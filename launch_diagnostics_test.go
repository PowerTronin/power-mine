package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"power-mine/internal/domain"
	"power-mine/internal/minecraft"
)

const windowFailure = "Failed to create window: \r\nehn$a: GLFW error 65542: WGL: The driver does not appear to support OpenGL\r\n"

func TestClientGraphicsExit(t *testing.T) {
	app := NewApp()
	exit := errors.New("exit status 1")
	for _, tc := range []struct {
		name, out, stderr string
		err               error
		stopping          bool
		want              domain.LaunchStatus
		text              string
	}{
		{"handled window failure", windowFailure, "", nil, false, domain.LaunchFailed, "65542"},
		{"split streams", "Failed to create window:", "GLFW error 65542: WGL: The driver does not appear to support OpenGL", nil, false, domain.LaunchFailed, "65542"},
		{"version unavailable", "", "GLFW error 65543: WGL: OpenGL profile requested but unavailable", exit, false, domain.LaunchFailed, "65543"},
		{"user stopped", windowFailure, "", exit, true, domain.LaunchStopped, "stopped"},
		{"chat", "[CHAT] Failed to create window: GLFW error 65542: OpenGL", "", nil, false, domain.LaunchStopped, "stopped"},
		{"warning", "GLFW error 65543: OpenGL unavailable", "", nil, false, domain.LaunchStopped, "stopped"},
		{"unrelated", "GLFW error 65542: no Vulkan support", "", exit, false, domain.LaunchFailed, "exit status 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := domain.PlayerSession{ID: "test", ProfileID: "profile", Name: "TestPlayer"}
			progress := app.newLaunchProgress(client)
			out := app.streamLaunchOutput(progress, "stdout", io.NopCloser(strings.NewReader(tc.out)))
			diag := app.streamLaunchOutput(progress, "stderr", io.NopCloser(strings.NewReader(tc.stderr)))
			status, message, action := clientExitStatus(tc.err, tc.stopping, out, diag, minecraft.TrackLaunchLogs(t.TempDir()))
			if status != tc.want || !strings.Contains(message, tc.text) {
				t.Fatalf("got %s %q", status, message)
			}
			wantGraphics := tc.text == "65542" || tc.text == "65543"
			if wantGraphics != (action != nil && action.Kind == "graphics") {
				t.Fatalf("unexpected graphics action %+v", action)
			}
		})
	}
}

func TestClientGraphicsLatestLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "latest.log")
	if err := os.Mkdir(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(log minecraft.LaunchLogs, want domain.LaunchStatus) {
		t.Helper()
		status, message, action := clientExitStatus(nil, false, minecraft.LaunchDiagnostics{}, minecraft.LaunchDiagnostics{}, log)
		if status != want || (want == domain.LaunchFailed && !strings.Contains(message, "OpenGL")) {
			t.Fatalf("got %s %q, want %s", status, message, want)
		}
		if (want == domain.LaunchFailed) != (action != nil && action.Kind == "graphics") {
			t.Fatalf("unexpected graphics action %+v", action)
		}
	}
	log := minecraft.TrackLaunchLogs(dir)
	write(windowFailure)
	check(log, domain.LaunchFailed)
	log = minecraft.TrackLaunchLogs(dir)
	check(log, domain.LaunchStopped)
	write(windowFailure + "Starting a new session\n")
	check(log, domain.LaunchStopped)
	log = minecraft.TrackLaunchLogs(dir)
	write(windowFailure + strings.Repeat("x", 300))
	check(log, domain.LaunchFailed)
	log = minecraft.TrackLaunchLogs(dir)
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	write(strings.Repeat("x", 70000) + "\n" + windowFailure)
	check(log, domain.LaunchFailed)
}

func TestClientDiagnosticsExit(t *testing.T) {
	app := NewApp()
	exit := errors.New("exit status 1")
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "latest.log")
	if err := os.Mkdir(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	logs := minecraft.TrackLaunchLogs(dir)
	if err := os.WriteFile(path, []byte("Incompatible mods found!\nMod 'Test' (test) requires any version of mod 'API' (test-api), which is missing!"), 0600); err != nil {
		t.Fatal(err)
	}
	var empty minecraft.LaunchDiagnostics
	status, message, action := clientExitStatus(exit, false, empty, empty, logs)
	if status != domain.LaunchFailed || action == nil || action.Kind != "searchMod" || action.ModID != "test-api" || !strings.Contains(message, "'test-api'") {
		t.Fatalf("dependency error: %s %q", status, message)
	}
	logs = minecraft.TrackLaunchLogs(dir)
	errs := app.streamLaunchOutput(app.newLaunchProgress(domain.PlayerSession{}), "stderr", io.NopCloser(strings.NewReader("java.lang.OutOfMemoryError: Java heap space")))
	status, message, action = clientExitStatus(exit, false, empty, errs, logs)
	if status != domain.LaunchFailed || action == nil || action.Kind != "memory" || !strings.Contains(message, "raise Max memory") {
		t.Fatalf("heap error: %s %q", status, message)
	}
	status, message, action = clientExitStatus(exit, true, empty, errs, logs)
	if status != domain.LaunchStopped || action != nil {
		t.Fatalf("manual stop: %s %q", status, message)
	}
	status, message, action = clientExitStatus(exit, false, empty, empty, logs)
	if status != domain.LaunchFailed || action != nil || !strings.Contains(message, "exit status 1") {
		t.Fatalf("generic error: %s %q", status, message)
	}
}

