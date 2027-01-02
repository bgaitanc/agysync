package syncer

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/store"
)

// CheckIgnoreOptions configures an ignore-rule diagnostic pass.
type CheckIgnoreOptions struct {
	EnvOverride *ignore.Env `json:"env_override,omitempty"`
	IncludeAll  bool        `json:"include_all,omitempty"`
	Filters     []string    `json:"filters,omitempty"`
}

// CheckIgnoreItem reports the resolved .agysyncignore decision for one item.
type CheckIgnoreItem struct {
	Kind          string        `json:"kind"`
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Action        ignore.Action `json:"action"`
	Rule          *ignore.Rule  `json:"rule,omitempty"`
	InheritedFrom string        `json:"inherited_from,omitempty"`
	InLocal       bool          `json:"in_local"`
	InRepo        bool          `json:"in_repo"`
}

// CheckIgnoreReport summarizes .agysyncignore evaluation across projects, conversations, skills, and files.
type CheckIgnoreReport struct {
	Env                ignore.Env        `json:"env"`
	RepoIgnorePath     string            `json:"repo_ignore_path"`
	RepoIgnoreExists   bool              `json:"repo_ignore_exists"`
	LocalIgnorePath    string            `json:"local_ignore_path"`
	LocalIgnoreExists  bool              `json:"local_ignore_exists"`
	RuleCount          int               `json:"rule_count"`
	Items              []CheckIgnoreItem `json:"items,omitempty"`
	StaleIgnoredInRepo int               `json:"stale_ignored_in_repo"`
}

// CheckIgnore evaluates .agysyncignore rules against local and repo items under the active or simulated Env.
func (e *Engine) CheckIgnore(opts CheckIgnoreOptions) (*CheckIgnoreReport, error) {
	return e.CheckIgnoreContext(context.Background(), opts)
}

