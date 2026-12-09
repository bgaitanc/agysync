//go:build unix && !linux && !darwin

package safety

import (
	"errors"
	"syscall"
	"time"
)

func inspectPID(pid int, _ time.Time) pidStatus {
	if pid <= 0 {
		return pidDead
	}
	err := syscall.Kill(pid, 0)
	if errors.Is(err, syscall.EPERM) {
		return pidAccessDenied
	}
	if err != nil {
		return pidDead
	}
	return pidAlive
}
