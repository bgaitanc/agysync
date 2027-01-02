package safety

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const manifestFilename = "restore_manifest.json"

// BackedUpEntry records a single file or directory captured in a pre-sync backup.
type BackedUpEntry struct {
	OriginalPath  string `json:"original_path"`
	BackupRelPath string `json:"backup_rel_path"`
	IsDir         bool   `json:"is_dir"`
}

// RestoreManifest describes a pre-sync backup so it can be restored accurately.
type RestoreManifest struct {
	Timestamp      string          `json:"timestamp"`
	CreatedAt      time.Time       `json:"created_at"`
	AntigravityDir string          `json:"antigravity_dir"`
	ConfigDir      string          `json:"config_dir"`
	BackedUpFiles  []BackedUpEntry `json:"backed_up_files"`
	CreatedPaths   []string        `json:"created_paths,omitempty"`
}

// BackupSummary describes a saved pre-sync backup directory for listing.
type BackupSummary struct {
	Timestamp string    `json:"timestamp"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"created_at"`
	FileCount int       `json:"file_count"`
}

// CreatePreSyncBackup creates a timestamped pre-sync backup of summaries, projects, hub cache,
// and any targetUUIDs that already exist locally, then prunes backups older than keepCount.
func CreatePreSyncBackup(backupRoot, antigravityDir, configDir string, targetUUIDs []string, keepCount int) (string, *RestoreManifest, error) {
	if err := os.MkdirAll(backupRoot, 0o755); err != nil {
		return "", nil, fmt.Errorf("create backup root %q: %w", backupRoot, err)
	}

	now := time.Now().UTC()
	baseName := now.Format("20060102-150405")
	backupPath := filepath.Join(backupRoot, baseName)
	for suffix := 2; pathExists(backupPath); suffix++ {
		backupPath = filepath.Join(backupRoot, fmt.Sprintf("%s-%d", baseName, suffix))
	}
	if err := os.MkdirAll(backupPath, 0o755); err != nil {
		return "", nil, fmt.Errorf("create backup dir %q: %w", backupPath, err)
	}

	manifest := &RestoreManifest{
		Timestamp:      filepath.Base(backupPath),
		CreatedAt:      now,
		AntigravityDir: antigravityDir,
		ConfigDir:      configDir,
	}

	addFile := func(src, rel string) error {
		if !pathExists(src) {
			return nil
		}
		dst := filepath.Join(backupPath, rel)
		if err := copyFile(src, dst); err != nil {
			return err
		}
		manifest.BackedUpFiles = append(manifest.BackedUpFiles, BackedUpEntry{
			OriginalPath:  src,
			BackupRelPath: filepath.ToSlash(rel),
			IsDir:         false,
		})
		return nil
	}

	addDir := func(src, rel string) error {
		if !pathExists(src) {
			return nil
		}
		dst := filepath.Join(backupPath, rel)
		if err := copyDir(src, dst); err != nil {
			return err
		}
		manifest.BackedUpFiles = append(manifest.BackedUpFiles, BackedUpEntry{
			OriginalPath:  src,
			BackupRelPath: filepath.ToSlash(rel),
			IsDir:         true,
		})
		return nil
	}

	for _, name := range []string{
		"conversation_summaries.db",
		"conversation_summaries.db-wal",
		"conversation_summaries.db-shm",
		"agyhub_summaries_proto.pb",
	} {
		if err := addFile(filepath.Join(antigravityDir, name), filepath.Join("antigravity", name)); err != nil {
			return "", nil, err
		}
	}

	if err := addDir(filepath.Join(configDir, "projects"), filepath.Join("config", "projects")); err != nil {
		return "", nil, err
	}
	if err := addDir(filepath.Join(configDir, "skills"), filepath.Join("config", "skills")); err != nil {
		return "", nil, err
	}
	for _, name := range []string{"skills.json", "mcp_config.json"} {
		if err := addFile(filepath.Join(configDir, name), filepath.Join("config", name)); err != nil {
			return "", nil, err
		}
	}
	geminiDir := filepath.Dir(filepath.Clean(configDir))
	if geminiDir != "." && geminiDir != filepath.Clean(configDir) {
		for _, name := range []string{"GEMINI.md", "AGENTS.md"} {
			if err := addFile(filepath.Join(geminiDir, name), filepath.Join("gemini", name)); err != nil {
				return "", nil, err
			}
		}
	}

	seen := map[string]struct{}{}
	for _, id := range targetUUIDs {
		if _, dup := seen[id]; dup || id == "" {
			continue
		}
		seen[id] = struct{}{}
		for _, name := range []string{id + ".db", id + ".db-wal", id + ".db-shm"} {
			if err := addFile(filepath.Join(antigravityDir, "conversations", name), filepath.Join("antigravity", "conversations", name)); err != nil {
				return "", nil, err
			}
		}
		if err := addFile(filepath.Join(antigravityDir, "annotations", id+".pbtxt"), filepath.Join("antigravity", "annotations", id+".pbtxt")); err != nil {
			return "", nil, err
		}
		if err := addDir(filepath.Join(antigravityDir, "brain", id), filepath.Join("antigravity", "brain", id)); err != nil {
			return "", nil, err
		}
	}

	if err := writeManifest(backupPath, manifest); err != nil {
		return "", nil, err
	}

	if keepCount > 0 {
		_ = pruneOldBackups(backupRoot, keepCount)
	}
	return backupPath, manifest, nil
}

