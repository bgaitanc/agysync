package store

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SummaryRecord is the portable JSON representation of a conversation_summaries row (+ parent_id).
type SummaryRecord struct {
	ConversationID         string   `json:"conversation_id"`
	Title                  string   `json:"title"`
	Preview                string   `json:"preview"`
	StepCount              int64    `json:"step_count"`
	LastModifiedTime       string   `json:"last_modified_time"`
	WorkspaceURIs          []string `json:"workspace_uris"`
	Status                 string   `json:"status"`
	Source                 string   `json:"source"`
	ProjectID              string   `json:"project_id"`
	AgentName              string   `json:"agent_name"`
	ParentConversationID   string   `json:"parent_conversation_id"`
	NestingDepth           int64    `json:"nesting_depth"`
	BattleID               string   `json:"battle_id"`
	WinningConversationID  string   `json:"winning_conversation_id"`
	NotFullyIdle           int64    `json:"not_fully_idle"`
	Killed                 int64    `json:"killed"`
	LastUserInputTime      string   `json:"last_user_input_time"`
	LastUserInputStepIndex int64    `json:"last_user_input_step_index"`
	AppDataDir             string   `json:"app_data_dir"`
	RawSummaryBase64       string   `json:"raw_summary_base64,omitempty"`
	GroupID                string   `json:"group_id"`
	ParentID               string   `json:"parent_id,omitempty"`
	AnnotationUpdatedAt    string   `json:"annotation_updated_at,omitempty"`
}

// FTSRow represents a single row in Antigravity's conversations_fts FTS5 virtual table.
type FTSRow struct {
	ConversationID           string `json:"conversation_id"`
	ChunkIndex               int64  `json:"chunk_index"`
	ChunkFirstStep           int64  `json:"chunk_first_step"`
	ChunkLastStep            int64  `json:"chunk_last_step"`
	LastModifiedTime         int64  `json:"last_modified_time"`
	StepCount                int64  `json:"step_count"`
	LastStepCreatedAt        int64  `json:"last_step_created_at"`
	Archived                 int64  `json:"archived"`
	UserStepByteOffsets      string `json:"user_step_byte_offsets"`
	UserStepByteOffsetsBlob  bool   `json:"user_step_byte_offsets_blob,omitempty"`
	AgentStepByteOffsets     string `json:"agent_step_byte_offsets"`
	AgentStepByteOffsetsBlob bool   `json:"agent_step_byte_offsets_blob,omitempty"`
	Title                    string `json:"title"`
	Workspace                string `json:"workspace"`
	Project                  string `json:"project"`
	UserBody                 string `json:"user_body"`
	AgentBody                string `json:"agent_body"`
}

// MergeItem bundles one conversation summary and its FTS5 rows for atomic import.
type MergeItem struct {
	Summary *SummaryRecord
	FTSRows []FTSRow
}

// RawSummaryBytes decodes RawSummaryBase64 into raw protobuf bytes.
func (s *SummaryRecord) RawSummaryBytes() ([]byte, error) {
	if s.RawSummaryBase64 == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(s.RawSummaryBase64)
}

// SetRawSummaryBytes encodes raw protobuf bytes into RawSummaryBase64.
func (s *SummaryRecord) SetRawSummaryBytes(b []byte) {
	if len(b) == 0 {
		s.RawSummaryBase64 = ""
		return
	}
	s.RawSummaryBase64 = base64.StdEncoding.EncodeToString(b)
}

// Clone returns a deep copy of SummaryRecord.
func (s *SummaryRecord) Clone() *SummaryRecord {
	cp := *s
	cp.WorkspaceURIs = append([]string(nil), s.WorkspaceURIs...)
	return &cp
}

var timestampLayouts = []string{
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05-07:00",
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
}

// ParseTimestamp parses Antigravity SQLite timestamp strings across supported formats.
func ParseTimestamp(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	for _, layout := range timestampLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported timestamp format: %q", s)
}

