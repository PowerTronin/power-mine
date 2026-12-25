package platform

import (
	"bytes"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDisableConsoleKeepsRedirectedStreams(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "cmd.exe", "/D", "/Q")
	DisableConsole(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatal("expected CREATE_NO_WINDOW")
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdin = strings.NewReader("echo client-output\r\necho client-error 1>&2\r\nexit 0\r\n")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "client-output") || !strings.Contains(stderr.String(), "client-error") {
		t.Fatalf("stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}

func TestDisableConsolePreservesProcessFlags(t *testing.T) {
	cmd := &exec.Cmd{SysProcAttr: &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}}
	DisableConsole(cmd)
	if flags := cmd.SysProcAttr.CreationFlags; flags != windows.CREATE_NEW_PROCESS_GROUP|windows.CREATE_NO_WINDOW {
		t.Fatalf("unexpected creation flags %#x", flags)
	}
}
