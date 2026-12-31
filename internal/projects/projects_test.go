package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

func TestExportAndDeduplicateProjectsLinuxToWindows(t *testing.T) {
	tmp := t.TempDir()
	linuxProjects := filepath.Join(tmp, "linux-projects")
	repoProjects := filepath.Join(tmp, "repo-projects")
	winProjects := filepath.Join(tmp, "win-projects")

	if err := os.MkdirAll(linuxProjects, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(winProjects, 0o755); err != nil {
		t.Fatal(err)
	}

	// Linux has two projects: shared-proj (linux-id-1) and linux-only (linux-id-2)
	linuxShared := `{
  "id": "linux-id-1",
  "name": "proj-a",
  "projectResources": {"resources": [{"folderUri": "file:///home/brian/Source/proj-a/"}]},
  "permissionGrants": {"allow": {"commands": ["rm -rf /tmp/x"]}, "v2Migrated": true},
  "settings": {},
  "isWorkspaceOnly": false
}`
	linuxOnly := `{
  "id": "linux-id-2",
  "name": "gentoo-only",
  "projectResources": {"resources": [{"folderUri": "file:///home/brian/Source/gentoo-only"}]},
  "permissionGrants": {"v2Migrated": true},
  "settings": {}
}`
	if err := os.WriteFile(filepath.Join(linuxProjects, "linux-id-1.json"), []byte(linuxShared), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linuxProjects, "linux-id-2.json"), []byte(linuxOnly), 0o644); err != nil {
		t.Fatal(err)
	}

	// Windows already has proj-a opened under its own UUID (win-id-1), with trailing slash omitted & lowercase drive.
	winShared := `{
  "id": "win-id-1",
  "name": "proj-a",
  "projectResources": {"resources": [{"folderUri": "file:///c%3A/Users/brian/Source/proj-a"}]},
  "permissionGrants": {"v2Migrated": true},
  "settings": {}
}`
	if err := os.WriteFile(filepath.Join(winProjects, "win-id-1.json"), []byte(winShared), 0o644); err != nil {
		t.Fatal(err)
	}

	linuxMapper := pathmap.New(map[string]string{"source": "/home/brian/Source"}, "linux")
	exported, err := ExportProjects(linuxProjects, repoProjects, linuxMapper)
	if err != nil {
		t.Fatalf("ExportProjects failed: %v", err)
	}
	if exported != 2 {
		t.Fatalf("exported = %d, want 2", exported)
	}

	// Verify machine-specific allow grants were stripped from exported JSON.
	repoSharedBytes, _ := os.ReadFile(filepath.Join(repoProjects, "linux-id-1.json"))
	var doc map[string]any
	if err := json.Unmarshal(repoSharedBytes, &doc); err != nil {
		t.Fatal(err)
	}
	pg := doc["permissionGrants"].(map[string]any)
	if _, hasAllow := pg["allow"]; hasAllow {
		t.Fatalf("expected machine-local allow grants to be stripped on export")
	}

	// Merge into Windows: linux-id-1 should deduplicate to win-id-1; linux-id-2 should be created.
	winMapper := pathmap.New(map[string]string{"source": `C:\Users\brian\Source`}, "windows")
	plan, err := MergeProjects(repoProjects, winProjects, winMapper, false)
	if err != nil {
		t.Fatalf("MergeProjects failed: %v", err)
	}

	if got := plan.IDRemap["linux-id-1"]; got != "win-id-1" {
		t.Fatalf("IDRemap[linux-id-1] = %q, want win-id-1", got)
	}
	if len(plan.Deduplicated) != 1 || len(plan.NewProjects) != 1 {
		t.Fatalf("unexpected plan counts: dedup=%d new=%d", len(plan.Deduplicated), len(plan.NewProjects))
	}

	// Confirm winProjects now has ONLY win-id-1.json and linux-id-2.json (no duplicate linux-id-1.json!).
	if _, err := os.Stat(filepath.Join(winProjects, "linux-id-1.json")); !os.IsNotExist(err) {
		t.Fatalf("deduplicated project linux-id-1.json should not be created in winProjects")
	}
	winNewBytes, err := os.ReadFile(filepath.Join(winProjects, "linux-id-2.json"))
	if err != nil {
		t.Fatalf("expected linux-id-2.json to be created: %v", err)
	}
	var newDoc map[string]any
	if err := json.Unmarshal(winNewBytes, &newDoc); err != nil {
		t.Fatal(err)
	}
	uris := extractFolderURIs(newDoc)
	if len(uris) != 1 || uris[0] != "file:///C:/Users/brian/Source/gentoo-only" {
		t.Fatalf("translated windows URI = %v", uris)
	}
}

