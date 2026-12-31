package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/markdown"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// PushOptions configures an export + Git push run.
type PushOptions struct {
	OnlyUUID        string
	Pretend          bool
	NoGitPush       bool
	IncludeThinking bool
	Force           bool
	Prune           bool
	CommitMessage   string
	SkipGit         bool
}

// PushReport summarizes the result of a Push operation.
type PushReport struct {
	TotalLocal          int
	Exported            []string
	SkippedUnchanged    []string
	MarkdownPaths       []string
	ProjectsExported    int
	PrunedConversations []string
	PrunedProjects      []string
	Customizations      *customizations.PushResult
	UnmappedURIs        []string
	Committed           bool
	Pushed              bool
}

// PrunedTotal returns the total number of conversations, projects, skills, and customization files pruned.
func (r *PushReport) PrunedTotal() int {
	if r == nil {
		return 0
	}
	n := len(r.PrunedConversations) + len(r.PrunedProjects)
	if r.Customizations != nil {
		n += len(r.Customizations.PrunedSkills) + len(r.Customizations.PrunedFiles)
	}
	return n
}

type repoManifest struct {
	FormatVersion int       `json:"format_version"`
	LastMachine   string    `json:"last_machine"`
	LastSyncAt    time.Time `json:"last_sync_at"`
}

