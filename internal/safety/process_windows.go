//go:build windows

package safety

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

const stillActiveExitCode = 259 // STILL_ACTIVE

func inspectPID(pid int, fileModTime time.Time) pidStatus {
	if pid <= 0 {
		return pidDead
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return pidAccessDenied
		}
		return pidDead
	}
	defer windows.CloseHandle(h)

	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil || exitCode != stillActiveExitCode {
		return pidDead
	}

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err == nil {
		if ns := creation.Nanoseconds(); ns > 0 && isRecycledPID(time.Unix(0, ns), fileModTime) {
			return pidDead
		}
	}
	return pidAlive
}