func TestProjectRenameSyncAndTimestampProtection(t *testing.T) {
	tmp := t.TempDir()
	linuxProjects := filepath.Join(tmp, "linux-projects")
	repoProjects := filepath.Join(tmp, "repo-projects")
	winProjects := filepath.Join(tmp, "win-projects")
	_ = os.MkdirAll(linuxProjects, 0o755)
	_ = os.MkdirAll(winProjects, 0o755)

	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(10 * time.Minute)
	t2 := t0.Add(20 * time.Minute)

	linuxMapper := pathmap.New(map[string]string{"source": "/home/brian/Source"}, "linux")
	winMapper := pathmap.New(map[string]string{"source": `C:\Users\brian\Source`}, "windows")

	// Deduplicated shared project (linux-id-1 vs win-id-1) and exact-ID project (shared-id-2).
	writeProj := func(dir, file, id, name, folderURI, allowCmd string, mtime time.Time) {
		t.Helper()
		p := filepath.Join(dir, file)
		doc := map[string]any{
			"id":   id,
			"name": name,
			"projectResources": map[string]any{
				"resources": []any{map[string]any{"folderUri": folderURI}},
			},
			"permissionGrants": map[string]any{
				"allow":      map[string]any{"commands": []string{allowCmd}},
				"v2Migrated": true,
			},
			"settings": map[string]any{"theme": "keep-local"},
		}
		b, _ := json.MarshalIndent(doc, "", "  ")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}

	writeProj(linuxProjects, "linux-id-1.json", "linux-id-1", "Old Shared", "file:///home/brian/Source/shared", "ls", t0)
	writeProj(linuxProjects, "shared-id-2.json", "shared-id-2", "Old Exact", "file:///home/brian/Source/exact", "cat", t0)

	writeProj(winProjects, "win-id-1.json", "win-id-1", "Old Shared", "file:///C:/Users/brian/Source/shared", "win-allow-keep", t0)
	writeProj(winProjects, "shared-id-2.json", "shared-id-2", "Old Exact", "file:///C:/Users/brian/Source/exact", "win-exact-keep", t2)

	// Rename both on Linux at t1, push to repo.
	writeProj(linuxProjects, "linux-id-1.json", "linux-id-1", "Renamed Shared", "file:///home/brian/Source/shared", "ls", t1)
	writeProj(linuxProjects, "shared-id-2.json", "shared-id-2", "Older Repo Exact", "file:///home/brian/Source/exact", "cat", t1)

	// Also add an already-existing older deduplicated file (win-id-1.json at t0) to verify order independence.
	if _, err := ExportProjectsWithOptions(linuxProjects, repoProjects, linuxMapper, ExportOptions{MachineName: "linux"}); err != nil {
		t.Fatal(err)
	}
	// Seed an older duplicate in repo under "000-old.json" with older name to test deterministic merge order.
	oldRepoBytes, _ := json.MarshalIndent(map[string]any{
		"id":               "000-old-id",
		"name":             "Stale Earlier Name",
		"projectResources": map[string]any{"resources": []any{map[string]any{"folderUri": "agysync://root/source/shared"}}},
	}, "", "  ")
	_ = os.WriteFile(filepath.Join(repoProjects, "000-old-id.json"), oldRepoBytes, 0o644)

	// Windows has shared-id-2 at t2 (newer than t1), win-id-1 at t0 (older than t1).
	plan, err := MergeProjectsWithOptions(repoProjects, winProjects, winMapper, MergeOptions{Pretend: false})
	if err != nil {
		t.Fatalf("MergeProjectsWithOptions failed: %v", err)
	}
	if len(plan.RenamedProjects) != 1 || plan.RenamedProjects[0].ID != "win-id-1" || plan.RenamedProjects[0].NewName != "Renamed Shared" {
		t.Fatalf("unexpected RenamedProjects: %+v", plan.RenamedProjects)
	}

	// Verify Windows win-id-1 got renamed while preserving Windows folderUri, permissionGrants, and settings.
	winRaw, _ := os.ReadFile(filepath.Join(winProjects, "win-id-1.json"))
	var winDoc map[string]any
	_ = json.Unmarshal(winRaw, &winDoc)
	if winDoc["name"] != "Renamed Shared" {
		t.Fatalf("win-id-1 name = %v, want Renamed Shared", winDoc["name"])
	}
	if uris := extractFolderURIs(winDoc); len(uris) != 1 || uris[0] != "file:///C:/Users/brian/Source/shared" {
		t.Fatalf("win-id-1 folderUri clobbered: %v", uris)
	}
	pg := winDoc["permissionGrants"].(map[string]any)
	allow := pg["allow"].(map[string]any)
	cmds := allow["commands"].([]any)
	if len(cmds) != 1 || cmds[0] != "win-allow-keep" {
		t.Fatalf("win-id-1 permissionGrants clobbered: %v", pg)
	}

	// Verify shared-id-2 (t2 > t1) was NOT overwritten by older repo rename.
	exactRaw, _ := os.ReadFile(filepath.Join(winProjects, "shared-id-2.json"))
	var exactDoc map[string]any
	_ = json.Unmarshal(exactRaw, &exactDoc)
	if exactDoc["name"] != "Old Exact" {
		t.Fatalf("newer local project shared-id-2 was overwritten: got %v", exactDoc["name"])
	}
}

