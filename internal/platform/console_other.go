//go:build !windows

package platform

import "os/exec"

// DisableConsole only applies to Windows console programs.
func DisableConsole(cmd *exec.Cmd) {}
