package safety

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/i18n"
)

// RunningReasonKind identifies why Antigravity was detected as running.
type RunningReasonKind string

const (
	ReasonActivePID  RunningReasonKind = "pid"
	ReasonActivePort RunningReasonKind = "port"
)

// RunningProcessInfo describes a detected active Antigravity language server or daemon.
type RunningProcessInfo struct {
	File       string            `json:"file"`
	FileName   string            `json:"file_name"`
	PID        int               `json:"pid"`
	HTTPPort   int               `json:"http_port"`
	ReasonKind RunningReasonKind `json:"reason_kind"`
	Reason     string            `json:"reason"`
}

// FormatReason renders a localized description of why Antigravity was detected as running.
func (r *RunningProcessInfo) FormatReason(tr *i18n.Translator) string {
	if r == nil {
		return ""
	}
	if tr != nil {
		switch r.ReasonKind {
		case ReasonActivePID:
			return tr.T(i18n.KeyDaemonActivePID, r.PID, r.FileName)
		case ReasonActivePort:
			return tr.T(i18n.KeyDaemonActivePort, r.HTTPPort, r.FileName)
		}
	}
	return r.Reason
}

// RunningChecker checks whether Antigravity appears to be running against antigravityDir.
type RunningChecker func(antigravityDir string) (*RunningProcessInfo, error)

type pidStatus int

const (
	pidDead pidStatus = iota
	pidAlive
	pidAccessDenied
)

// pidReuseSlack allows minor clock or filesystem mtime jitter between process
// launch and daemon/*.json creation while reliably rejecting recycled PIDs.
const pidReuseSlack = 5 * time.Second

// inspectPIDFunc is a package-level hook so unit tests can simulate OS PID states.
var inspectPIDFunc = inspectPID

// isRecycledPID reports whether a live process started significantly after the
// daemon metadata file was written, indicating the OS recycled the recorded PID.
func isRecycledPID(startTime, fileModTime time.Time) bool {
	if startTime.IsZero() || fileModTime.IsZero() {
		return false
	}
	return startTime.After(fileModTime.Add(pidReuseSlack))
}

func activePort(httpPort, httpsPort int) int {
	if httpPort > 0 && isPortListening(httpPort) {
		return httpPort
	}
	if httpsPort > 0 && isPortListening(httpsPort) {
		return httpsPort
	}
	return 0
}

// CheckAntigravityRunning inspects <antigravityDir>/daemon/*.json for active PIDs or listening ports.
func CheckAntigravityRunning(antigravityDir string) (*RunningProcessInfo, error) {
	daemonDir := filepath.Join(antigravityDir, "daemon")
	entries, err := os.ReadDir(daemonDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read daemon dir %q: %w", daemonDir, err)
	}

	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		fullPath := filepath.Join(daemonDir, ent.Name())
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		var meta struct {
			PID       int `json:"pid"`
			HTTPPort  int `json:"httpPort"`
			HTTPSPort int `json:"httpsPort"`
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		var fileModTime time.Time
		if fi, err := ent.Info(); err == nil {
			fileModTime = fi.ModTime()
		}
		if meta.PID > 0 {
			switch inspectPIDFunc(meta.PID, fileModTime) {
			case pidAlive:
				return &RunningProcessInfo{
					File:       fullPath,
					FileName:   ent.Name(),
					PID:        meta.PID,
					HTTPPort:   meta.HTTPPort,
					ReasonKind: ReasonActivePID,
					Reason:     fmt.Sprintf("active process with PID %d (%s)", meta.PID, ent.Name()),
				}, nil
			case pidDead:
				// The recorded PID has exited (or was recycled by a newer process), so this
				// daemon file is stale; do not fall back to checking ephemeral local ports.
				continue
			case pidAccessDenied:
				if meta.HTTPPort > 0 || meta.HTTPSPort > 0 {
					if port := activePort(meta.HTTPPort, meta.HTTPSPort); port > 0 {
						return &RunningProcessInfo{
							File:       fullPath,
							FileName:   ent.Name(),
							PID:        meta.PID,
							HTTPPort:   port,
							ReasonKind: ReasonActivePort,
							Reason:     fmt.Sprintf("active local port %d (%s)", port, ent.Name()),
						}, nil
					}
					continue
				}
				return &RunningProcessInfo{
					File:       fullPath,
					FileName:   ent.Name(),
					PID:        meta.PID,
					HTTPPort:   meta.HTTPPort,
					ReasonKind: ReasonActivePID,
					Reason:     fmt.Sprintf("active process with PID %d (%s)", meta.PID, ent.Name()),
				}, nil
			}
		} else if port := activePort(meta.HTTPPort, meta.HTTPSPort); port > 0 {
			return &RunningProcessInfo{
				File:       fullPath,
				FileName:   ent.Name(),
				PID:        meta.PID,
				HTTPPort:   port,
				ReasonKind: ReasonActivePort,
				Reason:     fmt.Sprintf("active local port %d (%s)", port, ent.Name()),
			}, nil
		}
	}
	return nil, nil
}

func isPortListening(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 150*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
