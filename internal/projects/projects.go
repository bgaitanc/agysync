package projects

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

const metadataFileName = "metadata.json"

// ProjectMeta tracks modification timestamp and digest for an exported project JSON.
type ProjectMeta struct {
	Name      string    `json:"name,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	SHA256    string    `json:"sha256"`
	Machine   string    `json:"machine,omitempty"`
}

// MetadataStore holds tracked metadata inside <repo>/projects/metadata.json.
type MetadataStore struct {
	Projects map[string]ProjectMeta `json:"projects"`
}

// ProjectAction describes a new project created or planned during pull.
type ProjectAction struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	TargetPath string   `json:"target_path"`
	FolderURIs []string `json:"folder_uris,omitempty"`
}

// DedupAction describes a remote project mapped to an already-existing local project.
type DedupAction struct {
	RemoteID string   `json:"remote_id"`
	LocalID  string   `json:"local_id"`
	Name     string   `json:"name"`
	Folders  []string `json:"folders,omitempty"`
}

// ProjectRenameAction describes an existing local project whose name was updated from the repo.
type ProjectRenameAction struct {
	ID         string `json:"id"`
	OldName    string `json:"old_name"`
	NewName    string `json:"new_name"`
	TargetPath string `json:"target_path"`
}

// ProjectPruneAction describes a local project deleted (or protected) during pull --prune.
type ProjectPruneAction struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	TargetPath        string `json:"target_path"`
	SkippedLocalNewer bool   `json:"skipped_local_newer,omitempty"`
}

// ProjectMergePlan holds the outcome (or pretend plan) of merging repo projects into local config.
type ProjectMergePlan struct {
	IDRemap               map[string]string     `json:"id_remap,omitempty"` // remote project_id -> local project_id (for deduplicated projects)
	LocalNames            map[string]string     `json:"local_names,omitempty"` // project_id -> human-readable project name
	NewProjects           []ProjectAction       `json:"new_projects,omitempty"`
	Deduplicated          []DedupAction         `json:"deduplicated,omitempty"`
	RenamedProjects       []ProjectRenameAction `json:"renamed_projects,omitempty"`
	PrunedProjects        []ProjectPruneAction  `json:"pruned_projects,omitempty"`
	FilteredProjects      []ProjectAction       `json:"filtered_projects,omitempty"`
	PrunedIgnoredProjects []ProjectPruneAction  `json:"pruned_ignored_projects,omitempty"`
	CreatedFiles          []string              `json:"created_files,omitempty"`
}

// ExportOptions configures exporting local projects to the sync repository.
type ExportOptions struct {
	MachineName  string
	Prune        bool
	PruneIgnored bool
	Force        bool
	Pretend      bool
	Tombstones   *tombstones.Store
	Ignore       *ignore.Matcher
}

// ExportResult summarizes a project export pass.
type ExportResult struct {
	Exported      int      `json:"exported"`
	Filtered      int      `json:"filtered"`
	Pruned        []string `json:"pruned,omitempty"`
	PrunedIgnored []string `json:"pruned_ignored,omitempty"`
}

// MergeOptions configures merging repository projects into the local config directory.
type MergeOptions struct {
	Pretend        bool
	ForceOverwrite bool
	Prune          bool
	PruneIgnored   bool
	Tombstones     *tombstones.Store
	Ignore         *ignore.Matcher
}

// ExportProjects reads local <localProjectsDir>/*.json, normalizes folderUri entries to portable
// placeholders, strips machine-specific allow/deny permission grants, and writes them to repoProjectsDir.
func ExportProjects(localProjectsDir, repoProjectsDir string, mapper *pathmap.Mapper) (int, error) {
	res, err := ExportProjectsWithOptions(localProjectsDir, repoProjectsDir, mapper, ExportOptions{})
	if err != nil {
		return 0, err
	}
	return res.Exported, nil
}

// ExportProjectsWithOptions exports local projects, updates projects/metadata.json, prevents
// zombie resurrection of tombstoned projects, and optionally prunes deleted projects.
func ExportProjectsWithOptions(localProjectsDir, repoProjectsDir string, mapper *pathmap.Mapper, opts ExportOptions) (*ExportResult, error) {
	res := &ExportResult{}

	entries, err := os.ReadDir(localProjectsDir)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read local projects dir %q: %w", localProjectsDir, err)
		}
		if !opts.Prune && !opts.PruneIgnored {
			return res, nil
		}
		entries = nil
	}

	metaPath := filepath.Join(repoProjectsDir, metadataFileName)
	meta, origMetaBytes := loadMetadata(metaPath)

	localByID := map[string]struct{}{}
	localByFolderKey := map[string]string{}

	// Pre-compute canonical local folder keys for existing tombstones for fast lookup.
	// Skip merged tombstones (MergedInto != "") so they only match by exact project ID.
	tombFolderKeys := map[string]string{}
	if opts.Tombstones != nil {
		for tid, tomb := range opts.Tombstones.Projects {
			if tomb.MergedInto != "" {
				continue
			}
			if len(tomb.FolderURIs) > 0 {
				localURIs := translateURIsToLocal(tomb.FolderURIs, mapper)
				if k := canonicalFolderKeySet(localURIs, mapper); k != "" {
					tombFolderKeys[tid] = k
				}
			}
		}
	}

	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(localProjectsDir, ent.Name()))
		if err != nil {
			return res, err
		}
		doc, err := decodeJSONMap(raw)
		if err != nil {
			return res, fmt.Errorf("parse project %q: %w", ent.Name(), err)
		}

		id := stringField(doc, "id")
		if id == "" {
			id = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
		}
		localMTime := time.Now().UTC()
		if info, statErr := ent.Info(); statErr == nil {
			localMTime = info.ModTime().UTC()
		}

		localKey := canonicalFolderKeySet(extractFolderURIs(doc), mapper)
		localByID[id] = struct{}{}
		if localKey != "" {
			if _, exists := localByFolderKey[localKey]; !exists {
				localByFolderKey[localKey] = id
			}
		}

		// Filter out projects excluded by .agysyncignore (skip export; still tracked so prune protects them).
		if opts.Ignore != nil {
			target := buildProjectTarget(id, stringField(doc, "name"), extractFolderURIs(doc), mapper)
			if dec := opts.Ignore.MatchProject(target); dec.Action != ignore.ActionInclude {
				res.Filtered++
				continue
			}
		}

		// Zombie protection: do not re-export a tombstoned project unless locally modified newer or Force.
		if opts.Tombstones != nil && len(opts.Tombstones.Projects) > 0 {
			var matchedTombIDs []string
			var latestDeletedAt time.Time
			for tid, tomb := range opts.Tombstones.Projects {
				if tid == id || (localKey != "" && tombFolderKeys[tid] == localKey) {
					matchedTombIDs = append(matchedTombIDs, tid)
					if tomb.DeletedAt.After(latestDeletedAt) {
						latestDeletedAt = tomb.DeletedAt
					}
				}
			}
			if len(matchedTombIDs) > 0 {
				if !opts.Force && !latestDeletedAt.IsZero() && !localMTime.After(latestDeletedAt) {
					continue
				}
				if !opts.Pretend {
					for _, tid := range matchedTombIDs {
						delete(opts.Tombstones.Projects, tid)
					}
				}
			}
		}

		translateProjectURIs(doc, mapper, false)
		sanitizeMachineSpecificFields(doc)

		outBytes, err := marshalPrettyJSON(doc)
		if err != nil {
			return res, err
		}
		sum := sha256Hex(outBytes)
		dst := filepath.Join(repoProjectsDir, ent.Name())
		if existing, err := os.ReadFile(dst); err != nil || !bytes.Equal(existing, outBytes) {
			if !opts.Pretend {
				if err := os.MkdirAll(repoProjectsDir, 0o755); err != nil {
					return res, fmt.Errorf("create repo projects dir %q: %w", repoProjectsDir, err)
				}
				if err := atomicWrite(dst, outBytes); err != nil {
					return res, err
				}
				meta.Projects[id] = ProjectMeta{
					Name:      stringField(doc, "name"),
					UpdatedAt: localMTime,
					SHA256:    sum,
					Machine:   opts.MachineName,
				}
			}
			res.Exported++
		} else if !opts.Pretend {
			if _, ok := meta.Projects[id]; !ok {
				meta.Projects[id] = ProjectMeta{
					Name:      stringField(doc, "name"),
					UpdatedAt: localMTime,
					SHA256:    sum,
					Machine:   opts.MachineName,
				}
			}
		}
	}

	if opts.Prune || (opts.PruneIgnored && opts.Ignore != nil) {
		if repoEntries, err := os.ReadDir(repoProjectsDir); err == nil {
			sort.Slice(repoEntries, func(i, j int) bool { return repoEntries[i].Name() < repoEntries[j].Name() })
			now := time.Now().UTC()
			for _, ent := range repoEntries {
				if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") || isMetadataFile(ent.Name()) {
					continue
				}
				repoFile := filepath.Join(repoProjectsDir, ent.Name())
				raw, err := os.ReadFile(repoFile)
				if err != nil {
					return res, err
				}
				doc, err := decodeJSONMap(raw)
				if err != nil {
					return res, fmt.Errorf("parse repo project %q: %w", ent.Name(), err)
				}
				remoteID := stringField(doc, "id")
				if remoteID == "" {
					remoteID = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
				}
				remoteName := stringField(doc, "name")
				portableURIs := extractFolderURIs(doc)
				localURIs := translateURIsToLocal(portableURIs, mapper)
				key := canonicalFolderKeySet(localURIs, mapper)

				ignoreAct := ignore.ActionInclude
				if opts.Ignore != nil {
					target := buildProjectTarget(remoteID, remoteName, append(append([]string(nil), portableURIs...), localURIs...), mapper)
					ignoreAct = opts.Ignore.MatchProject(target).Action
				}

				// push --prune-ignored removes ONLY repo snapshots of [ignore] items (never out_of_scope),
				// without touching local files or creating tombstones.
				if opts.PruneIgnored && ignoreAct == ignore.ActionIgnore {
					res.PrunedIgnored = append(res.PrunedIgnored, remoteID)
					if !opts.Pretend {
						if err := os.Remove(repoFile); err != nil && !os.IsNotExist(err) {
							return res, fmt.Errorf("remove ignored repo project %q: %w", repoFile, err)
						}
						delete(meta.Projects, remoteID)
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

				_, hasByID := localByID[remoteID]
				_, hasByFolder := localByFolderKey[key]
				if hasByID || (key != "" && hasByFolder) {
					continue
				}

				res.Pruned = append(res.Pruned, remoteID)
				if !opts.Pretend {
					if opts.Tombstones != nil {
						opts.Tombstones.Projects[remoteID] = tombstones.ProjectEntry{
							DeletedAt:  now,
							Machine:    opts.MachineName,
							Name:       remoteName,
							FolderURIs: portableURIs,
						}
					}
					if err := os.Remove(repoFile); err != nil && !os.IsNotExist(err) {
						return res, fmt.Errorf("remove pruned repo project %q: %w", repoFile, err)
					}
					delete(meta.Projects, remoteID)
				}
			}
		} else if !os.IsNotExist(err) {
			return res, fmt.Errorf("read repo projects dir %q: %w", repoProjectsDir, err)
		}
	}

	if !opts.Pretend && (len(meta.Projects) > 0 || len(origMetaBytes) > 0) {
		newMetaBytes, err := marshalMetadata(meta)
		if err != nil {
			return res, err
		}
		if !bytes.Equal(origMetaBytes, newMetaBytes) {
			if err := os.MkdirAll(repoProjectsDir, 0o755); err != nil {
				return res, fmt.Errorf("create repo projects dir %q: %w", repoProjectsDir, err)
			}
			if err := atomicWrite(metaPath, newMetaBytes); err != nil {
				return res, err
			}
		}
	}

	return res, nil
}

// MergeProjects compares projects stored in repoProjectsDir against localProjectsDir.
// Projects whose translated folderUri set matches an existing local project are deduplicated via IDRemap.
func MergeProjects(repoProjectsDir, localProjectsDir string, mapper *pathmap.Mapper, pretend bool) (*ProjectMergePlan, error) {
	return MergeProjectsWithOptions(repoProjectsDir, localProjectsDir, mapper, MergeOptions{Pretend: pretend})
}

// MergeProjectsWithOptions merges repository projects into localProjectsDir, syncing renames
// on existing/deduplicated projects and optionally pruning tombstoned projects.
func MergeProjectsWithOptions(repoProjectsDir, localProjectsDir string, mapper *pathmap.Mapper, opts MergeOptions) (*ProjectMergePlan, error) {
	plan := &ProjectMergePlan{
		IDRemap:    map[string]string{},
		LocalNames: map[string]string{},
	}

	localByID := map[string]map[string]any{}
	localFilePathByID := map[string]string{}
	localModTimeByID := map[string]time.Time{}
	localFolderKeyByID := map[string]string{}
	localByFolderKey := map[string]string{}

	isMergedTombstone := func(id string) bool {
		if opts.Tombstones == nil {
			return false
		}
		tomb, ok := opts.Tombstones.Projects[id]
		return ok && tomb.MergedInto != ""
	}

	if entries, err := os.ReadDir(localProjectsDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
				continue
			}
			fullPath := filepath.Join(localProjectsDir, ent.Name())
			raw, err := os.ReadFile(fullPath)
			if err != nil {
				continue
			}
			doc, err := decodeJSONMap(raw)
			if err != nil {
				continue
			}
			id := stringField(doc, "id")
			if id == "" {
				id = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
			}
			localByID[id] = doc
			localFilePathByID[id] = fullPath
			if info, statErr := ent.Info(); statErr == nil {
				localModTimeByID[id] = info.ModTime().UTC()
			}
			if name := stringField(doc, "name"); name != "" {
				plan.LocalNames[id] = name
			}
			key := canonicalFolderKeySet(extractFolderURIs(doc), mapper)
			if key != "" {
				localFolderKeyByID[id] = key
				if !isMergedTombstone(id) {
					if _, exists := localByFolderKey[key]; !exists {
						localByFolderKey[key] = id
					}
				}
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read local projects dir %q: %w", localProjectsDir, err)
	}

	meta, _ := loadMetadata(filepath.Join(repoProjectsDir, metadataFileName))

	renameIndexByID := map[string]int{}
	maybeRenameLocalProject := func(targetID, remoteName string, remoteUpdatedAt time.Time) error {
		if remoteName == "" {
			return nil
		}
		localDoc, ok := localByID[targetID]
		if !ok {
			return nil
		}
		localName := stringField(localDoc, "name")
		if remoteName == localName {
			return nil
		}
		localMTime := localModTimeByID[targetID]
		if !opts.ForceOverwrite && (remoteUpdatedAt.IsZero() || !remoteUpdatedAt.After(localMTime)) {
			return nil
		}

		localDoc["name"] = remoteName
		plan.LocalNames[targetID] = remoteName
		if !remoteUpdatedAt.IsZero() {
			localModTimeByID[targetID] = remoteUpdatedAt
		}
		targetPath := localFilePathByID[targetID]
		if idx, exists := renameIndexByID[targetID]; exists {
			plan.RenamedProjects[idx].NewName = remoteName
		} else {
			renameIndexByID[targetID] = len(plan.RenamedProjects)
			plan.RenamedProjects = append(plan.RenamedProjects, ProjectRenameAction{
				ID:         targetID,
				OldName:    localName,
				NewName:    remoteName,
				TargetPath: targetPath,
			})
		}
		if !opts.Pretend {
			outBytes, err := marshalPrettyJSON(localDoc)
			if err != nil {
				return err
			}
			if err := atomicWrite(targetPath, outBytes); err != nil {
				return err
			}
			if !remoteUpdatedAt.IsZero() {
				_ = os.Chtimes(targetPath, remoteUpdatedAt, remoteUpdatedAt)
			}
		}
		return nil
	}

	repoActiveIDs := map[string]bool{}
	repoActiveFolderKeys := map[string]bool{}

	repoEntries, err := os.ReadDir(repoProjectsDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read repo projects dir %q: %w", repoProjectsDir, err)
	}
	if err == nil {
		sort.Slice(repoEntries, func(i, j int) bool { return repoEntries[i].Name() < repoEntries[j].Name() })
		for _, ent := range repoEntries {
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") || isMetadataFile(ent.Name()) {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(repoProjectsDir, ent.Name()))
			if err != nil {
				return nil, err
			}
			doc, err := decodeJSONMap(raw)
			if err != nil {
				return nil, fmt.Errorf("parse repo project %q: %w", ent.Name(), err)
			}

			remoteID := stringField(doc, "id")
			if remoteID == "" {
				remoteID = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
			}
			name := stringField(doc, "name")
			if _, has := plan.LocalNames[remoteID]; !has && name != "" {
				plan.LocalNames[remoteID] = name
			}
			var remoteUpdatedAt time.Time
			if pm, ok := meta.Projects[remoteID]; ok && !pm.UpdatedAt.IsZero() {
				remoteUpdatedAt = pm.UpdatedAt
			}

			portableURIs := extractFolderURIs(doc)
			translateProjectURIs(doc, mapper, true)
			localURIs := extractFolderURIs(doc)
			key := canonicalFolderKeySet(localURIs, mapper)

			if opts.Ignore != nil {
				target := buildProjectTarget(remoteID, name, append(append([]string(nil), portableURIs...), localURIs...), mapper)
				if dec := opts.Ignore.MatchProject(target); dec.Action != ignore.ActionInclude {
					plan.FilteredProjects = append(plan.FilteredProjects, ProjectAction{
						ID:         remoteID,
						Name:       name,
						TargetPath: filepath.Join(localProjectsDir, ent.Name()),
						FolderURIs: localURIs,
					})
					continue
				}
			}

			repoActiveIDs[remoteID] = true
			if key != "" {
				repoActiveFolderKeys[key] = true
			}

			// 1. Exact ID already exists locally: preserve local settings/grants, sync rename if newer.
			if _, exists := localByID[remoteID]; exists {
				if err := maybeRenameLocalProject(remoteID, name, remoteUpdatedAt); err != nil {
					return nil, err
				}
				continue
			}

			// 2. Folder set matches an existing local project under a different ID: deduplicate & sync rename.
			if key != "" {
				if existingLocalID, found := localByFolderKey[key]; found {
					plan.IDRemap[remoteID] = existingLocalID
					plan.Deduplicated = append(plan.Deduplicated, DedupAction{
						RemoteID: remoteID,
						LocalID:  existingLocalID,
						Name:     name,
						Folders:  localURIs,
					})
					if err := maybeRenameLocalProject(existingLocalID, name, remoteUpdatedAt); err != nil {
						return nil, err
					}
					continue
				}
			}

			// 3. Brand new project for this machine.
			targetPath := filepath.Join(localProjectsDir, ent.Name())
			plan.NewProjects = append(plan.NewProjects, ProjectAction{
				ID:         remoteID,
				Name:       name,
				TargetPath: targetPath,
				FolderURIs: localURIs,
			})
			if !opts.Pretend {
				outBytes, err := marshalPrettyJSON(doc)
				if err != nil {
					return nil, err
				}
				if err := os.MkdirAll(localProjectsDir, 0o755); err != nil {
					return nil, err
				}
				if err := atomicWrite(targetPath, outBytes); err != nil {
					return nil, err
				}
				if !remoteUpdatedAt.IsZero() {
					_ = os.Chtimes(targetPath, remoteUpdatedAt, remoteUpdatedAt)
				}
				plan.CreatedFiles = append(plan.CreatedFiles, targetPath)
				localByID[remoteID] = doc
				localFilePathByID[remoteID] = targetPath
				if !remoteUpdatedAt.IsZero() {
					localModTimeByID[remoteID] = remoteUpdatedAt
				}
				if key != "" {
					localFolderKeyByID[remoteID] = key
					localByFolderKey[key] = remoteID
				}
			}
		}
	}

	if opts.Prune && opts.Tombstones != nil && len(opts.Tombstones.Projects) > 0 {
		tombIDs := make([]string, 0, len(opts.Tombstones.Projects))
		for id := range opts.Tombstones.Projects {
			tombIDs = append(tombIDs, id)
		}
		sort.Strings(tombIDs)

		handledLocalIDs := map[string]bool{}
		for _, tombID := range tombIDs {
			tomb := opts.Tombstones.Projects[tombID]
			var matched []string
			if _, ok := localByID[tombID]; ok && !repoActiveIDs[tombID] {
				matched = append(matched, tombID)
			}
			if tomb.MergedInto == "" && len(tomb.FolderURIs) > 0 {
				tombKey := canonicalFolderKeySet(translateURIsToLocal(tomb.FolderURIs, mapper), mapper)
				if tombKey != "" && !repoActiveFolderKeys[tombKey] {
					localIDs := make([]string, 0, len(localByID))
					for lid := range localByID {
						localIDs = append(localIDs, lid)
					}
					sort.Strings(localIDs)
					for _, lid := range localIDs {
						if lid == tombID || repoActiveIDs[lid] {
							continue
						}
						if localFolderKeyByID[lid] == tombKey {
							matched = append(matched, lid)
						}
					}
				}
			}

			for _, localID := range matched {
				if handledLocalIDs[localID] {
					continue
				}
				handledLocalIDs[localID] = true

				localDoc := localByID[localID]
				localName := stringField(localDoc, "name")
				localPath := localFilePathByID[localID]
				localMTime := localModTimeByID[localID]

				if !opts.ForceOverwrite && !tomb.DeletedAt.IsZero() && localMTime.After(tomb.DeletedAt) {
					plan.PrunedProjects = append(plan.PrunedProjects, ProjectPruneAction{
						ID:                localID,
						Name:              localName,
						TargetPath:        localPath,
						SkippedLocalNewer: true,
					})
					continue
				}

				plan.PrunedProjects = append(plan.PrunedProjects, ProjectPruneAction{
					ID:         localID,
					Name:       localName,
					TargetPath: localPath,
				})
				if !opts.Pretend {
					if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove pruned local project %q: %w", localPath, err)
					}
					delete(localByID, localID)
					delete(localFilePathByID, localID)
					delete(localModTimeByID, localID)
					delete(localFolderKeyByID, localID)
					delete(plan.LocalNames, localID)
				}
			}
		}
	}

	if opts.PruneIgnored && opts.Ignore != nil {
		localIDs := make([]string, 0, len(localByID))
		for lid := range localByID {
			localIDs = append(localIDs, lid)
		}
		sort.Strings(localIDs)
		for _, lid := range localIDs {
			localDoc := localByID[lid]
			localName := stringField(localDoc, "name")
			localPath := localFilePathByID[lid]
			localURIs := extractFolderURIs(localDoc)
			target := buildProjectTarget(lid, localName, localURIs, mapper)
			// pull --prune-ignored removes ONLY out_of_scope local copies (never [ignore] items).
			if opts.Ignore.MatchProject(target).Action != ignore.ActionOutOfScope {
				continue
			}
			plan.PrunedIgnoredProjects = append(plan.PrunedIgnoredProjects, ProjectPruneAction{
				ID:         lid,
				Name:       localName,
				TargetPath: localPath,
			})
			if !opts.Pretend {
				if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
					return nil, fmt.Errorf("remove out-of-scope local project %q: %w", localPath, err)
				}
				delete(localByID, lid)
				delete(localFilePathByID, lid)
				delete(localModTimeByID, lid)
				delete(localFolderKeyByID, lid)
				delete(plan.LocalNames, lid)
			}
		}
	}

	return plan, nil
}

// LocalProjectInfo describes a project JSON stored in the local Antigravity config directory.
type LocalProjectInfo struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	FilePath     string    `json:"file_path"`
	FolderURIs   []string  `json:"folder_uris,omitempty"`
	CanonicalKey string    `json:"canonical_key,omitempty"`
	ModTime      time.Time `json:"mod_time"`
}

// ListLocalProjects reads all local project JSON files from localProjectsDir, sorted by name then ID.
func ListLocalProjects(localProjectsDir string, mapper *pathmap.Mapper) ([]LocalProjectInfo, error) {
	entries, err := os.ReadDir(localProjectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read local projects dir %q: %w", localProjectsDir, err)
	}

	var out []LocalProjectInfo
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") || isMetadataFile(ent.Name()) {
			continue
		}
		fullPath := filepath.Join(localProjectsDir, ent.Name())
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return nil, fmt.Errorf("read project %q: %w", fullPath, err)
		}
		doc, err := decodeJSONMap(raw)
		if err != nil {
			return nil, fmt.Errorf("parse project %q: %w", ent.Name(), err)
		}
		id := stringField(doc, "id")
		if id == "" {
			id = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
		}
		uris := extractFolderURIs(doc)
		var modTime time.Time
		if info, statErr := ent.Info(); statErr == nil {
			modTime = info.ModTime().UTC()
		}
		out = append(out, LocalProjectInfo{
			ID:           id,
			Name:         stringField(doc, "name"),
			FilePath:     fullPath,
			FolderURIs:   uris,
			CanonicalKey: canonicalFolderKeySet(uris, mapper),
			ModTime:      modTime,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		ni := strings.ToLower(out[i].Name)
		nj := strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// RenameLocalProject updates only the "name" field of a local project JSON file, preserving
// permissionGrants, projectResources, settings, and other fields.
func RenameLocalProject(targetPath, newName string, now time.Time) (oldName string, changed bool, err error) {
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return "", false, fmt.Errorf("read project %q: %w", targetPath, err)
	}
	doc, err := decodeJSONMap(raw)
	if err != nil {
		return "", false, fmt.Errorf("parse project %q: %w", targetPath, err)
	}
	oldName = stringField(doc, "name")
	if oldName == newName {
		return oldName, false, nil
	}
	doc["name"] = newName
	outBytes, err := marshalPrettyJSON(doc)
	if err != nil {
		return oldName, false, err
	}
	if err := atomicWrite(targetPath, outBytes); err != nil {
		return oldName, false, err
	}
	if !now.IsZero() {
		_ = os.Chtimes(targetPath, now, now)
	}
	return oldName, true, nil
}

// RemoveRepoProject deletes a project JSON matching projectID from repoProjectsDir and removes
// its entry from projects/metadata.json.
func RemoveRepoProject(repoProjectsDir, projectID string) (removed bool, err error) {
	entries, err := os.ReadDir(repoProjectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read repo projects dir %q: %w", repoProjectsDir, err)
	}

	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") || isMetadataFile(ent.Name()) {
			continue
		}
		fullPath := filepath.Join(repoProjectsDir, ent.Name())
		stem := strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
		match := stem == projectID
		if !match {
			raw, readErr := os.ReadFile(fullPath)
			if readErr != nil {
				continue
			}
			doc, parseErr := decodeJSONMap(raw)
			if parseErr != nil {
				continue
			}
			if stringField(doc, "id") == projectID {
				match = true
			}
		}
		if match {
			if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
				return removed, fmt.Errorf("remove repo project %q: %w", fullPath, err)
			}
			removed = true
		}
	}

	metaPath := filepath.Join(repoProjectsDir, metadataFileName)
	meta, origMetaBytes := loadMetadata(metaPath)
	if _, ok := meta.Projects[projectID]; ok {
		delete(meta.Projects, projectID)
		removed = true
		newMetaBytes, err := marshalMetadata(meta)
		if err != nil {
			return removed, err
		}
		if !bytes.Equal(origMetaBytes, newMetaBytes) {
			if err := atomicWrite(metaPath, newMetaBytes); err != nil {
				return removed, err
			}
		}
	}
	return removed, nil
}

// ListRepoProjects reads all project JSON files from repoProjectsDir (skipping metadata.json),
// preserving both portable and mapper-translated local URIs for ignore matching.
func ListRepoProjects(repoProjectsDir string, mapper *pathmap.Mapper) ([]LocalProjectInfo, error) {
	entries, err := os.ReadDir(repoProjectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read repo projects dir %q: %w", repoProjectsDir, err)
	}

	var out []LocalProjectInfo
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") || isMetadataFile(ent.Name()) {
			continue
		}
		fullPath := filepath.Join(repoProjectsDir, ent.Name())
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		doc, err := decodeJSONMap(raw)
		if err != nil {
			continue
		}
		id := stringField(doc, "id")
		if id == "" {
			id = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
		}
		portableURIs := extractFolderURIs(doc)
		localURIs := translateURIsToLocal(portableURIs, mapper)
		combined := append([]string(nil), portableURIs...)
		combined = append(combined, localURIs...)
		out = append(out, LocalProjectInfo{
			ID:           id,
			Name:         stringField(doc, "name"),
			FilePath:     fullPath,
			FolderURIs:   combined,
			CanonicalKey: canonicalFolderKeySet(localURIs, mapper),
		})
	}
	return out, nil
}

func buildProjectTarget(id, name string, uris []string, mapper *pathmap.Mapper) ignore.ProjectTarget {
	all := make([]string, 0, len(uris)*2)
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		all = append(all, u)
	}
	for _, u := range uris {
		add(u)
		if mapper != nil {
			if port, changed := mapper.ToPortable(u); changed {
				add(port)
			}
			if loc, changed := mapper.ToLocal(u); changed {
				add(loc)
			}
		}
	}
	return ignore.ProjectTarget{
		ID:           id,
		Name:         name,
		URIs:         all,
		CanonicalKey: canonicalFolderKeySet(uris, mapper),
	}
}

// LocalProjectNames reads all project IDs -> names from a local projects dir.
func LocalProjectNames(localProjectsDir string) map[string]string {
	out := map[string]string{}
	entries, err := os.ReadDir(localProjectsDir)
	if err != nil {
		return out
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(localProjectsDir, ent.Name()))
		if err != nil {
			continue
		}
		doc, err := decodeJSONMap(raw)
		if err != nil {
			continue
		}
		id := stringField(doc, "id")
		name := stringField(doc, "name")
		if id != "" && name != "" {
			out[id] = name
		}
	}
	return out
}

func isMetadataFile(name string) bool {
	return strings.EqualFold(name, metadataFileName)
}

func loadMetadata(path string) (MetadataStore, []byte) {
	meta := MetadataStore{Projects: map[string]ProjectMeta{}}
	raw, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(raw, &meta)
		if meta.Projects == nil {
			meta.Projects = map[string]ProjectMeta{}
		}
	}
	return meta, raw
}

func marshalMetadata(meta MetadataStore) ([]byte, error) {
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func translateURIsToLocal(uris []string, mapper *pathmap.Mapper) []string {
	if len(uris) == 0 {
		return nil
	}
	out := make([]string, len(uris))
	for i, u := range uris {
		if mapper != nil {
			if loc, changed := mapper.ToLocal(u); changed {
				out[i] = loc
				continue
			}
		}
		out[i] = u
	}
	return out
}

func decodeJSONMap(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func marshalPrettyJSON(doc map[string]any) ([]byte, error) {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func visitProjectResourceURIs(doc map[string]any, fn func(uri string) (string, bool)) {
	pr, ok := doc["projectResources"].(map[string]any)
	if !ok {
		return
	}
	resList, ok := pr["resources"].([]any)
	if !ok {
		return
	}
	for _, item := range resList {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if uri, ok := m["folderUri"].(string); ok && uri != "" {
			if fn != nil {
				if updated, changed := fn(uri); changed {
					m["folderUri"] = updated
				}
			}
		}
		// Also handle nested wrappers such as {"gitFolder": {"folderUri": "..."}} deterministically.
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sub, ok := m[k].(map[string]any)
			if !ok {
				continue
			}
			if uri, ok := sub["folderUri"].(string); ok && uri != "" {
				if fn != nil {
					if updated, changed := fn(uri); changed {
						sub["folderUri"] = updated
					}
				}
			}
		}
	}
}

func translateProjectURIs(doc map[string]any, mapper *pathmap.Mapper, toLocal bool) {
	if mapper == nil {
		return
	}
	visitProjectResourceURIs(doc, func(uri string) (string, bool) {
		if toLocal {
			return mapper.ToLocal(uri)
		}
		return mapper.ToPortable(uri)
	})
}

func sanitizeMachineSpecificFields(doc map[string]any) {
	pg, ok := doc["permissionGrants"].(map[string]any)
	if !ok {
		return
	}
	// Preserve v2Migrated flag while omitting machine-local file/command allowlists.
	clean := map[string]any{}
	if v2, exists := pg["v2Migrated"]; exists {
		clean["v2Migrated"] = v2
	}
	doc["permissionGrants"] = clean
}

func extractFolderURIs(doc map[string]any) []string {
	var uris []string
	visitProjectResourceURIs(doc, func(uri string) (string, bool) {
		uris = append(uris, uri)
		return "", false
	})
	return uris
}

func canonicalFolderKeySet(uris []string, mapper *pathmap.Mapper) string {
	if len(uris) == 0 {
		return ""
	}
	keys := make([]string, 0, len(uris))
	for _, u := range uris {
		if mapper != nil {
			keys = append(keys, mapper.CanonicalFolderKey(u))
		} else {
			keys = append(keys, u)
		}
	}
	sort.Strings(keys)
	return strings.Join(keys, "|")
}

func stringField(doc map[string]any, k string) string {
	v, _ := doc[k].(string)
	return v
}

func atomicWrite(dst string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".agysync-proj-*")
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
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
