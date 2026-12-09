package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/protofix"
	"google.golang.org/protobuf/encoding/protowire"
)

func createTestConversationDB(t *testing.T, dbPath string, uri, projID string) *sql.DB {
	t.Helper()
	db, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`PRAGMA journal_mode=WAL;`,
		`CREATE TABLE trajectory_meta (trajectory_id text PRIMARY KEY, cascade_id text, trajectory_type integer, source integer);`,
		`CREATE TABLE steps (idx integer PRIMARY KEY, step_type integer NOT NULL DEFAULT 0, metadata blob);`,
		`CREATE TABLE trajectory_metadata_blob (id text DEFAULT "main" PRIMARY KEY, data blob);`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}

	var sub1 []byte
	sub1 = protowire.AppendTag(sub1, 1, protowire.BytesType)
	sub1 = protowire.AppendBytes(sub1, []byte(uri))
	var blob []byte
	blob = protowire.AppendTag(blob, 1, protowire.BytesType)
	blob = protowire.AppendBytes(blob, sub1)
	blob = protowire.AppendTag(blob, 18, protowire.BytesType)
	blob = protowire.AppendBytes(blob, []byte(projID))

	if _, err := db.Exec(`INSERT INTO trajectory_metadata_blob(id, data) VALUES ('main', ?)`, blob); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO steps(idx, step_type, metadata) VALUES (0, 1, ?)`, []byte("committed-step")); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSnapshotSQLiteWithUncommittedWAL(t *testing.T) {
	tmp := t.TempDir()
	srcDB := filepath.Join(tmp, "conv.db")
	snapDB := filepath.Join(tmp, "snap", "conversation.db")

	// Open writer DB in WAL mode and keep it open so WAL contains uncheckpointed pages.
	writer := createTestConversationDB(t, srcDB, "file:///home/brian/Source/proj-a", "proj-linux-1")
	defer writer.Close()

	// Insert new row in WAL without checkpointing!
	if _, err := writer.Exec(`INSERT INTO steps(idx, step_type, metadata) VALUES (1, 2, ?)`, []byte("uncheckpointed-wal-step")); err != nil {
		t.Fatal(err)
	}
	// Verify WAL file exists before snapshot.
	if st, err := os.Stat(srcDB + "-wal"); err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty WAL file, err=%v", err)
	}

	if err := SnapshotSQLite(srcDB, snapDB); err != nil {
		t.Fatalf("SnapshotSQLite failed: %v", err)
	}

	// Verify snapshot contains the uncheckpointed WAL row and no lingering WAL files.
	if _, err := os.Stat(snapDB + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("snapshot should not have -wal file")
	}

	snap, err := openSQLite(snapDB)
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()

	var count int
	if err := snap.QueryRow(`SELECT count(*) FROM steps`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("snapshot steps count = %d, want 2 (including uncommitted WAL row)", count)
	}

	// Rewrite trajectory metadata on snapshot from Linux to portable.
	mapper := pathmap.New(map[string]string{"source": "/home/brian/Source"}, "linux")
	changed, err := RewriteTrajectoryMetadata(snapDB, protofix.MakeTransform(mapper, false, nil))
	if err != nil || !changed {
		t.Fatalf("RewriteTrajectoryMetadata = (%v, %v), want (true, nil)", changed, err)
	}
}

func TestAdditiveMergeSummariesAndFTS(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "conversation_summaries.db")

	// Seed pre-existing Windows conversation that MUST survive intact.
	winSummary := &SummaryRecord{
		ConversationID:    "win-conv-1",
		Title:             "Windows Original Chat",
		Preview:           "Existing windows work",
		StepCount:         10,
		LastModifiedTime:  "2026-12-08 10:00:00.123456789+00:00",
		WorkspaceURIs:     []string{"file:///C:/Users/brian/Source/win-proj"},
		Status:            "CASCADE_RUN_STATUS_IDLE",
		ProjectID:         "win-proj-id",
		LastUserInputTime: "2026-12-08 09:55:00.000000000+00:00",
		AppDataDir:        "antigravity",
	}
	winFTS := []FTSRow{
		{
			ConversationID:       "win-conv-1",
			ChunkIndex:           -1,
			LastModifiedTime:     1796724000000000000,
			StepCount:            10,
			LastStepCreatedAt:    1796724000000000000,
			Title:                "Windows Original Chat",
			Workspace:            "win-proj",
			Project:              "win-proj",
		},
		{
			ConversationID:           "win-conv-1",
			ChunkIndex:               0,
			ChunkFirstStep:           0,
			ChunkLastStep:            9,
			UserStepByteOffsets:      "[[0,0]]",
			UserStepByteOffsetsBlob:  true,
			AgentStepByteOffsets:     "[[1,0]]",
			AgentStepByteOffsetsBlob: true,
			UserBody:                 "configure windows powershell script",
			AgentBody:                "windows registry and path setup complete",
		},
	}

	if err := MergeSummaries(dbPath, []MergeItem{{Summary: winSummary, FTSRows: winFTS}}); err != nil {
		t.Fatalf("initial seed MergeSummaries failed: %v", err)
	}

	// Now merge an incoming Gentoo conversation.
	gentooSummary := &SummaryRecord{
		ConversationID:    "gentoo-conv-1",
		Title:             "Gentoo Ebuild Overlay",
		Preview:           "Gentoo sync chat",
		StepCount:         25,
		LastModifiedTime:  "2026-12-08 11:00:00.987654321+00:00",
		WorkspaceURIs:     []string{"file:///C:/Users/brian/Source/gentoo-stuff"},
		Status:            "CASCADE_RUN_STATUS_IDLE",
		ProjectID:         "gentoo-proj-id",
		LastUserInputTime: "2026-12-08 10:50:00.000000000+00:00",
		AppDataDir:        "antigravity",
		ParentID:          "win-conv-1",
	}
	gentooFTS := []FTSRow{
		{
			ConversationID:       "gentoo-conv-1",
			ChunkIndex:           -1,
			LastModifiedTime:     1796727600000000000,
			StepCount:            25,
			LastStepCreatedAt:    1796727600000000000,
			Title:                "Gentoo Ebuild Overlay",
			Workspace:            "gentoo-stuff",
			Project:              "gentoo-stuff",
		},
		{
			ConversationID:           "gentoo-conv-1",
			ChunkIndex:               0,
			ChunkFirstStep:           0,
			ChunkLastStep:            24,
			UserStepByteOffsets:      "[[0,0]]",
			UserStepByteOffsetsBlob:  true,
			AgentStepByteOffsets:     "[[1,0]]",
			AgentStepByteOffsetsBlob: true,
			UserBody:                 "portage emerge eapi 8 ebuild",
			AgentBody:                "overlay manifest updated",
		},
	}

	if err := MergeSummaries(dbPath, []MergeItem{{Summary: gentooSummary, FTSRows: gentooFTS}}); err != nil {
		t.Fatalf("second MergeSummaries failed: %v", err)
	}

	got, err := ReadAllSummaries(dbPath)
	if err != nil {
		t.Fatalf("ReadAllSummaries failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 summaries preserved, got %d", len(got))
	}
	if got["win-conv-1"].LastModifiedTime != winSummary.LastModifiedTime {
		t.Fatalf("win timestamp altered: %q vs %q", got["win-conv-1"].LastModifiedTime, winSummary.LastModifiedTime)
	}
	if got["gentoo-conv-1"].ParentID != "win-conv-1" {
		t.Fatalf("parent_id = %q, want win-conv-1", got["gentoo-conv-1"].ParentID)
	}

	// Verify FTS5 MATCH works for both pre-existing Windows and newly merged Gentoo conversations!
	db, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, tc := range []struct {
		query  string
		wantID string
	}{
		{"powershell", "win-conv-1"},
		{"portage", "gentoo-conv-1"},
	} {
		var cid string
		if err := db.QueryRow(`SELECT conversation_id FROM conversations_fts WHERE conversations_fts MATCH ?`, tc.query).Scan(&cid); err != nil {
			t.Fatalf("FTS MATCH %q failed: %v", tc.query, err)
		}
		if cid != tc.wantID {
			t.Fatalf("FTS MATCH %q returned %q, want %q", tc.query, cid, tc.wantID)
		}
	}

	// Verify ReadFTSRows preserves blob type and exact fields.
	ftsRead, err := ReadFTSRows(dbPath, "gentoo-conv-1")
	if err != nil || len(ftsRead) != 2 {
		t.Fatalf("ReadFTSRows failed: len=%d err=%v", len(ftsRead), err)
	}
	if !ftsRead[1].UserStepByteOffsetsBlob || ftsRead[1].UserStepByteOffsets != "[[0,0]]" {
		t.Fatalf("ReadFTSRows offsets mismatch: %+v", ftsRead[1])
	}
}

func TestDeleteSummariesRemovesTargetAndPreservesOthers(t *testing.T) {
	tmp := t.TempDir()
	missingDB := filepath.Join(tmp, "missing.db")
	if err := DeleteSummaries(missingDB, []string{"conv-a"}); err != nil {
		t.Fatalf("DeleteSummaries on missing DB should be no-op, got: %v", err)
	}

	dbPath := filepath.Join(tmp, "conversation_summaries.db")
	items := []MergeItem{
		{
			Summary: &SummaryRecord{
				ConversationID:    "conv-keep",
				Title:             "Keep Chat",
				StepCount:         3,
				LastModifiedTime:  "2026-12-08 10:00:00+00:00",
				LastUserInputTime: "2026-12-08 09:55:00+00:00",
				ParentID:          "parent-0",
			},
			FTSRows: []FTSRow{
				{ConversationID: "conv-keep", ChunkIndex: -1, Title: "Keep Chat"},
				{ConversationID: "conv-keep", ChunkIndex: 0, UserBody: "keepquery"},
			},
		},
		{
			Summary: &SummaryRecord{
				ConversationID:    "conv-drop",
				Title:             "Drop Chat",
				StepCount:         5,
				LastModifiedTime:  "2026-12-08 11:00:00+00:00",
				LastUserInputTime: "2026-12-08 10:55:00+00:00",
				ParentID:          "conv-keep",
			},
			FTSRows: []FTSRow{
				{ConversationID: "conv-drop", ChunkIndex: -1, Title: "Drop Chat"},
				{ConversationID: "conv-drop", ChunkIndex: 0, UserBody: "dropquery"},
			},
		},
	}
	if err := MergeSummaries(dbPath, items); err != nil {
		t.Fatalf("MergeSummaries failed: %v", err)
	}

	if err := DeleteSummaries(dbPath, []string{"conv-drop"}); err != nil {
		t.Fatalf("DeleteSummaries failed: %v", err)
	}

	got, err := ReadAllSummaries(dbPath)
	if err != nil {
		t.Fatalf("ReadAllSummaries failed: %v", err)
	}
	if len(got) != 1 || got["conv-keep"] == nil || got["conv-drop"] != nil {
		t.Fatalf("unexpected summaries after delete: %+v", got)
	}

	dropFTS, err := ReadFTSRows(dbPath, "conv-drop")
	if err != nil {
		t.Fatalf("ReadFTSRows(conv-drop) failed: %v", err)
	}
	if len(dropFTS) != 0 {
		t.Fatalf("expected 0 FTS rows for deleted conv, got %d", len(dropFTS))
	}

	keepFTS, err := ReadFTSRows(dbPath, "conv-keep")
	if err != nil || len(keepFTS) != 2 {
		t.Fatalf("expected 2 FTS rows for kept conv, got len=%d err=%v", len(keepFTS), err)
	}
}