func TestProjectPruneAndZombieProtection(t *testing.T) {
	tmp := t.TempDir()
	linuxProjects := filepath.Join(tmp, "linux-projects")
	repoProjects := filepath.Join(tmp, "repo-projects")
	winProjects := filepath.Join(tmp, "win-projects")
	_ = os.MkdirAll(linuxProjects, 0o755)
	_ = os.MkdirAll(winProjects, 0o755)

	t0 := time.Now().UTC().Add(-10 * time.Minute)

	writeProj := func(dir, file, id, name, folderURI string, mtime time.Time) {
		t.Helper()
		p := filepath.Join(dir, file)
		doc := map[string]any{
			"id":               id,
			"name":             name,
			"projectResources": map[string]any{"resources": []any{map[string]any{"folderUri": folderURI}}},
		}
		b, _ := json.MarshalIndent(doc, "", "  ")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, mtime, mtime)
	}

	writeProj(linuxProjects, "linux-shared.json", "linux-shared", "Shared", "file:///home/brian/Source/shared", t0)
	writeProj(linuxProjects, "linux-keep.json", "linux-keep", "Kept", "file:///home/brian/Source/kept", t0)

	writeProj(winProjects, "win-shared.json", "win-shared", "Shared", "file:///C:/Users/brian/Source/shared", t0)
	writeProj(winProjects, "win-unpushed.json", "win-unpushed", "Unpushed Win", "file:///C:/Users/brian/Source/win-only", t0)

	linuxMapper := pathmap.New(map[string]string{"source": "/home/brian/Source"}, "linux")
	winMapper := pathmap.New(map[string]string{"source": `C:\Users\brian\Source`}, "windows")

	tombs := tombstones.New()
	if _, err := ExportProjectsWithOptions(linuxProjects, repoProjects, linuxMapper, ExportOptions{MachineName: "linux", Tombstones: tombs}); err != nil {
		t.Fatal(err)
	}

	// Delete linux-shared on Linux and run push --prune.
	_ = os.Remove(filepath.Join(linuxProjects, "linux-shared.json"))
	expRes, err := ExportProjectsWithOptions(linuxProjects, repoProjects, linuxMapper, ExportOptions{
		MachineName: "linux",
		Prune:       true,
		Tombstones:  tombs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(expRes.Pruned) != 1 || expRes.Pruned[0] != "linux-shared" {
		t.Fatalf("Pruned = %v, want [linux-shared]", expRes.Pruned)
	}
	if _, err := os.Stat(filepath.Join(repoProjects, "linux-shared.json")); !os.IsNotExist(err) {
		t.Fatalf("expected repo linux-shared.json removed")
	}
	if _, hasTomb := tombs.Projects["linux-shared"]; !hasTomb {
		t.Fatalf("expected tombstone for linux-shared")
	}

	// Zombie protection: Machine C (Windows) runs push WITHOUT --prune before pulling.
	// It still has win-shared (older than DeletedAt), so it must NOT resurrect it!
	expWin, err := ExportProjectsWithOptions(winProjects, repoProjects, winMapper, ExportOptions{
		MachineName: "windows",
		Prune:       false,
		Tombstones:  tombs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoProjects, "win-shared.json")); !os.IsNotExist(err) {
		t.Fatalf("zombie protection failed: win-shared resurrected in repo")
	}
	if expWin.Exported != 1 { // Only win-unpushed should export!
		t.Fatalf("expWin.Exported = %d, want 1 (only win-unpushed)", expWin.Exported)
	}

	// Now Windows runs pull --prune: win-shared (deduplicated by folder key!) is pruned,
	// while win-unpushed and linux-keep stay intact!
	plan, err := MergeProjectsWithOptions(repoProjects, winProjects, winMapper, MergeOptions{
		Pretend:    false,
		Prune:      true,
		Tombstones: tombs,
	})
	if err != nil {
		t.Fatalf("MergeProjectsWithOptions prune failed: %v", err)
	}
	if len(plan.PrunedProjects) != 1 || plan.PrunedProjects[0].ID != "win-shared" || plan.PrunedProjects[0].SkippedLocalNewer {
		t.Fatalf("unexpected PrunedProjects: %+v", plan.PrunedProjects)
	}
	if _, err := os.Stat(filepath.Join(winProjects, "win-shared.json")); !os.IsNotExist(err) {
		t.Fatalf("expected win-shared.json to be pruned")
	}
	if _, err := os.Stat(filepath.Join(winProjects, "win-unpushed.json")); err != nil {
		t.Fatalf("unpushed win-unpushed.json must survive pull --prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(winProjects, "linux-keep.json")); err != nil {
		t.Fatalf("linux-keep.json should be imported: %v", err)
	}

	// Local newer protection on pull --prune: if local project was modified AFTER tombstone DeletedAt, skip pruning.
	future := time.Now().UTC().Add(5 * time.Minute)
	writeProj(winProjects, "win-recreated.json", "linux-shared", "Recreated Local", "file:///C:/Users/brian/Source/shared", future)
	plan2, err := MergeProjectsWithOptions(repoProjects, winProjects, winMapper, MergeOptions{
		Pretend:    false,
		Prune:      true,
		Tombstones: tombs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan2.PrunedProjects) != 1 || !plan2.PrunedProjects[0].SkippedLocalNewer {
		t.Fatalf("expected newer local project to be protected from prune, got %+v", plan2.PrunedProjects)
	}
	if _, err := os.Stat(filepath.Join(winProjects, "win-recreated.json")); err != nil {
		t.Fatalf("protected local project should still exist: %v", err)
	}
}

func TestGitFolderURIExportAndDeduplication(t *testing.T) {
	tmp := t.TempDir()
	linuxProjects := filepath.Join(tmp, "linux-projects")
	repoProjects := filepath.Join(tmp, "repo-projects")
	winProjects := filepath.Join(tmp, "win-projects")
	_ = os.MkdirAll(linuxProjects, 0o755)
	_ = os.MkdirAll(winProjects, 0o755)

	linuxGit := `{
  "id": "linux-git-1",
  "name": "repo-app",
  "projectResources": {"resources": [{"gitFolder": {"folderUri": "file:///home/user/Source/repo-app/"}}]},
  "permissionGrants": {"allow": ["cmd"], "v2Migrated": true},
  "settings": {}
}`
	if err := os.WriteFile(filepath.Join(linuxProjects, "linux-git-1.json"), []byte(linuxGit), 0o644); err != nil {
		t.Fatal(err)
	}

	winGit := `{
  "id": "win-git-1",
  "name": "repo-app",
  "projectResources": {"resources": [{"gitFolder": {"folderUri": "file:///c%3A/Users/user/Source/repo-app"}}]},
  "permissionGrants": {"v2Migrated": true},
  "settings": {}
}`
	if err := os.WriteFile(filepath.Join(winProjects, "win-git-1.json"), []byte(winGit), 0o644); err != nil {
		t.Fatal(err)
	}

	linuxMapper := pathmap.New(map[string]string{"source": "/home/user/Source"}, "linux")
	exported, err := ExportProjects(linuxProjects, repoProjects, linuxMapper)
	if err != nil {
		t.Fatalf("ExportProjects failed: %v", err)
	}
	if exported != 1 {
		t.Fatalf("exported = %d, want 1", exported)
	}

	repoRaw, err := os.ReadFile(filepath.Join(repoProjects, "linux-git-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(repoRaw, &doc); err != nil {
		t.Fatal(err)
	}
	uris := extractFolderURIs(doc)
	if len(uris) != 1 || uris[0] != "agysync://root/source/repo-app/" {
		t.Fatalf("expected portable gitFolder.folderUri, got %v", uris)
	}

	winMapper := pathmap.New(map[string]string{"source": `C:\Users\user\Source`}, "windows")
	plan, err := MergeProjects(repoProjects, winProjects, winMapper, false)
	if err != nil {
		t.Fatalf("MergeProjects failed: %v", err)
	}
	if got := plan.IDRemap["linux-git-1"]; got != "win-git-1" {
		t.Fatalf("IDRemap[linux-git-1] = %q, want win-git-1", got)
	}
	if len(plan.NewProjects) != 0 || len(plan.Deduplicated) != 1 {
		t.Fatalf("unexpected plan: new=%d dedup=%d", len(plan.NewProjects), len(plan.Deduplicated))
	}
}

func TestPruneProtectsActiveFolderAndMergedTombstone(t *testing.T) {
	tmp := t.TempDir()
	linuxProjects := filepath.Join(tmp, "linux-projects")
	repoProjects := filepath.Join(tmp, "repo-projects")
	winProjects := filepath.Join(tmp, "win-projects")
	_ = os.MkdirAll(linuxProjects, 0o755)
	_ = os.MkdirAll(repoProjects, 0o755)
	_ = os.MkdirAll(winProjects, 0o755)

	oldTime := time.Now().UTC().Add(-10 * time.Minute)
	writeGitProj := func(dir, file, id, name, uri string, mt time.Time) {
		p := filepath.Join(dir, file)
		body := `{
  "id": "` + id + `",
  "name": "` + name + `",
  "projectResources": {"resources": [{"gitFolder": {"folderUri": "` + uri + `"}}]},
  "permissionGrants": {"v2Migrated": true},
  "settings": {}
}`
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, mt, mt)
	}

	// Surviving target in repo & locally, plus duplicate source on Windows and a Windows-native UUID for the same folder.
	writeGitProj(repoProjects, "dst-id.json", "dst-id", "unified-app", "agysync://root/source/repo-app", oldTime)
	writeGitProj(winProjects, "src-id.json", "src-id", "old-dup", "file:///C:/Users/user/Source/repo-app/", oldTime)
	writeGitProj(winProjects, "dst-id.json", "dst-id", "old-name", "file:///C:/Users/user/Source/repo-app", oldTime)
	writeGitProj(winProjects, "win-native.json", "win-native", "local-app", "file:///C:/Users/user/Source/repo-app", oldTime)

	tombs := tombstones.New()
	tombs.Projects["src-id"] = tombstones.ProjectEntry{
		DeletedAt:  time.Now().UTC().Add(-1 * time.Minute),
		Machine:    "linux",
		Name:       "old-dup",
		FolderURIs: []string{"agysync://root/source/repo-app/"},
		MergedInto: "dst-id",
	}

	// Stale machine still having src-id AND dst-id: zombie protection must block src-id only, not dst-id.
	writeGitProj(linuxProjects, "src-id.json", "src-id", "old-dup", "file:///home/user/Source/repo-app/", oldTime)
	writeGitProj(linuxProjects, "dst-id.json", "dst-id", "unified-app", "file:///home/user/Source/repo-app", oldTime)
	linuxMapper := pathmap.New(map[string]string{"source": "/home/user/Source"}, "linux")
	if _, err := ExportProjectsWithOptions(linuxProjects, repoProjects, linuxMapper, ExportOptions{
		MachineName: "stale",
		Tombstones:  tombs,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoProjects, "src-id.json")); !os.IsNotExist(err) {
		t.Fatalf("merged tombstone must block stale src-id.json resurrection")
	}
	if _, err := os.Stat(filepath.Join(repoProjects, "dst-id.json")); err != nil {
		t.Fatalf("surviving dst-id.json must remain in repo: %v", err)
	}

	// Pull --prune on Windows must prune ONLY exact src-id, preserving both dst-id and win-native.
	winMapper := pathmap.New(map[string]string{"source": `C:\Users\user\Source`}, "windows")
	plan, err := MergeProjectsWithOptions(repoProjects, winProjects, winMapper, MergeOptions{
		Pretend:    false,
		Prune:      true,
		Tombstones: tombs,
	})
	if err != nil {
		t.Fatalf("MergeProjectsWithOptions failed: %v", err)
	}
	if len(plan.PrunedProjects) != 1 || plan.PrunedProjects[0].ID != "src-id" {
		t.Fatalf("expected only src-id pruned, got %+v", plan.PrunedProjects)
	}
	if _, err := os.Stat(filepath.Join(winProjects, "src-id.json")); !os.IsNotExist(err) {
		t.Fatalf("expected src-id.json pruned")
	}
	if _, err := os.Stat(filepath.Join(winProjects, "dst-id.json")); err != nil {
		t.Fatalf("dst-id.json must survive merged prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(winProjects, "win-native.json")); err != nil {
		t.Fatalf("win-native.json must survive merged prune: %v", err)
	}
}

func TestListRenameAndRemoveRepoProject(t *testing.T) {
	tmp := t.TempDir()
	localDir := filepath.Join(tmp, "local")
	repoDir := filepath.Join(tmp, "repo")
	_ = os.MkdirAll(localDir, 0o755)
	_ = os.MkdirAll(repoDir, 0o755)

	p1 := `{
  "id": "aaa-111",
  "name": "Beta",
  "projectResources": {"resources": [{"gitFolder": {"folderUri": "file:///home/user/Source/beta/"}}]},
  "permissionGrants": {"allow": ["read_file"], "v2Migrated": true},
  "settings": {"theme": "dark"}
}`
	p2 := `{
  "id": "bbb-222",
  "name": "Alpha",
  "projectResources": {"resources": [{"gitFolder": {"folderUri": "file:///home/user/Source/beta"}}]},
  "permissionGrants": {"v2Migrated": true},
  "settings": {}
}`
	if err := os.WriteFile(filepath.Join(localDir, "aaa-111.json"), []byte(p1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "bbb-222.json"), []byte(p2), 0o644); err != nil {
		t.Fatal(err)
	}

	mapper := pathmap.New(map[string]string{"source": "/home/user/Source"}, "linux")
	list, err := ListLocalProjects(localDir, mapper)
	if err != nil {
		t.Fatalf("ListLocalProjects failed: %v", err)
	}
	if len(list) != 2 || list[0].Name != "Alpha" || list[1].Name != "Beta" {
		t.Fatalf("unexpected sorted list: %+v", list)
	}
	if list[0].CanonicalKey != list[1].CanonicalKey || list[0].CanonicalKey == "" {
		t.Fatalf("expected matching CanonicalKey, got %q vs %q", list[0].CanonicalKey, list[1].CanonicalKey)
	}

	targetPath := filepath.Join(localDir, "aaa-111.json")
	oldName, changed, err := RenameLocalProject(targetPath, "Gamma", time.Now().UTC())
	if err != nil || !changed || oldName != "Beta" {
		t.Fatalf("RenameLocalProject got old=%q changed=%v err=%v", oldName, changed, err)
	}
	renamedRaw, _ := os.ReadFile(targetPath)
	var doc map[string]any
	_ = json.Unmarshal(renamedRaw, &doc)
	if doc["name"] != "Gamma" {
		t.Fatalf("expected renamed name Gamma, got %v", doc["name"])
	}
	if pg, ok := doc["permissionGrants"].(map[string]any); !ok || pg["allow"] == nil {
		t.Fatalf("expected permissionGrants preserved, got %v", doc["permissionGrants"])
	}

	// Export to repo then remove by ID (including metadata entry).
	if _, err := ExportProjects(localDir, repoDir, mapper); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveRepoProject(repoDir, "bbb-222")
	if err != nil || !removed {
		t.Fatalf("RemoveRepoProject got removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "bbb-222.json")); !os.IsNotExist(err) {
		t.Fatalf("expected bbb-222.json removed from repo")
	}
	meta, _ := loadMetadata(filepath.Join(repoDir, metadataFileName))
	if _, exists := meta.Projects["bbb-222"]; exists {
		t.Fatalf("expected bbb-222 removed from metadata.json")
	}
}
