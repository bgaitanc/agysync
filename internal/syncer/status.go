package syncer

import (
	"path/filepath"
	"sort"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// ConvBrief summarizes one conversation for status reporting.
type ConvBrief struct {
	ID               string
	Title            string
	LastModifiedTime string
	StepCount        int64
}

// StatusReport summarizes local vs repository synchronization state without mutating disk.
type StatusReport struct {
	Running             *safety.RunningProcessInfo
	RepoExists          bool
	LocalCount          int
	RepoCount           int
	OnlyLocal           []ConvBrief
	OnlyRepo            []ConvBrief
	RepoNewer           []ConvBrief
	LocalNewer          []ConvBrief
	SyncedCount         int
	PendingPruneConvs   int
	PendingPruneProjects int
	PendingPruneSkills  int
	PendingPruneFiles   int
	Customizations      *customizations.StatusResult
	UnmappedURIs        []string
}

// Status inspects local Antigravity state and the local clone of the data repository.
func (e *Engine) Status() (*StatusReport, error) {
	rep := &StatusReport{
		RepoExists: dirExists(filepath.Join(e.Cfg.RepoPath, ".git")) || dirExists(filepath.Join(e.Cfg.RepoPath, "conversations")),
	}

	if e.RunningChecker != nil {
		running, err := e.RunningChecker(e.Cfg.AntigravityDir)
		if err == nil {
			rep.Running = running
		}
	}

	e.reportProgress(i18n.KeyProgressScanLocal)
	localMap, localIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	e.reportProgress(i18n.KeyProgressScanRepo)
	remoteMap, remoteIDs, err := e.scanRepoConversations()
	if err != nil {
		return nil, err
	}
	tombs, _, err := tombstones.Load(e.Cfg.RepoPath)
	if err != nil {
		return nil, err
	}

	rep.LocalCount = len(localIDs)
	rep.RepoCount = len(remoteIDs)

	var projPlan *projects.ProjectMergePlan
	idRemap := map[string]string{}
	if rep.RepoExists {
		if plan, pErr := projects.MergeProjectsWithOptions(
			filepath.Join(e.Cfg.RepoPath, "projects"),
			filepath.Join(e.Cfg.ConfigDir, "projects"),
			e.Mapper,
			projects.MergeOptions{Pretend: true, Prune: true, Tombstones: tombs},
		); pErr == nil {
			projPlan = plan
			idRemap = plan.IDRemap
		}
	}

	seen := map[string]struct{}{}
	for _, cid := range localIDs {
		seen[cid] = struct{}{}
		loc := localMap[cid]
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
	if custStatus, err := customizations.Status(e.customizationOptions(false, false, false, tombs)); err == nil {
		rep.Customizations = custStatus
		rep.PendingPruneSkills = custStatus.PendingPruneSkills
		rep.PendingPruneFiles = custStatus.PendingPruneFiles
	}
	rep.UnmappedURIs = e.Mapper.Unmapped()
	return rep, nil
}
