package syncer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// ErrAntigravityRunning is returned when pull is aborted because Antigravity is running.
var ErrAntigravityRunning = errors.New("antigravity is running")

// AntigravityRunningError wraps ErrAntigravityRunning with a localized user-facing message.
type AntigravityRunningError struct {
	Message string
}

func (e *AntigravityRunningError) Error() string { return e.Message }
func (e *AntigravityRunningError) Unwrap() error { return ErrAntigravityRunning }

// PullOptions configures an import from the data repository into local Antigravity dirs.
type PullOptions struct {
	OnlyUUID        string   `json:"only_uuid,omitempty"`
	OnlyUUIDs       []string `json:"only_uuids,omitempty"`
	Pretend         bool     `json:"pretend,omitempty"`
	NoBackup        bool     `json:"no_backup,omitempty"`
	ForceOverwrite  bool     `json:"force_overwrite,omitempty"`
	RefreshHubCache bool     `json:"refresh_hub_cache,omitempty"`
	Prune           bool     `json:"prune,omitempty"`
	PruneIgnored    bool     `json:"prune_ignored,omitempty"`
	NoIgnore        bool     `json:"no_ignore,omitempty"`
	SkipGit         bool     `json:"skip_git,omitempty"`
}

// PullActionKind classifies the planned/applied action for one conversation.
type PullActionKind string

const (
	PullImportNew      PullActionKind = "import"
	PullUpdate         PullActionKind = "update"
	PullPrune          PullActionKind = "prune"
	PullPruneIgnored   PullActionKind = "prune_ignored"
	PullSkipLocalNewer PullActionKind = "skip_local_newer"
	PullSkipUnchanged  PullActionKind = "skip_unchanged"
)

// PullConvAction describes the action taken (or planned in --pretend) for a conversation.
type PullConvAction struct {
	ConversationID string         `json:"conversation_id"`
	Title          string         `json:"title"`
	Action         PullActionKind `json:"action"`
	Reason         string         `json:"reason"`
}

// PullReport summarizes a Pull operation.
type PullReport struct {
	Actions            []PullConvAction           `json:"actions,omitempty"`
	ProjectPlan        *projects.ProjectMergePlan `json:"project_plan,omitempty"`
	Customizations     *customizations.PullResult `json:"customizations,omitempty"`
	BackupPath         string                     `json:"backup_path,omitempty"`
	ImportedCount      int                        `json:"imported_count"`
	UpdatedCount       int                        `json:"updated_count"`
	PrunedCount        int                        `json:"pruned_count"`
	PrunedIgnoredCount int                        `json:"pruned_ignored_count"`
	FilteredCount      int                        `json:"filtered_count"`
	SkippedCount       int                        `json:"skipped_count"`
	HubCacheRefreshed  bool                       `json:"hub_cache_refreshed"`
	UnmappedURIs       []string                   `json:"unmapped_uris,omitempty"`
}

type remoteConversation struct {
	id         string
	dir        string
	dbPath     string
	annPath    string
	ftsPath    string
	brainDir   string
	summary    *store.SummaryRecord
	action     PullActionKind
	reason     string
}

// Pull imports new or newer conversations from the sync repository into local Antigravity storage
// in a strictly additive manner. It refuses to write if Antigravity appears to be running.
func (e *Engine) Pull(opts PullOptions) (*PullReport, error) {
	return e.PullContext(context.Background(), opts)
}

