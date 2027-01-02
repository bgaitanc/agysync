package ui

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Mode controls when ANSI color output is emitted.
type Mode string

const (
	ModeAuto   Mode = "auto"
	ModeAlways Mode = "always"
	ModeNever  Mode = "never"

	// EnvNoColor disables automatic color output when set to a non-empty value (no-color.org).
	EnvNoColor = "NO_COLOR"
)

const ansiReset = "\x1b[0m"

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// NormalizeMode parses color modes in POSIX/Git or Portage style
// (auto, always/y/yes/true/1, never/n/no/false/0).
func NormalizeMode(raw string) (Mode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ModeAuto):
		return ModeAuto, true
	case string(ModeAlways), "y", "yes", "true", "1":
		return ModeAlways, true
	case string(ModeNever), "n", "no", "false", "0":
		return ModeNever, true
	default:
		return "", false
	}
}

// ResolveMode resolves the effective color mode with precedence:
// flagVal > envVal > cfgVal > ModeAuto.
// An invalid non-empty flagVal returns an error; invalid env/config values fall back cleanly.
func ResolveMode(flagVal, envVal, cfgVal string) (Mode, error) {
	if strings.TrimSpace(flagVal) != "" {
		m, ok := NormalizeMode(flagVal)
		if !ok {
			return ModeAuto, ErrUnsupportedMode(flagVal)
		}
		return m, nil
	}
	if strings.TrimSpace(envVal) != "" {
		if m, ok := NormalizeMode(envVal); ok {
			return m, nil
		}
	}
	if strings.TrimSpace(cfgVal) != "" {
		if m, ok := NormalizeMode(cfgVal); ok {
			return m, nil
		}
	}
	return ModeAuto, nil
}

// ErrUnsupportedMode represents an invalid CLI --color value.
type ErrUnsupportedMode string

func (e ErrUnsupportedMode) Error() string {
	return "unsupported color mode: " + string(e)
}

// IsTerminal reports whether w writes to an interactive terminal.
func IsTerminal(w io.Writer) bool {
	return isTerminal(w)
}

// TerminalWidth returns the column width of w if it is an interactive terminal,
// or 0 if the width cannot be determined.
func TerminalWidth(w io.Writer) int {
	return terminalWidth(w)
}

// ShouldSpin reports whether animated progress output should be rendered on w.
// Unlike ShouldColor, NO_COLOR and --color never do not disable spinning; only
// non-interactive writers and TERM=dumb disable it.
func ShouldSpin(w io.Writer) bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return false
	}
	return isTerminal(w)
}

// ShouldColor decides whether ANSI styling should be emitted to w for mode.
func ShouldColor(mode Mode, w io.Writer) bool {
	switch mode {
	case ModeNever:
		return false
	case ModeAlways:
		tryEnableVT(w)
		return true
	default:
		if os.Getenv(EnvNoColor) != "" {
			return false
		}
		if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
			return false
		}
		return enableTerminal(w)
	}
}

// Style formats CLI text using a Gentoo Portage / emerge-inspired 16-color palette.
type Style struct {
	enabled bool
}

// New returns a Style with ANSI output explicitly enabled or disabled.
func New(enabled bool) *Style {
	return &Style{enabled: enabled}
}

// ForWriter creates a Style configured for mode and destination writer w.
func ForWriter(mode Mode, w io.Writer) *Style {
	return &Style{enabled: ShouldColor(mode, w)}
}

// Enabled reports whether ANSI escapes are active.
func (s *Style) Enabled() bool {
	return s != nil && s.enabled
}

func (s *Style) wrap(code, text string) string {
	if !s.Enabled() || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + ansiReset
}

// Standard 16-color SGR primitives (harmonizes with dark and light terminal themes).
func (s *Style) Bold(text string) string        { return s.wrap("1", text) }
func (s *Style) Dim(text string) string         { return s.wrap("2", text) }
func (s *Style) Red(text string) string         { return s.wrap("31", text) }
func (s *Style) Green(text string) string       { return s.wrap("32", text) }
func (s *Style) Yellow(text string) string      { return s.wrap("33", text) }
func (s *Style) Blue(text string) string        { return s.wrap("34", text) }
func (s *Style) Magenta(text string) string     { return s.wrap("35", text) }
func (s *Style) Cyan(text string) string        { return s.wrap("36", text) }
func (s *Style) BoldRed(text string) string     { return s.wrap("1;31", text) }
func (s *Style) BoldGreen(text string) string   { return s.wrap("1;32", text) }
func (s *Style) BoldYellow(text string) string  { return s.wrap("1;33", text) }
func (s *Style) BoldBlue(text string) string    { return s.wrap("1;34", text) }
func (s *Style) BoldMagenta(text string) string { return s.wrap("1;35", text) }
func (s *Style) BoldCyan(text string) string    { return s.wrap("1;36", text) }

