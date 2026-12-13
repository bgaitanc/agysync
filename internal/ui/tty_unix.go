//go:build unix

package ui

import (
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func enableTerminal(w io.Writer) bool {
	return isTerminal(w)
}

func terminalWidth(w io.Writer) int {
	f, ok := w.(*os.File)
	if !ok {
		return 0
	}
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 {
		return 0
	}
	return int(ws.Col)
}

func supportsUnicode() bool {
	term := strings.ToLower(strings.TrimSpace(os.Getenv("TERM")))
	switch term {
	case "dumb", "linux", "vt100", "vt220", "cons25":
		return false
	}
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			low := strings.ToLower(val)
			return strings.Contains(low, "utf-8") || strings.Contains(low, "utf8")
		}
	}
	return true
}

func tryEnableVT(_ io.Writer) {}