// PullContext is the context-aware variant of Pull.
func (e *Engine) PullContext(ctx context.Context, opts PullOptions) (*PullReport, error) {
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

	report := &PullReport{}
	git := e.gitClient()

	if !opts.Pretend && e.RunningChecker != nil {
		info, err := e.RunningChecker(e.Cfg.AntigravityDir)
		if err != nil {
			return nil, fmt.Errorf(e.tr().T(i18n.KeySyncVerifyProcessErr), err)
		}
		if info != nil {
			return nil, &AntigravityRunningError{
				Message: e.tr().T(i18n.KeySyncAntigravityRunning, info.FormatReason(e.tr())),
			}
		}
	}

	if !opts.SkipGit {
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

	tombs, _, err := tombstones.Load(e.Cfg.RepoPath)
	if err != nil {
		return nil, err
	}

	e.reportProgress(i18n.KeyProgressScanRepo)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	remoteMap, allRemoteIDs, err := e.scanRepoConversations()
	if err != nil {
		return nil, err
	}
	targetIDs, err := resolveUUIDFilters(opts.OnlyUUID, opts.OnlyUUIDs, allRemoteIDs, e.tr())
	if err != nil {
		return nil, err
	}

	e.reportProgress(i18n.KeyProgressPullPlanning)
	repoProjectsDir := filepath.Join(e.Cfg.RepoPath, "projects")
	localProjectsDir := filepath.Join(e.Cfg.ConfigDir, "projects")
	projPlan, err := projects.MergeProjectsWithOptions(repoProjectsDir, localProjectsDir, e.Mapper, projects.MergeOptions{
		Pretend:        true,
		ForceOverwrite: opts.ForceOverwrite,
		Prune:          opts.Prune,
		PruneIgnored:   opts.PruneIgnored,
		Tombstones:     tombs,
		Ignore:         matcher,
	})
	if err != nil {
		return nil, fmt.Errorf("plan project merge: %w", err)
	}
	report.ProjectPlan = projPlan

	summariesDB := filepath.Join(e.Cfg.AntigravityDir, "conversation_summaries.db")
	localSummaries, err := store.ReadAllSummaries(summariesDB)
	if err != nil {
		return nil, err
	}

	var toApply []*remoteConversation
	var updateUUIDs []string

	for _, cid := range targetIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rc := remoteMap[cid]
		if matcher.MatchConversation(e.convTargetFromSummary(cid, rc.summary), projIdx).Action != ignore.ActionInclude {
			report.FilteredCount++
			continue
		}
		localSum, hasLocalSummary := localSummaries[cid]
		localDBExists := fileExists(filepath.Join(e.Cfg.AntigravityDir, "conversations", cid+".db"))
		localAnnPath := filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt")

		action, reason := classifyPullAction(rc.summary, localSum, hasLocalSummary, localDBExists, localAnnPath, rc.annPath, projPlan.IDRemap, tombs, opts.ForceOverwrite, e.tr())
		rc.action = action
		rc.reason = reason

		report.Actions = append(report.Actions, PullConvAction{
			ConversationID: cid,
			Title:          rc.summary.Title,
			Action:         action,
			Reason:         reason,
		})

		switch action {
		case PullImportNew:
			report.ImportedCount++
			toApply = append(toApply, rc)
		case PullUpdate:
			report.UpdatedCount++
			toApply = append(toApply, rc)
			updateUUIDs = append(updateUUIDs, cid)
		default:
			report.SkippedCount++
		}
	}

	var pruneUUIDs []string
	if opts.Prune && len(tombs.Conversations) > 0 {
		tombIDs := make([]string, 0, len(tombs.Conversations))
		for cid := range tombs.Conversations {
			tombIDs = append(tombIDs, cid)
		}
		sort.Strings(tombIDs)

		for _, cid := range tombIDs {
			if !tombstones.IsSafeSingleSegment(cid) {
				continue
			}
			if _, inRepo := remoteMap[cid]; inRepo {
				continue
			}
			localSum, hasLocalSummary := localSummaries[cid]
			localDB := filepath.Join(e.Cfg.AntigravityDir, "conversations", cid+".db")
			localAnn := filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt")
			localBrain := filepath.Join(e.Cfg.AntigravityDir, "brain", cid)
			existsLocally := hasLocalSummary || fileExists(localDB) || fileExists(localAnn) || dirExists(localBrain)
			if !existsLocally {
				continue
			}

			tomb := tombs.Conversations[cid]
			if !opts.ForceOverwrite && hasLocalSummary {
				locT, locErr := store.ParseTimestamp(localSum.LastModifiedTime)
				if locErr == nil && !tomb.DeletedAt.IsZero() && locT.After(tomb.DeletedAt) {
					report.Actions = append(report.Actions, PullConvAction{
						ConversationID: cid,
						Title:          localSum.Title,
						Action:         PullSkipLocalNewer,
						Reason:         e.tr().T(i18n.KeySyncReasonLocalNewer),
					})
					report.SkippedCount++
					continue
				}
			}

			title := tomb.Title
			if hasLocalSummary && localSum.Title != "" {
				title = localSum.Title
			}
			report.Actions = append(report.Actions, PullConvAction{
				ConversationID: cid,
				Title:          title,
				Action:         PullPrune,
				Reason:         e.tr().T(i18n.KeySyncReasonPruned),
			})
			pruneUUIDs = append(pruneUUIDs, cid)
			report.PrunedCount++
		}
	}

	var pruneIgnoredUUIDs []string
	if opts.PruneIgnored && matcher.HasRules() {
		// pull --prune-ignored removes ONLY out_of_scope local copies (never [ignore] items).
		localSet := map[string]bool{}
		for cid := range localSummaries {
			localSet[cid] = true
		}
		if entries, err := os.ReadDir(filepath.Join(e.Cfg.AntigravityDir, "conversations")); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".db") {
					localSet[strings.TrimSuffix(ent.Name(), ".db")] = true
				}
			}
		}
		allLocalIDs := make([]string, 0, len(localSet))
		for cid := range localSet {
			allLocalIDs = append(allLocalIDs, cid)
		}
		sort.Strings(allLocalIDs)
		for _, cid := range allLocalIDs {
			if !tombstones.IsSafeSingleSegment(cid) {
				continue
			}
			locSum := localSummaries[cid]
			dec := matcher.MatchConversation(e.convTargetFromSummary(cid, locSum), projIdx)
			if dec.Action != ignore.ActionOutOfScope {
				continue
			}
			title := ""
			if locSum != nil {
				title = locSum.Title
			}
			report.Actions = append(report.Actions, PullConvAction{
				ConversationID: cid,
				Title:          title,
				Action:         PullPruneIgnored,
				Reason:         e.tr().T(i18n.KeyIgnoreActionOutOfScope),
			})
			pruneIgnoredUUIDs = append(pruneIgnoredUUIDs, cid)
			report.PrunedIgnoredCount++
		}
	}

	var custNeedsWrite bool
	custOpts := e.customizationOptions(opts.ForceOverwrite, opts.Prune, opts.PruneIgnored, false, matcher, tombs)
	if !filteredOnly {
		custPlan, err := customizations.Pull(custOpts, true)
		if err != nil {
			return nil, fmt.Errorf("plan customizations pull: %w", err)
		}
		report.Customizations = custPlan
		custNeedsWrite = custPlan != nil && (custPlan.ImportedCount > 0 || custPlan.UpdatedCount > 0 || custPlan.PrunedCount > 0 || custPlan.PrunedIgnoredCount > 0)
	}

	if opts.Pretend {
		report.UnmappedURIs = e.Mapper.Unmapped()
		return report, nil
	}

	projNeedsWrite := len(projPlan.NewProjects) > 0 || len(projPlan.RenamedProjects) > 0 || hasAppliedProjectPrunes(projPlan) || len(projPlan.PrunedIgnoredProjects) > 0
	nothingToWrite := len(toApply) == 0 && len(pruneUUIDs) == 0 && len(pruneIgnoredUUIDs) == 0 && !projNeedsWrite && !opts.RefreshHubCache && !custNeedsWrite
	if nothingToWrite {
		report.UnmappedURIs = e.Mapper.Unmapped()
		return report, nil
	}

	// Create automatic pre-sync backup before writing anything to ~/.gemini/.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	backupTargets := append([]string(nil), updateUUIDs...)
	backupTargets = append(backupTargets, pruneUUIDs...)
	backupTargets = append(backupTargets, pruneIgnoredUUIDs...)
	var backupPath string
	if !opts.NoBackup {
		e.reportProgress(i18n.KeyProgressCreatingBackup)
		bp, _, err := safety.CreatePreSyncBackup(
			e.Cfg.BackupDir,
			e.Cfg.AntigravityDir,
			e.Cfg.ConfigDir,
			backupTargets,
			e.Cfg.Sync.KeepPreSyncBackups,
		)
		if err != nil {
			return nil, fmt.Errorf(e.tr().T(i18n.KeySyncCreateBackupErr), err)
		}
		backupPath = bp
		report.BackupPath = bp
	}

	var createdPaths []string

	// 1. Apply project changes (new projects, renames, deduplicated IDRemap, prunes, and prune-ignored).
	e.reportProgress(i18n.KeyProgressPullProjects)
	appliedProjPlan, err := projects.MergeProjectsWithOptions(repoProjectsDir, localProjectsDir, e.Mapper, projects.MergeOptions{
		Pretend:        false,
		ForceOverwrite: opts.ForceOverwrite,
		Prune:          opts.Prune,
		PruneIgnored:   opts.PruneIgnored,
		Tombstones:     tombs,
		Ignore:         matcher,
	})
	if err != nil {
		return nil, fmt.Errorf("apply project merge: %w", err)
	}
	report.ProjectPlan = appliedProjPlan
	createdPaths = append(createdPaths, appliedProjPlan.CreatedFiles...)

	localConvsDir := filepath.Join(e.Cfg.AntigravityDir, "conversations")
	localAnnsDir := filepath.Join(e.Cfg.AntigravityDir, "annotations")
	localBrainRoot := filepath.Join(e.Cfg.AntigravityDir, "brain")
	if err := os.MkdirAll(localConvsDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(localAnnsDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(localBrainRoot, 0o755); err != nil {
		return nil, err
	}

	toLocalTransform := protofix.MakeTransform(e.Mapper, true, appliedProjPlan.IDRemap)
	var mergeItems []store.MergeItem

	for i, rc := range toApply {
		e.reportProgressStep(i+1, len(toApply), i18n.KeyProgressPullImporting)
		cid := rc.id

		// 2a. Copy conversation.db to temp, rewrite trajectory_metadata_blob, verify, atomic rename.
		if fileExists(rc.dbPath) {
			dstDB := filepath.Join(localConvsDir, cid+".db")
			wasNewDB := !fileExists(dstDB)
			tmpDB := filepath.Join(localConvsDir, fmt.Sprintf(".tmp-import-%s.db", cid))
			if _, _, err := copyFileIfChanged(rc.dbPath, tmpDB); err != nil {
				return nil, fmt.Errorf("copy conversation.db %s: %w", cid, err)
			}
			if _, err := store.RewriteTrajectoryMetadata(tmpDB, toLocalTransform); err != nil {
				_ = os.Remove(tmpDB)
				return nil, fmt.Errorf("rewrite trajectory metadata %s: %w", cid, err)
			}
			if err := store.CheckIntegrity(tmpDB); err != nil {
				_ = os.Remove(tmpDB)
				return nil, fmt.Errorf("verify imported db %s: %w", cid, err)
			}
			if !wasNewDB {
				// Remove any stale WAL/SHM before replacing overwritten conversation DB (Antigravity is closed).
				_ = os.Remove(dstDB + "-wal")
				_ = os.Remove(dstDB + "-shm")
			}
			if err := os.Rename(tmpDB, dstDB); err != nil {
				_ = os.Remove(tmpDB)
				return nil, fmt.Errorf("install conversation.db %s: %w", cid, err)
			}
			if wasNewDB {
				createdPaths = append(createdPaths, dstDB)
			}
		}

		// 2b. Copy annotation.pbtxt if present.
		if fileExists(rc.annPath) {
			dstAnn := filepath.Join(localAnnsDir, cid+".pbtxt")
			wasNew, _, err := copyFileIfChanged(rc.annPath, dstAnn)
			if err != nil {
				return nil, fmt.Errorf("copy annotation %s: %w", cid, err)
			}
			if rc.summary != nil && rc.summary.AnnotationUpdatedAt != "" {
				if annT, tErr := store.ParseTimestamp(rc.summary.AnnotationUpdatedAt); tErr == nil {
					_ = os.Chtimes(dstAnn, annT, annT)
				}
			}
			if wasNew {
				createdPaths = append(createdPaths, dstAnn)
			}
		}

		// 2c. Sync brain/<uuid>/ additively.
		brainCreated, err := SyncBrainToLocal(rc.brainDir, filepath.Join(localBrainRoot, cid))
		if err != nil {
			return nil, fmt.Errorf("sync brain %s: %w", cid, err)
		}
		createdPaths = append(createdPaths, brainCreated...)

		// 2d. Prepare SummaryRecord + FTSRows with local paths and remapped project_id.
		localSum := e.makeLocalSummary(rc.summary, appliedProjPlan.IDRemap, toLocalTransform)
		var ftsRows []store.FTSRow
		if fileExists(rc.ftsPath) {
			if err := store.ReadJSONFile(rc.ftsPath, &ftsRows); err != nil {
				return nil, fmt.Errorf("read fts.json %s: %w", cid, err)
			}
			if localSum.ProjectID != "" {
				if localProjName, ok := appliedProjPlan.LocalNames[localSum.ProjectID]; ok && localProjName != "" {
					for i := range ftsRows {
						if ftsRows[i].ChunkIndex == -1 && ftsRows[i].Project != "" {
							ftsRows[i].Project = localProjName
						}
					}
				}
			}
		}
		mergeItems = append(mergeItems, store.MergeItem{
			Summary: localSum,
			FTSRows: ftsRows,
		})
	}

	if len(mergeItems) > 0 {
		e.reportProgress(i18n.KeyProgressPullMergingDB)
		summariesExisted := fileExists(summariesDB)
		if err := store.MergeSummaries(summariesDB, mergeItems); err != nil {
			return nil, fmt.Errorf("merge conversation_summaries.db: %w", err)
		}
		if !summariesExisted {
			createdPaths = append(createdPaths, summariesDB)
		}
	}

	// 2e. Remove pruned and out-of-scope (--prune-ignored) conversations (already captured in pre-sync backup).
	allRemoveUUIDs := append([]string(nil), pruneUUIDs...)
	allRemoveUUIDs = append(allRemoveUUIDs, pruneIgnoredUUIDs...)
	if len(allRemoveUUIDs) > 0 {
		e.reportProgress(i18n.KeyProgressPullPruning)
		if err := store.DeleteSummaries(summariesDB, allRemoveUUIDs); err != nil {
			return nil, fmt.Errorf("delete pruned summaries: %w", err)
		}
		for _, cid := range allRemoveUUIDs {
			for _, suffix := range []string{".db", ".db-wal", ".db-shm"} {
				p := filepath.Join(localConvsDir, cid+suffix)
				if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
					return nil, fmt.Errorf("remove pruned conversation file %q: %w", p, err)
				}
			}
			annP := filepath.Join(localAnnsDir, cid+".pbtxt")
			if err := os.Remove(annP); err != nil && !os.IsNotExist(err) {
				return nil, fmt.Errorf("remove pruned annotation %q: %w", annP, err)
			}
			brainP := filepath.Join(localBrainRoot, cid)
			if err := os.RemoveAll(brainP); err != nil {
				return nil, fmt.Errorf("remove pruned brain %q: %w", brainP, err)
			}
		}
	}

	if custNeedsWrite {
		e.reportProgress(i18n.KeyProgressPullCustomizations)
		appliedCust, err := customizations.Pull(custOpts, false)
		if err != nil {
			return nil, fmt.Errorf("apply customizations pull: %w", err)
		}
		report.Customizations = appliedCust
		createdPaths = append(createdPaths, appliedCust.CreatedPaths...)
	}

	if opts.RefreshHubCache {
		hubCache := filepath.Join(e.Cfg.AntigravityDir, "agyhub_summaries_proto.pb")
		if fileExists(hubCache) {
			if err := os.Remove(hubCache); err != nil {
				return nil, fmt.Errorf("remove hub cache %q: %w", hubCache, err)
			}
			report.HubCacheRefreshed = true
		}
	}

	if backupPath != "" && len(createdPaths) > 0 {
		if err := safety.RecordCreatedPaths(backupPath, createdPaths); err != nil {
			return nil, fmt.Errorf("record created paths in backup manifest: %w", err)
		}
	}

	report.UnmappedURIs = e.Mapper.Unmapped()
	return report, nil
}

