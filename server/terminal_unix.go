//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package server

import (
	"os"

	"golang.org/x/sys/unix"
)

func terminalSize(f *os.File) (int, bool) {
	size, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, false
	}
	return int(size.Col), true
}
