//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package server

import "os"

// Auto color conservatively stays off without a supported terminal probe.
func terminalSize(*os.File) (int, bool) { return 0, false }
