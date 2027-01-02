package syncer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// ProjectListItem describes one local Antigravity project with its conversation count and duplicate status.
type ProjectListItem struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	FilePath          string   `json:"file_path"`
	FolderURIs        []string `json:"folder_uris,omitempty"`
	CanonicalKey      string   `json:"canonical_key,omitempty"`
	ConversationCount int      `json:"conversation_count"`
	DuplicateFolder   bool     `json:"duplicate_folder"`
}

// MergeProjectsOptions configures merging a duplicate source project into a target project.
type MergeProjectsOptions struct {
	Source        string `json:"source"`
	Target        string `json:"target"`
	NewName       string `json:"new_name,omitempty"`
	Pretend       bool   `json:"pretend,omitempty"`
	NoBackup      bool   `json:"no_backup,omitempty"`
	NoRepoCleanup bool   `json:"no_repo_cleanup,omitempty"`
}

// MergedConvBrief identifies a conversation reassigned during merge-projects.
type MergedConvBrief struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// MergeProjectsReport summarizes a MergeProjects execution or pretend plan.
type MergeProjectsReport struct {
	SourceID              string            `json:"source_id"`
	SourceName            string            `json:"source_name"`
	TargetID              string            `json:"target_id"`
	TargetOldName         string            `json:"target_old_name"`
	TargetNewName         string            `json:"target_new_name"`
	RenamedTarget         bool              `json:"renamed_target"`
	MovedConversations    []MergedConvBrief `json:"moved_conversations,omitempty"`
	FTSUpdatedTargetCount int               `json:"fts_updated_target_count"`
	BackupPath            string            `json:"backup_path,omitempty"`
	HubCacheRefreshed     bool              `json:"hub_cache_refreshed"`
	RepoProjectRemoved    bool              `json:"repo_project_removed"`
	RepoTombstoneRecorded bool              `json:"repo_tombstone_recorded"`
}

// ListLocalProjects lists all local Antigravity projects, counts conversations assigned to each,
// and marks projects sharing the same canonical folder URI set as duplicates. Strictly read-only.
func (e *Engine) ListLocalProjects() ([]ProjectListItem, error) {
	return e.ListLocalProjectsContext(context.Background())
}

// ListLocalProjectsContext is the context-aware variant of ListLocalProjects.
func (e *Engine) ListLocalProjectsContext(ctx context.Context) ([]ProjectListItem, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e.reportProgress(i18n.KeyProgressScanLocal)
	list, err := projects.ListLocalProjects(filepath.Join(e.Cfg.ConfigDir, "projects"), e.Mapper)
	if err != nil {
		return nil, err
	}

	summariesDB := filepath.Join(e.Cfg.AntigravityDir, "conversation_summaries.db")
	summaries, err := store.ReadAllSummaries(summariesDB)
	if err != nil {
		return nil, err
	}

	convCounts := map[string]int{}
	for _, s := range summaries {
		if s.ProjectID != "" {
			convCounts[s.ProjectID]++
		}
	}

	keyCounts := map[string]int{}
	for _, p := range list {
		if p.CanonicalKey != "" {
			keyCounts[p.CanonicalKey]++
		}
	}

	out := make([]ProjectListItem, 0, len(list))
	for _, p := range list {
		out = append(out, ProjectListItem{
			ID:                p.ID,
			Name:              p.Name,
			FilePath:          p.FilePath,
			FolderURIs:        p.FolderURIs,
			CanonicalKey:      p.CanonicalKey,
			ConversationCount: convCounts[p.ID],
			DuplicateFolder:   p.CanonicalKey != "" && keyCounts[p.CanonicalKey] > 1,
		})
	}
	return out, nil
}

// MergeProjects safely reassigns all conversations from Source to Target (updating SQLite DBs,
// raw_summary, trajectory_metadata_blob, and FTS5 project metadata), optionally renames Target,
// removes the duplicate project JSON, clears the UI hub cache, and records a merge tombstone
// in repo_path unless NoRepoCleanup is set.
func (e *Engine) MergeProjects(opts MergeProjectsOptions) (*MergeProjectsReport, error) {
	return e.MergeProjectsContext(context.Background(), opts)
}

