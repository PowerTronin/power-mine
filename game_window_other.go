//go:build !windows

package main

// Only Windows has a native game-window probe.
var gameWindowVisible func(int) bool
