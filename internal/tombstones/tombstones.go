package tombstones

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FileName is the JSON file inside the sync repository recording explicit deletions.
const FileName = "deletions.json"

// ConversationEntry records a deleted conversation tombstone.
type ConversationEntry struct {
	DeletedAt time.Time `json:"deleted_at"`
	Machine   string    `json:"machine,omitempty"`
	Title     string    `json:"title,omitempty"`
}

// ProjectEntry records a deleted or merged project tombstone.
type ProjectEntry struct {
	DeletedAt  time.Time `json:"deleted_at"`
	Machine    string    `json:"machine,omitempty"`
	Name       string    `json:"name,omitempty"`
	FolderURIs []string  `json:"folder_uris,omitempty"`
	MergedInto string    `json:"merged_into,omitempty"`
}

// SkillEntry records a deleted skill directory tombstone.
type SkillEntry struct {
	DeletedAt time.Time `json:"deleted_at"`
	Machine   string    `json:"machine,omitempty"`
}

// FileEntry records a deleted customization file tombstone.
type FileEntry struct {
	DeletedAt time.Time `json:"deleted_at"`
	Machine   string    `json:"machine,omitempty"`
}

// Store holds tombstones for conversations, projects, skills, and customization files.
type Store struct {
	FormatVersion  int                          `json:"format_version"`
	Conversations  map[string]ConversationEntry `json:"conversations,omitempty"`
	Projects       map[string]ProjectEntry      `json:"projects,omitempty"`
	Skills         map[string]SkillEntry        `json:"skills,omitempty"`
	Customizations map[string]FileEntry         `json:"customizations,omitempty"`
}

// New creates an initialized empty tombstone Store.
func New() *Store {
	return &Store{
		FormatVersion:  1,
		Conversations:  map[string]ConversationEntry{},
		Projects:       map[string]ProjectEntry{},
		Skills:         map[string]SkillEntry{},
		Customizations: map[string]FileEntry{},
	}
}

func (s *Store) ensureMaps() {
	if s.FormatVersion == 0 {
		s.FormatVersion = 1
	}
	if s.Conversations == nil {
		s.Conversations = map[string]ConversationEntry{}
	}
	if s.Projects == nil {
		s.Projects = map[string]ProjectEntry{}
	}
	if s.Skills == nil {
		s.Skills = map[string]SkillEntry{}
	}
	if s.Customizations == nil {
		s.Customizations = map[string]FileEntry{}
	}
}

// Load reads <repoPath>/deletions.json. If the file does not exist, it returns New(), nil, nil.
func Load(repoPath string) (*Store, []byte, error) {
	path := filepath.Join(repoPath, FileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return New(), nil, nil
		}
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	s := New()
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, s); err != nil {
			return nil, nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	s.ensureMaps()
	return s, raw, nil
}

// Clone returns a deep copy of the Store for pretend safety.
func (s *Store) Clone() *Store {
	if s == nil {
		return New()
	}
	cp := New()
	cp.FormatVersion = s.FormatVersion
	if cp.FormatVersion == 0 {
		cp.FormatVersion = 1
	}
	for k, v := range s.Conversations {
		cp.Conversations[k] = v
	}
	for k, v := range s.Projects {
		vCopy := v
		if v.FolderURIs != nil {
			vCopy.FolderURIs = append([]string(nil), v.FolderURIs...)
		}
		cp.Projects[k] = vCopy
	}
	for k, v := range s.Skills {
		cp.Skills[k] = v
	}
	for k, v := range s.Customizations {
		cp.Customizations[k] = v
	}
	return cp
}

// IsEmpty reports whether all tombstone maps are empty.
func (s *Store) IsEmpty() bool {
	if s == nil {
		return true
	}
	return len(s.Conversations) == 0 &&
		len(s.Projects) == 0 &&
		len(s.Skills) == 0 &&
		len(s.Customizations) == 0
}

// SaveIfChanged atomically writes <repoPath>/deletions.json when its serialized bytes differ
// from origBytes. It avoids creating a brand-new empty deletions.json when no tombstones exist.
func (s *Store) SaveIfChanged(repoPath string, origBytes []byte) (bool, error) {
	if s == nil {
		return false, nil
	}
	s.ensureMaps()
	if s.IsEmpty() && len(origBytes) == 0 {
		return false, nil
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return false, fmt.Errorf("marshal %s: %w", FileName, err)
	}
	newBytes := append(b, '\n')
	if bytes.Equal(origBytes, newBytes) {
		return false, nil
	}
	dst := filepath.Join(repoPath, FileName)
	if err := atomicWriteBytes(dst, newBytes); err != nil {
		return false, fmt.Errorf("write %s: %w", dst, err)
	}
	return true, nil
}

// IsSafeSingleSegment checks that name is a safe single path component (not empty, ".", "..",
// and containing no path separators, drive colons, or NUL bytes).
func IsSafeSingleSegment(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, "/\\:\x00") {
		return false
	}
	return true
}

// IsSafeRelSlashPath checks that rel is a safe relative forward-slash path with no backslashes,
// leading/trailing slashes, NUL bytes, drive colons, "." or ".." segments.
func IsSafeRelSlashPath(rel string) bool {
	if rel == "" || strings.ContainsRune(rel, '\\') || strings.ContainsRune(rel, '\x00') {
		return false
	}
	if strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if !IsSafeSingleSegment(p) {
			return false
		}
	}
	return true
}

func atomicWriteBytes(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".agysync-tomb-*")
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
	if err := tmp.Chmod(0o644); err != nil {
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
