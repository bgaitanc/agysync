package customizations

import (
	"path/filepath"
	"strings"

	"github.com/bgaitanc/agysync/internal/ignore"
)

// Status reports read-only local vs repository customization summary.
func Status(opts Options) (*StatusResult, error) {
	st := &StatusResult{
		MCPEnabled: opts.IncludeMCPConfig,
	}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)
	if opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			if fileExists(filepath.Join(opts.GeminiDir, name)) {
				st.LocalRules = append(st.LocalRules, name)
			}
			if fileExists(filepath.Join(custDir, "rules", name)) {
				st.RepoRules = append(st.RepoRules, name)
			}
		}
	}
	if opts.ConfigDir != "" {
		st.LocalSkills = listSkillDirs(filepath.Join(opts.ConfigDir, "skills"))
		st.RepoSkills = listSkillDirs(filepath.Join(custDir, "skills"))
		if entries, err := collectLocalPlugins(opts.ConfigDir); err == nil {
			st.PluginsCount = len(entries)
		}
	}

	pushOpts := opts
	pushOpts.Prune = false
	pushOpts.PruneIgnored = false
	pushOpts.OnWarning = nil
	if pushRep, err := Push(pushOpts, true, nil); err == nil {
		st.PendingPushFiles = pushRep.ChangedCount()
		st.FilteredSkills = pushRep.FilteredSkills
		st.FilteredFiles = pushRep.FilteredFiles
	}

	pullOpts := opts
	pullOpts.Prune = false
	pullOpts.PruneIgnored = false
	if pullRep, err := Pull(pullOpts, true); err == nil {
		st.PendingPullFiles = pullRep.ImportedCount + pullRep.UpdatedCount
	}

	if opts.Ignore != nil && opts.Ignore.HasRules() && dirExists(custDir) {
		for _, cand := range collectPullCandidates(custDir, opts) {
			if matchFileAction(opts.Ignore, cand.relKey) == ignore.ActionIgnore {
				st.StaleIgnoredInRepo++
			}
		}
	}

	if opts.Tombstones != nil {
		pruneOpts := opts
		pruneOpts.Prune = true
		if pruneRep, err := Pull(pruneOpts, true); err == nil {
			for _, act := range pruneRep.Actions {
				if act.Action != ActionPrune {
					continue
				}
				if act.Category == "skill" && strings.Count(act.RelPath, "/") == 1 && act.RelPath != "skills/skills.json" {
					st.PendingPruneSkills++
				} else {
					st.PendingPruneFiles++
				}
			}
		}
	}
	return st, nil
}

// ListRepoCustomizationKeys returns the sorted relative keys of customization files present in the repo.
func ListRepoCustomizationKeys(repoDir string, opts Options) []string {
	opts.RepoDir = repoDir
	cands := collectPullCandidates(filepath.Join(repoDir, customizationsDirName), opts)
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.relKey)
	}
	return out
}