// MergeProjectsContext is the context-aware variant of MergeProjects.
func (e *Engine) MergeProjectsContext(ctx context.Context, opts MergeProjectsOptions) (*MergeProjectsReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !opts.Pretend && e.RunningChecker != nil {
		info, err := e.RunningChecker(e.Cfg.AntigravityDir)
		if err != nil {
			return nil, fmt.Errorf(e.tr().T(i18n.KeySyncVerifyProcessErr), err)
		}
		if info != nil {
			return nil, &AntigravityRunningError{
				Message: e.tr().T(i18n.KeyMergeErrAgyRunning, info.FormatReason(e.tr())),
			}
		}
	}

	e.reportProgress(i18n.KeyProgressMergePlanning)
	localProjectsDir := filepath.Join(e.Cfg.ConfigDir, "projects")
	list, err := projects.ListLocalProjects(localProjectsDir, e.Mapper)
	if err != nil {
		return nil, err
	}

	src, err := resolveProjectSelector(list, opts.Source, e.tr())
	if err != nil {
		return nil, err
	}
	dst, err := resolveProjectSelector(list, opts.Target, e.tr())
	if err != nil {
		return nil, err
	}
	if src.ID == dst.ID {
		return nil, fmt.Errorf("%s", e.tr().T(i18n.KeyMergeErrSameProject, src.ID))
	}

	finalName := strings.TrimSpace(opts.NewName)
	if finalName == "" {
		finalName = dst.Name
	}
	renamed := finalName != dst.Name

	summariesDB := filepath.Join(e.Cfg.AntigravityDir, "conversation_summaries.db")
	localSummaries, err := store.ReadAllSummaries(summariesDB)
	if err != nil {
		return nil, err
	}

	var movedIDs []string
	var targetIDs []string
	for cid, s := range localSummaries {
		switch s.ProjectID {
		case src.ID:
			movedIDs = append(movedIDs, cid)
		case dst.ID:
			targetIDs = append(targetIDs, cid)
		}
	}
	sort.Strings(movedIDs)
	sort.Strings(targetIDs)

	report := &MergeProjectsReport{
		SourceID:      src.ID,
		SourceName:    src.Name,
		TargetID:      dst.ID,
		TargetOldName: dst.Name,
		TargetNewName: finalName,
		RenamedTarget: renamed,
	}
	for _, cid := range movedIDs {
		report.MovedConversations = append(report.MovedConversations, MergedConvBrief{
			ID:    cid,
			Title: localSummaries[cid].Title,
		})
	}

	repoProjectsDir := filepath.Join(e.Cfg.RepoPath, "projects")
	repoInitialized := !opts.NoRepoCleanup && (dirExists(repoProjectsDir) || dirExists(filepath.Join(e.Cfg.RepoPath, ".git")))

	if opts.Pretend {
		if repoInitialized {
			if fileExists(filepath.Join(repoProjectsDir, src.ID+".json")) {
				report.RepoProjectRemoved = true
			} else if repoList, lErr := projects.ListLocalProjects(repoProjectsDir, nil); lErr == nil {
				for _, rp := range repoList {
					if rp.ID == src.ID {
						report.RepoProjectRemoved = true
						break
					}
				}
			}
			report.RepoTombstoneRecorded = true
		}
		if fileExists(filepath.Join(e.Cfg.AntigravityDir, "agyhub_summaries_proto.pb")) {
			report.HubCacheRefreshed = true
		}
		return report, nil
	}

	if !opts.NoBackup {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e.reportProgress(i18n.KeyProgressCreatingBackup)
		bp, _, err := safety.CreatePreSyncBackup(
			e.Cfg.BackupDir,
			e.Cfg.AntigravityDir,
			e.Cfg.ConfigDir,
			movedIDs,
			e.Cfg.Sync.KeepPreSyncBackups,
		)
		if err != nil {
			return nil, fmt.Errorf(e.tr().T(i18n.KeySyncCreateBackupErr), err)
		}
		report.BackupPath = bp
	}

	remapTransform := protofix.MakeTransform(nil, false, map[string]string{src.ID: dst.ID})
	localConvsDir := filepath.Join(e.Cfg.AntigravityDir, "conversations")
	var mergeItems []store.MergeItem

	for i, cid := range movedIDs {
		e.reportProgressStep(i+1, len(movedIDs), i18n.KeyProgressMergeConvs)

		dstDB := filepath.Join(localConvsDir, cid+".db")
		if fileExists(dstDB) {
			tmpDB := filepath.Join(localConvsDir, fmt.Sprintf(".tmp-merge-%s.db", cid))
			if _, _, err := copyFileIfChanged(dstDB, tmpDB); err != nil {
				return nil, fmt.Errorf("copy conversation.db %s: %w", cid, err)
			}
			if _, err := store.RewriteTrajectoryMetadata(tmpDB, remapTransform); err != nil {
				_ = os.Remove(tmpDB)
				return nil, fmt.Errorf("rewrite trajectory metadata %s: %w", cid, err)
			}
			if err := store.CheckIntegrity(tmpDB); err != nil {
				_ = os.Remove(tmpDB)
				return nil, fmt.Errorf("verify merged db %s: %w", cid, err)
			}
			_ = os.Remove(dstDB + "-wal")
			_ = os.Remove(dstDB + "-shm")
			if err := os.Rename(tmpDB, dstDB); err != nil {
				_ = os.Remove(tmpDB)
				return nil, fmt.Errorf("replace conversation.db %s: %w", cid, err)
			}
		}

		cp := localSummaries[cid].Clone()
		cp.ProjectID = dst.ID
		if raw, err := cp.RawSummaryBytes(); err == nil && len(raw) > 0 {
			updated, changed, err := protofix.RewriteBlob(raw, remapTransform)
			if err != nil {
				return nil, fmt.Errorf("rewrite raw_summary %s: %w", cid, err)
			}
			if changed {
				cp.SetRawSummaryBytes(updated)
			}
		}

		ftsRows, err := store.ReadFTSRows(summariesDB, cid)
		if err != nil {
			return nil, fmt.Errorf("read FTS rows %s: %w", cid, err)
		}
		if finalName != "" {
			for j := range ftsRows {
				if ftsRows[j].ChunkIndex == -1 {
					ftsRows[j].Project = finalName
				}
			}
		}
		mergeItems = append(mergeItems, store.MergeItem{
			Summary: cp,
			FTSRows: ftsRows,
		})
	}

	if renamed && finalName != "" {
		for _, cid := range targetIDs {
			ftsRows, err := store.ReadFTSRows(summariesDB, cid)
			if err != nil {
				return nil, fmt.Errorf("read FTS rows %s: %w", cid, err)
			}
			changed := false
			for j := range ftsRows {
				if ftsRows[j].ChunkIndex == -1 && ftsRows[j].Project != finalName {
					ftsRows[j].Project = finalName
					changed = true
				}
			}
			if changed {
				mergeItems = append(mergeItems, store.MergeItem{
					Summary: localSummaries[cid].Clone(),
					FTSRows: ftsRows,
				})
				report.FTSUpdatedTargetCount++
			}
		}
	}

	if len(mergeItems) > 0 {
		e.reportProgress(i18n.KeyProgressPullMergingDB)
		if err := store.MergeSummaries(summariesDB, mergeItems); err != nil {
			return nil, fmt.Errorf("update conversation_summaries.db: %w", err)
		}
	}

	e.reportProgress(i18n.KeyProgressMergeProjects)
	now := time.Now().UTC()
	if renamed {
		if _, _, err := projects.RenameLocalProject(dst.FilePath, finalName, now); err != nil {
			return nil, fmt.Errorf("rename target project %s: %w", dst.ID, err)
		}
	}
	if err := os.Remove(src.FilePath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("remove source project %q: %w", src.FilePath, err)
	}

	hubCache := filepath.Join(e.Cfg.AntigravityDir, "agyhub_summaries_proto.pb")
	if fileExists(hubCache) {
		if err := os.Remove(hubCache); err != nil {
			return nil, fmt.Errorf("remove hub cache %q: %w", hubCache, err)
		}
		report.HubCacheRefreshed = true
	}

	if repoInitialized {
		removed, err := projects.RemoveRepoProject(repoProjectsDir, src.ID)
		if err != nil {
			return nil, fmt.Errorf("clean repo project %s: %w", src.ID, err)
		}
		report.RepoProjectRemoved = removed

		tombs, origTombBytes, err := tombstones.Load(e.Cfg.RepoPath)
		if err != nil {
			return nil, err
		}
		// Never store FolderURIs on a merge tombstone so pull --prune only removes the exact source ID.
		tombs.Projects[src.ID] = tombstones.ProjectEntry{
			DeletedAt:  now,
			Machine:    e.Cfg.MachineName,
			Name:       src.Name,
			MergedInto: dst.ID,
		}
		if _, err := tombs.SaveIfChanged(e.Cfg.RepoPath, origTombBytes); err != nil {
			return nil, err
		}
		report.RepoTombstoneRecorded = true
	}

	return report, nil
}

