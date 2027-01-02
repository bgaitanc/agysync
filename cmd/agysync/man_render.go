package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bgaitanc/agysync/internal/ui"
)

type roffFont uint8

const (
	fontRoman roffFont = iota
	fontBold
	fontItalic
)

type roffSpan struct {
	text string
	font roffFont
}

func renderRoff(src string, width int, st *ui.Style) string {
	if st == nil {
		st = ui.New(false)
	}
	if width <= 0 {
		width = 80
	} else if width < 40 {
		width = 40
	} else if width > 100 {
		width = 100
	}

	const (
		bodyIndent = 4
		tpIndent   = 8
	)

	var (
		out      strings.Builder
		para     []roffSpan
		inEx     bool
		tpPend   bool
		inTPBody bool
		hasOut   bool
		needGap  bool
	)

	currentIndent := func() int {
		if inTPBody {
			return tpIndent
		}
		return bodyIndent
	}

	ensureGap := func() {
		if hasOut && needGap {
			out.WriteByte('\n')
		}
		needGap = false
	}

	emitLine := func(line string) {
		ensureGap()
		out.WriteString(line)
		out.WriteByte('\n')
		hasOut = true
	}

	flushPara := func() {
		if len(para) == 0 {
			return
		}
		indent := currentIndent()
		for _, line := range wrapRoffSpans(para, indent, width, st) {
			emitLine(line)
		}
		para = para[:0]
	}

	appendParaSpans := func(spans []roffSpan) {
		if len(spans) == 0 {
			return
		}
		if len(para) > 0 {
			para = append(para, roffSpan{text: " ", font: fontRoman})
		}
		para = append(para, spans...)
	}

	emitTagLine := func(spans []roffSpan) {
		for _, line := range wrapRoffSpans(spans, bodyIndent, width, st) {
			emitLine(line)
		}
		tpPend = false
		inTPBody = true
	}

	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	for _, rawLine := range lines {
		if inEx {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == ".EE" {
				inEx = false
				needGap = hasOut
				continue
			}
			exIndent := strings.Repeat(" ", currentIndent()+4)
			spans := parseRoffInline(rawLine, fontRoman)
			emitLine(exIndent + renderRoffSpans(spans, st))
			continue
		}

		if strings.TrimSpace(rawLine) == "" {
			continue
		}

		if strings.HasPrefix(rawLine, ".") {
			macro, rest := splitRoffMacro(rawLine)
			switch macro {
			case "TH":
				flushPara()
				tpPend = false
				inTPBody = false
				args := parseRoffArgs(rest)
				emitLine(formatTHHeader(args, width, st))
				needGap = true

			case "SH":
				flushPara()
				tpPend = false
				inTPBody = false
				needGap = hasOut
				heading := strings.TrimSpace(roffPlainText(parseRoffInline(rest, fontRoman)))
				emitLine(st.BoldYellow(heading))
				needGap = false

			case "SS":
				flushPara()
				tpPend = false
				inTPBody = false
				needGap = hasOut
				sub := strings.TrimSpace(roffPlainText(parseRoffInline(rest, fontRoman)))
				emitLine("  " + st.BoldCyan(sub))
				needGap = false

			case "PP":
				flushPara()
				tpPend = false
				inTPBody = false
				needGap = hasOut

			case "TP":
				flushPara()
				tpPend = true
				inTPBody = false
				needGap = hasOut

			case "EX":
				flushPara()
				if hasOut {
					needGap = true
				}
				inEx = true

			case "EE":
				inEx = false
				needGap = hasOut

			case "br":
				flushPara()

			case "B":
				args := parseRoffArgs(rest)
				spans := parseRoffInline(strings.Join(args, " "), fontBold)
				if tpPend {
					emitTagLine(spans)
				} else {
					appendParaSpans(spans)
				}

			case "I":
				args := parseRoffArgs(rest)
				spans := parseRoffInline(strings.Join(args, " "), fontItalic)
				if tpPend {
					emitTagLine(spans)
				} else {
					appendParaSpans(spans)
				}

			case "BR":
				spans := parseAlternatingRoffArgs(rest, fontBold, fontRoman)
				if tpPend {
					emitTagLine(spans)
				} else {
					appendParaSpans(spans)
				}

			case "BI":
				spans := parseAlternatingRoffArgs(rest, fontBold, fontItalic)
				if tpPend {
					emitTagLine(spans)
				} else {
					appendParaSpans(spans)
				}

			case "RB":
				spans := parseAlternatingRoffArgs(rest, fontRoman, fontBold)
				if tpPend {
					emitTagLine(spans)
				} else {
					appendParaSpans(spans)
				}

			case "RI":
				spans := parseAlternatingRoffArgs(rest, fontRoman, fontItalic)
				if tpPend {
					emitTagLine(spans)
				} else {
					appendParaSpans(spans)
				}

			default:
				// Ignore unknown directives cleanly without leaking raw roff.
			}
			continue
		}

		spans := parseRoffInline(rawLine, fontRoman)
		if tpPend {
			emitTagLine(spans)
		} else {
			appendParaSpans(spans)
		}
	}

	flushPara()
	return out.String()
}