// Semantic Portage-style helpers.
func (s *Style) Good(text string) string    { return s.BoldGreen(text) }
func (s *Style) Warn(text string) string    { return s.BoldYellow(text) }
func (s *Style) Bad(text string) string     { return s.BoldRed(text) }
func (s *Style) Info(text string) string    { return s.BoldCyan(text) }
func (s *Style) Accent(text string) string  { return s.BoldMagenta(text) }
func (s *Style) Key(text string) string     { return s.BoldCyan(text) }
func (s *Style) Path(text string) string    { return s.Cyan(text) }
func (s *Style) ID(text string) string      { return s.Cyan(text) }
func (s *Style) Muted(text string) string   { return s.Dim(text) }
func (s *Style) Bracket(text string) string { return s.BoldBlue(text) }

// Bool renders a boolean value in Portage style (true=bold green, false=dim).
func (s *Style) Bool(b bool) string {
	if b {
		return s.BoldGreen("true")
	}
	return s.Dim("false")
}

// Tag renders `[inner]` with bold blue brackets and colorFn applied to inner.
func (s *Style) Tag(inner string, colorFn func(string) string) string {
	if !s.Enabled() {
		return "[" + inner + "]"
	}
	if colorFn == nil {
		colorFn = s.BoldGreen
	}
	return s.BoldBlue("[") + colorFn(inner) + s.BoldBlue("]")
}

// Badge styles a padded tag such as "[OK]     " or "[AVISO]  " while keeping
// trailing alignment whitespace intact.
func (s *Style) Badge(paddedTag string, colorFn func(string) string) string {
	if !s.Enabled() {
		return paddedTag
	}
	trimmed := strings.TrimRight(paddedTag, " \t")
	trail := paddedTag[len(trimmed):]
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") && len(trimmed) >= 2 {
		inner := trimmed[1 : len(trimmed)-1]
		return s.Tag(inner, colorFn) + trail
	}
	if colorFn != nil {
		return colorFn(trimmed) + trail
	}
	return paddedTag
}

// PretendTag returns the Portage pretend tag `[PRETEND]`.
func (s *Style) PretendTag() string {
	return s.Tag("PRETEND", s.BoldMagenta)
}

func (s *Style) actionColorFn(action string) func(string) string {
	switch action {
	case "import", "include":
		return s.BoldGreen
	case "update":
		return s.BoldCyan
	case "prune", "prune_ignored":
		return s.BoldRed
	case "skip_local_newer", "out_of_scope":
		return s.BoldYellow
	case "ignore":
		return s.BoldMagenta
	default:
		return s.Dim
	}
}

// ActionTag formats a sync action badge `[import]`, `[update]`, `[prune]`, etc.
func (s *Style) ActionTag(action string) string {
	return s.Tag(action, s.actionColorFn(action))
}

// CustActionTag formats a customization action badge `[category:action]`.
func (s *Style) CustActionTag(category, action string) string {
	if !s.Enabled() {
		return "[" + category + ":" + action + "]"
	}
	return s.BoldBlue("[") + s.Magenta(category) + s.Dim(":") + s.actionColorFn(action)(action) + s.BoldBlue("]")
}

// StyleBeforeColon preserves leading whitespace and styles up to and including the
// first ':' with fn. If no ':' is present, the entire line is styled with fn.
func (s *Style) StyleBeforeColon(line string, fn func(string) string) string {
	if !s.Enabled() || fn == nil {
		return line
	}
	trimmed := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(trimmed)]
	idx := strings.IndexByte(trimmed, ':')
	if idx < 0 {
		return indent + fn(trimmed)
	}
	return indent + fn(trimmed[:idx+1]) + trimmed[idx+1:]
}

// LabelLine styles the label prefix (before ':') in bold cyan.
func (s *Style) LabelLine(line string) string {
	return s.StyleBeforeColon(line, s.BoldCyan)
}

// StatusLine styles the label before ':' in bold cyan and the value after ': ' with valueFn.
func (s *Style) StatusLine(line string, valueFn func(string) string) string {
	if !s.Enabled() {
		return line
	}
	trimmed := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(trimmed)]
	idx := strings.IndexByte(trimmed, ':')
	if idx < 0 {
		return indent + s.BoldCyan(trimmed)
	}
	label := trimmed[:idx+1]
	rest := trimmed[idx+1:]
	if valueFn == nil {
		return indent + s.BoldCyan(label) + rest
	}
	spacePrefix := rest[:len(rest)-len(strings.TrimLeft(rest, " \t"))]
	val := rest[len(spacePrefix):]
	return indent + s.BoldCyan(label) + spacePrefix + valueFn(val)
}

