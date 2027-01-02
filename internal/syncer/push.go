package syncer

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/markdown"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// ExportMarkdownOptions configures standalone Markdown export.
type ExportMarkdownOptions struct {
	OutDir          string   `json:"out_dir"`
	OnlyUUID        string   `json:"only_uuid,omitempty"`
	OnlyUUIDs       []string `json:"only_uuids,omitempty"`
	IncludeThinking bool     `json:"include_thinking,omitempty"`
	NoIgnore        bool     `json:"no_ignore,omitempty"`
}

// PushOptions configures an export + Git push run.
type PushOptions struct {
	OnlyUUID        string   `json:"only_uuid,omitempty"`
	OnlyUUIDs       []string `json:"only_uuids,omitempty"`
	Pretend         bool     `json:"pretend,omitempty"`
	NoGitPush       bool     `json:"no_git_push,omitempty"`
	IncludeThinking bool     `json:"include_thinking,omitempty"`
	Force           bool     `json:"force,omitempty"`
	Prune           bool     `json:"prune,omitempty"`
	PruneIgnored    bool     `json:"prune_ignored,omitempty"`
	NoIgnore        bool     `json:"no_ignore,omitempty"`
	CommitMessage   string   `json:"commit_message,omitempty"`
	SkipGit         bool     `json:"skip_git,omitempty"`
}

