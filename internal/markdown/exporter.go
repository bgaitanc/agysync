package markdown

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/bgaitanc/agysync/internal/store"
	"gopkg.in/yaml.v3"
)

// ExportOptions controls Markdown generation for a single conversation.
type ExportOptions struct {
	Summary         *store.SummaryRecord
	OverrideTitle   string
	ProjectName     string
	BrainDir        string
	ArchiveRoot     string
	IncludeThinking bool
}

type transcriptMedia struct {
	MimeType string `json:"mime_type"`
	URI      string `json:"uri"`
}

type transcriptToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type transcriptEvent struct {
	StepIndex  int                  `json:"step_index"`
	Source     string               `json:"source"`
	Type       string               `json:"type"`
	Status     string               `json:"status"`
	CreatedAt  string               `json:"created_at"`
	Content    string               `json:"content"`
	Thinking   string               `json:"thinking"`
	Model      string               `json:"model"`
	Media      []transcriptMedia    `json:"media"`
	ToolCalls  []transcriptToolCall `json:"tool_calls"`
}

type frontmatter struct {
	ConversationID string `yaml:"conversation_id"`
	Title          string `yaml:"title"`
	Project        string `yaml:"project,omitempty"`
	CreatedAt      string `yaml:"created_at,omitempty"`
	UpdatedAt      string `yaml:"updated_at,omitempty"`
	StepCount      int64  `yaml:"step_count"`
}

// ExportConversation renders a conversation transcript (or summary fallback) to a clean Markdown file
// under <ArchiveRoot>/<project-slug>/<YYYY-MM-DD>-<title-slug>-<uuid8>.md, removing stale renamed
// copies matching *-<uuid8>.md elsewhere in ArchiveRoot.
func ExportConversation(opts ExportOptions) (string, error) {
	if opts.Summary == nil || opts.Summary.ConversationID == "" {
		return "", fmt.Errorf("missing conversation summary for markdown export")
	}
	cid := opts.Summary.ConversationID
	title := strings.TrimSpace(opts.OverrideTitle)
	if title == "" {
		title = strings.TrimSpace(opts.Summary.Title)
	}
	if title == "" {
		title = "Conversation " + uuidShort(cid)
	}

	events, err := loadTranscriptEvents(opts.BrainDir)
	if err != nil {
		return "", err
	}

	createdAt := ""
	if len(events) > 0 && events[0].CreatedAt != "" {
		createdAt = events[0].CreatedAt
	} else if opts.Summary.LastUserInputTime != "" {
		createdAt = opts.Summary.LastUserInputTime
	}

	datePrefix := resolveDatePrefix(createdAt, opts.Summary.LastModifiedTime)
	projName := strings.TrimSpace(opts.ProjectName)
	if projName == "" {
		projName = "no-project"
	}

	projSlug := SanitizeSlug(projName, 40, "no-project")
	titleSlug := SanitizeSlug(title, 50, "conversation")
	shortID := uuidShort(cid)

	fileName := fmt.Sprintf("%s-%s-%s.md", datePrefix, titleSlug, shortID)
	targetPath := filepath.Join(opts.ArchiveRoot, projSlug, fileName)

	// Remove any stale exported file for this UUID if title or project changed.
	cleanupOldExports(opts.ArchiveRoot, shortID, targetPath)

	fm := frontmatter{
		ConversationID: cid,
		Title:          title,
		Project:        opts.ProjectName,
		CreatedAt:      createdAt,
		UpdatedAt:      opts.Summary.LastModifiedTime,
		StepCount:      opts.Summary.StepCount,
	}
	fmBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return "", fmt.Errorf("marshal markdown frontmatter: %w", err)
	}

	var b strings.Builder
	b.WriteString("---\n")
	b.Write(fmBytes)
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s\n\n", title)
	if opts.ProjectName != "" {
		fmt.Fprintf(&b, "- **Project:** `%s`\n", opts.ProjectName)
	}
	fmt.Fprintf(&b, "- **ID:** `%s`\n", cid)
	if opts.Summary.LastModifiedTime != "" {
		fmt.Fprintf(&b, "- **Last updated:** %s\n", opts.Summary.LastModifiedTime)
	}
	b.WriteString("\n---\n\n")

	renderedTurns := 0
	for _, ev := range events {
		switch ev.Type {
		case "USER_INPUT":
			renderedTurns++
			writeHeader(&b, "User", ev.CreatedAt, "")
			if strings.TrimSpace(ev.Content) != "" {
				b.WriteString(strings.TrimSpace(ev.Content))
				b.WriteString("\n\n")
			}
			if len(ev.Media) > 0 {
				b.WriteString("**Attachments:**\n")
				for _, m := range ev.Media {
					fmt.Fprintf(&b, "- `%s` (%s)\n", m.URI, m.MimeType)
				}
				b.WriteString("\n")
			}
		case "PLANNER_RESPONSE":
			hasContent := strings.TrimSpace(ev.Content) != ""
			hasThinking := opts.IncludeThinking && strings.TrimSpace(ev.Thinking) != ""
			hasTools := len(ev.ToolCalls) > 0
			if !hasContent && !hasThinking && !hasTools {
				continue
			}
			renderedTurns++
			writeHeader(&b, "Assistant", ev.CreatedAt, ev.Model)
			if hasThinking {
				b.WriteString("<details>\n<summary>Thinking</summary>\n\n")
				b.WriteString(strings.TrimSpace(ev.Thinking))
				b.WriteString("\n\n</details>\n\n")
			}
			if hasTools {
				fmt.Fprintf(&b, "<details>\n<summary>Tools (%d)</summary>\n\n", len(ev.ToolCalls))
				for _, tc := range ev.ToolCalls {
					summary := summarizeToolArgs(tc.Args)
					if summary != "" {
						fmt.Fprintf(&b, "- `%s` (%s)\n", tc.Name, summary)
					} else {
						fmt.Fprintf(&b, "- `%s`\n", tc.Name)
					}
				}
				b.WriteString("\n</details>\n\n")
			}
			if hasContent {
				b.WriteString(strings.TrimSpace(ev.Content))
				b.WriteString("\n\n")
			}
		case "CHECKPOINT":
			if strings.TrimSpace(ev.Content) != "" {
				renderedTurns++
				fmt.Fprintf(&b, "> **Checkpoint:** %s\n\n", strings.ReplaceAll(strings.TrimSpace(ev.Content), "\n", "\n> "))
			}
		case "SYSTEM_MESSAGE", "GENERIC":
			// Internal noise omitted from readable archive.
		}
	}

	if renderedTurns == 0 {
		if preview := strings.TrimSpace(opts.Summary.Preview); preview != "" {
			b.WriteString("## Summary\n\n")
			b.WriteString(preview)
			b.WriteString("\n")
		} else {
			b.WriteString("_No readable transcript available for this conversation._\n")
		}
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", fmt.Errorf("create archive dir: %w", err)
	}
	content := []byte(b.String())
	if existing, err := os.ReadFile(targetPath); err != nil || !bytes.Equal(existing, content) {
		if err := atomicWriteFile(targetPath, content); err != nil {
			return "", err
		}
	}
	return targetPath, nil
}

