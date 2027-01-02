package customizations

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// Push exports enabled local rules, skills, optional mcp_config.json, and plugins-installed.json
// to <RepoDir>/customizations/ without deleting skills belonging to other machines unless Prune is set.
func Push(opts Options, pretend bool, errOut io.Writer) (*PushResult, error) {
	res := &PushResult{}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)
	now := time.Now().UTC()

	metaPath := filepath.Join(custDir, metadataFileName)
	meta, origMetaBytes := loadMetadata(metaPath)

	if opts.IncludeRules && opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			src := filepath.Join(opts.GeminiDir, name)
			relKey := "rules/" + name
			dst := filepath.Join(custDir, "rules", name)
			ignoreAct := matchFileAction(opts.Ignore, relKey)
			if opts.PruneIgnored && ignoreAct == ignore.ActionIgnore && fileExists(dst) {
				res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, relKey)
				if !pretend {
					if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
						return nil, err
					}
					delete(meta.Files, relKey)
				}
				continue
			}
			if ignoreAct != ignore.ActionInclude {
				if fileExists(src) {
					res.FilteredFiles++
				}
				continue
			}
			if !fileExists(src) {
				if opts.Prune && fileExists(dst) {
					res.PrunedFiles = append(res.PrunedFiles, relKey)
					if !pretend {
						if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
							return nil, err
						}
						delete(meta.Files, relKey)
						if opts.Tombstones != nil {
							opts.Tombstones.Customizations[relKey] = tombstones.FileEntry{
								DeletedAt: now,
								Machine:   opts.MachineName,
							}
						}
					}
				}
				continue
			}
			changed, oversized, err := syncFileToRepo(src, dst, relKey, opts, &meta, pretend, errOut)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
				continue
			}
			if changed {
				res.RulesExported++
			}
		}
	}

	if opts.IncludeSkills && opts.ConfigDir != "" {
		skillsJSON := filepath.Join(opts.ConfigDir, "skills.json")
		repoSkillsJSON := filepath.Join(custDir, "skills", "skills.json")
		skillsJSONAct := matchFileAction(opts.Ignore, "skills/skills.json")
		if opts.PruneIgnored && skillsJSONAct == ignore.ActionIgnore && fileExists(repoSkillsJSON) {
			relKey := "skills/skills.json"
			res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, relKey)
			if !pretend {
				if err := os.Remove(repoSkillsJSON); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, relKey)
			}
		} else if skillsJSONAct != ignore.ActionInclude {
			if fileExists(skillsJSON) {
				res.FilteredFiles++
			}
		} else if fileExists(skillsJSON) {
			changed, oversized, err := syncFileToRepo(
				skillsJSON,
				repoSkillsJSON,
				"skills/skills.json",
				opts, &meta, pretend, errOut,
			)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
			} else if changed {
				res.SkillFilesExported++
			}
		} else if opts.Prune && fileExists(repoSkillsJSON) {
			relKey := "skills/skills.json"
			res.PrunedFiles = append(res.PrunedFiles, relKey)
			if !pretend {
				if err := os.Remove(repoSkillsJSON); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, relKey)
				if opts.Tombstones != nil {
					opts.Tombstones.Customizations[relKey] = tombstones.FileEntry{
						DeletedAt: now,
						Machine:   opts.MachineName,
					}
				}
			}
		}

		localSkillsDir := filepath.Join(opts.ConfigDir, "skills")
		localSkillSet := map[string]struct{}{}
		if entries, err := os.ReadDir(localSkillsDir); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(ent.Name(), true) {
					continue
				}
				skillName := ent.Name()
				localSkillSet[skillName] = struct{}{}
				srcSkill := filepath.Join(localSkillsDir, skillName)
				dstSkill := filepath.Join(custDir, "skills", skillName)

				if matchSkillAction(opts.Ignore, skillName) != ignore.ActionInclude {
					res.FilteredSkills++
					continue
				}

				// Zombie protection for entire tombstoned skill folder.
				if opts.Tombstones != nil {
					if tomb, ok := opts.Tombstones.Skills[skillName]; ok {
						newest := newestDirMTime(srcSkill)
						if !opts.ForcePush && !tomb.DeletedAt.IsZero() && !newest.After(tomb.DeletedAt) {
							continue
						}
						if !pretend {
							delete(opts.Tombstones.Skills, skillName)
						}
					}
				}

				keep := map[string]struct{}{}
				walkErr := filepath.WalkDir(srcSkill, func(p string, d os.DirEntry, wErr error) error {
					if wErr != nil || p == srcSkill {
						return wErr
					}
					if d.Type()&os.ModeSymlink != 0 {
						return nil
					}
					if shouldSkipSkillEntry(d.Name(), d.IsDir()) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					if d.IsDir() {
						return nil
					}
					rel, err := filepath.Rel(srcSkill, p)
					if err != nil {
						return err
					}
					relSlash := filepath.ToSlash(rel)
					relKey := "skills/" + skillName + "/" + relSlash
					fileAct := matchFileAction(opts.Ignore, relKey)
					if fileAct != ignore.ActionInclude {
						res.FilteredFiles++
						// Keep in map so non-prune-ignored stale cleanup does not touch out_of_scope files.
						if fileAct == ignore.ActionOutOfScope {
							keep[relSlash] = struct{}{}
						}
						return nil
					}
					keep[relSlash] = struct{}{}

					changed, oversized, err := syncFileToRepo(p, filepath.Join(dstSkill, rel), relKey, opts, &meta, pretend, errOut)
					if err != nil {
						return err
					}
					if oversized {
						res.SkippedOversized++
					} else if changed {
						res.SkillFilesExported++
					}
					return nil
				})
				if walkErr != nil {
					return nil, fmt.Errorf("walk skill %q: %w", skillName, walkErr)
				}

				if dirExists(dstSkill) {
					staleKeys := pruneStaleSkillFiles(dstSkill, skillName, keep, &meta, opts.Ignore, opts.PruneIgnored, pretend)
					for _, rk := range staleKeys {
						if opts.PruneIgnored && matchFileAction(opts.Ignore, rk) == ignore.ActionIgnore {
							res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, rk)
							continue
						}
						if opts.Prune && matchFileAction(opts.Ignore, rk) == ignore.ActionInclude {
							res.PrunedFiles = append(res.PrunedFiles, rk)
							if !pretend && opts.Tombstones != nil {
								opts.Tombstones.Customizations[rk] = tombstones.FileEntry{
									DeletedAt: now,
									Machine:   opts.MachineName,
								}
							}
						}
					}
				}
			}
		}

		// Check repo skills for push --prune and push --prune-ignored.
		if opts.Prune || (opts.PruneIgnored && opts.Ignore != nil) {
			repoSkillsDir := filepath.Join(custDir, "skills")
			if repoEntries, err := os.ReadDir(repoSkillsDir); err == nil {
				for _, ent := range repoEntries {
					if !ent.IsDir() || shouldSkipSkillEntry(ent.Name(), true) {
						continue
					}
					skillName := ent.Name()
					skillAct := matchSkillAction(opts.Ignore, skillName)
					repoSkillPath := filepath.Join(repoSkillsDir, skillName)

					if opts.PruneIgnored && skillAct == ignore.ActionIgnore {
						res.PrunedIgnoredSkills = append(res.PrunedIgnoredSkills, skillName)
						if !pretend {
							if err := os.RemoveAll(repoSkillPath); err != nil {
								return nil, err
							}
							prefix := "skills/" + skillName + "/"
							for k := range meta.Files {
								if strings.HasPrefix(k, prefix) {
									delete(meta.Files, k)
								}
							}
						}
						continue
					}

					// Also prune individual [ignore] files inside an included repo skill.
					if opts.PruneIgnored && skillAct == ignore.ActionInclude {
						_ = filepath.WalkDir(repoSkillPath, func(p string, d os.DirEntry, wErr error) error {
							if wErr != nil || p == repoSkillPath || d.IsDir() {
								return wErr
							}
							rel, rErr := filepath.Rel(repoSkillPath, p)
							if rErr != nil {
								return nil
							}
							rk := "skills/" + skillName + "/" + filepath.ToSlash(rel)
							if matchFileAction(opts.Ignore, rk) == ignore.ActionIgnore {
								res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, rk)
								if !pretend {
									if err := os.Remove(p); err == nil {
										delete(meta.Files, rk)
									}
									cleanupEmptySkillParents(filepath.Dir(p), repoSkillPath)
								}
							}
							return nil
						})
					}

					if !opts.Prune {
						continue
					}
					if skillAct != ignore.ActionInclude {
						continue
					}
					if _, exists := localSkillSet[skillName]; exists {
						continue
					}
					res.PrunedSkills = append(res.PrunedSkills, skillName)
					if !pretend {
						if err := os.RemoveAll(repoSkillPath); err != nil {
							return nil, err
						}
						prefix := "skills/" + skillName + "/"
						for k := range meta.Files {
							if strings.HasPrefix(k, prefix) {
								delete(meta.Files, k)
							}
						}
						if opts.Tombstones != nil {
							for k := range opts.Tombstones.Customizations {
								if strings.HasPrefix(k, prefix) {
									delete(opts.Tombstones.Customizations, k)
								}
							}
							opts.Tombstones.Skills[skillName] = tombstones.SkillEntry{
								DeletedAt: now,
								Machine:   opts.MachineName,
							}
						}
					}
				}
			}
		}
	}

	if opts.IncludeMCPConfig && opts.ConfigDir != "" {
		mcpSrc := filepath.Join(opts.ConfigDir, "mcp_config.json")
		mcpDst := filepath.Join(custDir, "mcp_config.json")
		mcpAct := matchFileAction(opts.Ignore, "mcp_config.json")
		if opts.PruneIgnored && mcpAct == ignore.ActionIgnore && fileExists(mcpDst) {
			res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, "mcp_config.json")
			if !pretend {
				if err := os.Remove(mcpDst); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, "mcp_config.json")
			}
		} else if mcpAct != ignore.ActionInclude {
			if fileExists(mcpSrc) {
				res.FilteredFiles++
			}
		} else if fileExists(mcpSrc) {
			changed, oversized, err := syncFileToRepo(
				mcpSrc,
				mcpDst,
				"mcp_config.json",
				opts, &meta, pretend, errOut,
			)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
			} else if changed {
				res.MCPExported = true
			}
		} else if opts.Prune && fileExists(mcpDst) {
			res.PrunedFiles = append(res.PrunedFiles, "mcp_config.json")
			if !pretend {
				if err := os.Remove(mcpDst); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, "mcp_config.json")
				if opts.Tombstones != nil {
					opts.Tombstones.Customizations["mcp_config.json"] = tombstones.FileEntry{
						DeletedAt: now,
						Machine:   opts.MachineName,
					}
				}
			}
		}
	}

	sort.Strings(res.PrunedSkills)
	sort.Strings(res.PrunedFiles)
	sort.Strings(res.PrunedIgnoredSkills)
	res.PrunedIgnoredFiles = dedupeSorted(res.PrunedIgnoredFiles)

	if opts.IncludePluginsManifest && opts.ConfigDir != "" {
		updated, err := updatePluginsManifest(opts.ConfigDir, filepath.Join(custDir, pluginsFileName), opts.MachineName, pretend)
		if err != nil {
			return nil, err
		}
		res.PluginsManifestUpdated = updated
	}

	if !pretend {
		newMetaBytes, err := marshalPretty(meta)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(origMetaBytes, newMetaBytes) {
			if err := atomicWriteBytes(metaPath, newMetaBytes, 0o644); err != nil {
				return nil, err
			}
		}
	}

	return res, nil
}