// EnsureSummariesSchema initializes the exact Antigravity schema in dbPath if missing.
func EnsureSummariesSchema(dbPath string) error {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return fmt.Errorf("create dir for %q: %w", dbPath, err)
	}
	db, err := openSQLite(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	stmts := []string{
		`CREATE TABLE IF NOT EXISTS conversation_summaries (
			conversation_id text,
			title text NOT NULL DEFAULT "",
			preview text NOT NULL DEFAULT "",
			step_count integer NOT NULL DEFAULT 0,
			last_modified_time datetime NOT NULL,
			workspace_uris text NOT NULL,
			status text NOT NULL DEFAULT "",
			source text NOT NULL DEFAULT "",
			project_id text NOT NULL DEFAULT "",
			agent_name text NOT NULL DEFAULT "",
			parent_conversation_id text NOT NULL DEFAULT "",
			nesting_depth integer NOT NULL DEFAULT 0,
			battle_id text NOT NULL DEFAULT "",
			winning_conversation_id text NOT NULL DEFAULT "",
			not_fully_idle numeric NOT NULL DEFAULT false,
			killed numeric NOT NULL DEFAULT false,
			last_user_input_time datetime NOT NULL,
			last_user_input_step_index integer NOT NULL DEFAULT -1,
			app_data_dir text NOT NULL DEFAULT "",
			raw_summary blob,
			group_id text NOT NULL DEFAULT "",
			PRIMARY KEY (conversation_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_conversation_summaries_last_user_input_time ON conversation_summaries(last_user_input_time);`,
		`CREATE INDEX IF NOT EXISTS idx_conversation_summaries_last_modified_time ON conversation_summaries(last_modified_time);`,
		`CREATE TABLE IF NOT EXISTS search_schema_version (version INTEGER PRIMARY KEY);`,
		`INSERT OR IGNORE INTO search_schema_version(version) VALUES (3);`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS conversations_fts USING fts5(
			conversation_id UNINDEXED,
			chunk_index UNINDEXED,
			chunk_first_step UNINDEXED,
			chunk_last_step UNINDEXED,
			last_modified_time UNINDEXED,
			step_count UNINDEXED,
			last_step_created_at UNINDEXED,
			archived UNINDEXED,
			user_step_byte_offsets UNINDEXED,
			agent_step_byte_offsets UNINDEXED,
			title,
			workspace,
			project,
			user_body,
			agent_body,
			tokenize = 'unicode61 remove_diacritics 2',
			prefix = '1 2 3'
		);`,
		`CREATE TABLE IF NOT EXISTS conversation_parents (conversation_id TEXT PRIMARY KEY, parent_id TEXT NOT NULL) WITHOUT ROWID;`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("init schema on %q: %w", dbPath, err)
		}
	}
	return nil
}

// ReadAllSummaries reads all conversation_summaries rows and conversation_parents from dbPath.
// If dbPath does not exist, it returns an empty map without creating any file.
func ReadAllSummaries(dbPath string) (map[string]*SummaryRecord, error) {
	result := map[string]*SummaryRecord{}
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return result, nil
	}

	db, err := openSQLite(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var tblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='conversation_summaries'").Scan(&tblCount); err != nil {
		return nil, err
	}
	if tblCount == 0 {
		return result, nil
	}

	rows, err := db.Query(`
		SELECT
			conversation_id,
			title,
			preview,
			step_count,
			CAST(last_modified_time AS TEXT),
			workspace_uris,
			status,
			source,
			project_id,
			agent_name,
			parent_conversation_id,
			nesting_depth,
			battle_id,
			winning_conversation_id,
			CAST(not_fully_idle AS INTEGER),
			CAST(killed AS INTEGER),
			CAST(last_user_input_time AS TEXT),
			last_user_input_step_index,
			app_data_dir,
			raw_summary,
			group_id
		FROM conversation_summaries
	`)
	if err != nil {
		return nil, fmt.Errorf("query conversation_summaries in %q: %w", dbPath, err)
	}
	defer rows.Close()

	for rows.Next() {
		var rec SummaryRecord
		var urisJSON string
		var rawBlob []byte
		if err := rows.Scan(
			&rec.ConversationID,
			&rec.Title,
			&rec.Preview,
			&rec.StepCount,
			&rec.LastModifiedTime,
			&urisJSON,
			&rec.Status,
			&rec.Source,
			&rec.ProjectID,
			&rec.AgentName,
			&rec.ParentConversationID,
			&rec.NestingDepth,
			&rec.BattleID,
			&rec.WinningConversationID,
			&rec.NotFullyIdle,
			&rec.Killed,
			&rec.LastUserInputTime,
			&rec.LastUserInputStepIndex,
			&rec.AppDataDir,
			&rawBlob,
			&rec.GroupID,
		); err != nil {
			return nil, fmt.Errorf("scan conversation_summaries row: %w", err)
		}
		if strings.TrimSpace(urisJSON) != "" {
			if err := json.Unmarshal([]byte(urisJSON), &rec.WorkspaceURIs); err != nil {
				rec.WorkspaceURIs = []string{urisJSON}
			}
		}
		if rec.WorkspaceURIs == nil {
			rec.WorkspaceURIs = []string{}
		}
		rec.SetRawSummaryBytes(rawBlob)
		result[rec.ConversationID] = &rec
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Load conversation_parents if present.
	var parentTblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='conversation_parents'").Scan(&parentTblCount); err == nil && parentTblCount > 0 {
		pRows, err := db.Query("SELECT conversation_id, parent_id FROM conversation_parents")
		if err != nil {
			return nil, fmt.Errorf("query conversation_parents: %w", err)
		}
		defer pRows.Close()
		for pRows.Next() {
			var cid, pid string
			if err := pRows.Scan(&cid, &pid); err != nil {
				return nil, err
			}
			if rec, ok := result[cid]; ok {
				rec.ParentID = pid
			}
		}
		if err := pRows.Err(); err != nil {
			return nil, err
		}
	}

	return result, nil
}

// ReadFTSRows reads all conversations_fts rows belonging to conversationID.
func ReadFTSRows(dbPath, conversationID string) ([]FTSRow, error) {
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return nil, nil
	}
	db, err := openSQLite(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var tblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='conversations_fts'").Scan(&tblCount); err != nil {
		return nil, err
	}
	if tblCount == 0 {
		return nil, nil
	}

	rows, err := db.Query(`
		SELECT
			conversation_id,
			COALESCE(chunk_index, 0),
			COALESCE(chunk_first_step, 0),
			COALESCE(chunk_last_step, 0),
			COALESCE(CAST(last_modified_time AS INTEGER), 0),
			COALESCE(step_count, 0),
			COALESCE(CAST(last_step_created_at AS INTEGER), 0),
			COALESCE(archived, 0),
			user_step_byte_offsets,
			agent_step_byte_offsets,
			COALESCE(title, ''),
			COALESCE(workspace, ''),
			COALESCE(project, ''),
			COALESCE(user_body, ''),
			COALESCE(agent_body, '')
		FROM conversations_fts
		WHERE conversation_id = ?
		ORDER BY chunk_index ASC
	`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("query conversations_fts for %s: %w", conversationID, err)
	}
	defer rows.Close()

	var out []FTSRow
	for rows.Next() {
		var r FTSRow
		var uOffsets, aOffsets any
		if err := rows.Scan(
			&r.ConversationID,
			&r.ChunkIndex,
			&r.ChunkFirstStep,
			&r.ChunkLastStep,
			&r.LastModifiedTime,
			&r.StepCount,
			&r.LastStepCreatedAt,
			&r.Archived,
			&uOffsets,
			&aOffsets,
			&r.Title,
			&r.Workspace,
			&r.Project,
			&r.UserBody,
			&r.AgentBody,
		); err != nil {
			return nil, fmt.Errorf("scan conversations_fts row: %w", err)
		}
		r.UserStepByteOffsets, r.UserStepByteOffsetsBlob = anyToStringOrBlob(uOffsets)
		r.AgentStepByteOffsets, r.AgentStepByteOffsetsBlob = anyToStringOrBlob(aOffsets)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func anyToStringOrBlob(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case []byte:
		return string(x), true
	case string:
		return x, false
	default:
		return fmt.Sprint(x), false
	}
}

// MergeSummaries atomically upserts incoming summaries, parents, and FTS5 rows into dbPath
// inside a single BEGIN IMMEDIATE transaction without touching unrelated local conversations.
func MergeSummaries(dbPath string, incoming []MergeItem) error {
	if len(incoming) == 0 {
		return nil
	}
	if err := EnsureSummariesSchema(dbPath); err != nil {
		return err
	}
	db, err := openSQLite(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err := db.Exec("BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin immediate on %q: %w", dbPath, err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = db.Exec("ROLLBACK")
		}
	}()

	upsertStmt, err := db.Prepare(`
		INSERT OR REPLACE INTO conversation_summaries (
			conversation_id, title, preview, step_count, last_modified_time,
			workspace_uris, status, source, project_id, agent_name,
			parent_conversation_id, nesting_depth, battle_id, winning_conversation_id,
			not_fully_idle, killed, last_user_input_time, last_user_input_step_index,
			app_data_dir, raw_summary, group_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare summary upsert: %w", err)
	}
	defer upsertStmt.Close()

	parentStmt, err := db.Prepare(`INSERT OR REPLACE INTO conversation_parents (conversation_id, parent_id) VALUES (?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare parent upsert: %w", err)
	}
	defer parentStmt.Close()

	delFTSStmt, err := db.Prepare(`DELETE FROM conversations_fts WHERE conversation_id = ?`)
	if err != nil {
		return fmt.Errorf("prepare fts delete: %w", err)
	}
	defer delFTSStmt.Close()

	insFTSStmt, err := db.Prepare(`
		INSERT INTO conversations_fts (
			conversation_id, chunk_index, chunk_first_step, chunk_last_step,
			last_modified_time, step_count, last_step_created_at, archived,
			user_step_byte_offsets, agent_step_byte_offsets,
			title, workspace, project, user_body, agent_body
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare fts insert: %w", err)
	}
	defer insFTSStmt.Close()

	for _, item := range incoming {
		s := item.Summary
		if s == nil {
			continue
		}
		uris := s.WorkspaceURIs
		if uris == nil {
			uris = []string{}
		}
		urisBytes, err := json.Marshal(uris)
		if err != nil {
			return fmt.Errorf("marshal workspace_uris for %s: %w", s.ConversationID, err)
		}
		rawBlob, err := s.RawSummaryBytes()
		if err != nil {
			return fmt.Errorf("decode raw_summary for %s: %w", s.ConversationID, err)
		}

		if _, err := upsertStmt.Exec(
			s.ConversationID,
			s.Title,
			s.Preview,
			s.StepCount,
			s.LastModifiedTime,
			string(urisBytes),
			s.Status,
			s.Source,
			s.ProjectID,
			s.AgentName,
			s.ParentConversationID,
			s.NestingDepth,
			s.BattleID,
			s.WinningConversationID,
			s.NotFullyIdle,
			s.Killed,
			s.LastUserInputTime,
			s.LastUserInputStepIndex,
			s.AppDataDir,
			rawBlob,
			s.GroupID,
		); err != nil {
			return fmt.Errorf("upsert summary %s: %w", s.ConversationID, err)
		}

		if s.ParentID != "" {
			if _, err := parentStmt.Exec(s.ConversationID, s.ParentID); err != nil {
				return fmt.Errorf("upsert parent %s: %w", s.ConversationID, err)
			}
		}

		if len(item.FTSRows) > 0 {
			if _, err := delFTSStmt.Exec(s.ConversationID); err != nil {
				return fmt.Errorf("delete old fts for %s: %w", s.ConversationID, err)
			}
			for _, r := range item.FTSRows {
				var uArg any = r.UserStepByteOffsets
				if r.UserStepByteOffsetsBlob {
					uArg = []byte(r.UserStepByteOffsets)
				}
				var aArg any = r.AgentStepByteOffsets
				if r.AgentStepByteOffsetsBlob {
					aArg = []byte(r.AgentStepByteOffsets)
				}
				if _, err := insFTSStmt.Exec(
					s.ConversationID,
					r.ChunkIndex,
					r.ChunkFirstStep,
					r.ChunkLastStep,
					r.LastModifiedTime,
					r.StepCount,
					r.LastStepCreatedAt,
					r.Archived,
					uArg,
					aArg,
					r.Title,
					r.Workspace,
					r.Project,
					r.UserBody,
					r.AgentBody,
				); err != nil {
					return fmt.Errorf("insert fts row for %s: %w", s.ConversationID, err)
				}
			}
		}
	}

	if _, err := db.Exec("COMMIT"); err != nil {
		return fmt.Errorf("commit summaries merge on %q: %w", dbPath, err)
	}
	committed = true
	if err := db.Close(); err != nil {
		return err
	}
	return CheckIntegrity(dbPath)
}

// DeleteSummaries atomically removes conversationIDs from conversation_summaries,
// conversation_parents, and conversations_fts inside a single BEGIN IMMEDIATE transaction.
func DeleteSummaries(dbPath string, conversationIDs []string) error {
	if len(conversationIDs) == 0 {
		return nil
	}
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return nil
	}

	db, err := openSQLite(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	tableExists := func(name string) (bool, error) {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil {
			return false, err
		}
		return count > 0, nil
	}

	hasSummaries, err := tableExists("conversation_summaries")
	if err != nil {
		return fmt.Errorf("check conversation_summaries in %q: %w", dbPath, err)
	}
	hasParents, err := tableExists("conversation_parents")
	if err != nil {
		return fmt.Errorf("check conversation_parents in %q: %w", dbPath, err)
	}
	hasFTS, err := tableExists("conversations_fts")
	if err != nil {
		return fmt.Errorf("check conversations_fts in %q: %w", dbPath, err)
	}
	if !hasSummaries && !hasParents && !hasFTS {
		return nil
	}

	if _, err := db.Exec("BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin immediate on %q: %w", dbPath, err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = db.Exec("ROLLBACK")
		}
	}()

	deleteForTable := func(table string) error {
		stmt, err := db.Prepare(fmt.Sprintf("DELETE FROM %s WHERE conversation_id = ?", table))
		if err != nil {
			return fmt.Errorf("prepare delete on %s: %w", table, err)
		}
		defer stmt.Close()
		for _, cid := range conversationIDs {
			if _, err := stmt.Exec(cid); err != nil {
				return fmt.Errorf("delete %s from %s: %w", cid, table, err)
			}
		}
		return nil
	}

	if hasSummaries {
		if err := deleteForTable("conversation_summaries"); err != nil {
			return err
		}
	}
	if hasParents {
		if err := deleteForTable("conversation_parents"); err != nil {
			return err
		}
	}
	if hasFTS {
		if err := deleteForTable("conversations_fts"); err != nil {
			return err
		}
	}

	if _, err := db.Exec("COMMIT"); err != nil {
		return fmt.Errorf("commit summaries delete on %q: %w", dbPath, err)
	}
	committed = true
	if err := db.Close(); err != nil {
		return err
	}
	return CheckIntegrity(dbPath)
}

// ReadJSONFile unmarshals a JSON file into dst.
func ReadJSONFile(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// WriteJSONFile writes v indented with 2 spaces atomically to path.
func WriteJSONFile(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileIfChanged(path, data)
}

func writeFileIfChanged(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(data) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agysync-json-*")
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
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Unused sql import guard (used via sql.ErrNoRows in sqlite.go).
var _ = sql.ErrNoRows
