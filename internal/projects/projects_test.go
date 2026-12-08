package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/bgaitanc/agysync/internal/pathmap"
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
