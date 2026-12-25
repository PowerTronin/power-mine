//go:build !windows

package javasvc

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockInstall(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return errInstallBusy
	}
	return err
}
