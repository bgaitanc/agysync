//go:build unix

package ui

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func enableTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func tryEnableVT(_ io.Writer) {}
