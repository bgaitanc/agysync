package syncer

import (
	"context"
	"path/filepath"
	"sort"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// ConvBrief summarizes one conversation for status reporting and UI listings.
type ConvBrief struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	LastModifiedTime string `json:"last_modified_time"`
	StepCount        int64  `json:"step_count"`
	ProjectID        string `json:"project_id,omitempty"`
	ProjectName      string `json:"project_name,omitempty"`
}

// StatusOptions configures a read-only status inspection.
type StatusOptions struct {
	NoIgnore bool `json:"no_ignore,omitempty"`
}

// StatusReport summarizes local vs repository synchronization state without mutating disk.
type StatusReport struct {
	Running              *safety.RunningProcessInfo   `json:"running,omitempty"`
	RepoExists           bool                         `json:"repo_exists"`
	RepoIgnoreExists     bool                         `json:"repo_ignore_exists"`
	LocalIgnoreExists    bool                         `json:"local_ignore_exists"`
	LocalCount           int                          `json:"local_count"`
	RepoCount            int                          `json:"repo_count"`
	OnlyLocal            []ConvBrief                  `json:"only_local,omitempty"`
	OnlyRepo             []ConvBrief                  `json:"only_repo,omitempty"`
	RepoNewer            []ConvBrief                  `json:"repo_newer,omitempty"`
	LocalNewer           []ConvBrief                  `json:"local_newer,omitempty"`
	SyncedCount          int                          `json:"synced_count"`
	FilteredConvs        int                          `json:"filtered_convs"`
	FilteredProjects     int                          `json:"filtered_projects"`
	FilteredSkills       int                          `json:"filtered_skills"`
	FilteredFiles        int                          `json:"filtered_files"`
	StaleIgnoredConvs    int                          `json:"stale_ignored_convs"`
	StaleIgnoredProjects int                          `json:"stale_ignored_projects"`
	StaleIgnoredCust     int                          `json:"stale_ignored_cust"`
	PendingPruneConvs    int                          `json:"pending_prune_convs"`
	PendingPruneProjects int                          `json:"pending_prune_projects"`
	PendingPruneSkills   int                          `json:"pending_prune_skills"`
	PendingPruneFiles    int                          `json:"pending_prune_files"`
	Customizations       *customizations.StatusResult `json:"customizations,omitempty"`
	UnmappedURIs         []string                     `json:"unmapped_uris,omitempty"`
}

// StaleIgnoredTotal returns the total count of [ignore] items that still have snapshots in the repo.
func (r *StatusReport) StaleIgnoredTotal() int {
	if r == nil {
		return 0
	}
	return r.StaleIgnoredConvs + r.StaleIgnoredProjects + r.StaleIgnoredCust
}

// Status inspects local Antigravity state and the local clone of the data repository.
func (e *Engine) Status() (*StatusReport, error) {
	return e.StatusContext(context.Background(), StatusOptions{})
}

// StatusWithOptions inspects local Antigravity state and the local clone of the data repository.
func (e *Engine) StatusWithOptions(opts StatusOptions) (*StatusReport, error) {
	return e.StatusContext(context.Background(), opts)
}