// PushReport summarizes the result of a Push operation.
type PushReport struct {
	TotalLocal                 int                        `json:"total_local"`
	Exported                   []string                   `json:"exported,omitempty"`
	SkippedUnchanged           []string                   `json:"skipped_unchanged,omitempty"`
	FilteredConversations      int                        `json:"filtered_conversations"`
	MarkdownPaths              []string                   `json:"markdown_paths,omitempty"`
	ProjectsExported           int                        `json:"projects_exported"`
	FilteredProjects           int                        `json:"filtered_projects"`
	PrunedConversations        []string                   `json:"pruned_conversations,omitempty"`
	PrunedProjects             []string                   `json:"pruned_projects,omitempty"`
	PrunedIgnoredConversations []string                   `json:"pruned_ignored_conversations,omitempty"`
	PrunedIgnoredProjects      []string                   `json:"pruned_ignored_projects,omitempty"`
	Customizations             *customizations.PushResult `json:"customizations,omitempty"`
	UnmappedURIs               []string                   `json:"unmapped_uris,omitempty"`
	Committed                  bool                       `json:"committed"`
	Pushed                     bool                       `json:"pushed"`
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

// PrunedIgnoredTotal returns the total number of stale [ignore] snapshots removed from the repository.
func (r *PushReport) PrunedIgnoredTotal() int {
	if r == nil {
		return 0
	}
	n := len(r.PrunedIgnoredConversations) + len(r.PrunedIgnoredProjects)
	if r.Customizations != nil {
		n += len(r.Customizations.PrunedIgnoredSkills) + len(r.Customizations.PrunedIgnoredFiles)
	}
	return n
}

type repoManifest struct {
	FormatVersion int       `json:"format_version"`
	LastMachine   string    `json:"last_machine"`
	LastSyncAt    time.Time `json:"last_sync_at"`
}

// ExportMarkdownOnly generates readable Markdown files from local conversations without touching
// the sync repo or Git, honoring .agysyncignore rules.
func (e *Engine) ExportMarkdownOnly(outDir, onlyUUID string, includeThinking bool) ([]string, error) {
	return e.ExportMarkdownContext(context.Background(), ExportMarkdownOptions{
		OutDir:          outDir,
		OnlyUUID:        onlyUUID,
		IncludeThinking: includeThinking,
	})
}

// ExportMarkdownWithOptions generates readable Markdown files from local conversations,
// optionally bypassing .agysyncignore when noIgnore is true.
func (e *Engine) ExportMarkdownWithOptions(outDir, onlyUUID string, includeThinking, noIgnore bool) ([]string, error) {
	return e.ExportMarkdownContext(context.Background(), ExportMarkdownOptions{
		OutDir:          outDir,
		OnlyUUID:        onlyUUID,
		IncludeThinking: includeThinking,
		NoIgnore:        noIgnore,
	})
}

// ExportMarkdownContext generates readable Markdown files from local conversations with context
// cancellation and multi-UUID selection support.
func (e *Engine) ExportMarkdownContext(ctx context.Context, opts ExportMarkdownOptions) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	matcher, err := e.LoadIgnoreMatcher(opts.NoIgnore)
	if err != nil {
		return nil, err
	}
	e.reportProgress(i18n.KeyProgressScanLocal)
	localSummaries, allIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	targetIDs, err := resolveUUIDFilters(opts.OnlyUUID, opts.OnlyUUIDs, allIDs, e.tr())
	if err != nil {
		return nil, err
	}
	projNames := projects.LocalProjectNames(filepath.Join(e.Cfg.ConfigDir, "projects"))
	projIdx := e.buildProjectIndex()

	var written []string
	for i, cid := range targetIDs {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		e.reportProgressStep(i+1, len(targetIDs), i18n.KeyProgressExportingMD)
		sum := localSummaries[cid]
		if matcher.MatchConversation(e.convTargetFromSummary(cid, sum), projIdx).Action != ignore.ActionInclude {
			continue
		}
		annTitle := extractAnnotationTitle(filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt"))
		outPath, err := markdown.ExportConversation(markdown.ExportOptions{
			Summary:         sum,
			OverrideTitle:   annTitle,
			ProjectName:     resolveProjectDisplayName(sum, projNames),
			BrainDir:        filepath.Join(e.Cfg.AntigravityDir, "brain", cid),
			ArchiveRoot:     opts.OutDir,
			IncludeThinking: opts.IncludeThinking,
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
	return e.PushContext(context.Background(), opts)
}

// PushContext is the context-aware variant of Push.
func (e *Engine) PushContext(ctx context.Context, opts PushOptions) (*PushReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filteredOnly := hasUUIDFilter(opts.OnlyUUID, opts.OnlyUUIDs)
	if (opts.Prune || opts.PruneIgnored) && filteredOnly {
		return nil, fmt.Errorf("%s", e.tr().T(i18n.KeySyncPruneWithOnlyErr))
	}

	report := &PushReport{}
	git := e.gitClient()

	if !opts.Pretend && !opts.SkipGit {
		e.reportProgress(i18n.KeyProgressGitPrepare)
		if err := git.EnsureRepo(ctx, e.Cfg.RepoPath, e.Cfg.RemoteURL, e.Cfg.Branch); err != nil {
			return nil, err
		}
		e.reportProgress(i18n.KeyProgressGitPull)
		if err := git.PullRebase(ctx, e.Cfg.RepoPath, e.Cfg.Branch); err != nil {
			return nil, err
		}
	}

	matcher, err := e.LoadIgnoreMatcher(opts.NoIgnore)
	if err != nil {
		return nil, err
	}
	projIdx := e.buildProjectIndex()

	tombs, origTombBytes, err := tombstones.Load(e.Cfg.RepoPath)
	if err != nil {
		return nil, err
	}
	workTombs := tombs
	if opts.Pretend {
		workTombs = tombs.Clone()
	}

	e.reportProgress(i18n.KeyProgressScanLocal)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	localSummaries, allIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	report.TotalLocal = len(allIDs)

	targetIDs, err := resolveUUIDFilters(opts.OnlyUUID, opts.OnlyUUIDs, allIDs, e.tr())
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
	var brainErrOut io.Writer = e.Err
	if e.OnWarning != nil {
		brainOpts.OnWarning = func(code, message, p string) {
			e.emitWarning(code, message, p)
		}
		brainErrOut = nil
	}
	toPortableTransform := protofix.MakeTransform(e.Mapper, false, nil)

	for i, cid := range targetIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e.reportProgressStep(i+1, len(targetIDs), i18n.KeyProgressPushExporting)
		localSum := localSummaries[cid]

		if matcher.MatchConversation(e.convTargetFromSummary(cid, localSum), projIdx).Action != ignore.ActionInclude {
			report.FilteredConversations++
			continue
		}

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
			brainErrOut,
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

	if (opts.Prune || opts.PruneIgnored) && !filteredOnly {
		e.reportProgress(i18n.KeyProgressPushPruning)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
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
			if !tombstones.IsSafeSingleSegment(cid) {
				continue
			}
			var repoSum *store.SummaryRecord
			if rc := repoMap[cid]; rc != nil {
				repoSum = rc.summary
			}
			ignoreAct := matcher.MatchConversation(e.convTargetFromSummary(cid, repoSum), projIdx).Action

			// push --prune-ignored removes ONLY repo snapshots of [ignore] items (never out_of_scope),
			// without touching local files or creating tombstones.
			if opts.PruneIgnored && ignoreAct == ignore.ActionIgnore {
				report.PrunedIgnoredConversations = append(report.PrunedIgnoredConversations, cid)
				if !opts.Pretend {
					if err := os.RemoveAll(filepath.Join(e.Cfg.RepoPath, "conversations", cid)); err != nil {
						return nil, fmt.Errorf("remove ignored repo conversation %s: %w", cid, err)
					}
					if _, err := markdown.RemoveArchivedConversation(filepath.Join(e.Cfg.RepoPath, "archive"), cid); err != nil {
						return nil, fmt.Errorf("remove ignored archive %s: %w", cid, err)
					}
				}
				continue
			}

			if !opts.Prune {
				continue
			}
			// Protect out_of_scope and ignore items from push --prune.
			if ignoreAct != ignore.ActionInclude {
				continue
			}
			if _, exists := localSet[cid]; exists {
				continue
			}
			report.PrunedConversations = append(report.PrunedConversations, cid)
			if !opts.Pretend {
				title := ""
				if repoSum != nil {
					title = repoSum.Title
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

	if !filteredOnly {
		e.reportProgress(i18n.KeyProgressPushCustomizations)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var custErrOut io.Writer = e.Err
		if e.OnWarning != nil {
			custErrOut = nil
		}
		custRes, err := customizations.Push(e.customizationOptions(false, opts.Prune, opts.PruneIgnored, opts.Force, matcher, workTombs), opts.Pretend, custErrOut)
		if err != nil {
			return nil, fmt.Errorf("export customizations: %w", err)
		}
		report.Customizations = custRes
	}

	e.reportProgress(i18n.KeyProgressPushProjects)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	projRes, err := projects.ExportProjectsWithOptions(
		filepath.Join(e.Cfg.ConfigDir, "projects"),
		filepath.Join(e.Cfg.RepoPath, "projects"),
		e.Mapper,
		projects.ExportOptions{
			MachineName:  e.Cfg.MachineName,
			Prune:        opts.Prune,
			PruneIgnored: opts.PruneIgnored,
			Force:        opts.Force,
			Pretend:      opts.Pretend,
			Tombstones:   workTombs,
			Ignore:       matcher,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("export projects: %w", err)
	}
	report.ProjectsExported = projRes.Exported
	report.FilteredProjects = projRes.Filtered
	report.PrunedProjects = projRes.Pruned
	report.PrunedIgnoredProjects = projRes.PrunedIgnored

	if !opts.Pretend {
		tombChanged, err := workTombs.SaveIfChanged(e.Cfg.RepoPath, origTombBytes)
		if err != nil {
			return nil, err
		}

		custChanged := report.Customizations != nil && report.Customizations.ChangedCount() > 0
		manifestPath := filepath.Join(e.Cfg.RepoPath, "manifest.json")
		prunedIgnored := report.PrunedIgnoredTotal()
		if len(report.Exported) > 0 || report.ProjectsExported > 0 || custChanged || report.PrunedTotal() > 0 || prunedIgnored > 0 || tombChanged || !fileExists(manifestPath) {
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
				ignoreOnly := false
				if len(report.Exported) == 0 && report.ProjectsExported == 0 && !custChanged && pruned == 0 && prunedIgnored == 0 {
					if por, pErr := git.StatusPorcelain(ctx, e.Cfg.RepoPath); pErr == nil && strings.Contains(por, ignore.FileName) {
						ignoreOnly = true
					}
				}
				switch {
				case prunedIgnored > 0 && pruned == 0:
					msg = fmt.Sprintf("agysync: remove %d ignored snapshot(s) from %s", prunedIgnored, e.Cfg.MachineName)
				case pruned > 0:
					msg = fmt.Sprintf("agysync: push %d conv(s), prune %d item(s) from %s", len(report.Exported), pruned, e.Cfg.MachineName)
				case ignoreOnly:
					msg = fmt.Sprintf("agysync: update %s from %s", ignore.FileName, e.Cfg.MachineName)
				case len(report.Exported) == 0 && custChanged:
					msg = fmt.Sprintf("agysync: push customizations from %s", e.Cfg.MachineName)
				default:
					msg = fmt.Sprintf("agysync: push %d conv(s) from %s", len(report.Exported), e.Cfg.MachineName)
				}
			}
			e.reportProgress(i18n.KeyProgressGitCommit)
			committed, err := git.StageAndCommit(ctx, e.Cfg.RepoPath, e.Cfg.Branch, msg)
			if err != nil {
				return nil, err
			}
			report.Committed = committed
			if !opts.NoGitPush && git.HasRemote(ctx, e.Cfg.RepoPath, "origin") {
				e.reportProgress(i18n.KeyProgressGitPush)
				if err := git.PushBranch(ctx, e.Cfg.RepoPath, e.Cfg.Branch); err != nil {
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