func syncFileToRepo(src, dst, relKey string, opts Options, meta *MetadataStore, pretend bool, errOut io.Writer) (changed bool, oversized bool, err error) {
	info, err := os.Stat(src)
	if err != nil {
		return false, false, err
	}

	if opts.Tombstones != nil {
		if tomb, ok := opts.Tombstones.Customizations[relKey]; ok {
			if !opts.ForcePush && !tomb.DeletedAt.IsZero() && !info.ModTime().UTC().After(tomb.DeletedAt) {
				return false, false, nil
			}
			if !pretend {
				delete(opts.Tombstones.Customizations, relKey)
			}
		}
	}

	if opts.MaxFileSizeBytes > 0 && info.Size() > opts.MaxFileSizeBytes {
		msg := opts.tr().T(i18n.KeyCustSkippedOversized, float64(info.Size())/(1024*1024), src)
		if opts.OnWarning != nil {
			opts.OnWarning("cust_oversized", msg, src)
		} else if errOut != nil {
			fmt.Fprintln(errOut, msg)
		}
		return false, true, nil
	}

	srcData, err := os.ReadFile(src)
	if err != nil {
		return false, false, err
	}
	sum := sha256Hex(srcData)

	if dstData, err := os.ReadFile(dst); err == nil && sha256Hex(dstData) == sum {
		return false, false, nil
	}

	if !pretend {
		if err := atomicWriteBytes(dst, srcData, 0o644); err != nil {
			return false, false, err
		}
		meta.Files[relKey] = FileMeta{
			UpdatedAt: info.ModTime().UTC(),
			SHA256:    sum,
			Machine:   opts.MachineName,
		}
	}
	return true, false, nil
}

func pruneStaleSkillFiles(dstSkill, skillName string, keep map[string]struct{}, meta *MetadataStore, matcher *ignore.Matcher, pruneIgnored, pretend bool) []string {
	var staleKeys []string
	var dirs []string
	_ = filepath.WalkDir(dstSkill, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dstSkill {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		rel, rErr := filepath.Rel(dstSkill, p)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if _, ok := keep[relSlash]; !ok {
			relKey := "skills/" + skillName + "/" + relSlash
			act := matchFileAction(matcher, relKey)
			if act == ignore.ActionOutOfScope {
				return nil
			}
			if act == ignore.ActionIgnore && !pruneIgnored {
				return nil
			}
			staleKeys = append(staleKeys, relKey)
			if !pretend {
				if os.Remove(p) == nil {
					delete(meta.Files, relKey)
				}
			}
		}
		return nil
	})
	if !pretend {
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
	}
	sort.Strings(staleKeys)
	return staleKeys
}
