package ui

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

func boolPtr(v bool) *bool { return &v }

func TestShouldSpin(t *testing.T) {
	var buf bytes.Buffer
	if ShouldSpin(&buf) {
		t.Fatalf("expected ShouldSpin on bytes.Buffer to return false")
	}
	t.Setenv("TERM", "dumb")
	if ShouldSpin(os.Stderr) {
		t.Fatalf("expected ShouldSpin with TERM=dumb to return false")
	}
}

func TestSpinnerDisabledAndWrapPassThrough(t *testing.T) {
	var buf syncBuffer
	sp := NewSpinner(SpinnerOptions{
		Writer:  &buf,
		Style:   New(false),
		Enabled: false,
	})
	sp.Start("Working...")
	sp.UpdateProgress("Step", 1, 3)
	sp.Stop()

	if buf.Len() != 0 {
		t.Fatalf("disabled spinner wrote %q, expected empty", buf.String())
	}

	wrapped := sp.WrapWriter(&buf)
	if wrapped != &buf {
		t.Fatalf("expected disabled WrapWriter to return original writer")
	}
}

func TestSpinnerStartDelayPreventsFlicker(t *testing.T) {
	var buf syncBuffer
	sp := NewSpinner(SpinnerOptions{
		Writer:     &buf,
		Style:      New(false),
		Enabled:    true,
		Interval:   10 * time.Millisecond,
		StartDelay: 200 * time.Millisecond,
	})
	sp.Start("Quick task...")
	time.Sleep(15 * time.Millisecond)
	sp.Stop()

	if buf.Len() != 0 {
		t.Fatalf("expected zero output when stopped before StartDelay, got %q", buf.String())
	}
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func TestSpinnerBrailleASCIIFormatsAndStyles(t *testing.T) {
	base := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	t.Run("braille_with_color", func(t *testing.T) {
		var buf syncBuffer
		clk := &testClock{now: base}
		sp := NewSpinner(SpinnerOptions{
			Writer:       &buf,
			Style:        New(true),
			Enabled:      true,
			Interval:     15 * time.Millisecond,
			StartDelay:   -1,
			ForceUnicode: boolPtr(true),
			Width:        80,
			Now:          clk.Now,
		})
		sp.Start("Exporting conversations")
		clk.Set(base.Add(1500 * time.Millisecond))
		sp.UpdateProgress("Exporting conversations", 3, 12)
		time.Sleep(45 * time.Millisecond)
		sp.Stop()

		out := buf.String()
		if !strings.Contains(out, "\x1b[") {
			t.Fatalf("expected ANSI codes when style enabled, got %q", out)
		}
		stripped := StripANSI(out)
		if !strings.Contains(stripped, "⠋") && !strings.Contains(stripped, "⠙") {
			t.Fatalf("expected Braille spinner frame in %q", stripped)
		}
		if !strings.Contains(stripped, "Exporting conversations (3/12) (1.5s)") {
			t.Fatalf("expected formatted counter and elapsed time, got %q", stripped)
		}
		// Must end with a clean carriage return clear.
		if !strings.HasSuffix(stripped, "\r") {
			t.Fatalf("expected output to end with clear carriage return, got %q", stripped)
		}
	})

	t.Run("ascii_without_color", func(t *testing.T) {
		var buf syncBuffer
		clk := &testClock{now: base}
		sp := NewSpinner(SpinnerOptions{
			Writer:       &buf,
			Style:        New(false),
			Enabled:      true,
			Interval:     15 * time.Millisecond,
			StartDelay:   -1,
			ForceUnicode: boolPtr(false),
			Width:        80,
			Now:          clk.Now,
		})
		sp.Start("Pushing changes")
		clk.Set(base.Add(65 * time.Second))
		sp.Update("Pushing changes")
		time.Sleep(45 * time.Millisecond)
		sp.Stop()

		out := buf.String()
		if strings.Contains(out, "\x1b[") {
			t.Fatalf("expected zero ANSI escapes when style disabled, got %q", out)
		}
		if !strings.Contains(out, "| Pushing changes") && !strings.Contains(out, "/ Pushing changes") {
			t.Fatalf("expected ASCII spinner frame in %q", out)
		}
		if !strings.Contains(out, "(1m05s)") {
			t.Fatalf("expected minute formatting (1m05s) in %q", out)
		}
	})
}

func TestSpinnerWidthTruncationAndStripParity(t *testing.T) {
	base := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	sp := &Spinner{
		style:        New(true),
		enabled:      true,
		frames:       brailleFrames,
		width:        30,
		now:          func() time.Time { return base.Add(1200 * time.Millisecond) },
		startedAt:    base,
		message:      "Very long localized synchronization phase message",
		current:      4,
		total:        10,
	}
	plain, styled := sp.formatLineLocked()
	if gotCols := utf8.RuneCountInString(plain); gotCols > 29 {
		t.Fatalf("truncated line exceeds width-1 (29): got %d (%q)", gotCols, plain)
	}
	if !strings.Contains(plain, "...") {
		t.Fatalf("expected ellipsis in truncated message, got %q", plain)
	}
	if StripANSI(styled) != plain {
		t.Fatalf("StripANSI mismatch:\ngot:  %q\nwant: %q", StripANSI(styled), plain)
	}
}

func TestSpinnerReuseAndConcurrentWrapWriter(t *testing.T) {
	var buf syncBuffer
	sp := NewSpinner(SpinnerOptions{
		Writer:       &buf,
		Style:        New(true),
		Enabled:      true,
		Interval:     10 * time.Millisecond,
		StartDelay:   -1,
		ForceUnicode: boolPtr(true),
		Width:        80,
	})

	w := New(true).WrapWarnWriter(sp.WrapWriter(&buf))
	sp.Start("Phase 1")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 1; i <= 10; i++ {
			sp.UpdateProgress("Phase 1", i, 10)
			time.Sleep(3 * time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			_, _ = fmt.Fprintf(w, "[warn] oversized item %d\n", i)
			time.Sleep(6 * time.Millisecond)
		}
	}()
	wg.Wait()

	sp.RunPaused(func() {
		_, _ = fmt.Fprintln(&buf, "paused-line")
	})

	// Idempotent stop + reuse.
	sp.Stop()
	sp.Stop()

	sp.Start("Phase 2")
	time.Sleep(25 * time.Millisecond)
	sp.Stop()

	stripped := StripANSI(buf.String())
	for i := 0; i < 4; i++ {
		want := fmt.Sprintf("[warn] oversized item %d", i)
		if !strings.Contains(stripped, want) {
			t.Fatalf("missing warning %q in %q", want, stripped)
		}
	}
	if !strings.Contains(stripped, "paused-line") {
		t.Fatalf("missing paused output in %q", stripped)
	}
	if !strings.Contains(stripped, "Phase 2") {
		t.Fatalf("expected reusable Start after Stop, got %q", stripped)
	}
}
