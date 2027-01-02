package webui

import (
	"fmt"
	"strings"
	"unicode"
)

// ManSpan represents a styled inline text run inside a manual block.
type ManSpan struct {
	Text  string `json:"text"`
	Style string `json:"style"` // "plain", "bold", "italic"
}

// ManBlock represents one block element inside a manual section.
type ManBlock struct {
	Type    string    `json:"type"` // "subheading", "paragraph", "definition", "code"
	Heading string    `json:"heading,omitempty"`
	Term    []ManSpan `json:"term,omitempty"`
	Spans   []ManSpan `json:"spans,omitempty"`
	Lines   []string  `json:"lines,omitempty"`
}

// ManSection represents a top-level .SH section of a manual page.
type ManSection struct {
	ID      string     `json:"id"`
	Heading string     `json:"heading"`
	Blocks  []ManBlock `json:"blocks"`
}

// ManDocument represents a parsed manual page suitable for safe declarative rendering.
type ManDocument struct {
	Locale   string       `json:"locale"`
	Title    string       `json:"title"`
	Section  string       `json:"section"`
	Date     string       `json:"date,omitempty"`
	Source   string       `json:"source,omitempty"`
	Manual   string       `json:"manual,omitempty"`
	Sections []ManSection `json:"sections"`
}

func parseManDocument(locale, src string) ManDocument {
	doc := ManDocument{
		Locale:   locale,
		Sections: []ManSection{},
	}

	var (
		curSection *ManSection
		usedIDs    = map[string]int{}
		para       []ManSpan
		codeLines  []string
		inEx       bool
		tpPend     bool
		tpTerm     []ManSpan
		tpBody     []ManSpan
		inTPBody   bool
	)

	ensureSection := func() *ManSection {
		if curSection == nil {
			doc.Sections = append(doc.Sections, ManSection{
				ID:      uniqueSlug("overview", usedIDs, len(doc.Sections)+1),
				Heading: "Overview",
				Blocks:  []ManBlock{},
			})
			curSection = &doc.Sections[len(doc.Sections)-1]
		}
		return curSection
	}

	flushPara := func() {
		if len(para) == 0 {
			return
		}
		sec := ensureSection()
		sec.Blocks = append(sec.Blocks, ManBlock{
			Type:  "paragraph",
			Spans: mergeManSpans(para),
		})
		para = nil
	}

	flushTP := func() {
		if len(tpTerm) == 0 && len(tpBody) == 0 {
			tpPend = false
			inTPBody = false
			return
		}
		sec := ensureSection()
		sec.Blocks = append(sec.Blocks, ManBlock{
			Type:  "definition",
			Term:  mergeManSpans(tpTerm),
			Spans: mergeManSpans(tpBody),
		})
		tpTerm = nil
		tpBody = nil
		tpPend = false
		inTPBody = false
	}

	flushCode := func() {
		if len(codeLines) == 0 {
			return
		}
		sec := ensureSection()
		cp := make([]string, len(codeLines))
		copy(cp, codeLines)
		sec.Blocks = append(sec.Blocks, ManBlock{
			Type:  "code",
			Lines: cp,
		})
		codeLines = nil
	}

	flushActive := func() {
		if inTPBody || tpPend {
			flushTP()
		} else {
			flushPara()
		}
	}

	appendText := func(spans []ManSpan) {
		if len(spans) == 0 {
			return
		}
		if tpPend {
			tpTerm = append(tpTerm, spans...)
			tpPend = false
			inTPBody = true
			return
		}
		if inTPBody {
			if len(tpBody) > 0 {
				tpBody = append(tpBody, ManSpan{Text: " ", Style: "plain"})
			}
			tpBody = append(tpBody, spans...)
			return
		}
		if len(para) > 0 {
			para = append(para, ManSpan{Text: " ", Style: "plain"})
		}
		para = append(para, spans...)
	}

	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	for _, rawLine := range lines {
		if inEx {
			if strings.TrimSpace(rawLine) == ".EE" {
				inEx = false
				flushCode()
				continue
			}
			codeLines = append(codeLines, manSpansPlain(parseManInline(rawLine, "plain")))
			continue
		}

		if strings.TrimSpace(rawLine) == "" {
			continue
		}

		if strings.HasPrefix(rawLine, ".") {
			macro, rest := splitManMacro(rawLine)
			switch macro {
			case "TH":
				flushActive()
				args := parseManArgs(rest)
				if len(args) > 0 {
					doc.Title = strings.ToUpper(args[0])
				}
				if len(args) > 1 {
					doc.Section = args[1]
				}
				if len(args) > 2 {
					doc.Date = args[2]
				}
				if len(args) > 3 {
					doc.Source = args[3]
				}
				if len(args) > 4 {
					doc.Manual = args[4]
				}

			case "SH":
				flushActive()
				heading := strings.TrimSpace(manSpansPlain(parseManInline(rest, "plain")))
				doc.Sections = append(doc.Sections, ManSection{
					ID:      uniqueSlug(heading, usedIDs, len(doc.Sections)+1),
					Heading: heading,
					Blocks:  []ManBlock{},
				})
				curSection = &doc.Sections[len(doc.Sections)-1]

			case "SS":
				flushActive()
				sec := ensureSection()
				sub := strings.TrimSpace(manSpansPlain(parseManInline(rest, "plain")))
				sec.Blocks = append(sec.Blocks, ManBlock{
					Type:    "subheading",
					Heading: sub,
				})

			case "PP":
				flushActive()

			case "TP":
				flushActive()
				tpPend = true

			case "EX":
				flushActive()
				inEx = true
				codeLines = []string{}

			case "EE":
				inEx = false
				flushCode()

			case "br":
				if inTPBody {
					tpBody = append(tpBody, ManSpan{Text: "\n", Style: "plain"})
				} else if len(para) > 0 {
					flushPara()
				}

			case "B":
				args := parseManArgs(rest)
				appendText(parseManInline(strings.Join(args, " "), "bold"))

			case "I":
				args := parseManArgs(rest)
				appendText(parseManInline(strings.Join(args, " "), "italic"))

			case "BR":
				appendText(parseAlternatingManArgs(rest, "bold", "plain"))

			case "BI":
				appendText(parseAlternatingManArgs(rest, "bold", "italic"))

			case "RB":
				appendText(parseAlternatingManArgs(rest, "plain", "bold"))

			case "RI":
				appendText(parseAlternatingManArgs(rest, "plain", "italic"))

			default:
				// Ignore unknown directives cleanly without leaking raw roff.
			}
			continue
		}

		appendText(parseManInline(rawLine, "plain"))
	}

	if inEx {
		flushCode()
	}
	flushActive()
	return doc
}