// RecordCreatedPaths saves the list of brand-new local paths created during pull into restore_manifest.json.
func RecordCreatedPaths(backupPath string, created []string) error {
	manifest, err := readManifest(backupPath)
	if err != nil {
		return err
	}
	manifest.CreatedPaths = append([]string(nil), created...)
	return writeManifest(backupPath, manifest)
}

// ListBackups returns all backups found in backupRoot, sorted newest first.
func ListBackups(backupRoot string) ([]BackupSummary, error) {
	entries, err := os.ReadDir(backupRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read backup root %q: %w", backupRoot, err)
	}

	var list []BackupSummary
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		full := filepath.Join(backupRoot, ent.Name())
		m, err := readManifest(full)
		if err != nil {
			continue
		}
		list = append(list, BackupSummary{
			Timestamp: m.Timestamp,
			Path:      full,
			CreatedAt: m.CreatedAt,
			FileCount: len(m.BackedUpFiles),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].Timestamp > list[j].Timestamp
	})
	return list, nil
}

// RestoreBackup restores backed-up files to their original paths and optionally removes paths
// that were newly created during the pull associated with that backup.
func RestoreBackup(backupPath string, removeCreated bool) error {
	manifest, err := readManifest(backupPath)
	if err != nil {
		return err
	}

	// Remove newly created files/dirs first if requested.
	if removeCreated {
		// Sort longest paths first so nested files are removed cleanly.
		created := append([]string(nil), manifest.CreatedPaths...)
		sort.Slice(created, func(i, j int) bool {
			return len(created[i]) > len(created[j])
		})
		for _, p := range created {
			if p == "" {
				continue
			}
			_ = os.RemoveAll(p)
		}
	}

	// If conversation_summaries.db did not have -wal/-shm at backup time, remove any current -wal/-shm
	// before restoring conversation_summaries.db so SQLite doesn't replay post-backup WAL entries.
	hasBackedUpSummaries := false
	hasBackedUpWAL := false
	hasBackedUpSHM := false
	for _, entry := range manifest.BackedUpFiles {
		switch filepath.Base(entry.OriginalPath) {
		case "conversation_summaries.db":
			hasBackedUpSummaries = true
		case "conversation_summaries.db-wal":
			hasBackedUpWAL = true
		case "conversation_summaries.db-shm":
			hasBackedUpSHM = true
		}
	}
	if hasBackedUpSummaries {
		if !hasBackedUpWAL {
			_ = os.Remove(filepath.Join(manifest.AntigravityDir, "conversation_summaries.db-wal"))
		}
		if !hasBackedUpSHM {
			_ = os.Remove(filepath.Join(manifest.AntigravityDir, "conversation_summaries.db-shm"))
		}
	}

	for _, entry := range manifest.BackedUpFiles {
		src := filepath.Join(backupPath, filepath.FromSlash(entry.BackupRelPath))
		if entry.IsDir {
			if err := os.RemoveAll(entry.OriginalPath); err != nil {
				return fmt.Errorf("clear dir %q: %w", entry.OriginalPath, err)
			}
			if err := copyDir(src, entry.OriginalPath); err != nil {
				return fmt.Errorf("restore dir %q: %w", entry.OriginalPath, err)
			}
		} else {
			if err := atomicCopyFile(src, entry.OriginalPath); err != nil {
				return fmt.Errorf("restore file %q: %w", entry.OriginalPath, err)
			}
		}
	}
	return nil
}

func pruneOldBackups(backupRoot string, keepCount int) error {
	list, err := ListBackups(backupRoot)
	if err != nil || len(list) <= keepCount {
		return err
	}
	for _, old := range list[keepCount:] {
		if strings.HasPrefix(old.Path, backupRoot) {
			_ = os.RemoveAll(old.Path)
		}
	}
	return nil
}

func writeManifest(backupPath string, m *RestoreManifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal restore manifest: %w", err)
	}
	return os.WriteFile(filepath.Join(backupPath, manifestFilename), data, 0o600)
}

func readManifest(backupPath string) (*RestoreManifest, error) {
	data, err := os.ReadFile(filepath.Join(backupPath, manifestFilename))
	if err != nil {
		return nil, fmt.Errorf("read restore manifest in %q: %w", backupPath, err)
	}
	var m RestoreManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse restore manifest in %q: %w", backupPath, err)
	}
	return &m, nil
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func atomicCopyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".agysync-restore-*")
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

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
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

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return copyFile(path, target)
	})
}
