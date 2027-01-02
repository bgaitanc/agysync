package syncer

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bgaitanc/agysync/internal/i18n"
)

// BrainOptions controls which files under brain/<uuid>/ are synchronized.
type BrainOptions struct {
	IncludeStepOutputs bool
	MaxFileSizeBytes   int64
	Translator         *i18n.Translator
	OnWarning          func(code, message, path string)
}

// BrainSyncStats summarizes a brain/<uuid>/ synchronization pass.
type BrainSyncStats struct {
	Copied      int `json:"copied"`
	SkippedSize int `json:"skipped_size"`
	Removed     int `json:"removed"`
}

func shouldExcludeBrainRel(relSlash string, isDir bool, includeStepOutputs bool) bool {
	low := strings.ToLower(relSlash)
	parts := strings.Split(low, "/")
	for _, p := range parts {
		if p == "browser_sandbox" {
			return true
		}
	}
	if !includeStepOutputs {
		if low == ".system_generated/steps" || strings.HasPrefix(low, ".system_generated/steps/") {
			return true
		}
	}
	if !isDir {
		if strings.HasSuffix(low, ".lock") || strings.HasSuffix(low, "-wal") || strings.HasSuffix(low, "-shm") {
			return true
		}
	}
	return false
}

// SyncBrainToRepo mirrors srcBrainDir into dstBrainDir applying exclusion filters, skipping
// oversized files with a warning, avoiding writes when hashes match, and removing stale repo files.
func SyncBrainToRepo(srcBrainDir, dstBrainDir string, opts BrainOptions, errOut io.Writer) (BrainSyncStats, error) {
	var stats BrainSyncStats
	if !dirExists(srcBrainDir) {
		return stats, nil
	}

	keepFiles := map[string]struct{}{}
	err := filepath.WalkDir(srcBrainDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == srcBrainDir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(srcBrainDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)

		if shouldExcludeBrainRel(relSlash, d.IsDir(), opts.IncludeStepOutputs) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		if opts.MaxFileSizeBytes > 0 && info.Size() > opts.MaxFileSizeBytes {
			stats.SkippedSize++
			tr := opts.Translator
			if tr == nil {
				tr = i18n.Default()
			}
			msg := tr.T(i18n.KeySyncBrainOversized, float64(info.Size())/(1024*1024), p)
			if opts.OnWarning != nil {
				opts.OnWarning("brain_oversized", msg, p)
			} else if errOut != nil {
				fmt.Fprintln(errOut, msg)
			}
			return nil
		}

		keepFiles[relSlash] = struct{}{}
		dstPath := filepath.Join(dstBrainDir, rel)
		_, changed, err := copyFileIfChanged(p, dstPath)
		if err != nil {
			return err
		}
		if changed {
			stats.Copied++
		}
		return nil
	})
	if err != nil {
		return stats, fmt.Errorf("walk src brain %q: %w", srcBrainDir, err)
	}

	// Prune stale files in dstBrainDir that no longer exist or are now excluded.
	if dirExists(dstBrainDir) {
		var dirs []string
		_ = filepath.WalkDir(dstBrainDir, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || p == dstBrainDir {
				return nil
			}
			rel, err := filepath.Rel(dstBrainDir, p)
			if err != nil {
				return nil
			}
			if d.IsDir() {
				dirs = append(dirs, p)
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if _, ok := keepFiles[relSlash]; !ok {
				if err := os.Remove(p); err == nil {
					stats.Removed++
				}
			}
			return nil
		})
		// Remove empty directories bottom-up.
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
	}

	return stats, nil
}

// SyncBrainToLocal additively copies brain files from repo's srcBrainDir to local dstBrainDir,
// returning newly created filesystem paths (for restore_manifest.json tracking).
func SyncBrainToLocal(srcBrainDir, dstBrainDir string) ([]string, error) {
	if !dirExists(srcBrainDir) {
		return nil, nil
	}
	var created []string
	dstRootExisted := dirExists(dstBrainDir)

	err := filepath.WalkDir(srcBrainDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == srcBrainDir || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(srcBrainDir, p)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dstBrainDir, rel)
		wasNew, _, err := copyFileIfChanged(p, dstPath)
		if err != nil {
			return err
		}
		if wasNew && dstRootExisted {
			created = append(created, dstPath)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sync brain to local %q: %w", dstBrainDir, err)
	}
	if !dstRootExisted && dirExists(dstBrainDir) {
		created = append([]string{dstBrainDir}, created...)
	}
	return created, nil
}

func sha256File(path string) ([32]byte, error) {
	var zero [32]byte
	f, err := os.Open(path)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return zero, err
	}
	copy(zero[:], h.Sum(nil))
	return zero, nil
}