func resolveProjectSelector(list []projects.LocalProjectInfo, query string, tr *i18n.Translator) (projects.LocalProjectInfo, error) {
	if tr == nil {
		tr = i18n.Default()
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return projects.LocalProjectInfo{}, fmt.Errorf("%s", tr.T(i18n.KeyMergeErrProjectNotFound, query))
	}
	qLow := strings.ToLower(q)

	// 1. Exact ID match.
	for _, p := range list {
		if strings.ToLower(p.ID) == qLow {
			return p, nil
		}
	}

	// 2. Unique ID prefix match.
	var prefixMatches []projects.LocalProjectInfo
	for _, p := range list {
		if strings.HasPrefix(strings.ToLower(p.ID), qLow) {
			prefixMatches = append(prefixMatches, p)
		}
	}
	if len(prefixMatches) == 1 {
		return prefixMatches[0], nil
	}
	if len(prefixMatches) > 1 {
		return projects.LocalProjectInfo{}, fmt.Errorf("%s", tr.T(i18n.KeyMergeErrProjectAmbiguous, q, len(prefixMatches), formatProjectMatches(prefixMatches)))
	}

	// 3. Unique exact name match (case-insensitive).
	var nameMatches []projects.LocalProjectInfo
	for _, p := range list {
		if strings.ToLower(p.Name) == qLow {
			nameMatches = append(nameMatches, p)
		}
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	if len(nameMatches) > 1 {
		return projects.LocalProjectInfo{}, fmt.Errorf("%s", tr.T(i18n.KeyMergeErrProjectAmbiguous, q, len(nameMatches), formatProjectMatches(nameMatches)))
	}

	return projects.LocalProjectInfo{}, fmt.Errorf("%s", tr.T(i18n.KeyMergeErrProjectNotFound, q))
}

func formatProjectMatches(matches []projects.LocalProjectInfo) string {
	parts := make([]string, 0, len(matches))
	for _, m := range matches {
		parts = append(parts, fmt.Sprintf("%s (%s)", m.ID, m.Name))
	}
	return strings.Join(parts, ", ")
}
