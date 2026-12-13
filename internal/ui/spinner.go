package ui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultSpinnerInterval   = 80 * time.Millisecond
	defaultSpinnerStartDelay = 100 * time.Millisecond
	defaultTerminalWidth     = 80
	minSpinnerCols           = 20
)

var (
	brailleFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	asciiFrames   = []string{"|", "/", "-", `\`}
)

// SpinnerOptions configures a TTY-aware animated progress spinner.
type SpinnerOptions struct {
	Writer       io.Writer
	Style        *Style
	Enabled      bool
	Interval     time.Duration    // defaults to 80ms when <= 0
	StartDelay   time.Duration    // 0 defaults to 100ms; < 0 disables initial delay
	ForceUnicode *bool            // nil auto-detects via supportsUnicode()
	Width        int              // <= 0 queries terminalWidth(Writer) with 80-col fallback
	Now          func() time.Time // defaults to time.Now
}

// Spinner renders an animated single-line progress indicator on a TTY writer
// (typically stderr) without interfering with non-TTY output or concurrent warnings.
type Spinner struct {
	mu         sync.Mutex
	out        io.Writer
	style      *Style
	enabled    bool
	interval   time.Duration
	startDelay time.Duration
	frames     []string
	width      int
	now        func() time.Time

	active    bool
	paused    bool
	visible   bool
	lastCols  int
	frameIdx  int
	message   string
	current   int
	total     int
	startedAt time.Time
	stopCh    chan struct{}
	stoppedCh chan struct{}
}

// NewSpinner constructs a Spinner with opts.
func NewSpinner(opts SpinnerOptions) *Spinner {
	interval := opts.Interval
	if interval <= 0 {
		interval = defaultSpinnerInterval
	}
	startDelay := opts.StartDelay
	switch {
	case startDelay < 0:
		startDelay = 0
	case startDelay == 0:
		startDelay = defaultSpinnerStartDelay
	}

	unicode := supportsUnicode()
	if opts.ForceUnicode != nil {
		unicode = *opts.ForceUnicode
	}
	frames := asciiFrames
	if unicode {
		frames = brailleFrames
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	enabled := opts.Enabled && opts.Writer != nil
	return &Spinner{
		out:        opts.Writer,
		style:      opts.Style,
		enabled:    enabled,
		interval:   interval,
		startDelay: startDelay,
		frames:     frames,
		width:      opts.Width,
		now:        nowFn,
	}
}

// Start begins animating the spinner with message. If already active, it updates the message.
func (s *Spinner) Start(message string) {
	if s == nil || !s.enabled {
		return
	}
	s.mu.Lock()
	if s.active {
		s.message = message
		s.current = 0
		s.total = 0
		if s.visible && !s.paused {
			s.renderLocked()
		}
		s.mu.Unlock()
		return
	}
	s.startedAt = s.now()
	s.message = message
	s.current = 0
	s.total = 0
	s.frameIdx = 0
	s.paused = false
	s.visible = false
	s.lastCols = 0
	s.active = true
	stopCh := make(chan struct{})
	stoppedCh := make(chan struct{})
	s.stopCh = stopCh
	s.stoppedCh = stoppedCh
	s.mu.Unlock()

	go s.loop(stopCh, stoppedCh)
}

// Update updates the displayed phase message and clears any item counter.
func (s *Spinner) Update(message string) {
	s.UpdateProgress(message, 0, 0)
}

// UpdateProgress updates the displayed phase message and optional (current/total) counter.
func (s *Spinner) UpdateProgress(message string, current, total int) {
	if s == nil || !s.enabled {
		return
	}
	s.mu.Lock()
	s.message = message
	s.current = current
	s.total = total
	if s.active && s.visible && !s.paused {
		s.renderLocked()
	}
	s.mu.Unlock()
}

// Stop halts the spinner goroutine, clears any visible spinner line, and allows future reuse.
func (s *Spinner) Stop() {
	if s == nil || !s.enabled {
		return
	}
	s.mu.Lock()
	if !s.active {
		s.clearLocked()
		s.mu.Unlock()
		return
	}
	stopCh := s.stopCh
	stoppedCh := s.stoppedCh
	s.active = false
	s.stopCh = nil
	s.stoppedCh = nil
	close(stopCh)
	s.mu.Unlock()

	<-stoppedCh

	s.mu.Lock()
	s.clearLocked()
	s.mu.Unlock()
}

// RunPaused temporarily clears the spinner line while fn executes (e.g., to emit stdout/stderr lines).
func (s *Spinner) RunPaused(fn func()) {
	if fn == nil {
		return
	}
	if s == nil || !s.enabled {
		fn()
		return
	}
	s.mu.Lock()
	wasActive := s.active
	s.paused = true
	s.clearLocked()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.paused = false
		_ = wasActive
		s.mu.Unlock()
	}()

	fn()
}

// WrapWriter wraps w so writes safely clear an active spinner line and redraw it after newlines.
func (s *Spinner) WrapWriter(w io.Writer) io.Writer {
	if s == nil || !s.enabled || w == nil {
		return w
	}
	return &spinnerWriter{sp: s, out: w}
}

type spinnerWriter struct {
	sp  *Spinner
	out io.Writer
}

func (sw *spinnerWriter) Write(p []byte) (int, error) {
	sw.sp.mu.Lock()
	defer sw.sp.mu.Unlock()

	wasVisible := sw.sp.visible
	sw.sp.clearLocked()
	n, err := sw.out.Write(p)
	if wasVisible && sw.sp.active && !sw.sp.paused && len(p) > 0 && p[len(p)-1] == '\n' {
		sw.sp.renderLocked()
	}
	return n, err
}

func (s *Spinner) loop(stopCh, stoppedCh chan struct{}) {
	defer close(stoppedCh)

	if s.startDelay > 0 {
		timer := time.NewTimer(s.startDelay)
		select {
		case <-stopCh:
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	s.mu.Lock()
	if s.active && !s.paused {
		s.renderLocked()
	}
	s.mu.Unlock()

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.active && !s.paused {
				s.frameIdx = (s.frameIdx + 1) % len(s.frames)
				s.renderLocked()
			}
			s.mu.Unlock()
		}
	}
}

func (s *Spinner) effectiveMaxCols() int {
	w := s.width
	if w <= 0 {
		w = terminalWidth(s.out)
	}
	if w <= 0 {
		w = defaultTerminalWidth
	}
	maxCols := w - 1
	if maxCols < minSpinnerCols {
		maxCols = minSpinnerCols
	}
	return maxCols
}

func (s *Spinner) formatLineLocked() (plain string, rendered string) {
	frame := s.frames[s.frameIdx%len(s.frames)]

	counterText := ""
	if s.total > 0 && s.current > 0 {
		counterText = fmt.Sprintf("(%d/%d)", s.current, s.total)
	}
	elapsedText := fmt.Sprintf("(%s)", formatElapsed(s.now().Sub(s.startedAt)))

	suffixPlain := ""
	if counterText != "" {
		suffixPlain += " " + counterText
	}
	suffixPlain += " " + elapsedText

	maxCols := s.effectiveMaxCols()
	msg := s.message
	msgPart := ""
	if msg != "" {
		avail := maxCols - utf8.RuneCountInString(frame) - 1 - utf8.RuneCountInString(suffixPlain)
		if avail > 0 {
			msg = truncateRunes(msg, avail)
			msgPart = " " + msg
		}
	}

	plain = frame + msgPart + suffixPlain
	if s.style == nil || !s.style.Enabled() {
		return plain, plain
	}

	styledFrame := s.style.BoldCyan(frame)
	styledSuffix := ""
	if counterText != "" {
		styledSuffix += " " + s.style.Cyan(counterText)
	}
	styledSuffix += " " + s.style.Dim(elapsedText)
	rendered = styledFrame + msgPart + styledSuffix
	return plain, rendered
}

func (s *Spinner) renderLocked() {
	plain, rendered := s.formatLineLocked()
	visibleCols := utf8.RuneCountInString(plain)
	pad := ""
	if s.lastCols > visibleCols {
		pad = strings.Repeat(" ", s.lastCols-visibleCols)
	}
	_, _ = io.WriteString(s.out, "\r"+rendered+pad)
	s.visible = true
	s.lastCols = visibleCols
}

func (s *Spinner) clearLocked() {
	if !s.visible || s.lastCols <= 0 {
		s.visible = false
		s.lastCols = 0
		return
	}
	_, _ = io.WriteString(s.out, "\r"+strings.Repeat(" ", s.lastCols)+"\r")
	s.visible = false
	s.lastCols = 0
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-3]) + "..."
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	return fmt.Sprintf("%dm%02ds", mins, secs)
}