func loadTranscriptEvents(brainDir string) ([]transcriptEvent, error) {
	if brainDir == "" {
		return nil, nil
	}
	candidates := []string{
		filepath.Join(brainDir, ".system_generated", "logs", "transcript_full.jsonl"),
		filepath.Join(brainDir, ".system_generated", "logs", "transcript.jsonl"),
	}
	var path string
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			path = c
			break
		}
	}
	if path == "" {
		return nil, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open transcript %q: %w", path, err)
	}
	defer f.Close()

	// Use bufio.Reader instead of bufio.Scanner so lines > 64KB never fail.
	reader := bufio.NewReaderSize(f, 64*1024)
	var events []transcriptEvent
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("read transcript %q: %w", path, err)
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var ev transcriptEvent
			if uErr := json.Unmarshal(trimmed, &ev); uErr == nil {
				events = append(events, ev)
			}
		}
		if err == io.EOF {
			break
		}
	}
	return events, nil
}

func writeHeader(b *strings.Builder, role, createdAt, model string) {
	var meta []string
	if model != "" {
		meta = append(meta, "`"+model+"`")
	}
	if createdAt != "" {
		meta = append(meta, createdAt)
	}
	if len(meta) > 0 {
		fmt.Fprintf(b, "## %s (%s)\n\n", role, strings.Join(meta, " · "))
	} else {
		fmt.Fprintf(b, "## %s\n\n", role)
	}
}

func summarizeToolArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		if len(parts) >= 3 {
			parts = append(parts, fmt.Sprintf("+%d more", len(keys)-3))
			break
		}
		valStr := fmt.Sprint(args[k])
		valStr = strings.ReplaceAll(valStr, "\n", " ")
		valStr = strings.ReplaceAll(valStr, "`", "'")
		if len(valStr) > 90 {
			valStr = valStr[:87] + "..."
		}
		parts = append(parts, fmt.Sprintf("%s=%s", k, valStr))
	}
	return strings.Join(parts, ", ")
}