// CheckIgnoreContext is the context-aware variant of CheckIgnore.
func (e *Engine) CheckIgnoreContext(ctx context.Context, opts CheckIgnoreOptions) (*CheckIgnoreReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	env := e.EffectiveEnv()
	if opts.EnvOverride != nil {
		env = *opts.EnvOverride
	}
	matcher, err := ignore.LoadFiles(e.RepoIgnorePath(), e.LocalIgnorePath, env)
	if err != nil {
		return nil, err
	}

	rep := &CheckIgnoreReport{
		Env:               env,
		RepoIgnorePath:    e.RepoIgnorePath(),
		RepoIgnoreExists:  matcher.RepoExists,
		LocalIgnorePath:   e.LocalIgnorePath,
		LocalIgnoreExists: matcher.LocalExists,
		RuleCount:         matcher.RuleCount(),
	}

	matchesFilter := func(id, name string) bool {
		if len(opts.Filters) == 0 {
			return true
		}
		lid := strings.ToLower(id)
		lname := strings.ToLower(name)
		for _, f := range opts.Filters {
			lf := strings.ToLower(strings.TrimSpace(f))
			if lf == "" {
				continue
			}
			if strings.Contains(lid, lf) || strings.Contains(lname, lf) {
				return true
			}
		}
		return false
	}

	addItem := func(it CheckIgnoreItem) {
		if it.Action == ignore.ActionIgnore && it.InRepo {
			rep.StaleIgnoredInRepo++
		}
		if !opts.IncludeAll && it.Action == ignore.ActionInclude && len(opts.Filters) == 0 {
			return
		}
		if !matchesFilter(it.ID, it.Name) {
			return
		}
		rep.Items = append(rep.Items, it)
	}

	// 1. Projects (union of local and repo).
	projMap := map[string]*CheckIgnoreItem{}
	projTargets := map[string]ignore.ProjectTarget{}
	localProjs, _ := projects.ListLocalProjects(filepath.Join(e.Cfg.ConfigDir, "projects"), e.Mapper)
	for _, p := range localProjs {
		pt := ignore.ProjectTarget{ID: p.ID, Name: p.Name, URIs: e.expandURIs(p.FolderURIs), CanonicalKey: p.CanonicalKey}
		projTargets[p.ID] = pt
		projMap[p.ID] = &CheckIgnoreItem{Kind: "project", ID: p.ID, Name: p.Name, InLocal: true}
	}
	repoProjs, _ := projects.ListRepoProjects(filepath.Join(e.Cfg.RepoPath, "projects"), e.Mapper)
	for _, p := range repoProjs {
		if existing, ok := projTargets[p.ID]; ok {
			existing.URIs = append(existing.URIs, e.expandURIs(p.FolderURIs)...)
			if existing.Name == "" {
				existing.Name = p.Name
			}
			projTargets[p.ID] = existing
			projMap[p.ID].InRepo = true
			if projMap[p.ID].Name == "" {
				projMap[p.ID].Name = p.Name
			}
		} else {
			projTargets[p.ID] = ignore.ProjectTarget{ID: p.ID, Name: p.Name, URIs: e.expandURIs(p.FolderURIs), CanonicalKey: p.CanonicalKey}
			projMap[p.ID] = &CheckIgnoreItem{Kind: "project", ID: p.ID, Name: p.Name, InRepo: true}
		}
	}
	var allTargets []ignore.ProjectTarget
	for _, pt := range projTargets {
		allTargets = append(allTargets, pt)
	}
	projIdx := ignore.NewProjectIndex(allTargets)
	for id, it := range projMap {
		dec := matcher.MatchProject(projTargets[id])
		it.Action = dec.Action
		it.Rule = dec.MatchedRule
		it.InheritedFrom = dec.InheritedFrom
		addItem(*it)
	}

	// 2. Conversations (union of local and repo).
	localSums, _, _ := e.scanLocalConversations()
	repoMap, _, _ := e.scanRepoConversations()
	convIDs := map[string]bool{}
	for cid := range localSums {
		convIDs[cid] = true
	}
	for cid := range repoMap {
		convIDs[cid] = true
	}
	for cid := range convIDs {
		var sum *store.SummaryRecord
		_, inLocal := localSums[cid]
		rc, inRepo := repoMap[cid]
		if inLocal {
			sum = localSums[cid]
		} else if rc != nil {
			sum = rc.summary
		}
		target := e.convTargetFromSummary(cid, sum)
		dec := matcher.MatchConversation(target, projIdx)
		addItem(CheckIgnoreItem{
			Kind:          "conv",
			ID:            cid,
			Name:          target.Title,
			Action:        dec.Action,
			Rule:          dec.MatchedRule,
			InheritedFrom: dec.InheritedFrom,
			InLocal:       inLocal,
			InRepo:        inRepo,
		})
	}

	// 3. Global skills (union of local and repo).
	skillMap := map[string]*CheckIgnoreItem{}
	if entries, err := os.ReadDir(filepath.Join(e.Cfg.ConfigDir, "skills")); err == nil {
		for _, ent := range entries {
			if ent.IsDir() {
				skillMap[ent.Name()] = &CheckIgnoreItem{Kind: "skill", ID: ent.Name(), Name: ent.Name(), InLocal: true}
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(e.Cfg.RepoPath, "customizations", "skills")); err == nil {
		for _, ent := range entries {
			if ent.IsDir() {
				if it, ok := skillMap[ent.Name()]; ok {
					it.InRepo = true
				} else {
					skillMap[ent.Name()] = &CheckIgnoreItem{Kind: "skill", ID: ent.Name(), Name: ent.Name(), InRepo: true}
				}
			}
		}
	}
	for name, it := range skillMap {
		dec := matcher.MatchSkill(name)
		it.Action = dec.Action
		it.Rule = dec.MatchedRule
		it.InheritedFrom = dec.InheritedFrom
		addItem(*it)
	}

	// 4. Customization files (rules, skills.json, mcp_config.json, and repo customization files).
	fileMap := map[string]*CheckIgnoreItem{}
	for _, rname := range []string{"GEMINI.md", "AGENTS.md"} {
		rk := "rules/" + rname
		if fileExists(filepath.Join(e.Cfg.GeminiDir, rname)) {
			fileMap[rk] = &CheckIgnoreItem{Kind: "file", ID: rk, Name: rk, InLocal: true}
		}
	}
	if fileExists(filepath.Join(e.Cfg.ConfigDir, "skills.json")) {
		fileMap["skills/skills.json"] = &CheckIgnoreItem{Kind: "file", ID: "skills/skills.json", Name: "skills/skills.json", InLocal: true}
	}
	if fileExists(filepath.Join(e.Cfg.ConfigDir, "mcp_config.json")) {
		fileMap["mcp_config.json"] = &CheckIgnoreItem{Kind: "file", ID: "mcp_config.json", Name: "mcp_config.json", InLocal: true}
	}
	custOpts := e.customizationOptions(false, false, false, false, nil, nil)
	for _, rk := range customizations.ListRepoCustomizationKeys(e.Cfg.RepoPath, custOpts) {
		if it, ok := fileMap[rk]; ok {
			it.InRepo = true
		} else {
			fileMap[rk] = &CheckIgnoreItem{Kind: "file", ID: rk, Name: rk, InRepo: true}
		}
	}
	for rk, it := range fileMap {
		dec := matcher.MatchFile(rk)
		it.Action = dec.Action
		it.Rule = dec.MatchedRule
		it.InheritedFrom = dec.InheritedFrom
		addItem(*it)
	}

	kindOrder := map[string]int{"project": 0, "conv": 1, "skill": 2, "file": 3}
	sort.Slice(rep.Items, func(i, j int) bool {
		ki, kj := kindOrder[rep.Items[i].Kind], kindOrder[rep.Items[j].Kind]
		if ki != kj {
			return ki < kj
		}
		ni, nj := strings.ToLower(rep.Items[i].Name), strings.ToLower(rep.Items[j].Name)
		if ni != nj {
			return ni < nj
		}
		return rep.Items[i].ID < rep.Items[j].ID
	})

	return rep, nil
}