// ErrorLine styles an error prefix (up to ':') in bold red.
func (s *Style) ErrorLine(line string) string {
	return s.StyleBeforeColon(line, s.BoldRed)
}

// WarnLine styles a warning line, rendering leading `[TAG]` in bold blue/yellow
// and the warning body in yellow.
func (s *Style) WarnLine(line string) string {
	if !s.Enabled() {
		return line
	}
	trimmed := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(trimmed)]
	if strings.HasPrefix(trimmed, "[") {
		if end := strings.IndexByte(trimmed, ']'); end > 1 {
			inner := trimmed[1:end]
			rest := trimmed[end+1:]
			return indent + s.Tag(inner, s.BoldYellow) + s.Yellow(rest)
		}
	}
	return indent + s.Yellow(trimmed)
}

// Prompt styles interactive init prompts while preserving exact characters when disabled.
func (s *Style) Prompt(label string) string {
	if !s.Enabled() {
		return label
	}
	if strings.HasSuffix(label, "]") {
		if idx := strings.LastIndex(label, " ["); idx >= 0 {
			prefix := label[:idx+1]
			inner := label[idx+2 : len(label)-1]
			return s.BoldCyan(prefix) + s.Tag(inner, s.BoldGreen)
		}
	}
	for _, suffix := range []string{" (y/N)", " (Y/n)", " (s/N)", " (S/n)"} {
		if strings.HasSuffix(label, suffix) {
			prefix := label[:len(label)-len(suffix)]
			return s.BoldCyan(prefix) + " " + s.BoldYellow(suffix[1:])
		}
	}
	return s.BoldCyan(label)
}

// WrapWarnWriter wraps w so lines beginning with `[warn]` or `[aviso]` are
// rendered with WarnLine. Non-warning writes pass through unchanged.
func (s *Style) WrapWarnWriter(w io.Writer) io.Writer {
	if w == nil || !s.Enabled() {
		return w
	}
	return &warnWriter{out: w, style: s}
}

type warnWriter struct {
	mu    sync.Mutex
	out   io.Writer
	style *Style
	buf   bytes.Buffer
}

func (w *warnWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, err := w.buf.Write(p); err != nil {
		return 0, err
	}

	for {
		data := w.buf.Bytes()
		nl := bytes.IndexByte(data, '\n')
		if nl < 0 {
			break
		}
		line := string(data[:nl])
		w.buf.Next(nl + 1)
		outLine := line
		lower := strings.ToLower(strings.TrimLeft(line, " \t"))
		if strings.HasPrefix(lower, "[warn]") || strings.HasPrefix(lower, "[aviso]") {
			outLine = w.style.WarnLine(line)
		}
		if _, err := io.WriteString(w.out, outLine+"\n"); err != nil {
			return len(p), err
		}
	}

	// Flush non-warning partial chunks immediately so prompts or partial writes never stall.
	if w.buf.Len() > 0 {
		rem := w.buf.String()
		trimmed := strings.TrimLeft(rem, " \t")
		if trimmed != "" && !strings.HasPrefix(trimmed, "[") {
			w.buf.Reset()
			if _, err := io.WriteString(w.out, rem); err != nil {
				return len(p), err
			}
		}
	}
	return len(p), nil
}

// StripANSI removes all ANSI CSI SGR escape sequences from s.
func StripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

var (
	usageFlagRe        = regexp.MustCompile(`^(\s*)(-[A-Za-z0-9](?:,\s*--[a-z0-9-]+)?|--[a-z0-9-]+)((?:\s+(?:<[^>]+>|\S+))?)(\s{2,})(.*)$`)
	usageSubFlagRe     = regexp.MustCompile(`^(\s*)(-[A-Za-z0-9],\s+--[a-z0-9-]+|--[a-z0-9-]+)((?:\s+(?:string|int|bool|<[^>]+>))?)(\s{2,})(.*)$`)
	usageCmdOrActionRe = regexp.MustCompile(`^(\s{2})([a-z0-9-]+(?:\s+<[^>]+>(?:\s+<[^>]+>)?)?)(\s{2,})(.*)$`)
	usagePlaceholderRe = regexp.MustCompile(`(\[[^\]]+\]|<[^>]+>)`)
)

