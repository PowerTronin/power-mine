package main

import (
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"power-mine/internal/account"
	"power-mine/internal/domain"
	"power-mine/internal/minecraft"
)

func (a *App) ListPlayers() []domain.PlayerSession {
	a.launchMu.Lock()
	defer a.launchMu.Unlock()
	players := make([]domain.PlayerSession, 0, len(a.players))
	for _, player := range a.players {
		players = append(players, player)
	}
	sort.Slice(players, func(i, j int) bool { return players[i].AgentPort < players[j].AgentPort })
	return players
}

func (a *App) LaunchPlayer(profileID, serverID, name string) error {
	if err := a.ensureReady(); err != nil {
		return err
	}
	client, err := a.reservePlayer(profileID, serverID, strings.TrimSpace(name))
	if err != nil {
		return err
	}
	if _, err := a.launchClient(client); err != nil {
		a.emitLaunchEvent(domain.LaunchEvent{
			ProfileID: profileID, PlayerName: client.Name, Status: domain.LaunchFailed,
			Message: err.Error(), Time: time.Now().UTC().Format(time.RFC3339),
		})
		return err
	}
	return nil
}

func (a *App) reservePlayer(profileID, serverID, name string) (domain.PlayerSession, error) {
	if name == "" {
		return domain.PlayerSession{}, fmt.Errorf("enter a player name")
	}
	if err := account.Validate(domain.AccountConfig{Mode: domain.AccountOffline, OfflineName: name}); err != nil {
		return domain.PlayerSession{}, err
	}
	a.launchMu.Lock()
	defer a.launchMu.Unlock()
	key := localServerRunningKey(serverID)
	if a.running[key] == nil || a.stopping[key] {
		return domain.PlayerSession{}, fmt.Errorf("start the selected server first")
	}
	used := make(map[int]bool)
	for _, player := range a.players {
		if strings.EqualFold(player.Name, name) {
			return domain.PlayerSession{}, fmt.Errorf("player %s is already running", player.Name)
		}
		used[player.AgentPort] = true
	}
	// Leave the default agent port for the regular Play action.
	for port := 39277; port < 39377; port++ {
		if used[port] {
			continue
		}
		listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		listener.Close()
		player := domain.PlayerSession{
			ID: "player:" + rand.Text(), ProfileID: profileID, ServerID: serverID,
			Name: name, AgentPort: port, Status: domain.LaunchStarting,
		}
		a.players[player.ID] = player
		a.running[player.ID] = nil
		return player, nil
	}
	return domain.PlayerSession{}, fmt.Errorf("no free local agent port")
}

func (a *App) configurePlayer(client domain.PlayerSession, profile *domain.Profile, options *minecraft.LaunchOptions) error {
	server, err := a.serverService.Get(client.ServerID)
	if err != nil {
		return err
	}
	if server.MinecraftVersion != profile.MinecraftVersion {
		return fmt.Errorf("select a Minecraft %s profile for this server", server.MinecraftVersion)
	}
	args, err := minecraft.LocalJoinArgs(profile.MinecraftVersion, server.Port)
	if err != nil {
		return err
	}
	if err := a.waitForPlayerServer(server); err != nil {
		return err
	}
	options.Account = account.Normalize(domain.AccountConfig{Mode: domain.AccountOffline, OfflineName: client.Name})
	options.ExtraGameArgs = args
	options.NativeInstance = options.Account.OfflineUUID
	gameDir, err := a.playerDirectory(profile.ID, options.Account.OfflineUUID)
	if err != nil {
		return err
	}
	if err := preparePlayerDirectory(profile.GameDir, gameDir); err != nil {
		return err
	}
	profile.GameDir = gameDir
	return nil
}

func (a *App) playerDirectory(profileID, uuid string) (string, error) {
	if !filepath.IsLocal(profileID) || filepath.Base(profileID) != profileID || profileID == "." {
		return "", fmt.Errorf("invalid profile ID")
	}
	return filepath.Join(a.dataDir, "players", profileID, uuid), nil
}

// The server process is visible before Java has opened its game port.
func (a *App) waitForPlayerServer(server domain.LocalServer) error {
	key := localServerRunningKey(server.ID)
	address := fmt.Sprintf("127.0.0.1:%d", server.Port)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		a.launchMu.Lock()
		running := a.running[key] != nil && !a.stopping[key]
		a.launchMu.Unlock()
		if !running {
			return fmt.Errorf("local server stopped before the player could join")
		}
		conn, err := net.DialTimeout("tcp4", address, time.Second)
		if err == nil {
			conn.Close()
			return nil
		}
		select {
		case <-a.ctx.Done():
			return a.ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("server is not accepting connections on %s yet. Check the server logs and retry", address)
}

// Seed mods once, leaving the player's settings, saves and later edits intact.
func preparePlayerDirectory(source, target string) error {
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".new-player-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	mods := filepath.Join(source, "mods")
	if _, err := os.Stat(mods); err == nil {
		if err := os.CopyFS(filepath.Join(tmp, "mods"), os.DirFS(mods)); err != nil {
			return fmt.Errorf("copy profile mods: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmp, target)
}

func (a *App) StopPlayer(id string) error {
	a.launchMu.Lock()
	defer a.launchMu.Unlock()
	player, ok := a.players[id]
	cmd := a.running[id]
	if !ok || cmd == nil || cmd.Process == nil || player.Status != domain.LaunchRunning {
		return fmt.Errorf("player is not running")
	}
	if a.stopping[id] {
		return nil
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		if err := cmd.Process.Kill(); err != nil {
			return err
		}
	}
	a.stopping[id] = true
	return nil
}
