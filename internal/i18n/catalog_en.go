package i18n

var catalogEn = map[Key]string{
	// CLI general & global flags
	KeyCLIErrorPrefix:       "Error: %v",
	KeyCLIFlagConfig:        "Path to config.yaml",
	KeyCLIFlagLang:          "CLI language (en, es, auto)",
	KeyCLIFlagColor:         "Color output mode (auto, always, never; also y/n)",
	KeyCLIFlagHelp:          "Show help for this command",
	KeyCLIFlagVersion:       "Print the installed version",
	KeyCLIUnsupportedLang:   "unsupported language %q (supported: en, es, auto)",
	KeyCLIUnsupportedColor:  "unsupported color mode %q (supported: auto, always, never, y, n)",
	KeyCLIUnknownSubcommand: "Unknown subcommand: %q",
	KeyCLIUsage: `agysync — Cross-OS backup and sync for Antigravity conversations

Usage:
  agysync [-c|--config <path>] [-l|--lang <en|es|auto>] [--color <auto|always|never>] <command> [options]

Commands:
  init            Create local config.yaml by detecting Antigravity paths and projects
  config          Inspect or update settings in config.yaml (list, get, set, unset)
  ignore          Manage .agysyncignore scope and ignore rules (init, path, show, check, edit)
  status          Show local vs. repository state (read-only)
  push            Export conversations, generate Markdown, and push changes to GitHub
  pull            Additively import conversations (requires Antigravity to be closed)
  merge-projects  List local projects or merge a duplicate project into another
  export-md       Export local conversations to readable Markdown files
  restore-backup  List or restore an automatic pre-sync backup
  doctor          Verify dependencies, SQLite integrity, path roots, and remote access
  ui              Start the embedded local web UI on 127.0.0.1
  man             Display the embedded manual page (formatted on TTY, or raw roff)
  version         Print the installed version

Global options:
  -c, --config <path>          Path to config.yaml
  -l, --lang <en|es|auto>      CLI language (en, es, auto)
      --color <mode>           Color output mode (auto, always, never; also y/n)
  -h, --help                   Show help for this command
  -v, --version                Print the installed version

Short flags can be bundled in POSIX style (e.g. "agysync push -pP", "agysync pull -fPr").
Run "agysync <command> --help" to see options for a specific command.
`,
	KeyCLIRunInitFirst:  "Run 'agysync init' first to create the local configuration",
	KeyCLIOptionsHeader: "Options:",
	KeyCLIWarningPrefix: "[WARN]",
	KeyCLIUntitled:      "(untitled)",

	// init command
	KeyInitUsageHeader:        "Usage: agysync init [options]\n\nCreate local config.yaml by detecting Antigravity paths and projects.",
	KeyInitFlagRemote:         "Private GitHub repository URL",
	KeyInitFlagMachine:        "Identifier name for this machine",
	KeyInitFlagRepoPath:       "Local folder where the data repository will be cloned",
	KeyInitFlagBranch:         "Git branch to use (default main)",
	KeyInitFlagAgyDir:         "Path to ~/.gemini/antigravity",
	KeyInitFlagCfgDir:         "Path to ~/.gemini/config",
	KeyInitFlagNonInteractive: "Do not prompt interactively",
	KeyInitFlagForce:          "Overwrite config.yaml if it already exists",
	KeyInitFileExists:         "File %s already exists. Use --force to overwrite.",
	KeyInitPromptOverwrite:    "%s already exists. Overwrite? (y/N)",
	KeyInitCancelled:          "Operation cancelled.",
	KeyInitPromptLanguage:     "CLI language / Idioma (en/es/auto) [%s]",
	KeyInitInvalidLanguage:    "Unsupported language %q. Use en, es, or auto.",
	KeyInitPromptMachine:      "Name for this machine [%s]",
	KeyInitPromptRemoteURL:    "Private GitHub repository URL [%s]",
	KeyInitPromptRepoPath:     "Local folder for the data repository [%s]",
	KeyInitDetectedRoots:      "Detected path roots for translating URIs across Linux/Windows/macOS:",
	KeyInitPromptAddRoot:      "Add or update a root (format name=/path, Enter to continue)",
	KeyInitInvalidRootFormat:  "Invalid format. Use name=/path (e.g. projects=/home/user/projects or projects=C:/Users/user/Projects)",
	KeyInitPromptAnotherRoot:  "Another root (Enter to finish)",
	KeyInitErrSavingConfig:    "Error saving configuration: %v",
	KeyInitSavedConfig:        "Configuration saved to: %s",
	KeyInitConfiguredRoots:    "Configured roots:",
	KeyInitPromptCloneRepo:    "Initialize/clone the data repository now? (Y/n)",
	KeyInitWarnPrepareRepo:    "Warning while preparing repository: %v",
	KeyInitRepoReady:          "Repository ready at: %s",

	// config command
	KeyConfigUsageHeader: `Usage: agysync config <action> [arguments]

Inspect or modify settings in config.yaml.

Actions:
  list                  Show all effective settings in key=value format
  get <key>             Print the current value of a setting
  set <key> <value>     Update a setting (also accepts <key>=<value>)
  unset <key>           Remove a roots.<name> entry or reset a setting to its default

Supported keys:
  machine_name, tags (comma-separated), language (en|es|auto), color (auto|always|never),
  gemini_dir, antigravity_dir, config_dir, repo_path, remote_url, branch, backup_dir,
  roots.<name>, sync.include_step_outputs, sync.include_thinking_in_md,
  sync.max_file_size_mb, sync.keep_pre_sync_backups, sync.include_global_rules,
  sync.include_global_skills, sync.include_plugins_manifest, sync.include_mcp_config

Run "agysync config <action> --help" for action-specific details.`,
	KeyConfigListUsageHeader:    "Usage: agysync config list\n\nList all effective configuration keys and values.",
	KeyConfigGetUsageHeader:     "Usage: agysync config get <key>\n\nPrint the current value of a configuration key.",
	KeyConfigSetUsageHeader:     "Usage: agysync config set <key> <value>\n       agysync config set <key>=<value>\n\nValidate and save a configuration value to config.yaml.",
	KeyConfigUnsetUsageHeader:   "Usage: agysync config unset <key>\n\nRemove a roots.<name> mapping or reset a setting to its default value.",
	KeyConfigUnknownAction:      "Unknown config action: %q",
	KeyConfigListArgsErr:        "config list does not accept positional arguments",
	KeyConfigGetArgsErr:         "config get requires exactly one key: agysync config get <key>",
	KeyConfigSetArgsErr:         "config set requires <key> <value> or <key>=<value>",
	KeyConfigUnsetArgsErr:       "config unset requires exactly one key: agysync config unset <key>",
	KeyConfigUpdated:            "Updated %s = %s in %s",
	KeyConfigRootRemoved:        "Removed %s from %s",
	KeyConfigResetDefault:       "Reset %s to default (%s) in %s",
	KeyConfigCleared:            "Cleared %s in %s",
	KeyConfigErrUnknownKey:      "unknown configuration key %q",
	KeyConfigErrRootNotFound:    "root %q is not defined in config.yaml",
	KeyConfigErrInvalidRootName: "invalid root name in %q (use letters, digits, '-' or '_', starting with a letter or digit)",
	KeyConfigErrInvalidValue:    "invalid value for %q: %v",
	KeyConfigWarnRemoteMismatch: "[WARN] Existing Git repository at %s still points origin to %q. Update it manually with: git -C %q remote set-url origin %q",
	KeyConfigWarnRemoteStillSet: "[WARN] Existing Git repository at %s still has origin configured as %q.",

	// status command
	KeyStatusUsageHeader:    "Usage: agysync status [options]\n\nShow local vs. repository state (read-only).",
	KeyStatusFlagNoIgnore:   "Bypass .agysyncignore rules for this run",
	KeyStatusMachine:        "Machine: %s (%s)",
	KeyStatusConfig:         "Config: %s",
	KeyStatusRepoData:       "Data repo: %s (initialized: %v)",
	KeyStatusIgnoreFiles:    "Ignore rules: repo=%v | local=%v",
	KeyStatusAgyRunning:     "Antigravity status: RUNNING (%s)",
	KeyStatusAgyClosed:      "Antigravity status: closed",
	KeyStatusSummary:        "Summary: %d local | %d in repo | %d synced",
	KeyStatusFiltered:       "  Filtered by .agysyncignore: %d conversation(s), %d project(s), %d skill(s), %d customization file(s)",
	KeyStatusStaleIgnored:   "  [WARN] %d [ignore] item(s) still have older snapshots in the repo (%d conv, %d project, %d customization). Run 'agysync push --prune-ignored -p' to preview removal.",
	KeyStatusEnabled:        "enabled",
	KeyStatusDisabled:       "disabled",
	KeyStatusCustomizations: "Customizations: %d local rule(s) / %d in repo | %d local skill(s) / %d in repo | %d plugin(s) | mcp_config=%s",
	KeyStatusCustPending:    "  Pending customizations: %d to push | %d to pull",
	KeyStatusPendingPrunes:  "  Pending prunes (with pull --prune): %d conversation(s), %d project(s), %d skill(s), %d customization file(s)",
	KeyStatusOnlyLocal:      "Local only (pending push)",
	KeyStatusOnlyRepo:       "Repo only (pending pull)",
	KeyStatusLocalNewer:     "Newer locally",
	KeyStatusRepoNewer:      "Newer in repo",
	KeyStatusSteps:          "steps=%d",
	KeyStatusUnmappedURIs:   "[WARN] URIs without a mapped root in config.yaml:",

	// push command
	KeyPushUsageHeader:     "Usage: agysync push [options]\n\nExport conversations, generate Markdown, and push changes to GitHub.",
	KeyPushFlagOnly:        "Sync only one UUID (or unique prefix)",
	KeyPushFlagPretend:      "Show what would be exported without writing anything",
	KeyPushFlagNoGitPush:   "Commit locally in repo_path without running git push",
	KeyPushFlagIncThinking: "Include reasoning blocks in exported .md files",
	KeyPushFlagForce:       "Re-export even if nothing changed",
	KeyPushFlagPrune:         "Remove items deleted locally from the sync repo and record tombstones (incompatible with --only)",
	KeyPushFlagPruneIgnored:  "Remove old repo snapshots of [ignore] items without touching local files or tombstones (incompatible with --only)",
	KeyPushFlagNoIgnore:      "Bypass .agysyncignore rules for this run",
	KeyPushFlagMessage:       "Custom Git commit message",
	KeyPushErr:               "Push error: %v",
	KeyPushGitCommitHint:     "Hint: make sure Git user.name and user.email are configured in repo_path or globally.",
	KeyPushCompleted:         "%sPush completed: %d exported, %d unchanged, %d project(s) updated.",
	KeyPushFiltered:          "%sFiltered by .agysyncignore: %d conversation(s), %d project(s), %d skill(s), %d customization file(s)",
	KeyPushPruned:            "%sPruned from repo: %d conversation(s), %d project(s), %d skill(s), %d customization file(s)",
	KeyPushPrunedIgnored:     "%sRemoved [ignore] snapshot(s) from repo: %d conversation(s), %d project(s), %d skill(s), %d customization file(s)",
	KeyPushPrunedIgnoredHint: "Note: local files were kept and no tombstones were created. Earlier Git commits still contain previous versions.",
	KeyPushCustomizations:  "%sCustomizations: %d rule(s), %d skill file(s), plugins-manifest=%v, mcp=%v",
	KeyPushGitStatus:       "Git commit: %v | Git push: %v",
	KeyPushUnmappedURIs:    "[WARN] Some paths did not match any entry in 'roots' (config.yaml):",

	// pull command
	KeyPullUsageHeader:       "Usage: agysync pull [options]\n\nAdditively import conversations (requires Antigravity to be closed).",
	KeyPullFlagOnly:          "Import only one UUID (or unique prefix)",
	KeyPullFlagPretend:        "Simulate pull without modifying ~/.gemini/",
	KeyPullFlagNoBackup:      "Skip automatic pre-sync backup",
	KeyPullFlagForceOver:        "Overwrite even when the local version is newer",
	KeyPullFlagRefreshHub:       "Remove agyhub_summaries_proto.pb (backed up first) to rebuild UI cache",
	KeyPullFlagPrune:            "Propagate deletions recorded in deletions.json to this machine (protects unpushed local items)",
	KeyPullFlagPruneIgnored:     "Remove local copies of out-of-scope ([only]/[exclude]) items after pre-sync backup (never removes [ignore] items)",
	KeyPullFlagNoIgnore:         "Bypass .agysyncignore rules for this run",
	KeyPullErr:                  "Pull error: %v",
	KeyPullBackupCreated:        "Pre-sync backup created at: %s",
	KeyPullSummary:              "%sPull summary: %d new, %d updated, %d skipped.",
	KeyPullFiltered:             "%sFiltered by .agysyncignore: %d conversation(s), %d project(s), %d customization(s)",
	KeyPullPruned:               "%sPruned locally: %d conversation(s), %d project(s), %d customization(s)",
	KeyPullPrunedIgnored:        "%sRemoved out-of-scope locally (--prune-ignored): %d conversation(s), %d project(s), %d customization(s)",
	KeyPullNewProjects:          "%sNew projects: %d",
	KeyPullDedupProjects:        "%sDeduplicated projects (reusing local ID): %d",
	KeyPullRenamedProjects:      "%sRenamed projects: %d",
	KeyPullPrunedProjects:       "%sPruned projects: %d",
	KeyPullCustomizations:       "%sCustomizations: %d new, %d updated, %d skipped.",
	KeyPullCustomizationsPruned: "%sCustomizations: %d new, %d updated, %d pruned, %d skipped.",
	KeyPullHubCacheRefreshed: "UI cache (agyhub_summaries_proto.pb) cleared; Antigravity will regenerate it on startup.",
	KeyPullUnmappedURIs:      "[WARN] Some paths did not match any entry in 'roots' (config.yaml):",

	// merge-projects command
	KeyMergeUsageHeader:        "Usage: agysync merge-projects --list [options]\n       agysync merge-projects [options] <source> <target>\n\nList local projects or merge a duplicate source project into a target project (requires Antigravity to be closed).",
	KeyMergeFlagList:           "List local projects with conversation counts and duplicate-folder markers (read-only)",
	KeyMergeFlagName:           "Rename the target project while merging",
	KeyMergeFlagPretend:        "Simulate the merge without modifying local files or repo_path",
	KeyMergeFlagNoBackup:       "Skip automatic pre-sync backup",
	KeyMergeFlagNoRepoCleanup:  "Do not remove the source project or record a merge tombstone in repo_path",
	KeyMergeArgsErr:            "merge-projects requires <source> and <target> (or --list)",
	KeyMergeListArgsErr:        "merge-projects --list does not accept positional arguments",
	KeyMergeErr:                "Merge error: %v",
	KeyMergeNoProjects:         "No local projects found in %s",
	KeyMergeProjectsHeader:     "Local projects (%d):",
	KeyMergeDupHint:            "Hint: projects marked [DUP] share the same folder URI. Run 'agysync merge-projects -p <source> <target>' to preview a merge.",
	KeyMergeConvsCount:         "%d conv(s)",
	KeyMergeBackupCreated:      "Pre-sync backup created at: %s",
	KeyMergeSummary:            "%sMerged %s (%s) -> %s (%s): %d conversation(s) moved.",
	KeyMergeRenamed:            "%sRenamed target project: %s -> %s",
	KeyMergeHubCacheRefreshed:  "UI cache (agyhub_summaries_proto.pb) cleared; Antigravity will regenerate it on startup.",
	KeyMergeRepoCleaned:        "%sRepository cleanup: source removed=%v | merge tombstone=%v",
	KeyMergeNextPushHint:       "Next step: run 'agysync push' to update the backup repository and archive.",
	KeyMergeErrAgyRunning:      "Antigravity is running (%s). Close it completely before running merge-projects to avoid SQLite corruption",
	KeyMergeErrProjectNotFound: "no local project found matching %q",
	KeyMergeErrProjectAmbiguous: "selector %q matches %d projects (%s); specify more characters or the full ID",
	KeyMergeErrSameProject:     "source and target refer to the same project (%s)",

	// ignore command
	KeyIgnoreUsageHeader: `Usage: agysync ignore <action> [options]

Manage shared (repo) and optional local .agysyncignore rules.

Actions:
  init      Create a commented .agysyncignore template
  path      Print the exact path to .agysyncignore (raw stdout)
  show      Display the active environment and parsed rules with line numbers
  check     Evaluate which rule matches each project, conversation, skill, or file
  edit      Open .agysyncignore in $VISUAL/$EDITOR and validate syntax on exit

Run "agysync ignore <action> --help" for action-specific options.`,
	KeyIgnoreInitUsageHeader:  "Usage: agysync ignore init [options]\n\nCreate a commented .agysyncignore template in the repo or local config dir.",
	KeyIgnorePathUsageHeader:  "Usage: agysync ignore path [options]\n\nPrint the resolved path to the shared or local .agysyncignore file.",
	KeyIgnoreShowUsageHeader:  "Usage: agysync ignore show [options]\n\nDisplay the effective environment and active rules with file:line numbers.",
	KeyIgnoreCheckUsageHeader: "Usage: agysync ignore check [options] [filter...]\n\nEvaluate .agysyncignore rules across projects, conversations, skills, and files.\nUse --os, --machine, or --tag to simulate another environment.",
	KeyIgnoreEditUsageHeader:  "Usage: agysync ignore edit [options]\n\nOpen .agysyncignore in $VISUAL or $EDITOR and validate syntax on exit.",
	KeyIgnoreUnknownAction:    "Unknown ignore action: %q",
	KeyIgnoreFlagLocal:        "Target the optional local .agysyncignore next to config.yaml (never pushed to Git)",
	KeyIgnoreFlagForce:        "Overwrite an existing .agysyncignore file",
	KeyIgnoreFlagOS:           "Simulate an operating system (linux, macos/darwin, windows/win, freebsd, openbsd, netbsd, dragonfly)",
	KeyIgnoreFlagMachine:      "Simulate a machine_name value",
	KeyIgnoreFlagTag:          "Simulate machine tag(s) (comma-separated or repeatable)",
	KeyIgnoreFlagAll:          "Show included items as well as filtered/ignored items",
	KeyIgnoreArgsErr:          "unexpected positional argument(s) for ignore %s",
	KeyIgnoreFileExists:       "File %s already exists. Use --force to overwrite.",
	KeyIgnoreCreated:          "Created template: %s",
	KeyIgnoreNotFound:         "No .agysyncignore file found at %s (run 'agysync ignore init%s' to create one)",
	KeyIgnoreEnvHeader:        "Environment: os=%s | families=%s | machine=%s | tags=%s",
	KeyIgnoreFileHeader:       "Rules file: %s (%d rule(s))",
	KeyIgnoreNoRules:          "No active .agysyncignore rules found.",
	KeyIgnoreCheckHeader:      "Evaluating %d rule(s) for os=%s machine=%s tags=%s:",
	KeyIgnoreCheckNoMatches:   "No items matched the filter (use --all to include unaffected items).",
	KeyIgnoreCheckStaleHint:   "[WARN] %d [ignore] item(s) still exist in the repo ([in-repo]). Run 'agysync push --prune-ignored -p' to preview removal.",
	KeyIgnoreInvalidOS:        "unsupported OS %q (supported: linux, macos/darwin, windows/win, freebsd, openbsd, netbsd, dragonfly, solaris, illumos, aix, plan9, android)",
	KeyIgnoreEditValidated:    "Syntax valid: %s (%d rule(s))",
	KeyIgnoreEditInvalid:      "Syntax error after editing: %v",
	KeyIgnoreEditErr:          "Error launching editor %q: %v",
	KeyIgnoreActionOutOfScope: "out of scope for this environment",
	KeyIgnoreActionIgnore:     "ignored everywhere ([ignore])",
	KeyIgnoreActionInclude:    "included",
	KeyIgnoreInheritedFrom:    "inherited from %s",
	KeyIgnoreInRepoTag:        "[in-repo]",

	// export-md command
	KeyExportUsageHeader:     "Usage: agysync export-md [options]\n\nExport local conversations to readable Markdown files.",
	KeyExportFlagOut:         "Output directory for Markdown files",
	KeyExportFlagOnly:        "Export only one UUID (or unique prefix)",
	KeyExportFlagIncThinking: "Include reasoning blocks",
	KeyExportFlagNoIgnore:    "Bypass .agysyncignore rules for this run",
	KeyExportErr:             "Error exporting Markdown: %v",
	KeyExportDone:            "Exported %d Markdown file(s) to %s",

	// restore-backup command
	KeyBackupUsageHeader:     "Usage: agysync restore-backup [options] [list | <timestamp> | latest]\n\nList or restore an automatic pre-sync backup.",
	KeyBackupFlagKeepCreated: "Keep new files created during that pull",
	KeyBackupErrList:         "Error listing backups: %v",
	KeyBackupNoneFound:       "No pre-sync backups found in %s",
	KeyBackupAvailable:       "Available backups in %s:",
	KeyBackupItem:            "  - %s  (%s, %d items)",
	KeyBackupErrAgyRunning:   "Error: Antigravity is running (%s). Close it before restoring.",
	KeyBackupErrNoneToRest:   "Error: no backups available to restore.",
	KeyBackupErrRestore:      "Error restoring %s: %v",
	KeyBackupRestored:        "Backup successfully restored from %s",

	// doctor command
	KeyDoctorUsageHeader:   "Usage: agysync doctor [options]\n\nVerify dependencies, SQLite integrity, path roots, and remote access.",
	KeyDoctorTagOK:         "[OK]     ",
	KeyDoctorTagWarn:       "[WARN]   ",
	KeyDoctorTagError:      "[ERROR]  ",
	KeyDoctorGitErr:        "git: %v",
	KeyDoctorGitOK:         "git installed: %s",
	KeyDoctorCfgErr:        "config: %v",
	KeyDoctorCfgOK:         "config loaded: %s (machine=%s, language=%s)",
	KeyDoctorLangInvalid:   "unsupported language %q in config.yaml; falling back to %s (supported: en, es, auto)",
	KeyDoctorColorInvalid:  "unsupported color mode %q in config.yaml; falling back to %s (supported: auto, always, never)",
	KeyDoctorAgyDirMissing: "antigravity_dir not found: %s",
	KeyDoctorAgyDirOK:      "antigravity_dir: %s",
	KeyDoctorDaemonErr:     "could not check daemon: %v",
	KeyDoctorDaemonRunning: "Antigravity is running (%s) — close it before running pull",
	KeyDoctorDaemonClosed:  "Antigravity is closed (ready for push or pull)",
	KeyDoctorSumDBErr:      "conversation_summaries.db: %v",
	KeyDoctorSumDBReadErr:  "read conversation_summaries.db: %v",
	KeyDoctorSumDBOK:       "conversation_summaries.db intact (%d conversations)",
	KeyDoctorURIsUnmapped:  "%d URI(s) without a matching root in config.yaml (e.g. %s)",
	KeyDoctorURIsOK:        "all workspace URIs match configured 'roots'",
	KeyDoctorSumDBMissing:  "conversation_summaries.db does not exist yet at %s",
	KeyDoctorConvDBCorrupt: "corrupt DB %s: %v",
	KeyDoctorConvDBOK:      "SQLite conversations verified: %d/%d intact",
	KeyDoctorCustOK:        "global customizations: rules=%v | skills=%d (%s) | plugins=%d | mcp_config=%s",
	KeyDoctorIgnoreOK:      ".agysyncignore valid (%s): %s (%d rule(s))",
	KeyDoctorIgnoreErr:     ".agysyncignore invalid (%s): %v",
	KeyDoctorIgnoreMissing: ".agysyncignore (%s): not configured (%s)",
	KeyDoctorRemoteErr:     "Git remote unreachable (%s): %v",
	KeyDoctorRemoteOK:      "GitHub remote connection verified (%s)",
	KeyDoctorNoOrigin:      "local repo has no 'origin' remote: %s",
	KeyDoctorRepoNotCloned: "repo_path not cloned yet: %s (will be cloned on first push/pull)",

	// man command
	KeyManUsageHeader: "Usage: agysync man [options]\n\nDisplay the embedded agysync(1) manual page formatted on interactive terminals\n(using man(1) when available, or the built-in renderer and pager on Windows),\nor print raw roff source when piped, redirected, or with --raw.",
	KeyManFlagRaw:     "Print raw roff source to stdout without formatting or paging",
	KeyManArgsErr:     "man does not accept positional arguments",
	KeyManViewerErr:   "Error launching man viewer: %v",

	// ui command
	KeyUIUsageHeader:     "Usage: agysync ui [options]\n\nStart the embedded local web UI strictly on 127.0.0.1.",
	KeyUIFlagPort:        "Local TCP port on 127.0.0.1 (0 = random ephemeral port)",
	KeyUIFlagNoOpen:      "Do not open the default browser automatically",
	KeyUIInvalidPort:     "invalid port %d (expected 0-65535)",
	KeyUIArgsErr:         "ui does not accept positional arguments",
	KeyUIListening:       "agysync web UI listening at: %s (press Ctrl+C to stop)",
	KeyUIOpenBrowserWarn: "Could not open browser automatically: %v",
	KeyUIShuttingDown:    "Shutting down web UI...",

	// internal/safety
	KeyDaemonActivePID:  "active process with PID %d (%s)",
	KeyDaemonActivePort: "active local port %d (%s)",

	// internal/syncer
	KeySyncVerifyProcessErr:    "verify Antigravity processes: %w",
	KeySyncAntigravityRunning:  "Antigravity is running (%s). Close it completely before running pull to avoid SQLite corruption",
	KeySyncCreateBackupErr:     "create pre-sync backup: %w",
	KeySyncUUIDNotFound:        "no conversation found matching %q",
	KeySyncUUIDAmbiguous:       "prefix %q matches %d conversations (%s); specify more characters",
	KeySyncPruneWithOnlyErr:    "--prune / --prune-ignored cannot be combined with --only",
	KeySyncBrainOversized:      "[warn] skipped oversized file (%.1f MB > limit): %s",
	KeySyncReasonNew:           "new conversation",
	KeySyncReasonForced:        "forced (--force-overwrite)",
	KeySyncReasonLocalDBNoSum:  "local .db exists without summary (use --force-overwrite to replace)",
	KeySyncReasonRemoteNewer:   "remote is newer",
	KeySyncReasonLocalNewer:    "local is newer",
	KeySyncReasonSameDateSteps: "same timestamp, remote has more steps (%d > %d)",
	KeySyncReasonMetaChanged:   "title or annotation changed",
	KeySyncReasonProjectMerged: "project merged",
	KeySyncReasonUnchanged:     "unchanged",
	KeySyncReasonRemoteSteps:   "remote has more steps",
	KeySyncReasonKeepLocal:     "keeping local version",
	KeySyncReasonPruned:        "deleted in repo (--prune)",

	// internal/customizations
	KeyCustSkippedOversized:  "[warn] skipped oversized customization (%.1f MB > limit): %s",
	KeyCustReasonNewFile:     "new file",
	KeyCustReasonReadErr:     "error reading local file: %v",
	KeyCustReasonUnchanged:   "unchanged",
	KeyCustReasonForced:      "forced (--force-overwrite)",
	KeyCustReasonRemoteNewer: "remote is newer",
	KeyCustReasonLocalNewer:  "local is newer",
	KeyCustReasonPruned:      "deleted in repo (--prune)",

	// internal/projects
	KeyProjReasonLocalNewer: "local project is newer",

	// progress spinner phases
	KeyProgressGitPrepare:           "Preparing Git repository...",
	KeyProgressGitPull:              "Fetching remote changes...",
	KeyProgressGitCommit:            "Committing changes...",
	KeyProgressGitPush:              "Pushing changes to Git remote...",
	KeyProgressScanLocal:            "Scanning local conversations...",
	KeyProgressScanRepo:             "Scanning repository conversations...",
	KeyProgressPushStarting:         "Starting push...",
	KeyProgressPushExporting:        "Exporting conversations",
	KeyProgressPushPruning:          "Checking deleted conversations...",
	KeyProgressPushCustomizations:   "Syncing global customizations...",
	KeyProgressPushProjects:         "Syncing projects...",
	KeyProgressPullStarting:         "Starting pull...",
	KeyProgressPullPlanning:         "Comparing local and remote state...",
	KeyProgressCreatingBackup:       "Creating pre-sync backup...",
	KeyProgressPullProjects:         "Merging projects...",
	KeyProgressPullImporting:        "Importing conversations",
	KeyProgressPullMergingDB:        "Updating summaries database...",
	KeyProgressPullPruning:          "Pruning deleted conversations...",
	KeyProgressPullCustomizations:   "Applying global customizations...",
	KeyProgressStatusStarting:       "Checking sync status...",
	KeyProgressStatusCustomizations: "Inspecting global customizations...",
	KeyProgressExportStarting:       "Preparing Markdown export...",
	KeyProgressExportingMD:          "Exporting Markdown",
	KeyProgressRestoringBackup:      "Restoring pre-sync backup...",
	KeyProgressCheckingSummaries:    "Checking conversation_summaries.db...",
	KeyProgressCheckingConvDBs:      "Verifying conversation databases",
	KeyProgressCheckingRemote:       "Checking Git remote connectivity...",
	KeyProgressMergeStarting:        "Starting project merge...",
	KeyProgressMergePlanning:        "Resolving projects and conversations...",
	KeyProgressMergeConvs:           "Reassigning conversations",
	KeyProgressMergeProjects:        "Updating project files...",
}
