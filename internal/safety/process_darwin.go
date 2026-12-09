//go:build darwin

package safety

import (
	"errors"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func inspectPID(pid int, fileModTime time.Time) pidStatus {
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

	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err == nil && kp != nil && (kp.Proc.P_starttime.Sec > 0 || kp.Proc.P_starttime.Usec > 0) {
		if isRecycledPID(time.Unix(kp.Proc.P_starttime.Unix()), fileModTime) {
			return pidDead
		}
	}
	return pidAlive
}