// ExportMarkdownOnly generates readable Markdown files from local conversations without touching
// the sync repo or Git.
func (e *Engine) ExportMarkdownOnly(outDir, onlyUUID string, includeThinking bool) ([]string, error) {
	e.reportProgress(i18n.KeyProgressScanLocal)
	localSummaries, allIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	targetIDs, err := resolveUUIDFilter(onlyUUID, allIDs, e.tr())
	if err != nil {
		return nil, err
	}
	projNames := projects.LocalProjectNames(filepath.Join(e.Cfg.ConfigDir, "projects"))

	var written []string
	for i, cid := range targetIDs {
		e.reportProgressStep(i+1, len(targetIDs), i18n.KeyProgressExportingMD)
		sum := localSummaries[cid]
		annTitle := extractAnnotationTitle(filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt"))
		outPath, err := markdown.ExportConversation(markdown.ExportOptions{
			Summary:         sum,
			OverrideTitle:   annTitle,
			ProjectName:     resolveProjectDisplayName(sum, projNames),
			BrainDir:        filepath.Join(e.Cfg.AntigravityDir, "brain", cid),
			ArchiveRoot:     outDir,
			IncludeThinking: includeThinking,
		})
		if err != nil {
			return written, fmt.Errorf("export markdown for %s: %w", cid, err)
		}
		written = append(written, outPath)
	}
	return written, nil
}

// Push exports local conversations (in strictly read-only mode against ~/.gemini/), updates the
// Markdown archive, and commits/pushes to the configured Git repository.
func (e *Engine) Push(opts PushOptions) (*PushReport, error) {
	if opts.Prune && strings.TrimSpace(opts.OnlyUUID) != "" {
		return nil, fmt.Errorf("%s", e.tr().T(i18n.KeySyncPruneWithOnlyErr))
	}

	report := &PushReport{}

	if !opts.Pretend && !opts.SkipGit {
		e.reportProgress(i18n.KeyProgressGitPrepare)
		if err := gitrepo.EnsureRepo(e.Cfg.RepoPath, e.Cfg.RemoteURL, e.Cfg.Branch); err != nil {
			return nil, err
		}
		e.reportProgress(i18n.KeyProgressGitPull)
		if err := gitrepo.PullRebase(e.Cfg.RepoPath, e.Cfg.Branch); err != nil {
			return nil, err
		}
	}

	tombs, origTombBytes, err := tombstones.Load(e.Cfg.RepoPath)
	if err != nil {
		return nil, err
	}
	workTombs := tombs
	if opts.Pretend {
		workTombs = tombs.Clone()
	}

	e.reportProgress(i18n.KeyProgressScanLocal)
	localSummaries, allIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	report.TotalLocal = len(allIDs)

	targetIDs, err := resolveUUIDFilter(opts.OnlyUUID, allIDs, e.tr())
	if err != nil {
		return nil, err
	}

	projNames := projects.LocalProjectNames(filepath.Join(e.Cfg.ConfigDir, "projects"))
	archiveSubdirs := markdown.IndexArchiveSubdirs(filepath.Join(e.Cfg.RepoPath, "archive"))
	summariesDB := filepath.Join(e.Cfg.AntigravityDir, "conversation_summaries.db")
	brainOpts := BrainOptions{
		IncludeStepOutputs: e.Cfg.Sync.IncludeStepOutputs,
		MaxFileSizeBytes:   int64(e.Cfg.Sync.MaxFileSizeMB) * 1024 * 1024,
		Translator:         e.tr(),
	}
	toPortableTransform := protofix.MakeTransform(e.Mapper, false, nil)

	for i, cid := range targetIDs {
		e.reportProgressStep(i+1, len(targetIDs), i18n.KeyProgressPushExporting)
		localSum := localSummaries[cid]

		// Zombie protection: do not resurrect a tombstoned conversation unless modified newer or Force.
		if tomb, ok := workTombs.Conversations[cid]; ok && !opts.Force {
			locT, locErr := store.ParseTimestamp(localSum.LastModifiedTime)
			if locErr == nil && !tomb.DeletedAt.IsZero() && !locT.After(tomb.DeletedAt) {
				report.SkippedUnchanged = append(report.SkippedUnchanged, cid)
				continue
			}
		}

		convRepoDir := filepath.Join(e.Cfg.RepoPath, "conversations", cid)
		repoSummaryPath := filepath.Join(convRepoDir, "summary.json")
		repoDBPath := filepath.Join(convRepoDir, "conversation.db")

		annSrc := filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt")
		annTitle := extractAnnotationTitle(annSrc)

		// Compute portable summary first so we can check if anything actually changed.
		portableSum := e.makePortableSummary(localSum, toPortableTransform)
		if st, sErr := os.Stat(annSrc); sErr == nil && !st.IsDir() {
			portableSum.AnnotationUpdatedAt = st.ModTime().UTC().Format(time.RFC3339Nano)
		}

		expectedSlug := markdown.SanitizeSlug(resolveProjectDisplayName(localSum, projNames), 40, "no-project")
		archiveMismatch := false
		shortID := strings.ToLower(strings.ReplaceAll(cid, "-", ""))
		if len(shortID) >= 8 {
			shortID = shortID[:8]
		}
		if curSlug, ok := archiveSubdirs[shortID]; ok && curSlug != expectedSlug {
			archiveMismatch = true
		}

		if !opts.Force && !archiveMismatch && e.isRepoConversationUpToDate(portableSum, annSrc, convRepoDir, repoSummaryPath, repoDBPath) {
			report.SkippedUnchanged = append(report.SkippedUnchanged, cid)
			continue
		}

		if opts.Pretend {
			report.Exported = append(report.Exported, cid)
			continue
		}

		delete(workTombs.Conversations, cid)

		if err := os.MkdirAll(convRepoDir, 0o755); err != nil {
			return nil, fmt.Errorf("create conv repo dir %q: %w", convRepoDir, err)
		}

		// 1. Clean WAL-safe SQLite snapshot + portable trajectory_metadata_blob rewrite.
		srcDB := filepath.Join(e.Cfg.AntigravityDir, "conversations", cid+".db")
		if fileExists(srcDB) {
			tmpSnap := filepath.Join(convRepoDir, ".tmp-conversation.db")
			if err := store.SnapshotSQLite(srcDB, tmpSnap); err != nil {
				return nil, fmt.Errorf("snapshot %s: %w", cid, err)
			}
			if _, err := store.RewriteTrajectoryMetadata(tmpSnap, toPortableTransform); err != nil {
				_ = os.Remove(tmpSnap)
				return nil, fmt.Errorf("rewrite trajectory metadata %s: %w", cid, err)
			}
			if err := replaceFileIfHashDiffers(tmpSnap, repoDBPath); err != nil {
				_ = os.Remove(tmpSnap)
				return nil, fmt.Errorf("place snapshot %s: %w", cid, err)
			}
		}

		// 2. Annotation file.
		annDst := filepath.Join(convRepoDir, "annotation.pbtxt")
		if fileExists(annSrc) {
			if _, _, err := copyFileIfChanged(annSrc, annDst); err != nil {
				return nil, fmt.Errorf("copy annotation %s: %w", cid, err)
			}
		}

		// 3. Summary & FTS rows.
		if err := store.WriteJSONFile(repoSummaryPath, portableSum); err != nil {
			return nil, fmt.Errorf("write summary.json %s: %w", cid, err)
		}
		ftsRows, err := store.ReadFTSRows(summariesDB, cid)
		if err != nil {
			return nil, fmt.Errorf("read FTS rows %s: %w", cid, err)
		}
		if len(ftsRows) > 0 {
			if err := store.WriteJSONFile(filepath.Join(convRepoDir, "fts.json"), ftsRows); err != nil {
				return nil, fmt.Errorf("write fts.json %s: %w", cid, err)
			}
		}

		// 4. Brain artifacts and transcript logs.
		if _, err := SyncBrainToRepo(
			filepath.Join(e.Cfg.AntigravityDir, "brain", cid),
			filepath.Join(convRepoDir, "brain"),
			brainOpts,
			e.Err,
		); err != nil {
			return nil, fmt.Errorf("sync brain %s: %w", cid, err)
		}

		// 5. Readable Markdown archive.
		mdPath, err := markdown.ExportConversation(markdown.ExportOptions{
			Summary:         localSum,
			OverrideTitle:   annTitle,
			ProjectName:     resolveProjectDisplayName(localSum, projNames),
			BrainDir:        filepath.Join(e.Cfg.AntigravityDir, "brain", cid),
			ArchiveRoot:     filepath.Join(e.Cfg.RepoPath, "archive"),
			IncludeThinking: opts.IncludeThinking || e.Cfg.Sync.IncludeThinkingInMD,
		})
		if err != nil {
			return nil, fmt.Errorf("export markdown %s: %w", cid, err)
		}
		report.MarkdownPaths = append(report.MarkdownPaths, mdPath)
		report.Exported = append(report.Exported, cid)
	}

	if opts.Prune && strings.TrimSpace(opts.OnlyUUID) == "" {
		e.reportProgress(i18n.KeyProgressPushPruning)
		repoMap, repoIDs, err := e.scanRepoConversations()
		if err != nil {
			return nil, err
		}
		localSet := make(map[string]struct{}, len(allIDs))
		for _, id := range allIDs {
			localSet[id] = struct{}{}
		}
		now := time.Now().UTC()
		for _, cid := range repoIDs {
			if _, exists := localSet[cid]; exists {
				continue
			}
			if !tombstones.IsSafeSingleSegment(cid) {
				continue
			}
			report.PrunedConversations = append(report.PrunedConversations, cid)
			if !opts.Pretend {
				title := ""
				if rc := repoMap[cid]; rc != nil && rc.summary != nil {
					title = rc.summary.Title
				}
				workTombs.Conversations[cid] = tombstones.ConversationEntry{
					DeletedAt: now,
					Machine:   e.Cfg.MachineName,
					Title:     title,
				}
				if err := os.RemoveAll(filepath.Join(e.Cfg.RepoPath, "conversations", cid)); err != nil {
					return nil, fmt.Errorf("remove pruned repo conversation %s: %w", cid, err)
				}
				if _, err := markdown.RemoveArchivedConversation(filepath.Join(e.Cfg.RepoPath, "archive"), cid); err != nil {
					return nil, fmt.Errorf("remove pruned archive %s: %w", cid, err)
				}
			}
		}
	}

	if strings.TrimSpace(opts.OnlyUUID) == "" {
		e.reportProgress(i18n.KeyProgressPushCustomizations)
		custRes, err := customizations.Push(e.customizationOptions(false, opts.Prune, opts.Force, workTombs), opts.Pretend, e.Err)
		if err != nil {
			return nil, fmt.Errorf("export customizations: %w", err)
		}
		report.Customizations = custRes
	}

	e.reportProgress(i18n.KeyProgressPushProjects)
	projRes, err := projects.ExportProjectsWithOptions(
		filepath.Join(e.Cfg.ConfigDir, "projects"),
		filepath.Join(e.Cfg.RepoPath, "projects"),
		e.Mapper,
		projects.ExportOptions{
			MachineName: e.Cfg.MachineName,
			Prune:       opts.Prune,
			Force:       opts.Force,
			Pretend:      opts.Pretend,
			Tombstones:  workTombs,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("export projects: %w", err)
	}
	report.ProjectsExported = projRes.Exported
	report.PrunedProjects = projRes.Pruned

	if !opts.Pretend {
		tombChanged, err := workTombs.SaveIfChanged(e.Cfg.RepoPath, origTombBytes)
		if err != nil {
			return nil, err
		}

		custChanged := report.Customizations != nil && report.Customizations.ChangedCount() > 0
		manifestPath := filepath.Join(e.Cfg.RepoPath, "manifest.json")
		if len(report.Exported) > 0 || report.ProjectsExported > 0 || custChanged || report.PrunedTotal() > 0 || tombChanged || !fileExists(manifestPath) {
			if err := store.WriteJSONFile(manifestPath, repoManifest{
				FormatVersion: 1,
				LastMachine:   e.Cfg.MachineName,
				LastSyncAt:    time.Now().UTC(),
			}); err != nil {
				return nil, err
			}
		}

		if !opts.SkipGit {
			msg := opts.CommitMessage
			if strings.TrimSpace(msg) == "" {
				pruned := report.PrunedTotal()
				switch {
				case pruned > 0:
					msg = fmt.Sprintf("agysync: push %d conv(s), prune %d item(s) from %s", len(report.Exported), pruned, e.Cfg.MachineName)
				case len(report.Exported) == 0 && custChanged:
					msg = fmt.Sprintf("agysync: push customizations from %s", e.Cfg.MachineName)
				default:
					msg = fmt.Sprintf("agysync: push %d conv(s) from %s", len(report.Exported), e.Cfg.MachineName)
				}
			}
			e.reportProgress(i18n.KeyProgressGitCommit)
			committed, err := gitrepo.StageAndCommit(e.Cfg.RepoPath, e.Cfg.Branch, msg)
			if err != nil {
				return nil, err
			}
			report.Committed = committed
			if !opts.NoGitPush && gitrepo.HasRemote(e.Cfg.RepoPath, "origin") {
				e.reportProgress(i18n.KeyProgressGitPush)
				if err := gitrepo.PushBranch(e.Cfg.RepoPath, e.Cfg.Branch); err != nil {
					return nil, err
				}
				report.Pushed = true
			}
		}
	}

	report.UnmappedURIs = e.Mapper.Unmapped()
	return report, nil
}

func (e *Engine) scanLocalConversations() (map[string]*store.SummaryRecord, []string, error) {
	summariesDB := filepath.Join(e.Cfg.AntigravityDir, "conversation_summaries.db")
	summaries, err := store.ReadAllSummaries(summariesDB)
	if err != nil {
		return nil, nil, err
	}

	// Also discover any <uuid>.db files in conversations/ that might lack a summary row.
	convsDir := filepath.Join(e.Cfg.AntigravityDir, "conversations")
	if entries, err := os.ReadDir(convsDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".db") {
				continue
			}
			cid := strings.TrimSuffix(ent.Name(), ".db")
			if _, exists := summaries[cid]; !exists {
				info, statErr := ent.Info()
				modTime := time.Now().UTC().Format(time.RFC3339Nano)
				if statErr == nil {
					modTime = info.ModTime().UTC().Format(time.RFC3339Nano)
				}
				annTitle := extractAnnotationTitle(filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt"))
				summaries[cid] = &store.SummaryRecord{
					ConversationID:    cid,
					Title:             annTitle,
					LastModifiedTime:  modTime,
					LastUserInputTime: modTime,
					WorkspaceURIs:     []string{},
					AppDataDir:        "antigravity",
				}
			}
		}
	}

	ids := make([]string, 0, len(summaries))
	for cid := range summaries {
		ids = append(ids, cid)
	}
	sort.Strings(ids)
	return summaries, ids, nil
}

func (e *Engine) makePortableSummary(local *store.SummaryRecord, transform protofix.TransformFunc) *store.SummaryRecord {
	cp := local.Clone()
	for i, u := range cp.WorkspaceURIs {
		if port, changed := e.Mapper.ToPortable(u); changed {
			cp.WorkspaceURIs[i] = port
		}
	}
	if raw, err := cp.RawSummaryBytes(); err == nil && len(raw) > 0 {
		if updated, changed, err := protofix.RewriteBlob(raw, transform); err == nil && changed {
			cp.SetRawSummaryBytes(updated)
		}
	}
	return cp
}

func (e *Engine) isRepoConversationUpToDate(portable *store.SummaryRecord, annSrc, convRepoDir, repoSummaryPath, repoDBPath string) bool {
	if !fileExists(repoSummaryPath) || !fileExists(repoDBPath) {
		return false
	}
	var existing store.SummaryRecord
	if err := store.ReadJSONFile(repoSummaryPath, &existing); err != nil {
		return false
	}
	if existing.LastModifiedTime != portable.LastModifiedTime ||
		existing.StepCount != portable.StepCount ||
		existing.Title != portable.Title ||
		existing.ProjectID != portable.ProjectID {
		return false
	}
	if fileExists(annSrc) {
		annDst := filepath.Join(convRepoDir, "annotation.pbtxt")
		if !fileExists(annDst) {
			return false
		}
		h1, e1 := sha256File(annSrc)
		h2, e2 := sha256File(annDst)
		if e1 != nil || e2 != nil || h1 != h2 {
			return false
		}
	}
	return true
}

func replaceFileIfHashDiffers(tmpSrc, dst string) error {
	if fileExists(dst) {
		h1, e1 := sha256File(tmpSrc)
		h2, e2 := sha256File(dst)
		if e1 == nil && e2 == nil && h1 == h2 {
			return os.Remove(tmpSrc)
		}
	}
	return os.Rename(tmpSrc, dst)
}
