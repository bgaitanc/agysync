package customizations

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

type pullCandidate struct {
	category     string
	relKey       string
	repoPath     string
	localPath    string
	skillRootDir string
}

// Pull additively imports rules, skills, and (if enabled) mcp_config.json from <RepoDir>/customizations/
// into local directories, preserving newer local files unless ForceOverwrite is true, and optionally
// pruning tombstoned skills/files when opts.Prune is true.
func Pull(opts Options, pretend bool) (*PullResult, error) {
	res := &PullResult{}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)

	if dirExists(custDir) {
		meta, _ := loadMetadata(filepath.Join(custDir, metadataFileName))
		candidates := collectPullCandidates(custDir, opts)
		trackedNewDirs := map[string]bool{}

		for _, cand := range candidates {
			if matchFileAction(opts.Ignore, cand.relKey) != ignore.ActionInclude {
				res.FilteredCount++
				continue
			}
			repoData, repoSum, repoMTime, err := readFileDigestAndTime(cand.repoPath)
			if err != nil {
				return nil, err
			}
			remoteTime := repoMTime
			if m, ok := meta.Files[cand.relKey]; ok && !m.UpdatedAt.IsZero() {
				remoteTime = m.UpdatedAt
			}

			action, reason := classifyLocalFile(cand.localPath, repoSum, remoteTime, opts.ForceOverwrite, opts.tr())
			res.Actions = append(res.Actions, FileAction{
				Category:  cand.category,
				RelPath:   cand.relKey,
				LocalPath: cand.localPath,
				Action:    action,
				Reason:    reason,
			})

			switch action {
			case ActionImport:
				res.ImportedCount++
			case ActionUpdate:
				res.UpdatedCount++
			default:
				res.SkippedCount++
				continue
			}

			if pretend {
				continue
			}

			// Record created path for restore-backup before writing.
			if action == ActionImport {
				if cand.skillRootDir != "" {
					if _, tracked := trackedNewDirs[cand.skillRootDir]; !tracked {
						dirExisted := dirExists(cand.skillRootDir)
						trackedNewDirs[cand.skillRootDir] = dirExisted
						if !dirExisted {
							res.CreatedPaths = append(res.CreatedPaths, cand.skillRootDir)
						}
					}
					if trackedNewDirs[cand.skillRootDir] {
						res.CreatedPaths = append(res.CreatedPaths, cand.localPath)
					}
				} else {
					res.CreatedPaths = append(res.CreatedPaths, cand.localPath)
				}
			}

			if err := atomicWriteBytes(cand.localPath, repoData, 0o644); err != nil {
				return nil, fmt.Errorf("write customization %q: %w", cand.localPath, err)
			}
			if !remoteTime.IsZero() {
				_ = os.Chtimes(cand.localPath, remoteTime, remoteTime)
			}
		}
	}

	if opts.Prune && opts.Tombstones != nil {
		prunedSkills := map[string]bool{}

		if opts.IncludeSkills && opts.ConfigDir != "" && len(opts.Tombstones.Skills) > 0 {
			skillNames := make([]string, 0, len(opts.Tombstones.Skills))
			for name := range opts.Tombstones.Skills {
				skillNames = append(skillNames, name)
			}
			sort.Strings(skillNames)

			for _, skillName := range skillNames {
				if !tombstones.IsSafeSingleSegment(skillName) {
					continue
				}
				tomb := opts.Tombstones.Skills[skillName]
				localSkill := filepath.Join(opts.ConfigDir, "skills", skillName)
				if !dirExists(localSkill) {
					continue
				}
				newest := newestDirMTime(localSkill)
				if !opts.ForceOverwrite && !tomb.DeletedAt.IsZero() && newest.After(tomb.DeletedAt) {
					res.Actions = append(res.Actions, FileAction{
						Category:  "skill",
						RelPath:   "skills/" + skillName,
						LocalPath: localSkill,
						Action:    ActionSkipLocalNewer,
						Reason:    opts.tr().T(i18n.KeyCustReasonLocalNewer),
					})
					res.SkippedCount++
					continue
				}

				res.Actions = append(res.Actions, FileAction{
					Category:  "skill",
					RelPath:   "skills/" + skillName,
					LocalPath: localSkill,
					Action:    ActionPrune,
					Reason:    opts.tr().T(i18n.KeyCustReasonPruned),
				})
				res.PrunedCount++
				prunedSkills[skillName] = true
				if !pretend {
					if err := os.RemoveAll(localSkill); err != nil {
						return nil, fmt.Errorf("remove pruned skill %q: %w", localSkill, err)
					}
				}
			}
		}

		if len(opts.Tombstones.Customizations) > 0 {
			relKeys := make([]string, 0, len(opts.Tombstones.Customizations))
			for rk := range opts.Tombstones.Customizations {
				relKeys = append(relKeys, rk)
			}
			sort.Strings(relKeys)

			for _, relKey := range relKeys {
				category, localPath, skillName, skillRootDir, enabled := resolveTombstoneFile(relKey, opts)
				if !enabled {
					continue
				}
				if skillName != "" && prunedSkills[skillName] {
					continue
				}
				if !fileExists(localPath) {
					continue
				}
				tomb := opts.Tombstones.Customizations[relKey]
				if st, err := os.Stat(localPath); err == nil {
					if !opts.ForceOverwrite && !tomb.DeletedAt.IsZero() && st.ModTime().UTC().After(tomb.DeletedAt) {
						res.Actions = append(res.Actions, FileAction{
							Category:  category,
							RelPath:   relKey,
							LocalPath: localPath,
							Action:    ActionSkipLocalNewer,
							Reason:    opts.tr().T(i18n.KeyCustReasonLocalNewer),
						})
						res.SkippedCount++
						continue
					}
				}

				res.Actions = append(res.Actions, FileAction{
					Category:  category,
					RelPath:   relKey,
					LocalPath: localPath,
					Action:    ActionPrune,
					Reason:    opts.tr().T(i18n.KeyCustReasonPruned),
				})
				res.PrunedCount++
				if !pretend {
					if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove pruned customization %q: %w", localPath, err)
					}
					if skillRootDir != "" {
						cleanupEmptySkillParents(filepath.Dir(localPath), skillRootDir)
					}
				}
			}
		}
	}

	if opts.PruneIgnored && opts.Ignore != nil {
		// pull --prune-ignored removes ONLY out_of_scope local copies (never [ignore] items).
		prunedSkills := map[string]bool{}
		if opts.IncludeRules && opts.GeminiDir != "" {
			for _, name := range globalRuleFiles {
				relKey := "rules/" + name
				localPath := filepath.Join(opts.GeminiDir, name)
				if fileExists(localPath) && matchFileAction(opts.Ignore, relKey) == ignore.ActionOutOfScope {
					res.Actions = append(res.Actions, FileAction{
						Category:  "rule",
						RelPath:   relKey,
						LocalPath: localPath,
						Action:    ActionPruneIgnored,
						Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
					})
					res.PrunedIgnoredCount++
					if !pretend {
						if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
							return nil, fmt.Errorf("remove out-of-scope rule %q: %w", localPath, err)
						}
					}
				}
			}
		}
		if opts.IncludeSkills && opts.ConfigDir != "" {
			skillsJSON := filepath.Join(opts.ConfigDir, "skills.json")
			if fileExists(skillsJSON) && matchFileAction(opts.Ignore, "skills/skills.json") == ignore.ActionOutOfScope {
				res.Actions = append(res.Actions, FileAction{
					Category:  "skill",
					RelPath:   "skills/skills.json",
					LocalPath: skillsJSON,
					Action:    ActionPruneIgnored,
					Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
				})
				res.PrunedIgnoredCount++
				if !pretend {
					if err := os.Remove(skillsJSON); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove out-of-scope skills.json: %w", err)
					}
				}
			}
			localSkillsDir := filepath.Join(opts.ConfigDir, "skills")
			if entries, err := os.ReadDir(localSkillsDir); err == nil {
				for _, ent := range entries {
					if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(ent.Name(), true) {
						continue
					}
					skillName := ent.Name()
					localSkill := filepath.Join(localSkillsDir, skillName)
					if matchSkillAction(opts.Ignore, skillName) == ignore.ActionOutOfScope {
						res.Actions = append(res.Actions, FileAction{
							Category:  "skill",
							RelPath:   "skills/" + skillName,
							LocalPath: localSkill,
							Action:    ActionPruneIgnored,
							Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
						})
						res.PrunedIgnoredCount++
						prunedSkills[skillName] = true
						if !pretend {
							if err := os.RemoveAll(localSkill); err != nil {
								return nil, fmt.Errorf("remove out-of-scope skill %q: %w", localSkill, err)
							}
						}
						continue
					}
					if !prunedSkills[skillName] {
						_ = filepath.WalkDir(localSkill, func(p string, d os.DirEntry, wErr error) error {
							if wErr != nil || p == localSkill || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
								return wErr
							}
							if shouldSkipSkillEntry(d.Name(), false) {
								return nil
							}
							rel, rErr := filepath.Rel(localSkill, p)
							if rErr != nil {
								return nil
							}
							relKey := "skills/" + skillName + "/" + filepath.ToSlash(rel)
							if matchFileAction(opts.Ignore, relKey) == ignore.ActionOutOfScope {
								res.Actions = append(res.Actions, FileAction{
									Category:  "skill",
									RelPath:   relKey,
									LocalPath: p,
									Action:    ActionPruneIgnored,
									Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
								})
								res.PrunedIgnoredCount++
								if !pretend {
									if err := os.Remove(p); err == nil {
										cleanupEmptySkillParents(filepath.Dir(p), localSkill)
									}
								}
							}
							return nil
						})
					}
				}
			}
		}
		if opts.IncludeMCPConfig && opts.ConfigDir != "" {
			mcpLocal := filepath.Join(opts.ConfigDir, "mcp_config.json")
			if fileExists(mcpLocal) && matchFileAction(opts.Ignore, "mcp_config.json") == ignore.ActionOutOfScope {
				res.Actions = append(res.Actions, FileAction{
					Category:  "mcp",
					RelPath:   "mcp_config.json",
					LocalPath: mcpLocal,
					Action:    ActionPruneIgnored,
					Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
				})
				res.PrunedIgnoredCount++
				if !pretend {
					if err := os.Remove(mcpLocal); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove out-of-scope mcp_config.json: %w", err)
					}
				}
			}
		}
	}

	return res, nil
}

