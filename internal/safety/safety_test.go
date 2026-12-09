package safety

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckAntigravityRunning(t *testing.T) {
	tmp := t.TempDir()
	daemonDir := filepath.Join(tmp, "daemon")
	if err := os.MkdirAll(daemonDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// No files -> not running
	info, err := CheckAntigravityRunning(tmp)
	if err != nil || info != nil {
		t.Fatalf("expected nil running info, got (%+v, %v)", info, err)
	}

	// Write current test process PID -> must detect running
	pidJSON := fmt.Sprintf(`{"pid": %d, "httpPort": 0}`, os.Getpid())
	hubFile := filepath.Join(daemonDir, "hub_test.json")
	if err := os.WriteFile(hubFile, []byte(pidJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err = CheckAntigravityRunning(tmp)
	if err != nil {
		t.Fatalf("CheckAntigravityRunning error: %v", err)
	}
	if info == nil || info.PID != os.Getpid() || info.ReasonKind != ReasonActivePID {
		t.Fatalf("expected PID %d detected, got %+v", os.Getpid(), info)
	}

	// Dead PID + closed port -> not running
	deadJSON := `{"pid": 99999999, "httpPort": 1}`
	if err := os.WriteFile(hubFile, []byte(deadJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = CheckAntigravityRunning(tmp)
	if err != nil || info != nil {
		t.Fatalf("expected nil for dead PID, got (%+v, %v)", info, err)
	}

	// Dead PID + unrelated local TCP listeners on httpPort and httpsPort -> must NOT trigger false positive
	lnHTTP, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lnHTTP.Close()
	lnHTTPS, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lnHTTPS.Close()

	httpPort := lnHTTP.Addr().(*net.TCPAddr).Port
	httpsPort := lnHTTPS.Addr().(*net.TCPAddr).Port
	staleWithActivePorts := fmt.Sprintf(`{"pid": 99999999, "httpPort": %d, "httpsPort": %d}`, httpPort, httpsPort)
	if err := os.WriteFile(hubFile, []byte(staleWithActivePorts), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = CheckAntigravityRunning(tmp)
	if err != nil || info != nil {
		t.Fatalf("expected nil when PID is dead even if ephemeral ports are bound, got (%+v, %v)", info, err)
	}

	// Zero/missing PID + active port -> must detect ReasonActivePort
	noPIDActivePort := fmt.Sprintf(`{"pid": 0, "httpPort": %d}`, httpPort)
	if err := os.WriteFile(hubFile, []byte(noPIDActivePort), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = CheckAntigravityRunning(tmp)
	if err != nil {
		t.Fatalf("CheckAntigravityRunning error: %v", err)
	}
	if info == nil || info.ReasonKind != ReasonActivePort || info.HTTPPort != httpPort {
		t.Fatalf("expected ReasonActivePort on %d, got %+v", httpPort, info)
	}

	// Recycled PID: live current PID + active port, but daemon file is 24h older than process start -> not running
	recycledJSON := fmt.Sprintf(`{"pid": %d, "httpPort": %d, "httpsPort": %d}`, os.Getpid(), httpPort, httpsPort)
	if err := os.WriteFile(hubFile, []byte(recycledJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(hubFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	info, err = CheckAntigravityRunning(tmp)
	if err != nil || info != nil {
		t.Fatalf("expected nil for recycled PID on stale daemon file, got (%+v, %v)", info, err)
	}
}

func TestCheckAntigravityRunning_AccessDenied(t *testing.T) {
	orig := inspectPIDFunc
	t.Cleanup(func() { inspectPIDFunc = orig })
	inspectPIDFunc = func(int, time.Time) pidStatus {
		return pidAccessDenied
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	activePortNum := ln.Addr().(*net.TCPAddr).Port

	lnClosed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPortNum := lnClosed.Addr().(*net.TCPAddr).Port
	_ = lnClosed.Close()

	tests := []struct {
		name       string
		json       string
		wantNil    bool
		wantKind   RunningReasonKind
		wantPort   int
	}{
		{
			name:    "access denied with closed port",
			json:    fmt.Sprintf(`{"pid": 1234, "httpPort": %d}`, closedPortNum),
			wantNil: true,
		},
		{
			name:     "access denied with active port",
			json:     fmt.Sprintf(`{"pid": 1234, "httpPort": %d}`, activePortNum),
			wantKind: ReasonActivePort,
			wantPort: activePortNum,
		},
		{
			name:     "access denied with active httpsPort fallback",
			json:     fmt.Sprintf(`{"pid": 1234, "httpPort": %d, "httpsPort": %d}`, closedPortNum, activePortNum),
			wantKind: ReasonActivePort,
			wantPort: activePortNum,
		},
		{
			name:     "access denied with no ports recorded fails safe",
			json:     `{"pid": 1234}`,
			wantKind: ReasonActivePID,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			daemonDir := filepath.Join(tmp, "daemon")
			if err := os.MkdirAll(daemonDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(daemonDir, "hub_test.json"), []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			info, err := CheckAntigravityRunning(tmp)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantNil {
				if info != nil {
					t.Fatalf("expected nil, got %+v", info)
				}
				return
			}
			if info == nil || info.ReasonKind != tc.wantKind || info.HTTPPort != tc.wantPort {
				t.Fatalf("got %+v, want kind=%q port=%d", info, tc.wantKind, tc.wantPort)
			}
		})
	}
}

func TestIsRecycledPID(t *testing.T) {
	base := time.Unix(1700000000, 0)
	tests := []struct {
		name        string
		startTime   time.Time
		fileModTime time.Time
		want        bool
	}{
		{name: "zero startTime", startTime: time.Time{}, fileModTime: base, want: false},
		{name: "zero fileModTime", startTime: base, fileModTime: time.Time{}, want: false},
		{name: "started before file", startTime: base.Add(-10 * time.Second), fileModTime: base, want: false},
		{name: "within slack", startTime: base.Add(pidReuseSlack), fileModTime: base, want: false},
		{name: "beyond slack", startTime: base.Add(pidReuseSlack + time.Millisecond), fileModTime: base, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRecycledPID(tc.startTime, tc.fileModTime); got != tc.want {
				t.Fatalf("isRecycledPID(%v, %v) = %v, want %v", tc.startTime, tc.fileModTime, got, tc.want)
			}
		})
	}
}

func TestCreateAndRestoreBackup(t *testing.T) {
	tmp := t.TempDir()
	agyDir := filepath.Join(tmp, "antigravity")
	cfgDir := filepath.Join(tmp, "config")
	backupRoot := filepath.Join(tmp, "backups")

	mustWrite := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	sumPath := filepath.Join(agyDir, "conversation_summaries.db")
	conv1DB := filepath.Join(agyDir, "conversations", "uuid-1.db")
	conv1Brain := filepath.Join(agyDir, "brain", "uuid-1", "note.md")
	proj1 := filepath.Join(cfgDir, "projects", "p1.json")
	geminiMD := filepath.Join(filepath.Dir(cfgDir), "GEMINI.md")
	skill1 := filepath.Join(cfgDir, "skills", "skill-a", "SKILL.md")

	mustWrite(sumPath, "orig-summaries")
	mustWrite(conv1DB, "orig-conv1")
	mustWrite(conv1Brain, "orig-brain")
	mustWrite(proj1, `{"id":"p1"}`)
	mustWrite(geminiMD, "# orig global rule")
	mustWrite(skill1, "orig skill a")

	bp, _, err := CreatePreSyncBackup(backupRoot, agyDir, cfgDir, []string{"uuid-1", "uuid-new"}, 2)
	if err != nil {
		t.Fatalf("CreatePreSyncBackup failed: %v", err)
	}

	// Simulate pull modifying existing files and creating new ones
	mustWrite(sumPath, "modified-summaries")
	mustWrite(conv1DB, "modified-conv1")
	mustWrite(geminiMD, "# modified global rule")
	mustWrite(skill1, "modified skill a")
	newConvDB := filepath.Join(agyDir, "conversations", "uuid-new.db")
	newBrainDir := filepath.Join(agyDir, "brain", "uuid-new")
	newSkillDir := filepath.Join(cfgDir, "skills", "skill-new")
	mustWrite(newConvDB, "new-conv")
	mustWrite(filepath.Join(newBrainDir, "x.md"), "new-brain")
	mustWrite(filepath.Join(newSkillDir, "SKILL.md"), "new skill")

	if err := RecordCreatedPaths(bp, []string{newConvDB, newBrainDir, newSkillDir}); err != nil {
		t.Fatalf("RecordCreatedPaths failed: %v", err)
	}

	if err := RestoreBackup(bp, true); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}

	gotSum, _ := os.ReadFile(sumPath)
	if string(gotSum) != "orig-summaries" {
		t.Fatalf("summaries not restored: %q", string(gotSum))
	}
	gotConv1, _ := os.ReadFile(conv1DB)
	if string(gotConv1) != "orig-conv1" {
		t.Fatalf("conv1 not restored: %q", string(gotConv1))
	}
	gotGemini, _ := os.ReadFile(geminiMD)
	if string(gotGemini) != "# orig global rule" {
		t.Fatalf("GEMINI.md not restored: %q", string(gotGemini))
	}
	gotSkill1, _ := os.ReadFile(skill1)
	if string(gotSkill1) != "orig skill a" {
		t.Fatalf("skill-a not restored: %q", string(gotSkill1))
	}
	if _, err := os.Stat(newConvDB); !os.IsNotExist(err) {
		t.Fatalf("expected newly created %q to be removed on restore", newConvDB)
	}
	if _, err := os.Stat(newBrainDir); !os.IsNotExist(err) {
		t.Fatalf("expected newly created %q to be removed on restore", newBrainDir)
	}
	if _, err := os.Stat(newSkillDir); !os.IsNotExist(err) {
		t.Fatalf("expected newly created %q to be removed on restore", newSkillDir)
	}
}
