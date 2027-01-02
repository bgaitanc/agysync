package webui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// DirEntry represents one subdirectory inside a BrowseResult.
type DirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Hidden bool   `json:"hidden"`
}

// BrowseResult describes the contents of a local directory for the read-only folder picker.
type BrowseResult struct {
	Path       string     `json:"path"`
	Parent     string     `json:"parent,omitempty"`
	HomeDir    string     `json:"home_dir,omitempty"`
	GeminiDir  string     `json:"gemini_dir,omitempty"`
	Drives     []string   `json:"drives,omitempty"`
	Entries    []DirEntry `json:"entries"`
	ShowHidden bool       `json:"show_hidden"`
}

// BrowseDir returns subdirectories of reqPath in strictly read-only mode.
func BrowseDir(reqPath string, showHidden bool) (*BrowseResult, error) {
	home, _ := os.UserHomeDir()
	geminiDir := ""
	if home != "" {
		geminiDir = filepath.Join(home, ".gemini")
	}

	target := strings.TrimSpace(reqPath)
	if target == "" {
		if home != "" {
			target = home
		} else {
			target = "."
		}
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return nil, fmt.Errorf("resolve path %q: %w", reqPath, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", abs)
	}

	rawEntries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}

	var entries []DirEntry
	for _, ent := range rawEntries {
		isDir := ent.IsDir()
		if !isDir && ent.Type()&os.ModeSymlink != 0 {
			if st, sErr := os.Stat(filepath.Join(abs, ent.Name())); sErr == nil && st.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		name := ent.Name()
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			continue
		}
		entries = append(entries, DirEntry{
			Name:   name,
			Path:   filepath.Join(abs, name),
			Hidden: hidden,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	if entries == nil {
		entries = []DirEntry{}
	}

	parent := filepath.Dir(abs)
	if parent == abs {
		parent = ""
	}

	var drives []string
	if runtime.GOOS == "windows" {
		for ch := 'A'; ch <= 'Z'; ch++ {
			drv := fmt.Sprintf("%c:\\", ch)
			if st, err := os.Stat(drv); err == nil && st.IsDir() {
				drives = append(drives, drv)
			}
		}
	}

	return &BrowseResult{
		Path:       abs,
		Parent:     parent,
		HomeDir:    home,
		GeminiDir:  geminiDir,
		Drives:     drives,
		Entries:    entries,
		ShowHidden: showHidden,
	}, nil
}