func collectPullCandidates(custDir string, opts Options) []pullCandidate {
	var out []pullCandidate

	if opts.IncludeRules && opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			p := filepath.Join(custDir, "rules", name)
			if fileExists(p) {
				out = append(out, pullCandidate{
					category:  "rule",
					relKey:    "rules/" + name,
					repoPath:  p,
					localPath: filepath.Join(opts.GeminiDir, name),
				})
			}
		}
	}

	if opts.IncludeSkills && opts.ConfigDir != "" {
		repoSkillsDir := filepath.Join(custDir, "skills")
		localSkillsDir := filepath.Join(opts.ConfigDir, "skills")

		skillsJSON := filepath.Join(repoSkillsDir, "skills.json")
		if fileExists(skillsJSON) {
			out = append(out, pullCandidate{
				category:  "skill",
				relKey:    "skills/skills.json",
				repoPath:  skillsJSON,
				localPath: filepath.Join(opts.ConfigDir, "skills.json"),
			})
		}

		if entries, err := os.ReadDir(repoSkillsDir); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || shouldSkipSkillEntry(ent.Name(), true) {
					continue
				}
				skillName := ent.Name()
				repoSkill := filepath.Join(repoSkillsDir, skillName)
				localSkill := filepath.Join(localSkillsDir, skillName)

				_ = filepath.WalkDir(repoSkill, func(p string, d os.DirEntry, wErr error) error {
					if wErr != nil || p == repoSkill || d.IsDir() {
						return wErr
					}
					if d.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(d.Name(), false) {
						return nil
					}
					rel, err := filepath.Rel(repoSkill, p)
					if err != nil {
						return nil
					}
					out = append(out, pullCandidate{
						category:     "skill",
						relKey:       "skills/" + skillName + "/" + filepath.ToSlash(rel),
						repoPath:     p,
						localPath:    filepath.Join(localSkill, rel),
						skillRootDir: localSkill,
					})
					return nil
				})
			}
		}
	}

	if opts.IncludeMCPConfig && opts.ConfigDir != "" {
		mcpRepo := filepath.Join(custDir, "mcp_config.json")
		if fileExists(mcpRepo) {
			out = append(out, pullCandidate{
				category:  "mcp",
				relKey:    "mcp_config.json",
				repoPath:  mcpRepo,
				localPath: filepath.Join(opts.ConfigDir, "mcp_config.json"),
			})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].relKey < out[j].relKey })
	return out
}

