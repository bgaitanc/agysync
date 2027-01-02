package app

import (
	"errors"
	"fmt"
	"sync"
)

// ErrOperationInProgress is returned when a mutating operation is requested while another
// mutating operation is already running on the same Service instance.
var ErrOperationInProgress = errors.New("another sync operation is already in progress")

// OpLock serializes mutating operations in long-lived processes such as desktop or web UIs.
type OpLock struct {
	mu     sync.Mutex
	active string
}

// TryAcquire attempts to claim the lock for op. It returns ErrOperationInProgress if another
// operation currently holds the lock.
func (l *OpLock) TryAcquire(op string) (func(), error) {
	l.mu.Lock()
	if l.active != "" {
		cur := l.active
		l.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrOperationInProgress, cur)
	}
	l.active = op
	l.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.active = ""
			l.mu.Unlock()
		})
	}, nil
}

// ActiveOperation returns the name of the currently executing mutating operation, or "".
func (l *OpLock) ActiveOperation() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active
}