// FormatUsage applies Portage-style ANSI coloring to CLI help/usage text while
// preserving exact plain-text characters (StripANSI(s.FormatUsage(text)) == text).
func (s *Style) FormatUsage(text string) string {
	if !s.Enabled() || text == "" {
		return text
	}

	lines := strings.Split(text, "\n")
	section := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case i == 0 && strings.HasPrefix(trimmed, "agysync "):
			lines[i] = s.styleBrandHeader(line)
			continue
		case strings.HasPrefix(trimmed, "Usage:") || strings.HasPrefix(trimmed, "Uso:"):
			if trimmed == "Usage:" || trimmed == "Uso:" {
				lines[i] = s.BoldYellow(line)
				section = "usage"
			} else {
				lines[i] = s.styleInlineUsageLine(line)
				section = ""
			}
			continue
		case strings.HasPrefix(line, "       agysync "):
			lines[i] = s.styleUsageCommandLine(line)
			continue
		case trimmed == "Commands:" || trimmed == "Comandos:":
			lines[i] = s.BoldYellow(line)
			section = "commands"
			continue
		case trimmed == "Actions:" || trimmed == "Acciones:":
			lines[i] = s.BoldYellow(line)
			section = "actions"
			continue
		case trimmed == "Global options:" || trimmed == "Opciones globales:":
			lines[i] = s.BoldYellow(line)
			section = "global_options"
			continue
		case trimmed == "Options:" || trimmed == "Opciones:":
			lines[i] = s.BoldYellow(line)
			section = "options"
			continue
		case trimmed == "Supported keys:" || trimmed == "Claves soportadas:":
			lines[i] = s.BoldYellow(line)
			section = "keys"
			continue
		case trimmed == "":
			section = ""
			continue
		}

		switch section {
		case "usage":
			lines[i] = s.styleUsageCommandLine(line)
		case "commands", "actions":
			if m := usageCmdOrActionRe.FindStringSubmatch(line); len(m) == 5 {
				lines[i] = m[1] + s.styleCommandNameAndArgs(m[2]) + m[3] + m[4]
			}
		case "global_options":
			if m := usageFlagRe.FindStringSubmatch(line); len(m) == 6 {
				lines[i] = m[1] + s.BoldCyan(m[2]) + s.Yellow(m[3]) + m[4] + m[5]
			}
		case "options":
			if m := usageSubFlagRe.FindStringSubmatch(line); len(m) == 6 {
				lines[i] = m[1] + s.BoldCyan(m[2]) + s.Yellow(m[3]) + m[4] + m[5]
			} else if m := usageFlagRe.FindStringSubmatch(line); len(m) == 6 {
				lines[i] = m[1] + s.BoldCyan(m[2]) + s.Yellow(m[3]) + m[4] + m[5]
			}
		case "keys":
			lines[i] = s.styleKeysLine(line)
		default:
			if strings.HasPrefix(trimmed, "Run ") || strings.HasPrefix(trimmed, "Usa ") ||
				strings.HasPrefix(trimmed, "Short flags") || strings.HasPrefix(trimmed, "Los flags") ||
				strings.HasPrefix(trimmed, "Ejecuta ") {
				lines[i] = s.Dim(line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (s *Style) styleBrandHeader(line string) string {
	const brand = "agysync"
	if strings.HasPrefix(line, brand) {
		return s.BoldGreen(brand) + s.Bold(line[len(brand):])
	}
	return s.Bold(line)
}

func (s *Style) styleInlineUsageLine(line string) string {
	idx := strings.IndexByte(line, ':')
	if idx < 0 {
		return line
	}
	label := line[:idx+1]
	rest := line[idx+1:]
	return s.BoldYellow(label) + s.styleUsageCommandLine(rest)
}

func (s *Style) styleUsageCommandLine(line string) string {
	idx := strings.Index(line, "agysync")
	if idx < 0 {
		return usagePlaceholderRe.ReplaceAllStringFunc(line, func(m string) string {
			return s.Cyan(m)
		})
	}
	prefix := line[:idx]
	after := line[idx+len("agysync"):]
	styledAfter := usagePlaceholderRe.ReplaceAllStringFunc(after, func(m string) string {
		return s.Cyan(m)
	})
	return prefix + s.BoldGreen("agysync") + styledAfter
}

func (s *Style) styleCommandNameAndArgs(part string) string {
	space := strings.IndexByte(part, ' ')
	if space < 0 {
		return s.BoldGreen(part)
	}
	return s.BoldGreen(part[:space]) + s.Cyan(part[space:])
}

func (s *Style) styleKeysLine(line string) string {
	trimmed := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(trimmed)]
	parts := strings.Split(trimmed, ", ")
	for idx, p := range parts {
		if p == "" {
			continue
		}
		if sp := strings.IndexByte(p, ' '); sp >= 0 {
			parts[idx] = s.Cyan(p[:sp]) + s.Dim(p[sp:])
		} else {
			parts[idx] = s.Cyan(p)
		}
	}
	return indent + strings.Join(parts, ", ")
}