func splitManMacro(line string) (macro, rest string) {
	trimmed := strings.TrimLeft(line[1:], " \t")
	idx := strings.IndexAny(trimmed, " \t")
	if idx < 0 {
		return trimmed, ""
	}
	return trimmed[:idx], strings.TrimSpace(trimmed[idx+1:])
}

func parseManArgs(rest string) []string {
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

func parseAlternatingManArgs(rest, first, second string) []ManSpan {
	args := parseManArgs(rest)
	var spans []ManSpan
	for idx, arg := range args {
		style := first
		if idx%2 == 1 {
			style = second
		}
		spans = append(spans, parseManInline(arg, style)...)
	}
	return spans
}

func parseManInline(raw, baseStyle string) []ManSpan {
	var (
		spans     []ManSpan
		buf       strings.Builder
		curStyle  = baseStyle
		prevStyle = baseStyle
	)

	flush := func() {
		if buf.Len() > 0 {
			spans = append(spans, ManSpan{Text: buf.String(), Style: curStyle})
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
						prevStyle = curStyle
						curStyle = "bold"
					case 'I':
						prevStyle = curStyle
						curStyle = "italic"
					case 'R':
						prevStyle = curStyle
						curStyle = "plain"
					case 'P':
						curStyle, prevStyle = prevStyle, curStyle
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

func mergeManSpans(in []ManSpan) []ManSpan {
	if len(in) == 0 {
		return nil
	}
	out := make([]ManSpan, 0, len(in))
	for _, s := range in {
		if s.Text == "" {
			continue
		}
		if len(out) > 0 && out[len(out)-1].Style == s.Style {
			out[len(out)-1].Text += s.Text
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func manSpansPlain(spans []ManSpan) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func uniqueSlug(heading string, used map[string]int, fallbackNum int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(heading) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == 'á' || r == 'à' || r == 'ä' || r == 'â':
			b.WriteByte('a')
			prevDash = false
		case r == 'é' || r == 'è' || r == 'ë' || r == 'ê':
			b.WriteByte('e')
			prevDash = false
		case r == 'í' || r == 'ì' || r == 'ï' || r == 'î':
			b.WriteByte('i')
			prevDash = false
		case r == 'ó' || r == 'ò' || r == 'ö' || r == 'ô':
			b.WriteByte('o')
			prevDash = false
		case r == 'ú' || r == 'ù' || r == 'ü' || r == 'û':
			b.WriteByte('u')
			prevDash = false
		case r == 'ñ':
			b.WriteByte('n')
			prevDash = false
		case unicode.IsSpace(r) || r == '-' || r == '_' || r == '/':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = fmt.Sprintf("section-%d", fallbackNum)
	}
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, count+1)
}