func (e *Engine) scanRepoConversations() (map[string]*remoteConversation, []string, error) {
	convsDir := filepath.Join(e.Cfg.RepoPath, "conversations")
	out := map[string]*remoteConversation{}
	entries, err := os.ReadDir(convsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil, nil
		}
		return nil, nil, fmt.Errorf("read repo conversations %q: %w", convsDir, err)
	}

	var ids []string
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		cid := ent.Name()
		dir := filepath.Join(convsDir, cid)
		sumPath := filepath.Join(dir, "summary.json")
		if !fileExists(sumPath) {
			continue
		}
		var sum store.SummaryRecord
		if err := store.ReadJSONFile(sumPath, &sum); err != nil {
			return nil, nil, fmt.Errorf("parse %q: %w", sumPath, err)
		}
		if sum.ConversationID == "" {
			sum.ConversationID = cid
		}
		out[cid] = &remoteConversation{
			id:       cid,
			dir:      dir,
			dbPath:   filepath.Join(dir, "conversation.db"),
			annPath:  filepath.Join(dir, "annotation.pbtxt"),
			ftsPath:  filepath.Join(dir, "fts.json"),
			brainDir: filepath.Join(dir, "brain"),
			summary:  &sum,
		}
		ids = append(ids, cid)
	}
	sort.Strings(ids)
	return out, ids, nil
}

