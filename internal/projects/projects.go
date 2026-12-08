package projects

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bgaitanc/agysync/internal/pathmap"
)

// ProjectAction describes a new project created or planned during pull.
type ProjectAction struct {
	ID         string
	Name       string
	TargetPath string
	FolderURIs []string
}

// DedupAction describes a remote project mapped to an already-existing local project.
type DedupAction struct {
	RemoteID string
	LocalID  string
	Name     string
	Folders  []string
}

// ProjectMergePlan holds the outcome (or dry-run plan) of merging repo projects into local config.
type ProjectMergePlan struct {
	IDRemap      map[string]string // remote project_id -> local project_id (for deduplicated projects)
	LocalNames   map[string]string // project_id -> human-readable project name
	NewProjects  []ProjectAction
	Deduplicated []DedupAction
	CreatedFiles []string
}

// ExportProjects reads local <localProjectsDir>/*.json, normalizes folderUri entries to portable
// placeholders, strips machine-specific allow/deny permission grants, and writes them to repoProjectsDir.
func ExportProjects(localProjectsDir, repoProjectsDir string, mapper *pathmap.Mapper) (int, error) {
	entries, err := os.ReadDir(localProjectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("read local projects dir %q: %w", localProjectsDir, err)
	}
	if err := os.MkdirAll(repoProjectsDir, 0o755); err != nil {
		return 0, fmt.Errorf("create repo projects dir %q: %w", repoProjectsDir, err)
	}

	exported := 0
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(localProjectsDir, ent.Name()))
		if err != nil {
			return exported, err
		}
		doc, err := decodeJSONMap(raw)
		if err != nil {
			return exported, fmt.Errorf("parse project %q: %w", ent.Name(), err)
		}

		translateProjectURIs(doc, mapper, false)
		sanitizeMachineSpecificFields(doc)

		outBytes, err := marshalPrettyJSON(doc)
		if err != nil {
			return exported, err
		}
		dst := filepath.Join(repoProjectsDir, ent.Name())
		if existing, err := os.ReadFile(dst); err != nil || !bytes.Equal(existing, outBytes) {
			if err := atomicWrite(dst, outBytes); err != nil {
				return exported, err
			}
			exported++
		}
	}
	return exported, nil
}

// MergeProjects compares projects stored in repoProjectsDir against localProjectsDir.
// Projects whose translated folderUri set matches an existing local project are deduplicated via IDRemap.
func MergeProjects(repoProjectsDir, localProjectsDir string, mapper *pathmap.Mapper, dryRun bool) (*ProjectMergePlan, error) {
	plan := &ProjectMergePlan{
		IDRemap:    map[string]string{},
		LocalNames: map[string]string{},
	}

	localByID := map[string]map[string]any{}
	localByFolderKey := map[string]string{}

	if entries, err := os.ReadDir(localProjectsDir); err == nil {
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
			if id == "" {
				id = strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
			}
			localByID[id] = doc
			if name := stringField(doc, "name"); name != "" {
				plan.LocalNames[id] = name
			}
			key := canonicalFolderKeySet(extractFolderURIs(doc), mapper)
			if key != "" {
				if _, exists := localByFolderKey[key]; !exists {
					localByFolderKey[key] = id
				}
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read local projects dir %q: %w", localProjectsDir, err)
	}

	repoEntries, err := os.ReadDir(repoProjectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return plan, nil
		}
		return nil, fmt.Errorf("read repo projects dir %q: %w", repoProjectsDir, err)
	}

	for _, ent := range repoEntries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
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

		translateProjectURIs(doc, mapper, true)
		localURIs := extractFolderURIs(doc)
		key := canonicalFolderKeySet(localURIs, mapper)

		// 1. Exact ID already exists locally: preserve local project untouched.
		if _, exists := localByID[remoteID]; exists {
			continue
		}

		// 2. Folder set matches an existing local project under a different ID: deduplicate!
		if key != "" {
			if existingLocalID, found := localByFolderKey[key]; found {
				plan.IDRemap[remoteID] = existingLocalID
				plan.Deduplicated = append(plan.Deduplicated, DedupAction{
					RemoteID: remoteID,
					LocalID:  existingLocalID,
					Name:     name,
					Folders:  localURIs,
				})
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
		if !dryRun {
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
			plan.CreatedFiles = append(plan.CreatedFiles, targetPath)
			localByID[remoteID] = doc
			if key != "" {
				localByFolderKey[key] = remoteID
			}
		}
	}

	return plan, nil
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

func translateProjectURIs(doc map[string]any, mapper *pathmap.Mapper, toLocal bool) {
	if mapper == nil {
		return
	}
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
		uri, ok := m["folderUri"].(string)
		if !ok || uri == "" {
			continue
		}
		if toLocal {
			if out, changed := mapper.ToLocal(uri); changed {
				m["folderUri"] = out
			}
		} else {
			if out, changed := mapper.ToPortable(uri); changed {
				m["folderUri"] = out
			}
		}
	}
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
	pr, ok := doc["projectResources"].(map[string]any)
	if !ok {
		return nil
	}
	resList, ok := pr["resources"].([]any)
	if !ok {
		return nil
	}
	var uris []string
	for _, item := range resList {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if uri, ok := m["folderUri"].(string); ok && uri != "" {
			uris = append(uris, uri)
		}
	}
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
