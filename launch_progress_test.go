package main

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"power-mine/internal/domain"
)

func TestLaunchProgressEvents(t *testing.T) {
	var events []domain.LaunchEvent
	p := launchProgress{
		client: domain.PlayerSession{Name: "Alex", ProfileID: "test"},
		emit:   func(e domain.LaunchEvent) { events = append(events, e) },
	}
	p.advance(stageJava)
	p.advance(stagePlayer)
	p.advance(stageFiles)
	p.advance(stageClient)
	p.observe("[CHAT] Sound engine started")
	p.observe("Backend library: LWJGL version 3.3.1")
	p.observe("LWJGL Version: 3.3.1")
	p.observe("Reloading ResourceManager: vanilla")
	p.observe("Backend library: LWJGL")
	p.advance(stageWindow)
	p.observe("Sound engine started")
	p.advance(stageUnconfirmed)

	want := []string{"java", "player", "files", "client", "graphics", "resources", "window"}
	if len(events) != len(want) {
		t.Fatalf("unexpected events %+v", events)
	}
	for i, e := range events {
		status := domain.LaunchStarting
		if i >= 3 {
			status = domain.LaunchRunning
		}
		if e.Stage != want[i] || e.Status != status || e.PlayerName != "Alex" || e.ProfileID != "test" || e.Message == "" || e.Time == "" {
			t.Errorf("unexpected event at %d: %+v", i, e)
		}
	}
}

func TestConcurrentLaunchProgress(t *testing.T) {
	var events []string
	p := launchProgress{emit: func(e domain.LaunchEvent) { events = append(events, e.Stage) }}
	var group sync.WaitGroup
	group.Go(func() { p.observe("Sound engine started") })
	group.Go(func() { p.observe("Reloading ResourceManager: vanilla") })
	group.Go(func() { p.advance(stageWindow) })
	group.Wait()
	if len(events) == 0 || len(events) > 2 || events[len(events)-1] != "window" || (len(events) == 2 && events[0] != "resources") {
		t.Fatalf("expected at most one resource event before the window, got %v", events)
	}
}

func TestLaunchWindowWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var stages []string
		p := launchProgress{emit: func(e domain.LaunchEvent) { stages = append(stages, e.Stage) }}
		probes := 0
		p.watch(t.Context(), 123, func(pid int) bool {
			if pid != 123 {
				t.Errorf("probed PID %d", pid)
			}
			probes++
			return probes == 2
		})
		if probes != 2 || len(stages) != 1 || stages[0] != "window" {
			t.Fatalf("got %v after %d probes", stages, probes)
		}
	})
}

func TestLaunchWatchWithoutWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := NewApp()
		for _, id := range []string{"loading", "unknown", "exited"} {
			client := domain.PlayerSession{ID: id, Name: id, ProfileID: "shared"}
			app.players[id] = client
			p := app.newLaunchProgress(client)
			p.advance(stageClient)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go p.watch(ctx, 1, nil)
			switch id {
			case "loading":
				p.observe("Sound engine started")
			case "exited":
				cancel()
			}
		}
		time.Sleep(2*time.Minute + time.Second)
		synctest.Wait()
		want := map[string]launchStage{"loading": stageResources, "unknown": stageUnconfirmed, "exited": stageClient}
		for id, stage := range want {
			if got := app.players[id].LaunchMessage; got != launchStages[stage].message {
				t.Errorf("%s got %q, want %q", id, got, launchStages[stage].message)
			}
		}
	})
}