func resolveTombstoneFile(relKey string, opts Options) (category, localPath, skillName, skillRootDir string, enabled bool) {
	if !tombstones.IsSafeRelSlashPath(relKey) {
		return "", "", "", "", false
	}
	if strings.HasPrefix(relKey, "rules/") {
		name := strings.TrimPrefix(relKey, "rules/")
		for _, allowed := range globalRuleFiles {
			if name == allowed {
				return "rule", filepath.Join(opts.GeminiDir, name), "", "", opts.IncludeRules && opts.GeminiDir != ""
			}
		}
		return "", "", "", "", false
	}
	if relKey == "skills/skills.json" {
		return "skill", filepath.Join(opts.ConfigDir, "skills.json"), "", "", opts.IncludeSkills && opts.ConfigDir != ""
	}
	if strings.HasPrefix(relKey, "skills/") {
		rest := strings.TrimPrefix(relKey, "skills/")
		sname, sub, ok := strings.Cut(rest, "/")
		if !ok || !tombstones.IsSafeSingleSegment(sname) || !tombstones.IsSafeRelSlashPath(sub) || shouldSkipSkillEntry(sname, true) {
			return "", "", "", "", false
		}
		root := filepath.Join(opts.ConfigDir, "skills", sname)
		return "skill", filepath.Join(root, filepath.FromSlash(sub)), sname, root, opts.IncludeSkills && opts.ConfigDir != ""
	}
	if relKey == "mcp_config.json" {
		return "mcp", filepath.Join(opts.ConfigDir, "mcp_config.json"), "", "", opts.IncludeMCPConfig && opts.ConfigDir != ""
	}
	return "", "", "", "", false
}

