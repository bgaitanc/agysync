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
	File       string
	FileName   string
	PID        int
	HTTPPort   int
	ReasonKind RunningReasonKind
	Reason     string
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
			PID      int `json:"pid"`
			HTTPPort int `json:"httpPort"`
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.PID > 0 && isPIDAlive(meta.PID) {
			return &RunningProcessInfo{
				File:       fullPath,
				FileName:   ent.Name(),
				PID:        meta.PID,
				HTTPPort:   meta.HTTPPort,
				ReasonKind: ReasonActivePID,
				Reason:     fmt.Sprintf("active process with PID %d (%s)", meta.PID, ent.Name()),
			}, nil
		}
		if meta.HTTPPort > 0 && isPortListening(meta.HTTPPort) {
			return &RunningProcessInfo{
				File:       fullPath,
				FileName:   ent.Name(),
				PID:        meta.PID,
				HTTPPort:   meta.HTTPPort,
				ReasonKind: ReasonActivePort,
				Reason:     fmt.Sprintf("active local port %d (%s)", meta.HTTPPort, ent.Name()),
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
