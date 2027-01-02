package webui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/syncer"
)

// JobInfo describes a background operation tracked by JobManager.
type JobInfo struct {
	ID         string     `json:"id"`
	Op         string     `json:"op"`
	Status     string     `json:"status"` // "running", "completed", "failed", "canceled"
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`
	HintCode   string     `json:"hint_code,omitempty"`
}

// SSEEvent represents a single event broadcast over GET /api/v1/events.
type SSEEvent struct {
	Type      string    `json:"type"`
	JobID     string    `json:"job_id,omitempty"`
	Op        string    `json:"op,omitempty"`
	Payload   any       `json:"payload,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// JobManager serializes background jobs and broadcasts events to SSE subscribers.
type JobManager struct {
	mu          sync.Mutex
	active      *JobInfo
	cancel      context.CancelFunc
	subscribers map[chan SSEEvent]struct{}
}

// NewJobManager constructs an empty JobManager.
func NewJobManager() *JobManager {
	return &JobManager{
		subscribers: make(map[chan SSEEvent]struct{}),
	}
}

func newJobID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Active returns a snapshot of the active or most recent job.
func (jm *JobManager) Active() *JobInfo {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	if jm.active == nil {
		return nil
	}
	cp := *jm.active
	if jm.active.FinishedAt != nil {
		t := *jm.active.FinishedAt
		cp.FinishedAt = &t
	}
	return &cp
}

// IsRunning reports whether a job is currently executing.
func (jm *JobManager) IsRunning() bool {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	return jm.active != nil && jm.active.Status == "running"
}

// Subscribe registers a listener channel for SSE events.
func (jm *JobManager) Subscribe(ctx context.Context) (<-chan SSEEvent, func()) {
	ch := make(chan SSEEvent, 64)
	jm.mu.Lock()
	jm.subscribers[ch] = struct{}{}
	jm.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			jm.mu.Lock()
			delete(jm.subscribers, ch)
			close(ch)
			jm.mu.Unlock()
		})
	}
	go func() {
		<-ctx.Done()
		unsub()
	}()
	return ch, unsub
}

// Broadcast sends an event non-blockingly to all connected SSE subscribers.
func (jm *JobManager) Broadcast(ev SSEEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	jm.mu.Lock()
	defer jm.mu.Unlock()
	for ch := range jm.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop oldest-style pressure only if client stalled so backend never blocks.
		}
	}
}

// StartJob launches fn in a goroutine with a cancellable context derived from parentCtx.
func (jm *JobManager) StartJob(
	parentCtx context.Context,
	op string,
	fn func(ctx context.Context, emit func(evType string, payload any)) (any, error),
) (JobInfo, error) {
	jm.mu.Lock()
	if jm.active != nil && jm.active.Status == "running" {
		cur := jm.active.Op
		jm.mu.Unlock()
		return JobInfo{}, errors.New(app.ErrOperationInProgress.Error() + ": " + cur)
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	jobCtx, cancel := context.WithCancel(parentCtx)
	info := JobInfo{
		ID:        newJobID(),
		Op:        op,
		Status:    "running",
		StartedAt: time.Now().UTC(),
	}
	activeCopy := info
	jm.active = &activeCopy
	jm.cancel = cancel
	jm.mu.Unlock()

	jm.Broadcast(SSEEvent{
		Type:    "job_started",
		JobID:   info.ID,
		Op:      info.Op,
		Payload: info,
	})

	go func() {
		emit := func(evType string, payload any) {
			jm.Broadcast(SSEEvent{
				Type:    evType,
				JobID:   info.ID,
				Op:      info.Op,
				Payload: payload,
			})
		}

		res, err := fn(jobCtx, emit)
		now := time.Now().UTC()

		jm.mu.Lock()
		cancel()
		jm.cancel = nil
		var finalInfo JobInfo
		if jm.active != nil && jm.active.ID == info.ID {
			jm.active.FinishedAt = &now
			switch {
			case err == nil:
				jm.active.Status = "completed"
			case errors.Is(err, context.Canceled) || errors.Is(jobCtx.Err(), context.Canceled):
				jm.active.Status = "canceled"
				jm.active.Error = err.Error()
			default:
				jm.active.Status = "failed"
				_, _, hint := classifyError(err)
				jm.active.Error = err.Error()
				jm.active.HintCode = hint
			}
			finalInfo = *jm.active
		}
		jm.mu.Unlock()

		switch finalInfo.Status {
		case "completed":
			jm.Broadcast(SSEEvent{
				Type:  "job_completed",
				JobID: info.ID,
				Op:    info.Op,
				Payload: map[string]any{
					"job":    finalInfo,
					"result": res,
				},
			})
		case "canceled":
			jm.Broadcast(SSEEvent{
				Type:  "job_canceled",
				JobID: info.ID,
				Op:    info.Op,
				Payload: map[string]any{
					"job": finalInfo,
				},
			})
		default:
			_, code, hint := classifyError(err)
			jm.Broadcast(SSEEvent{
				Type:  "job_failed",
				JobID: info.ID,
				Op:    info.Op,
				Payload: map[string]any{
					"job":       finalInfo,
					"code":      code,
					"error":     finalInfo.Error,
					"hint_code": hint,
				},
			})
		}
	}()

	return info, nil
}

// Cancel cancels the currently running job if jobID matches (or any running job when jobID is empty).
func (jm *JobManager) Cancel(jobID string) bool {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	if jm.active == nil || jm.active.Status != "running" || jm.cancel == nil {
		return false
	}
	if jobID != "" && jm.active.ID != jobID {
		return false
	}
	jm.cancel()
	return true
}

func classifyError(err error) (status int, code string, hint string) {
	if err == nil {
		return http.StatusOK, "", ""
	}
	var (
		cfgMissing *app.ConfigMissingError
		parseErr   *ignore.ParseError
	)
	switch {
	case errors.As(err, &parseErr):
		return http.StatusBadRequest, "ignore_parse_error", ""
	case errors.Is(err, os.ErrExist):
		return http.StatusConflict, "already_exists", ""
	case errors.Is(err, app.ErrOperationInProgress) || strings.Contains(err.Error(), app.ErrOperationInProgress.Error()):
		return http.StatusConflict, "operation_in_progress", ""
	case errors.Is(err, syncer.ErrAntigravityRunning):
		return http.StatusConflict, "antigravity_running", ""
	case errors.Is(err, app.ErrNoBackupsToRestore):
		return http.StatusNotFound, "no_backups", ""
	case errors.As(err, &cfgMissing):
		return http.StatusPreconditionFailed, "config_missing", ""
	case errors.Is(err, config.ErrUnknownKey),
		errors.Is(err, config.ErrInvalidValue),
		errors.Is(err, config.ErrInvalidRootName),
		errors.Is(err, config.ErrRootNotFound):
		return http.StatusBadRequest, "invalid_config", ""
	}
	if isGitAuthError(err.Error()) {
		return http.StatusBadGateway, "git_auth_failed", "git_auth_required"
	}
	return http.StatusInternalServerError, "internal_error", ""
}

func isGitAuthError(msg string) bool {
	low := strings.ToLower(msg)
	for _, needle := range []string{
		"authentication failed",
		"permission denied (publickey)",
		"could not read username",
		"terminal prompts disabled",
		"host key verification failed",
		"repository not found",
		"could not read password",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}
