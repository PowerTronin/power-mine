package javasvc

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"power-mine/internal/domain"
)

func TestParseJavaVersion(t *testing.T) {
	tests := map[string]string{
		`java version "21.0.5" 2024-10-15 LTS`: "21.0.5",
		`openjdk version "17.0.12" 2024-07-16`: "17.0.12",
		`openjdk 23.0.1 2024-10-15`:            "23.0.1",
		`some unexpected version output`:       "",
	}

	for input, want := range tests {
		if got := parseJavaVersion(input); got != want {
			t.Fatalf("parseJavaVersion(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestJavaVersionWithEnvironmentOptions(t *testing.T) {
	output := []byte("NOTE: Picked up JDK_JAVA_OPTIONS: -Xms64m\r\n" +
		"Picked up JAVA_TOOL_OPTIONS: -XX:ActiveProcessorCount=4\r\n" +
		"Picked up _JAVA_OPTIONS: -Xmx1g\r\n" +
		"openjdk version \"17.0.20.1\" 2026-08-18\r\n")
	if got := parseJavaVersion(normalizeJavaOutput(output)); got != "17.0.20.1" {
		t.Fatalf("unexpected Java version %q", got)
	}
}

func TestMajorVersion(t *testing.T) {
	tests := map[string]int{
		"1.8.0_482":       8,
		"8.0.482":         8,
		"17.0.12":         17,
		"21.0.11+10-LTS":  21,
		"unexpected text": 0,
	}

	for input, want := range tests {
		if got := MajorVersion(input); got != want {
			t.Fatalf("MajorVersion(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestCompatibleMajor(t *testing.T) {
	if !CompatibleMajor(8, 8) {
		t.Fatal("Java 8 should satisfy Java 8 requirement")
	}
	if CompatibleMajor(21, 8) {
		t.Fatal("Java 21 should not satisfy legacy Java 8 requirement")
	}
	if !CompatibleMajor(21, 17) {
		t.Fatal("Java 21 should satisfy Java 17 requirement")
	}
}

func TestAdoptiumPlatformMapping(t *testing.T) {
	if got, err := adoptiumOS("darwin"); err != nil || got != "mac" {
		t.Fatalf("adoptiumOS(darwin) = %q, %v; want mac, nil", got, err)
	}
	if got, err := adoptiumOS("linux"); err != nil || got != "linux" {
		t.Fatalf("adoptiumOS(linux) = %q, %v; want linux, nil", got, err)
	}
	if got, err := adoptiumOS("windows"); err != nil || got != "windows" {
		t.Fatalf("adoptiumOS(windows) = %q, %v; want windows, nil", got, err)
	}
	if got, err := adoptiumArch("amd64"); err != nil || got != "x64" {
		t.Fatalf("adoptiumArch(amd64) = %q, %v; want x64, nil", got, err)
	}
	if got, err := adoptiumArch("arm64"); err != nil || got != "aarch64" {
		t.Fatalf("adoptiumArch(arm64) = %q, %v; want aarch64, nil", got, err)
	}
}

func TestStripPathComponentsRejectsUnsafePaths(t *testing.T) {
	got, ok := stripPathComponents("jdk-21/bin/java", 1)
	if !ok || got != filepath.Join("bin", "java") {
		t.Fatalf("stripPathComponents returned %q, %v; want bin/java, true", got, ok)
	}
	if _, ok := stripPathComponents("../jdk/bin/java", 1); ok {
		t.Fatal("stripPathComponents should reject parent traversal")
	}
	if _, ok := stripPathComponents("/jdk/bin/java", 1); ok {
		t.Fatal("stripPathComponents should reject absolute paths")
	}
}

func TestFindJavaExecutableFindsNestedRuntime(t *testing.T) {
	root := t.TempDir()
	javaPath := filepath.Join(root, "Contents", "Home", "bin", "java")
	if err := os.MkdirAll(filepath.Dir(javaPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(javaPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := findJavaExecutable(root)
	if err != nil {
		t.Fatalf("findJavaExecutable returned error: %v", err)
	}
	if got != javaPath {
		t.Fatalf("findJavaExecutable = %q, want %q", got, javaPath)
	}
}

func TestExtractZipFindsWindowsJavaExecutable(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "temurin.zip")
	archiveFile, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(archiveFile)
	entry, err := writer.Create("jdk-21/bin/java.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("windows executable")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archiveFile.Close(); err != nil {
		t.Fatal(err)
	}

	installDir := filepath.Join(root, "runtime")
	if err := extractRuntimeArchive(context.Background(), archivePath, installDir, 1); err != nil {
		t.Fatalf("extractRuntimeArchive returned error: %v", err)
	}

	got, err := findJavaExecutable(installDir)
	if err != nil {
		t.Fatalf("findJavaExecutable returned error: %v", err)
	}
	want := filepath.Join(installDir, "bin", "java.exe")
	if got != want {
		t.Fatalf("findJavaExecutable = %q, want %q", got, want)
	}
}

func TestScaledPercent(t *testing.T) {
	if got := scaledPercent(50, 100, 10, 72); got != 46 {
		t.Fatalf("scaledPercent = %d, want 46", got)
	}
	if got := scaledPercent(100, 100, 10, 72); got != 82 {
		t.Fatalf("scaledPercent complete = %d, want 82", got)
	}
}

func TestJavaDownloadRecoversFromInterruptedTransfer(t *testing.T) {
	payload := strings.Repeat("x", 256*1024)
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			io.WriteString(w, payload[:100])
			return
		}
		if r.Header.Get("Range") != "bytes=100-" {
			t.Errorf("missing resume offset: %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 100-%d/%d", len(payload)-1, len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		io.WriteString(w, payload[100:])
	}))
	defer server.Close()
	dir := t.TempDir()
	s := NewService(dir)
	asset := temurinPackage{Link: server.URL, Size: int64(len(payload)), Checksum: fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
	path := filepath.Join(dir, "runtime.zip")
	ctx := context.Background()
	err := retryJavaRequest(ctx, func() error {
		return s.ensureArchive(ctx, path, asset, func(domain.JavaInstallProgress) {})
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts := attempts.Load(); attempts != 2 {
		t.Fatalf("got %d attempts, want 2", attempts)
	}
	if ok, err := validArchive(path, asset); !ok || err != nil {
		t.Fatalf("invalid archive: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("temporary files left after retry: %v %v", files, err)
	}
}

func TestJavaInstallReportsStageAndCause(t *testing.T) {
	cause := javaHTTPError{"Java package download", 403}
	attempts := 0
	err := retryJavaRequest(context.Background(), func() error { attempts++; return cause })
	if attempts != 1 {
		t.Fatalf("retried a permanent failure %d times", attempts)
	}
	var event domain.JavaInstallProgress
	result := emitError(func(e domain.JavaInstallProgress) { event = e }, "download", "Could not download Java runtime", err)
	if !errors.Is(result, cause) || !event.Done || event.Stage != "download" || event.Error != result.Error() ||
		!strings.Contains(event.Error, "Could not download Java runtime") || !strings.Contains(event.Error, "HTTP 403") {
		t.Fatalf("unexpected failure: %v %+v", result, event)
	}
}