func splitRoffMacro(line string) (macro, rest string) {
	trimmed := strings.TrimLeft(line[1:], " \t")
	idx := strings.IndexAny(trimmed, " \t")
	if idx < 0 {
		return trimmed, ""
	}
	return trimmed[:idx], strings.TrimSpace(trimmed[idx+1:])
}

func parseRoffArgs(rest string) []string {
	var args []string
	i := 0
	n := len(rest)
	for i < n {
		for i < n && (rest[i] == ' ' || rest[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		var b strings.Builder
		if rest[i] == '"' {
			i++
			for i < n {
				if rest[i] == '"' {
					if i+1 < n && rest[i+1] == '"' {
						b.WriteByte('"')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(rest[i])
				i++
			}
		} else {
			for i < n && rest[i] != ' ' && rest[i] != '\t' {
				b.WriteByte(rest[i])
				i++
			}
		}
		args = append(args, b.String())
	}
	return args
}

func parseAlternatingRoffArgs(rest string, first, second roffFont) []roffSpan {
	args := parseRoffArgs(rest)
	var spans []roffSpan
	for idx, arg := range args {
		f := first
		if idx%2 == 1 {
			f = second
		}
		spans = append(spans, parseRoffInline(arg, f)...)
	}
	return spans
}

func parseRoffInline(raw string, baseFont roffFont) []roffSpan {
	var (
		spans    []roffSpan
		buf      strings.Builder
		curFont  = baseFont
		prevFont = baseFont
	)

	flush := func() {
		if buf.Len() > 0 {
			spans = append(spans, roffSpan{text: buf.String(), font: curFont})
			buf.Reset()
		}
	}

	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			next := raw[i+1]
			switch next {
			case '-':
				buf.WriteByte('-')
				i++
				continue
			case 'e', '\\':
				buf.WriteByte('\\')
				i++
				continue
			case 'f':
				if i+2 < len(raw) {
					flush()
					switch raw[i+2] {
					case 'B':
						prevFont = curFont
						curFont = fontBold
					case 'I':
						prevFont = curFont
						curFont = fontItalic
					case 'R':
						prevFont = curFont
						curFont = fontRoman
					case 'P':
						curFont, prevFont = prevFont, curFont
					}
					i += 2
					continue
				}
			}
		}
		buf.WriteByte(raw[i])
	}
	flush()
	return spans
}

func roffPlainText(spans []roffSpan) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.text)
	}
	return b.String()
}

func applyRoffFont(text string, font roffFont, st *ui.Style) string {
	if text == "" || !st.Enabled() {
		return text
	}
	switch font {
	case fontBold:
		return st.Bold(text)
	case fontItalic:
		return st.Cyan(text)
	default:
		return text
	}
}

