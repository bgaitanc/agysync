//go:build linux

package safety

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const linuxClockTicksPerSec = 100 // USER_HZ in the Linux procfs ABI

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

	statBytes, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		if os.IsNotExist(err) {
			return pidDead
		}
		return pidAlive
	}
	procStatBytes, err := os.ReadFile("/proc/stat")
	if err != nil {
		return pidAlive
	}

	state, startTime, ok := parseLinuxProcStat(string(statBytes), string(procStatBytes))
	if ok {
		if state == 'Z' || state == 'X' {
			return pidDead
		}
		if isRecycledPID(startTime, fileModTime) {
			return pidDead
		}
	}
	return pidAlive
}

// parseLinuxProcStat extracts the process state and start time from /proc/<pid>/stat
// and /proc/stat contents. Do not rely on /proc/<pid> directory mtime, which reflects
// procfs inode instantiation rather than process creation time.
func parseLinuxProcStat(statContent, procStatContent string) (state byte, startTime time.Time, ok bool) {
	rparen := strings.LastIndexByte(statContent, ')')
	if rparen < 0 || rparen+1 >= len(statContent) {
		return 0, time.Time{}, false
	}
	fields := strings.Fields(statContent[rparen+1:])
	// fields[0] is state (field 3 in proc(5)); fields[19] is starttime in ticks (field 22).
	if len(fields) <= 19 || len(fields[0]) == 0 {
		return 0, time.Time{}, false
	}
	state = fields[0][0]
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil || ticks < 0 {
		return state, time.Time{}, false
	}

	var btime int64
	var foundBtime bool
	for _, line := range strings.Split(procStatContent, "\n") {
		if !strings.HasPrefix(line, "btime ") {
			continue
		}
		valStr := strings.TrimSpace(strings.TrimPrefix(line, "btime "))
		if parsed, err := strconv.ParseInt(valStr, 10, 64); err == nil {
			btime = parsed
			foundBtime = true
		}
		break
	}
	if !foundBtime {
		return state, time.Time{}, false
	}

	startTime = time.Unix(btime, 0).Add(time.Duration(ticks) * (time.Second / linuxClockTicksPerSec))
	return state, startTime, true
}
