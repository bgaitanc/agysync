package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
)

// ErrAntigravityRunning is returned when pull is aborted because Antigravity is running.
var ErrAntigravityRunning = errors.New("antigravity is running")

// AntigravityRunningError wraps ErrAntigravityRunning with a localized user-facing message.
type AntigravityRunningError struct {
	Message string
}

func (e *AntigravityRunningError) Error() string { return e.Message }
func (e *AntigravityRunningError) Unwrap() error { return ErrAntigravityRunning }

// PullOptions configures an additive import from the data repository into local Antigravity dirs.
type PullOptions struct {
	OnlyUUID        string
	DryRun          bool
	NoBackup        bool
	ForceOverwrite  bool
	RefreshHubCache bool
	SkipGit         bool
}

// PullActionKind classifies the planned/applied action for one conversation.
type PullActionKind string

const (
	PullImportNew      PullActionKind = "import"
	PullUpdate         PullActionKind = "update"
	PullSkipLocalNewer PullActionKind = "skip_local_newer"
	PullSkipUnchanged  PullActionKind = "skip_unchanged"
)

// PullConvAction describes the action taken (or planned in --dry-run) for a conversation.
type PullConvAction struct {
	ConversationID string
	Title          string
	Action         PullActionKind
	Reason         string
}

// PullReport summarizes a Pull operation.
type PullReport struct {
	Actions           []PullConvAction
	ProjectPlan       *projects.ProjectMergePlan
	Customizations    *customizations.PullResult
	BackupPath        string
	ImportedCount     int
	UpdatedCount      int
	SkippedCount      int
	HubCacheRefreshed bool
	UnmappedURIs      []string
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
	report := &PullReport{}

	if !opts.DryRun && e.RunningChecker != nil {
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
		if err := gitrepo.EnsureRepo(e.Cfg.RepoPath, e.Cfg.RemoteURL, e.Cfg.Branch); err != nil {
			return nil, err
		}
		if err := gitrepo.PullRebase(e.Cfg.RepoPath, e.Cfg.Branch); err != nil {
			return nil, err
		}
	}

	remoteMap, allRemoteIDs, err := e.scanRepoConversations()
	if err != nil {
		return nil, err
	}
	targetIDs, err := resolveUUIDFilter(opts.OnlyUUID, allRemoteIDs, e.tr())
	if err != nil {
		return nil, err
	}

	repoProjectsDir := filepath.Join(e.Cfg.RepoPath, "projects")
	localProjectsDir := filepath.Join(e.Cfg.ConfigDir, "projects")
	projPlan, err := projects.MergeProjects(repoProjectsDir, localProjectsDir, e.Mapper, true)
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
		rc := remoteMap[cid]
		localSum, hasLocalSummary := localSummaries[cid]
		localDBExists := fileExists(filepath.Join(e.Cfg.AntigravityDir, "conversations", cid+".db"))

		action, reason := classifyPullAction(rc.summary, localSum, hasLocalSummary, localDBExists, opts.ForceOverwrite, e.tr())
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

	var custNeedsWrite bool
	custOpts := e.customizationOptions(opts.ForceOverwrite)
	if opts.OnlyUUID == "" {
		custPlan, err := customizations.Pull(custOpts, true)
		if err != nil {
			return nil, fmt.Errorf("plan customizations pull: %w", err)
		}
		report.Customizations = custPlan
		custNeedsWrite = custPlan != nil && (custPlan.ImportedCount > 0 || custPlan.UpdatedCount > 0)
	}

	if opts.DryRun {
		report.UnmappedURIs = e.Mapper.Unmapped()
		return report, nil
	}

	nothingToWrite := len(toApply) == 0 && len(projPlan.NewProjects) == 0 && !opts.RefreshHubCache && !custNeedsWrite
	if nothingToWrite {
		report.UnmappedURIs = e.Mapper.Unmapped()
		return report, nil
	}

	// Create automatic pre-sync backup before writing anything to ~/.gemini/.
	var backupPath string
	if !opts.NoBackup {
		bp, _, err := safety.CreatePreSyncBackup(
			e.Cfg.BackupDir,
			e.Cfg.AntigravityDir,
			e.Cfg.ConfigDir,
			updateUUIDs,
			e.Cfg.Sync.KeepPreSyncBackups,
		)
		if err != nil {
			return nil, fmt.Errorf(e.tr().T(i18n.KeySyncCreateBackupErr), err)
		}
		backupPath = bp
		report.BackupPath = bp
	}

	var createdPaths []string

	// 1. Apply project changes (new projects only; deduplicated projects stay mapped in IDRemap).
	appliedProjPlan, err := projects.MergeProjects(repoProjectsDir, localProjectsDir, e.Mapper, false)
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

	for _, rc := range toApply {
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
		summariesExisted := fileExists(summariesDB)
		if err := store.MergeSummaries(summariesDB, mergeItems); err != nil {
			return nil, fmt.Errorf("merge conversation_summaries.db: %w", err)
		}
		if !summariesExisted {
			createdPaths = append(createdPaths, summariesDB)
		}
	}

	if custNeedsWrite {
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

func classifyPullAction(remote, local *store.SummaryRecord, hasLocalSummary, localDBExists, force bool, tr *i18n.Translator) (PullActionKind, string) {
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
		return PullSkipUnchanged, tr.T(i18n.KeySyncReasonUnchanged)
	}

	if remote.LastModifiedTime == local.LastModifiedTime && remote.StepCount == local.StepCount {
		return PullSkipUnchanged, tr.T(i18n.KeySyncReasonUnchanged)
	}
	if remote.StepCount > local.StepCount {
		return PullUpdate, tr.T(i18n.KeySyncReasonRemoteSteps)
	}
	return PullSkipLocalNewer, tr.T(i18n.KeySyncReasonKeepLocal)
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
