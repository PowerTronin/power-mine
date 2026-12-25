package platform

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// DisableConsole prevents java.exe from opening a console while keeping
// redirected streams and allowing the game to show its own windows.
func DisableConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
