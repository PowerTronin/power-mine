package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowSearch struct {
	pid   uint32
	found bool
}

// NewCallback allocations last for the lifetime of the launcher. Reuse a
// single synchronous EnumWindows callback for all concurrent Java processes.
var checkGameWindow = windows.NewCallback(func(hwnd windows.HWND, search *windowSearch) uintptr {
	var owner uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err != nil || owner != search.pid || !windows.IsWindowVisible(hwnd) {
		return 1
	}
	var name [64]uint16
	if n, err := windows.GetClassName(hwnd, &name[0], int32(len(name))); err == nil {
		switch windows.UTF16ToString(name[:n]) {
		case "GLFW30", "LWJGL":
			search.found = true
			return 0
		}
	}
	return 1
})

func gameWindowVisible(pid int) bool {
	search := windowSearch{pid: uint32(pid)}
	_ = windows.EnumWindows(checkGameWindow, unsafe.Pointer(&search))
	return search.found
}
