package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"power-mine/internal/domain"
)

func TestPlayersShareProfileWithIndependentSessions(t *testing.T) {
	app := NewApp()
	key := localServerRunningKey("test")
	if _, err := app.reservePlayer("profile", "test", "Alex"); err == nil {
		t.Fatal("joined a stopped server")
	}
	app.markLaunchRunning(key, &exec.Cmd{})
	if err := app.StopPlayer(key); err == nil {
		t.Fatal("player control accepted a server ID")
	}
	for _, name := range []string{"", "a", "Player 2", "../Player"} {
		if _, err := app.reservePlayer("profile", "test", name); err == nil {
			t.Fatalf("invalid player %q accepted", name)
		}
	}
	first, err := app.reservePlayer("profile", "test", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.reservePlayer("profile", "test", "ALEX"); err == nil {
		t.Fatal("duplicate name accepted")
	}
	second, err := app.reservePlayer("profile", "test", "Steve")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || first.AgentPort == second.AgentPort || first.AgentPort == 39276 {
		t.Fatalf("sessions overlap: %+v %+v", first, second)
	}
	app.markLaunchRunning(second.ID, &exec.Cmd{})
	app.releaseLaunch(first.ID)
	players := app.ListPlayers()
	if len(players) != 1 || players[0].ID != second.ID || players[0].Status != domain.LaunchRunning {
		t.Fatalf("wrong player state: %+v", players)
	}
	app.markLaunchStopping(key)
	if _, err := app.reservePlayer("profile", "test", "Alex"); err == nil {
		t.Fatal("joined a stopping server")
	}
}

func TestPlayerLaunchFailureReleasesReservation(t *testing.T) {
	app := NewApp()
	app.headless = true
	app.initServices(context.Background(), t.TempDir())
	app.markLaunchRunning(localServerRunningKey("test"), &exec.Cmd{})
	if err := app.LaunchPlayer("missing", "test", "Alex"); err == nil {
		t.Fatal("unexpected success for missing profile")
	}
	if len(app.ListPlayers()) != 0 || len(app.running) != 1 {
		t.Fatal("failed launch leaked a session")
	}
}

func TestPlayerDirectorySeedsModsOnceWithoutSaves(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "profile")
	if err := os.MkdirAll(filepath.Join(source, "mods"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(source, "saves"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "mods", "example.jar"), []byte("base"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, player := range []string{"Alex", "Steve"} {
		target := filepath.Join(root, "players", player)
		mod := filepath.Join(target, "mods", "example.jar")
		if err := preparePlayerDirectory(source, target); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(mod); err != nil || string(data) != "base" {
			t.Fatalf("bad copy %q: %v", data, err)
		}
		if _, err := os.Stat(filepath.Join(target, "saves")); !os.IsNotExist(err) {
			t.Fatal("copied saves")
		}
		if err := os.WriteFile(mod, []byte(player), 0644); err != nil {
			t.Fatal(err)
		}
		if err := preparePlayerDirectory(source, target); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(mod); err != nil || string(data) != player {
			t.Fatalf("overwrote %s changes", player)
		}
	}
}
