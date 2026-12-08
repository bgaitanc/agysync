package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bgaitanc/agysync/internal/protofix"
	_ "modernc.org/sqlite"
)

func openSQLite(path string) (*sql.DB, error) {
	// Using busy_timeout so reads/snapshots wait gracefully if another process holds a brief lock.
	dsn := path + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// CheckIntegrity runs PRAGMA integrity_check on dbPath and returns an error if it is not "ok".
func CheckIntegrity(dbPath string) error {
	db, err := openSQLite(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("integrity_check on %q: %w", dbPath, err)
	}
	if !strings.EqualFold(strings.TrimSpace(result), "ok") {
		return fmt.Errorf("integrity_check on %q failed: %s", dbPath, result)
	}
	return nil
}

// SnapshotSQLite creates a clean, standalone, WAL-free snapshot of srcPath at dstPath via VACUUM INTO,
// without mutating srcPath or deleting its active WAL files.
func SnapshotSQLite(srcPath, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create snapshot dir: %w", err)
	}
	// VACUUM INTO fails if the target file already exists.
	if err := os.Remove(dstPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove old snapshot %q: %w", dstPath, err)
	}

	db, err := openSQLite(srcPath)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err := db.Exec("VACUUM INTO ?", dstPath); err != nil {
		return fmt.Errorf("VACUUM INTO %q from %q: %w", dstPath, srcPath, err)
	}

	if err := CheckIntegrity(dstPath); err != nil {
		_ = os.Remove(dstPath)
		return err
	}
	return nil
}

// RewriteTrajectoryMetadata rewrites URIs and/or project IDs inside trajectory_metadata_blob (WHERE id='main')
// of a copied/snapshot conversation SQLite database without touching steps.
func RewriteTrajectoryMetadata(dbPath string, transform protofix.TransformFunc) (bool, error) {
	if transform == nil {
		return false, nil
	}
	db, err := openSQLite(dbPath)
	if err != nil {
		return false, err
	}
	defer db.Close()

	// Verify table exists first (defensive for unusual or empty DBs).
	var tblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='trajectory_metadata_blob'").Scan(&tblCount); err != nil {
		return false, fmt.Errorf("check trajectory_metadata_blob table in %q: %w", dbPath, err)
	}
	if tblCount == 0 {
		return false, nil
	}

	var raw []byte
	err = db.QueryRow("SELECT data FROM trajectory_metadata_blob WHERE id = 'main'").Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read trajectory_metadata_blob in %q: %w", dbPath, err)
	}

	updated, changed, err := protofix.RewriteBlob(raw, transform)
	if err != nil {
		return false, fmt.Errorf("rewrite trajectory_metadata_blob in %q: %w", dbPath, err)
	}
	if !changed {
		return false, nil
	}

	if _, err := db.Exec("UPDATE trajectory_metadata_blob SET data = ? WHERE id = 'main'", updated); err != nil {
		return false, fmt.Errorf("update trajectory_metadata_blob in %q: %w", dbPath, err)
	}
	if err := db.Close(); err != nil {
		return false, err
	}
	if err := CheckIntegrity(dbPath); err != nil {
		return false, err
	}
	return true, nil
}