func TestProfileJavaStatusMatchesLaunchWithoutSystemJava(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Java fixture uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	app := NewApp()
	app.initServices(t.Context(), dir)
	profile, err := app.CreateProfile(domain.ProfileInput{Name: "Test", MinecraftVersion: "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(wantPath string, managed bool) {
		t.Helper()
		status, err := app.GetProfileJavaRuntime(profile.ID)
		if err != nil {
			t.Fatal(err)
		}
		if status.Installed != (wantPath != "") || status.Managed != managed || status.JavaPath != wantPath || status.RequiredMajor != 17 {
			t.Fatalf("unexpected Java status %+v", status)
		}
		settings, err := app.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		path, major, err := app.javaPathForProfile(profile, settings.JavaPath)
		if path != wantPath || major != status.RequiredMajor || (err == nil) != status.Installed {
			t.Fatalf("launch path %q, major %d, error %v, status %+v", path, major, err, status)
		}
	}
	check("", false)
	java := filepath.Join(dir, "runtimes", "temurin-17", "current", "bin", "java")
	if err := os.MkdirAll(filepath.Dir(java), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(java, []byte("#!/bin/sh\necho 'openjdk version \"17.0.21\"' >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if fallback, err := app.ValidateJava(); err != nil || fallback.OK {
		t.Fatalf("expected a missing fallback, got %+v, %v", fallback, err)
	}
	check(java, true)
	settings, err := app.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.JavaPath = filepath.Join(dir, "custom-java")
	if err := os.Rename(java, settings.JavaPath); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	check(settings.JavaPath, false)
}

func TestProfileJavaSelection(t *testing.T) {
	app := NewApp()
	dir := t.TempDir()
	app.initServices(t.Context(), dir)
	legacy, err := app.CreateProfile(domain.ProfileInput{Name: "Legacy", MinecraftVersion: "1.12.2"})
	if err != nil {
		t.Fatal(err)
	}
	target, err := app.CreateProfile(domain.ProfileInput{Name: "Target", MinecraftVersion: "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id    string
		major int
	}{{legacy.ID, 21}, {target.ID, 8}, {target.ID, 21}} {
		if _, err := app.SetProfileJava(tc.id, tc.major); err == nil {
			t.Fatalf("accepted incompatible or absent runtime %d", tc.major)
		}
	}
	if runtime.GOOS == "windows" {
		return
	} // The executable fixture below is a shell script.
	bin := filepath.Join(dir, "runtimes", "temurin-21", "current", "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(bin, "java")
	if err := os.WriteFile(java, []byte("#!/bin/sh\necho 'openjdk version \"21.0.4\"' >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetProfileJava(target.ID, 21); err != nil {
		t.Fatal(err)
	}
	reopened := NewApp()
	reopened.initServices(t.Context(), dir)
	list, err := reopened.ListProfiles()
	if err != nil || list.SelectedProfileID != legacy.ID || list.Profiles[0].JavaMajor != 0 || list.Profiles[1].JavaMajor != 21 {
		t.Fatalf("unexpected profiles after restart: %+v %v", list, err)
	}
	saved, err := reopened.UpdateProfile(target.ID, domain.ProfileInput{Name: target.Name, MinecraftVersion: target.MinecraftVersion, Memory: domain.MemorySettings{MinMB: 1024, MaxMB: 6144}})
	if err != nil {
		t.Fatal(err)
	}
	path, major, err := reopened.javaPathForProfile(saved, "missing")
	if err != nil || major != 21 || path != java {
		t.Fatalf("launch runtime = %q %d %v", path, major, err)
	}
	reset, err := reopened.SetProfileJava(target.ID, 0)
	if err != nil || reset.JavaMajor != 0 || reset.Memory.MaxMB != 6144 {
		t.Fatalf("reset = %+v %v", reset, err)
	}
	if _, major, _ := reopened.javaPathForProfile(reset, "missing"); major != 17 {
		t.Fatalf("default major = %d", major)
	}
	if _, err := os.Stat(java); err != nil {
		t.Fatal(err)
	}
}
