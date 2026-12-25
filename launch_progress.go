package main

import (
	"context"
	"strings"
	"sync"
	"time"

	"power-mine/internal/domain"
)

type launchStage int

const (
	stageJava launchStage = iota + 1
	stagePlayer
	stageFiles
	stageClient
	stageGraphics
	stageResources
	stageWindow
	stageUnconfirmed
)

var launchStages = [...]struct{ key, message string }{
	stageJava:        {"java", "Checking Java runtime"},
	stagePlayer:      {"player", "Waiting for server and preparing player files"},
	stageFiles:       {"files", "Preparing libraries and game files"},
	stageClient:      {"client", "Starting Minecraft"},
	stageGraphics:    {"graphics", "Initializing graphics"},
	stageResources:   {"resources", "Minecraft started loading resources"},
	stageWindow:      {"window", "Minecraft window opened"},
	stageUnconfirmed: {"unconfirmed", "Minecraft is running. Window status unknown."},
}

// The process lifecycle and game startup are independent. In particular,
// running means that Java exists and can be stopped, not that it has a window.
type launchProgress struct {
	mu     sync.Mutex
	stage  launchStage
	client domain.PlayerSession
	emit   func(domain.LaunchEvent)
}

func (a *App) newLaunchProgress(client domain.PlayerSession) *launchProgress {
	return &launchProgress{client: client, emit: func(event domain.LaunchEvent) {
		if client.Name != "" {
			a.launchMu.Lock()
			if session, ok := a.players[client.ID]; ok {
				session.LaunchMessage = event.Message
				a.players[client.ID] = session
			}
			a.launchMu.Unlock()
		}
		a.emitLaunchEvent(event)
	}}
}

// stdout, stderr and the native window probe can arrive in any order.
func (p *launchProgress) advance(stage launchStage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if stage <= p.stage || p.stage == stageWindow || (stage == stageUnconfirmed && p.stage == stageResources) {
		return
	}
	p.stage = stage
	status := domain.LaunchStarting
	if stage >= stageClient {
		status = domain.LaunchRunning
	}
	step := launchStages[stage]
	p.emit(domain.LaunchEvent{
		PlayerName: p.client.Name, ProfileID: p.client.ProfileID,
		Status: status, Stage: step.key, Message: step.message,
		Time: time.Now().UTC().Format(time.RFC3339),
	})
}

func (p *launchProgress) observe(line string) {
	if strings.Contains(line, "[CHAT") {
		return
	}
	switch {
	case strings.Contains(line, "Reloading ResourceManager:") || strings.Contains(line, "Sound engine started"):
		p.advance(stageResources)
	case strings.Contains(line, "Backend library: LWJGL") || strings.Contains(line, "LWJGL Version:"):
		p.advance(stageGraphics)
	}
}

// Stop polling on exit even for a failed startup with no game window. If the
// platform has no native probe, resource loading is the last observable step.
func (p *launchProgress) watch(ctx context.Context, pid int, visible func(int) bool) {
	timeout := time.NewTimer(2 * time.Minute)
	defer timeout.Stop()
	var tick <-chan time.Time
	if visible != nil {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		tick = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timeout.C:
			p.advance(stageUnconfirmed)
			return
		case <-tick:
			if visible(pid) {
				p.advance(stageWindow)
				return
			}
		}
	}
}