func hasAppliedProjectPrunes(plan *projects.ProjectMergePlan) bool {
	if plan == nil {
		return false
	}
	for _, p := range plan.PrunedProjects {
		if !p.SkippedLocalNewer {
			return true
		}
	}
	return false
}

func classifyPullAction(remote, local *store.SummaryRecord, hasLocalSummary, localDBExists bool, localAnnPath, repoAnnPath string, idRemap map[string]string, tombs *tombstones.Store, force bool, tr *i18n.Translator) (PullActionKind, string) {
	if tr == nil {
		tr = i18n.Default()
	}
	if !hasLocalSummary && !localDBExists {
		return PullImportNew, tr.T(i18n.KeySyncReasonNew)
	}
	if force {
		return PullUpdate, tr.T(i18n.KeySyncReasonForced)
	}
	if !hasLocalSummary && localDBExists {
		return PullSkipLocalNewer, tr.T(i18n.KeySyncReasonLocalDBNoSum)
	}

	remT, remErr := store.ParseTimestamp(remote.LastModifiedTime)
	locT, locErr := store.ParseTimestamp(local.LastModifiedTime)

	if remErr == nil && locErr == nil {
		if remT.After(locT) {
			return PullUpdate, tr.T(i18n.KeySyncReasonRemoteNewer)
		}
		if locT.After(remT) {
			return PullSkipLocalNewer, tr.T(i18n.KeySyncReasonLocalNewer)
		}
		if remote.StepCount > local.StepCount {
			return PullUpdate, tr.T(i18n.KeySyncReasonSameDateSteps, remote.StepCount, local.StepCount)
		}
		if action, reason, handled := classifyMetadataDiff(remote, local, localAnnPath, repoAnnPath, idRemap, tombs, tr); handled {
			return action, reason
		}
		return PullSkipUnchanged, tr.T(i18n.KeySyncReasonUnchanged)
	}

	if remote.LastModifiedTime == local.LastModifiedTime && remote.StepCount == local.StepCount {
		if action, reason, handled := classifyMetadataDiff(remote, local, localAnnPath, repoAnnPath, idRemap, tombs, tr); handled {
			return action, reason
		}
		return PullSkipUnchanged, tr.T(i18n.KeySyncReasonUnchanged)
	}
	if remote.StepCount > local.StepCount {
		return PullUpdate, tr.T(i18n.KeySyncReasonRemoteSteps)
	}
	return PullSkipLocalNewer, tr.T(i18n.KeySyncReasonKeepLocal)
}