func resolveDatePrefix(candidates ...string) string {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if t, err := store.ParseTimestamp(c); err == nil && !t.IsZero() {
			return t.UTC().Format("2006-01-02")
		}
		if len(c) >= 10 && c[4] == '-' && c[7] == '-' {
			return c[:10]
		}
	}
	return "undated"
}

func uuidShort(id string) string {
	clean := strings.ReplaceAll(id, "-", "")
	if len(clean) >= 8 {
		return clean[:8]
	}
	return id
}

// SanitizeSlug converts a title or project name into a safe cross-OS (Linux/Windows/macOS) path slug.
func SanitizeSlug(s string, maxLen int, fallback string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		r = foldLatinAccent(r)
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if maxLen > 0 && b.Len() >= maxLen {
			break
		}
	}
	out := strings.Trim(b.String(), "-. ")
	if out == "" {
		out = fallback
	}
	if isWindowsReserved(out) {
		out += "-item"
	}
	return out
}

func foldLatinAccent(r rune) rune {
	switch r {
	case 'á', 'à', 'ä', 'â', 'ã':
		return 'a'
	case 'é', 'è', 'ë', 'ê':
		return 'e'
	case 'í', 'ì', 'ï', 'î':
		return 'i'
	case 'ó', 'ò', 'ö', 'ô', 'õ':
		return 'o'
	case 'ú', 'ù', 'ü', 'û':
		return 'u'
	case 'ñ':
		return 'n'
	case 'ç':
		return 'c'
	default:
		if unicode.IsLetter(r) && r > 127 {
			return '-'
		}
		return r
	}
}

func isWindowsReserved(s string) bool {
	switch strings.ToUpper(s) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

// IndexArchiveSubdirs scans archiveRoot once and returns a map of lowercase uuid8 -> project subdir slug.
func IndexArchiveSubdirs(archiveRoot string) map[string]string {
	out := map[string]string{}
	entries, err := os.ReadDir(archiveRoot)
	if err != nil {
		return out
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		subdir := ent.Name()
		subEntries, err := os.ReadDir(filepath.Join(archiveRoot, subdir))
		if err != nil {
			continue
		}
		for _, fe := range subEntries {
			if fe.IsDir() || !strings.HasSuffix(fe.Name(), ".md") {
				continue
			}
			stem := strings.TrimSuffix(fe.Name(), ".md")
			idx := strings.LastIndexByte(stem, '-')
			if idx < 0 || idx+1 >= len(stem) {
				continue
			}
			shortID := strings.ToLower(stem[idx+1:])
			if len(shortID) == 8 {
				out[shortID] = subdir
			}
		}
	}
	return out
}

func cleanupOldExports(archiveRoot, shortID, keepPath string) {
	suffix := "-" + shortID + ".md"
	cleanRoot := filepath.Clean(archiveRoot)
	_ = filepath.WalkDir(archiveRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), suffix) && path != keepPath {
			if rmErr := os.Remove(path); rmErr == nil {
				dir := filepath.Dir(path)
				if filepath.Clean(dir) != cleanRoot {
					_ = os.Remove(dir)
				}
			}
		}
		return nil
	})
}

// RemoveArchivedConversation removes any archived Markdown file matching *-<uuid8>.md
// under archiveRoot and cleans up empty subdirectories without removing archiveRoot itself.
func RemoveArchivedConversation(archiveRoot, conversationID string) (int, error) {
	if _, err := os.Stat(archiveRoot); os.IsNotExist(err) {
		return 0, nil
	}
	shortID := uuidShort(conversationID)
	if shortID == "" {
		return 0, nil
	}
	suffix := "-" + shortID + ".md"

	var toRemove []string
	var dirs []string
	if err := filepath.WalkDir(archiveRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == archiveRoot {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if strings.HasSuffix(d.Name(), suffix) {
			toRemove = append(toRemove, path)
		}
		return nil
	}); err != nil {
		return 0, err
	}

	removed := 0
	for _, p := range toRemove {
		if err := os.Remove(p); err == nil {
			removed++
		} else if !os.IsNotExist(err) {
			return removed, err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	return removed, nil
}

func atomicWriteFile(dst string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".agysync-md-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Keep unused time import valid if needed by time formatting extensions.
var _ = time.UTC
