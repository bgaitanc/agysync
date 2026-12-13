//go:build !unix && !windows

package ui

import "io"

func enableTerminal(_ io.Writer) bool { return false }

func tryEnableVT(_ io.Writer) {}