func classifyMetadataDiff(remote, local *store.SummaryRecord, localAnnPath, repoAnnPath string, idRemap map[string]string, tombs *tombstones.Store, tr *i18n.Translator) (PullActionKind, string, bool) {
	effectiveRemoteProj := remote.ProjectID
	if len(idRemap) > 0 {
		if mapped, ok := idRemap[effectiveRemoteProj]; ok && mapped != "" {
			effectiveRemoteProj = mapped
		}
	}
	if tombs != nil && local.ProjectID != "" && effectiveRemoteProj != "" && effectiveRemoteProj != local.ProjectID {
		if tomb, ok := tombs.Projects[local.ProjectID]; ok && tomb.MergedInto != "" {
			return PullUpdate, tr.T(i18n.KeySyncReasonProjectMerged), true
		}
	}

	titleChanged := remote.Title != "" && remote.Title != local.Title
	annChanged := false
	if fileExists(repoAnnPath) {
		if !fileExists(localAnnPath) {
			annChanged = true
		} else {
			h1, e1 := sha256File(repoAnnPath)
			h2, e2 := sha256File(localAnnPath)
			if e1 == nil && e2 == nil && h1 != h2 {
				annChanged = true
			}
		}
	}
	if !titleChanged && !annChanged {
		return "", "", false
	}
	if fileExists(localAnnPath) && remote.AnnotationUpdatedAt != "" {
		if remAnnT, annErr := store.ParseTimestamp(remote.AnnotationUpdatedAt); annErr == nil {
			if st, sErr := os.Stat(localAnnPath); sErr == nil && st.ModTime().UTC().After(remAnnT) {
				return PullSkipLocalNewer, tr.T(i18n.KeySyncReasonLocalNewer), true
			}
		}
	}
	return PullUpdate, tr.T(i18n.KeySyncReasonMetaChanged), true
}

func (e *Engine) makeLocalSummary(remote *store.SummaryRecord, idRemap map[string]string, transform protofix.TransformFunc) *store.SummaryRecord {
	cp := remote.Clone()
	for i, u := range cp.WorkspaceURIs {
		if loc, changed := e.Mapper.ToLocal(u); changed {
			cp.WorkspaceURIs[i] = loc
		}
	}
	if mappedID, ok := idRemap[cp.ProjectID]; ok && mappedID != "" {
		cp.ProjectID = mappedID
	}
	if raw, err := cp.RawSummaryBytes(); err == nil && len(raw) > 0 {
		if updated, changed, err := protofix.RewriteBlob(raw, transform); err == nil && changed {
			cp.SetRawSummaryBytes(updated)
		}
	}
	return cp
}