func cleanupEmptySkillParents(dir, stopAt string) {
	stopClean := filepath.Clean(stopAt)
	for {
		cur := filepath.Clean(dir)
		if cur == stopClean || !strings.HasPrefix(cur, stopClean+string(filepath.Separator)) {
			break
		}
		if err := os.Remove(cur); err != nil {
			break
		}
		dir = filepath.Dir(cur)
	}
}

func classifyLocalFile(localPath, repoSum string, remoteTime time.Time, force bool, tr *i18n.Translator) (ActionKind, string) {
	if tr == nil {
		tr = i18n.Default()
	}
	st, err := os.Stat(localPath)
	if os.IsNotExist(err) {
		return ActionImport, tr.T(i18n.KeyCustReasonNewFile)
	}
	if err != nil {
		return ActionSkipLocalNewer, tr.T(i18n.KeyCustReasonReadErr, err)
	}
	localData, err := os.ReadFile(localPath)
	if err == nil && sha256Hex(localData) == repoSum {
		return ActionSkipUnchanged, tr.T(i18n.KeyCustReasonUnchanged)
	}
	if force {
		return ActionUpdate, tr.T(i18n.KeyCustReasonForced)
	}
	if !remoteTime.IsZero() && remoteTime.After(st.ModTime().UTC()) {
		return ActionUpdate, tr.T(i18n.KeyCustReasonRemoteNewer)
	}
	return ActionSkipLocalNewer, tr.T(i18n.KeyCustReasonLocalNewer)
}