func renderRoffSpans(spans []roffSpan, st *ui.Style) string {
	var b strings.Builder
	for _, s := range spans {
		if s.text == "" {
			continue
		}
		if s.font == fontRoman || !st.Enabled() {
			b.WriteString(s.text)
			continue
		}
		// Style only non-whitespace runs so spaces never carry ANSI escapes.
		var seg strings.Builder
		segIsSpace := false
		initialized := false
		flushSeg := func() {
			if seg.Len() == 0 {
				return
			}
			if segIsSpace {
				b.WriteString(seg.String())
			} else {
				b.WriteString(applyRoffFont(seg.String(), s.font, st))
			}
			seg.Reset()
		}
		for _, r := range s.text {
			sp := unicode.IsSpace(r)
			if !initialized {
				segIsSpace = sp
				initialized = true
			} else if sp != segIsSpace {
				flushSeg()
				segIsSpace = sp
			}
			seg.WriteRune(r)
		}
		flushSeg()
	}
	return b.String()
}

type roffWord struct {
	plainLen int
	spans    []roffSpan
}

func splitRoffWords(spans []roffSpan) []roffWord {
	var (
		words []roffWord
		cur   roffWord
		buf   strings.Builder
		font  roffFont
	)

	flushBuf := func() {
		if buf.Len() > 0 {
			s := buf.String()
			cur.plainLen += utf8.RuneCountInString(s)
			cur.spans = append(cur.spans, roffSpan{text: s, font: font})
			buf.Reset()
		}
	}

	flushWord := func() {
		flushBuf()
		if cur.plainLen > 0 {
			words = append(words, cur)
			cur = roffWord{}
		}
	}

	for _, sp := range spans {
		for _, r := range sp.text {
			if unicode.IsSpace(r) {
				flushWord()
				continue
			}
			if buf.Len() > 0 && font != sp.font {
				flushBuf()
			}
			font = sp.font
			buf.WriteRune(r)
		}
	}
	flushWord()
	return words
}

func wrapRoffSpans(spans []roffSpan, indent, width int, st *ui.Style) []string {
	words := splitRoffWords(spans)
	if len(words) == 0 {
		return nil
	}

	prefix := strings.Repeat(" ", indent)
	maxCols := width - indent
	if maxCols < 10 {
		maxCols = 10
	}

	var (
		lines   []string
		lineBuf strings.Builder
		lineLen int
	)

	flushLine := func() {
		if lineBuf.Len() > 0 {
			lines = append(lines, prefix+lineBuf.String())
			lineBuf.Reset()
			lineLen = 0
		}
	}

	for _, w := range words {
		if lineLen == 0 {
			lineBuf.WriteString(renderRoffSpans(w.spans, st))
			lineLen = w.plainLen
			continue
		}
		if lineLen+1+w.plainLen > maxCols {
			flushLine()
			lineBuf.WriteString(renderRoffSpans(w.spans, st))
			lineLen = w.plainLen
			continue
		}
		lineBuf.WriteByte(' ')
		lineBuf.WriteString(renderRoffSpans(w.spans, st))
		lineLen += 1 + w.plainLen
	}
	flushLine()
	return lines
}

func formatTHHeader(args []string, width int, st *ui.Style) string {
	name := ""
	section := ""
	manual := ""
	if len(args) > 0 {
		name = strings.ToUpper(args[0])
	}
	if len(args) > 1 {
		section = args[1]
	}
	if len(args) > 4 {
		manual = args[4]
	} else if len(args) > 3 {
		manual = args[3]
	}

	tag := name
	if section != "" {
		tag = name + "(" + section + ")"
	}
	tagLen := utf8.RuneCountInString(tag)
	manLen := utf8.RuneCountInString(manual)

	styledTag := st.BoldGreen(tag)
	styledMan := st.Dim(manual)

	if manual == "" {
		gap := width - 2*tagLen
		if gap < 2 {
			return styledTag + "  " + styledTag
		}
		return styledTag + strings.Repeat(" ", gap) + styledTag
	}

	totalNeeded := 2*tagLen + manLen + 4
	if totalNeeded > width {
		return styledTag + "  " + styledMan + "  " + styledTag
	}

	remaining := width - 2*tagLen - manLen
	leftGap := remaining / 2
	rightGap := remaining - leftGap
	return styledTag + strings.Repeat(" ", leftGap) + styledMan + strings.Repeat(" ", rightGap) + styledTag
}
