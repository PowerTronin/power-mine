package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

const (
	AppName        = "Power Mine"
	LinuxAppDir    = "power-mine"
	macOSAppSubdir = "Library/Application Support/Power Mine"
)

func AppDataDir() (string, error) {
	if dataDir := os.Getenv("POWER_MINE_DATA_DIR"); dataDir != "" {
		return filepath.Clean(dataDir), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return appDataDir(runtime.GOOS, home, os.Getenv("XDG_DATA_HOME"), os.Getenv("LOCALAPPDATA"))
}

func appDataDir(goos string, home string, dataHome string, localAppData string) (string, error) {
	switch goos {
	case "darwin":
		return filepath.Join(home, macOSAppSubdir), nil
	case "linux":
		if dataHome != "" {
			return filepath.Join(dataHome, LinuxAppDir), nil
		}
		return filepath.Join(home, ".local", "share", LinuxAppDir), nil
	case "windows":
		if localAppData != "" {
			return filepath.Join(localAppData, AppName), nil
		}
		if home != "" {
			return filepath.Join(home, "AppData", "Local", AppName), nil
		}
		return "", errors.New("unable to determine Windows app data directory")
	default:
		return "", errors.New("unsupported platform for Power Mine MVP")
	}
}

func ProfileGameDir(dataDir string, profileID string) string {
	return filepath.Join(dataDir, "instances", profileID, "minecraft")
}

func LocalServerDir(dataDir string, serverID string) string {
	return filepath.Join(dataDir, "servers", serverID)
}