// StatusContext is the context-aware variant of StatusWithOptions.
func (e *Engine) StatusContext(ctx context.Context, opts StatusOptions) (*StatusReport, error) {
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

	rep := &StatusReport{
		RepoExists:        dirExists(filepath.Join(e.Cfg.RepoPath, ".git")) || dirExists(filepath.Join(e.Cfg.RepoPath, "conversations")),
		RepoIgnoreExists:  fileExists(e.RepoIgnorePath()),
		LocalIgnoreExists: e.LocalIgnorePath != "" && fileExists(e.LocalIgnorePath),
	}

	if e.RunningChecker != nil {
		running, err := e.RunningChecker(e.Cfg.AntigravityDir)
		if err == nil {
			rep.Running = running
		}
	}

	e.reportProgress(i18n.KeyProgressScanLocal)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	localMap, localIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	e.reportProgress(i18n.KeyProgressScanRepo)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	remoteMap, remoteIDs, err := e.scanRepoConversations()
	if err != nil {
		return nil, err
	}
	tombs, _, err := tombstones.Load(e.Cfg.RepoPath)
	if err != nil {
		return nil, err
	}
	projIdx := e.buildProjectIndex()

	rep.LocalCount = len(localIDs)
	rep.RepoCount = len(remoteIDs)

	var projPlan *projects.ProjectMergePlan
	idRemap := map[string]string{}
	if rep.RepoExists {
		if plan, pErr := projects.MergeProjectsWithOptions(
			filepath.Join(e.Cfg.RepoPath, "projects"),
			filepath.Join(e.Cfg.ConfigDir, "projects"),
			e.Mapper,
			projects.MergeOptions{Pretend: true, Prune: true, Tombstones: tombs, Ignore: matcher},
		); pErr == nil {
			projPlan = plan
			idRemap = plan.IDRemap
			rep.FilteredProjects = len(plan.FilteredProjects)
		}
		if matcher.HasRules() {
			if repoProjs, rErr := projects.ListRepoProjects(filepath.Join(e.Cfg.RepoPath, "projects"), e.Mapper); rErr == nil {
				for _, p := range repoProjs {
					if matcher.MatchProject(ignore.ProjectTarget{ID: p.ID, Name: p.Name, URIs: e.expandURIs(p.FolderURIs), CanonicalKey: p.CanonicalKey}).Action == ignore.ActionIgnore {
						rep.StaleIgnoredProjects++
					}
				}
			}
		}
	}

	seen := map[string]struct{}{}
	for _, cid := range localIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		seen[cid] = struct{}{}
		loc := localMap[cid]
		if act := matcher.MatchConversation(e.convTargetFromSummary(cid, loc), projIdx).Action; act != ignore.ActionInclude {
			rep.FilteredConvs++
			if _, inRepo := remoteMap[cid]; inRepo && act == ignore.ActionIgnore {
				rep.StaleIgnoredConvs++
			}
			continue
		}
		for _, u := range loc.WorkspaceURIs {
			e.Mapper.ToPortable(u)
		}

		rc, inRepo := remoteMap[cid]
		if !inRepo {
			rep.OnlyLocal = append(rep.OnlyLocal, ConvBrief{
				ID:               cid,
				Title:            loc.Title,
				LastModifiedTime: loc.LastModifiedTime,
				StepCount:        loc.StepCount,
			})
			continue
		}

		locT, locErr := store.ParseTimestamp(loc.LastModifiedTime)
		remT, remErr := store.ParseTimestamp(rc.summary.LastModifiedTime)
		if locErr == nil && remErr == nil {
			if remT.After(locT) {
				rep.RepoNewer = append(rep.RepoNewer, ConvBrief{ID: cid, Title: rc.summary.Title, LastModifiedTime: rc.summary.LastModifiedTime, StepCount: rc.summary.StepCount})
				continue
			}
			if locT.After(remT) {
				rep.LocalNewer = append(rep.LocalNewer, ConvBrief{ID: cid, Title: loc.Title, LastModifiedTime: loc.LastModifiedTime, StepCount: loc.StepCount})
				continue
			}
		}
		if loc.StepCount > rc.summary.StepCount {
			rep.LocalNewer = append(rep.LocalNewer, ConvBrief{ID: cid, Title: loc.Title, LastModifiedTime: loc.LastModifiedTime, StepCount: loc.StepCount})
		} else if rc.summary.StepCount > loc.StepCount {
			rep.RepoNewer = append(rep.RepoNewer, ConvBrief{ID: cid, Title: rc.summary.Title, LastModifiedTime: rc.summary.LastModifiedTime, StepCount: rc.summary.StepCount})
		} else {
			localAnnPath := filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt")
			action, _, diff := classifyMetadataDiff(rc.summary, loc, localAnnPath, rc.annPath, idRemap, tombs, e.tr())
			if diff {
				if action == PullSkipLocalNewer {
					rep.LocalNewer = append(rep.LocalNewer, ConvBrief{ID: cid, Title: loc.Title, LastModifiedTime: loc.LastModifiedTime, StepCount: loc.StepCount})
				} else {
					rep.RepoNewer = append(rep.RepoNewer, ConvBrief{ID: cid, Title: rc.summary.Title, LastModifiedTime: rc.summary.LastModifiedTime, StepCount: rc.summary.StepCount})
				}
			} else {
				rep.SyncedCount++
			}
		}
	}

	for _, cid := range remoteIDs {
		if _, ok := seen[cid]; ok {
			continue
		}
		rc := remoteMap[cid]
		if act := matcher.MatchConversation(e.convTargetFromSummary(cid, rc.summary), projIdx).Action; act != ignore.ActionInclude {
			rep.FilteredConvs++
			if act == ignore.ActionIgnore {
				rep.StaleIgnoredConvs++
			}
			continue
		}
		for _, u := range rc.summary.WorkspaceURIs {
			e.Mapper.ToLocal(u)
		}
		rep.OnlyRepo = append(rep.OnlyRepo, ConvBrief{
			ID:               cid,
			Title:            rc.summary.Title,
			LastModifiedTime: rc.summary.LastModifiedTime,
			StepCount:        rc.summary.StepCount,
		})
	}

	if tombs != nil {
		for cid, tomb := range tombs.Conversations {
			if !tombstones.IsSafeSingleSegment(cid) {
				continue
			}
			if _, inRepo := remoteMap[cid]; inRepo {
				continue
			}
			loc, hasLoc := localMap[cid]
			if hasLoc && matcher.MatchConversation(e.convTargetFromSummary(cid, loc), projIdx).Action != ignore.ActionInclude {
				continue
			}
			existsLocally := hasLoc ||
				fileExists(filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt")) ||
				dirExists(filepath.Join(e.Cfg.AntigravityDir, "brain", cid))
			if !existsLocally {
				continue
			}
			if hasLoc {
				locT, locErr := store.ParseTimestamp(loc.LastModifiedTime)
				if locErr == nil && !tomb.DeletedAt.IsZero() && locT.After(tomb.DeletedAt) {
					continue
				}
			}
			rep.PendingPruneConvs++
		}

		if projPlan != nil {
			for _, p := range projPlan.PrunedProjects {
				if !p.SkippedLocalNewer {
					rep.PendingPruneProjects++
				}
			}
		}
	}

	sort.Slice(rep.OnlyLocal, func(i, j int) bool { return rep.OnlyLocal[i].ID < rep.OnlyLocal[j].ID })
	sort.Slice(rep.OnlyRepo, func(i, j int) bool { return rep.OnlyRepo[i].ID < rep.OnlyRepo[j].ID })
	e.reportProgress(i18n.KeyProgressStatusCustomizations)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if custStatus, err := customizations.Status(e.customizationOptions(false, false, false, false, matcher, tombs)); err == nil {
		rep.Customizations = custStatus
		rep.PendingPruneSkills = custStatus.PendingPruneSkills
		rep.PendingPruneFiles = custStatus.PendingPruneFiles
		rep.FilteredSkills = custStatus.FilteredSkills
		rep.FilteredFiles = custStatus.FilteredFiles
		rep.StaleIgnoredCust = custStatus.StaleIgnoredInRepo
	}
	rep.UnmappedURIs = e.Mapper.Unmapped()
	return rep, nil
}
