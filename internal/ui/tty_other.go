//go:build !unix && !windows

package ui

import "io"

func isTerminal(_ io.Writer) bool { return false }

func enableTerminal(_ io.Writer) bool { return false }

func terminalWidth(_ io.Writer) int { return 0 }

func supportsUnicode() bool { return false }

func tryEnableVT(_ io.Writer) {}
