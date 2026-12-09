//go:build linux

package safety

import (
	"testing"
	"time"
)

func TestParseLinuxProcStat(t *testing.T) {
	const procStat = "cpu  0 0 0 0\nbtime 1700000000\nprocesses 100\n"

	tests := []struct {
		name      string
		stat      string
		procStat  string
		wantOK    bool
		wantState byte
		wantTime  time.Time
	}{
		{
			name:      "standard process",
			stat:      "96223 (language_server) S 96119 96119 96119 0 -1 4194304 0 0 0 0 1 2 3 4 20 0 1 0 250 0 0",
			procStat:  procStat,
			wantOK:    true,
			wantState: 'S',
			wantTime:  time.Unix(1700000000, 0).Add(250 * 10 * time.Millisecond),
		},
		{
			name:      "comm with spaces and parentheses",
			stat:      "1234 (worker (sub) 1) R 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 1000 0",
			procStat:  procStat,
			wantOK:    true,
			wantState: 'R',
			wantTime:  time.Unix(1700000000, 0).Add(10 * time.Second),
		},
		{
			name:      "zombie process",
			stat:      "42 (language_server) Z 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 500",
			procStat:  procStat,
			wantOK:    true,
			wantState: 'Z',
			wantTime:  time.Unix(1700000000, 0).Add(5 * time.Second),
		},
		{
			name:     "malformed stat missing rparen",
			stat:     "42 (broken S 1 2 3",
			procStat: procStat,
			wantOK:   false,
		},
		{
			name:     "too few fields",
			stat:     "42 (short) S 1 2 3",
			procStat: procStat,
			wantOK:   false,
		},
		{
			name:     "missing btime",
			stat:     "42 (ok) S 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 500",
			procStat: "cpu 0 0 0 0\n",
			wantOK:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st, tm, ok := parseLinuxProcStat(tc.stat, tc.procStat)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if st != tc.wantState {
				t.Fatalf("state = %q, want %q", st, tc.wantState)
			}
			if !tm.Equal(tc.wantTime) {
				t.Fatalf("startTime = %v, want %v", tm, tc.wantTime)
			}
		})
	}
}
