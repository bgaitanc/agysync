package i18n

import "fmt"

// Key identifies a localizable user-facing message template.
type Key string

const (
	// CLI general & global flags
	KeyCLIErrorPrefix       Key = "cli.error_prefix"
	KeyCLIFlagConfig        Key = "cli.flag.config"
	KeyCLIFlagLang          Key = "cli.flag.lang"
	KeyCLIFlagColor         Key = "cli.flag.color"
	KeyCLIFlagHelp          Key = "cli.flag.help"
	KeyCLIFlagVersion       Key = "cli.flag.version"
	KeyCLIUnsupportedLang   Key = "cli.unsupported_lang"
	KeyCLIUnsupportedColor  Key = "cli.unsupported_color"
	KeyCLIUnknownSubcommand Key = "cli.unknown_subcommand"
	KeyCLIUsage             Key = "cli.usage"
	KeyCLIRunInitFirst        Key = "cli.run_init_first"
	KeyCLIOptionsHeader       Key = "cli.options_header"
	KeyCLIWarningPrefix       Key = "cli.warning_prefix"
	KeyCLIUntitled            Key = "cli.untitled"

	// init command
	KeyInitUsageHeader       Key = "init.usage_header"
	KeyInitFlagRemote        Key = "init.flag.remote"
	KeyInitFlagMachine       Key = "init.flag.machine"
	KeyInitFlagRepoPath      Key = "init.flag.repo_path"
	KeyInitFlagBranch        Key = "init.flag.branch"
	KeyInitFlagAgyDir        Key = "init.flag.antigravity_dir"
	KeyInitFlagCfgDir        Key = "init.flag.config_dir"
	KeyInitFlagNonInteractive Key = "init.flag.non_interactive"
	KeyInitFlagForce         Key = "init.flag.force"
	KeyInitFileExists        Key = "init.file_exists"
	KeyInitPromptOverwrite   Key = "init.prompt_overwrite"
	KeyInitCancelled         Key = "init.cancelled"
	KeyInitPromptLanguage    Key = "init.prompt_language"
	KeyInitInvalidLanguage   Key = "init.invalid_language"
	KeyInitPromptMachine     Key = "init.prompt_machine"
	KeyInitPromptRemoteURL   Key = "init.prompt_remote_url"
	KeyInitPromptRepoPath    Key = "init.prompt_repo_path"
	KeyInitDetectedRoots     Key = "init.detected_roots"
	KeyInitPromptAddRoot     Key = "init.prompt_add_root"
	KeyInitInvalidRootFormat Key = "init.invalid_root_format"
	KeyInitPromptAnotherRoot Key = "init.prompt_another_root"
	KeyInitErrSavingConfig   Key = "init.err_saving_config"
	KeyInitSavedConfig       Key = "init.saved_config"
	KeyInitConfiguredRoots   Key = "init.configured_roots"
	KeyInitPromptCloneRepo   Key = "init.prompt_clone_repo"
	KeyInitWarnPrepareRepo   Key = "init.warn_prepare_repo"
	KeyInitRepoReady         Key = "init.repo_ready"

	// config command
	KeyConfigUsageHeader        Key = "config.usage_header"
	KeyConfigListUsageHeader    Key = "config.list.usage_header"
	KeyConfigGetUsageHeader     Key = "config.get.usage_header"
	KeyConfigSetUsageHeader     Key = "config.set.usage_header"
	KeyConfigUnsetUsageHeader   Key = "config.unset.usage_header"
	KeyConfigUnknownAction      Key = "config.unknown_action"
	KeyConfigListArgsErr        Key = "config.list.args_err"
	KeyConfigGetArgsErr         Key = "config.get.args_err"
	KeyConfigSetArgsErr         Key = "config.set.args_err"
	KeyConfigUnsetArgsErr       Key = "config.unset.args_err"
	KeyConfigUpdated            Key = "config.updated"
	KeyConfigRootRemoved        Key = "config.root_removed"
	KeyConfigResetDefault       Key = "config.reset_default"
	KeyConfigCleared            Key = "config.cleared"
	KeyConfigErrUnknownKey      Key = "config.err.unknown_key"
	KeyConfigErrRootNotFound    Key = "config.err.root_not_found"
	KeyConfigErrInvalidRootName Key = "config.err.invalid_root_name"
	KeyConfigErrInvalidValue    Key = "config.err.invalid_value"
	KeyConfigWarnRemoteMismatch Key = "config.warn.remote_mismatch"
	KeyConfigWarnRemoteStillSet Key = "config.warn.remote_still_set"

	// status command
	KeyStatusUsageHeader     Key = "status.usage_header"
	KeyStatusFlagNoIgnore    Key = "status.flag.no_ignore"
	KeyStatusMachine         Key = "status.machine"
	KeyStatusConfig          Key = "status.config"
	KeyStatusRepoData        Key = "status.repo_data"
	KeyStatusIgnoreFiles     Key = "status.ignore_files"
	KeyStatusAgyRunning      Key = "status.agy_running"
	KeyStatusAgyClosed       Key = "status.agy_closed"
	KeyStatusSummary         Key = "status.summary"
	KeyStatusFiltered        Key = "status.filtered"
	KeyStatusStaleIgnored    Key = "status.stale_ignored"
	KeyStatusEnabled         Key = "status.enabled"
	KeyStatusDisabled        Key = "status.disabled"
	KeyStatusCustomizations  Key = "status.customizations"
	KeyStatusCustPending     Key = "status.cust_pending"
	KeyStatusPendingPrunes   Key = "status.pending_prunes"
	KeyStatusOnlyLocal       Key = "status.only_local"
	KeyStatusOnlyRepo        Key = "status.only_repo"
	KeyStatusLocalNewer      Key = "status.local_newer"
	KeyStatusRepoNewer       Key = "status.repo_newer"
	KeyStatusSteps           Key = "status.steps"
	KeyStatusUnmappedURIs    Key = "status.unmapped_uris"

	// push command
	KeyPushUsageHeader       Key = "push.usage_header"
	KeyPushFlagOnly          Key = "push.flag.only"
	KeyPushFlagPretend       Key = "push.flag.pretend"
	KeyPushFlagNoGitPush     Key = "push.flag.no_git_push"
	KeyPushFlagIncThinking   Key = "push.flag.include_thinking"
	KeyPushFlagForce         Key = "push.flag.force"
	KeyPushFlagPrune         Key = "push.flag.prune"
	KeyPushFlagPruneIgnored  Key = "push.flag.prune_ignored"
	KeyPushFlagNoIgnore      Key = "push.flag.no_ignore"
	KeyPushFlagMessage       Key = "push.flag.message"
	KeyPushErr               Key = "push.err"
	KeyPushGitCommitHint     Key = "push.git_commit_hint"
	KeyPushCompleted         Key = "push.completed"
	KeyPushFiltered          Key = "push.filtered"
	KeyPushPruned            Key = "push.pruned"
	KeyPushPrunedIgnored     Key = "push.pruned_ignored"
	KeyPushPrunedIgnoredHint Key = "push.pruned_ignored_hint"
	KeyPushCustomizations    Key = "push.customizations"
	KeyPushGitStatus         Key = "push.git_status"
	KeyPushUnmappedURIs      Key = "push.unmapped_uris"

	// pull command
	KeyPullUsageHeader       Key = "pull.usage_header"
	KeyPullFlagOnly          Key = "pull.flag.only"
	KeyPullFlagPretend       Key = "pull.flag.pretend"
	KeyPullFlagNoBackup      Key = "pull.flag.no_backup"
	KeyPullFlagForceOver     Key = "pull.flag.force_overwrite"
	KeyPullFlagRefreshHub    Key = "pull.flag.refresh_hub_cache"
	KeyPullFlagPrune            Key = "pull.flag.prune"
	KeyPullFlagPruneIgnored     Key = "pull.flag.prune_ignored"
	KeyPullFlagNoIgnore         Key = "pull.flag.no_ignore"
	KeyPullErr                  Key = "pull.err"
	KeyPullBackupCreated        Key = "pull.backup_created"
	KeyPullSummary              Key = "pull.summary"
	KeyPullFiltered             Key = "pull.filtered"
	KeyPullPruned               Key = "pull.pruned"
	KeyPullPrunedIgnored        Key = "pull.pruned_ignored"
	KeyPullNewProjects       Key = "pull.new_projects"
	KeyPullDedupProjects     Key = "pull.dedup_projects"
	KeyPullRenamedProjects   Key = "pull.renamed_projects"
	KeyPullPrunedProjects    Key = "pull.pruned_projects"
	KeyPullCustomizations    Key = "pull.customizations"
	KeyPullCustomizationsPruned Key = "pull.customizations_pruned"
	KeyPullHubCacheRefreshed Key = "pull.hub_cache_refreshed"
	KeyPullUnmappedURIs      Key = "pull.unmapped_uris"

	// merge-projects command
	KeyMergeUsageHeader        Key = "merge.usage_header"
	KeyMergeFlagList           Key = "merge.flag.list"
	KeyMergeFlagName           Key = "merge.flag.name"
	KeyMergeFlagPretend        Key = "merge.flag.pretend"
	KeyMergeFlagNoBackup       Key = "merge.flag.no_backup"
	KeyMergeFlagNoRepoCleanup  Key = "merge.flag.no_repo_cleanup"
	KeyMergeArgsErr            Key = "merge.args_err"
	KeyMergeListArgsErr        Key = "merge.list_args_err"
	KeyMergeErr                Key = "merge.err"
	KeyMergeNoProjects         Key = "merge.no_projects"
	KeyMergeProjectsHeader     Key = "merge.projects_header"
	KeyMergeDupHint            Key = "merge.dup_hint"
	KeyMergeConvsCount         Key = "merge.convs_count"
	KeyMergeBackupCreated      Key = "merge.backup_created"
	KeyMergeSummary            Key = "merge.summary"
	KeyMergeRenamed            Key = "merge.renamed"
	KeyMergeHubCacheRefreshed  Key = "merge.hub_cache_refreshed"
	KeyMergeRepoCleaned        Key = "merge.repo_cleaned"
	KeyMergeNextPushHint       Key = "merge.next_push_hint"
	KeyMergeErrAgyRunning      Key = "merge.err.agy_running"
	KeyMergeErrProjectNotFound Key = "merge.err.project_not_found"
	KeyMergeErrProjectAmbiguous Key = "merge.err.project_ambiguous"
	KeyMergeErrSameProject     Key = "merge.err.same_project"

	// ignore command
	KeyIgnoreUsageHeader      Key = "ignore.usage_header"
	KeyIgnoreInitUsageHeader  Key = "ignore.init.usage_header"
	KeyIgnorePathUsageHeader  Key = "ignore.path.usage_header"
	KeyIgnoreShowUsageHeader  Key = "ignore.show.usage_header"
	KeyIgnoreCheckUsageHeader Key = "ignore.check.usage_header"
	KeyIgnoreEditUsageHeader  Key = "ignore.edit.usage_header"
	KeyIgnoreUnknownAction    Key = "ignore.unknown_action"
	KeyIgnoreFlagLocal        Key = "ignore.flag.local"
	KeyIgnoreFlagForce        Key = "ignore.flag.force"
	KeyIgnoreFlagOS           Key = "ignore.flag.os"
	KeyIgnoreFlagMachine      Key = "ignore.flag.machine"
	KeyIgnoreFlagTag          Key = "ignore.flag.tag"
	KeyIgnoreFlagAll          Key = "ignore.flag.all"
	KeyIgnoreArgsErr          Key = "ignore.args_err"
	KeyIgnoreFileExists       Key = "ignore.file_exists"
	KeyIgnoreCreated          Key = "ignore.created"
	KeyIgnoreNotFound         Key = "ignore.not_found"
	KeyIgnoreEnvHeader        Key = "ignore.env_header"
	KeyIgnoreFileHeader       Key = "ignore.file_header"
	KeyIgnoreNoRules          Key = "ignore.no_rules"
	KeyIgnoreCheckHeader      Key = "ignore.check_header"
	KeyIgnoreCheckNoMatches   Key = "ignore.check_no_matches"
	KeyIgnoreCheckStaleHint   Key = "ignore.check_stale_hint"
	KeyIgnoreInvalidOS        Key = "ignore.invalid_os"
	KeyIgnoreEditValidated    Key = "ignore.edit_validated"
	KeyIgnoreEditInvalid      Key = "ignore.edit_invalid"
	KeyIgnoreEditErr          Key = "ignore.edit_err"
	KeyIgnoreActionOutOfScope Key = "ignore.action.out_of_scope"
	KeyIgnoreActionIgnore     Key = "ignore.action.ignore"
	KeyIgnoreActionInclude    Key = "ignore.action.include"
	KeyIgnoreInheritedFrom    Key = "ignore.inherited_from"
	KeyIgnoreInRepoTag        Key = "ignore.in_repo_tag"

	// export-md command
	KeyExportUsageHeader     Key = "export.usage_header"
	KeyExportFlagOut         Key = "export.flag.out"
	KeyExportFlagOnly        Key = "export.flag.only"
	KeyExportFlagIncThinking Key = "export.flag.include_thinking"
	KeyExportFlagNoIgnore    Key = "export.flag.no_ignore"
	KeyExportErr             Key = "export.err"
	KeyExportDone            Key = "export.done"

	// restore-backup command
	KeyBackupUsageHeader     Key = "backup.usage_header"
	KeyBackupFlagKeepCreated Key = "backup.flag.keep_created"
	KeyBackupErrList         Key = "backup.err_list"
	KeyBackupNoneFound       Key = "backup.none_found"
	KeyBackupAvailable       Key = "backup.available"
	KeyBackupItem            Key = "backup.item"
	KeyBackupErrAgyRunning   Key = "backup.err_agy_running"
	KeyBackupErrNoneToRest   Key = "backup.err_none_to_restore"
	KeyBackupErrRestore      Key = "backup.err_restore"
	KeyBackupRestored        Key = "backup.restored"

	// doctor command
	KeyDoctorUsageHeader     Key = "doctor.usage_header"
	KeyDoctorTagOK           Key = "doctor.tag_ok"
	KeyDoctorTagWarn         Key = "doctor.tag_warn"
	KeyDoctorTagError        Key = "doctor.tag_error"
	KeyDoctorGitErr          Key = "doctor.git_err"
	KeyDoctorGitOK           Key = "doctor.git_ok"
	KeyDoctorCfgErr          Key = "doctor.cfg_err"
	KeyDoctorCfgOK           Key = "doctor.cfg_ok"
	KeyDoctorLangInvalid     Key = "doctor.lang_invalid"
	KeyDoctorColorInvalid    Key = "doctor.color_invalid"
	KeyDoctorAgyDirMissing   Key = "doctor.agy_dir_missing"
	KeyDoctorAgyDirOK        Key = "doctor.agy_dir_ok"
	KeyDoctorDaemonErr       Key = "doctor.daemon_err"
	KeyDoctorDaemonRunning   Key = "doctor.daemon_running"
	KeyDoctorDaemonClosed    Key = "doctor.daemon_closed"
	KeyDoctorSumDBErr        Key = "doctor.sum_db_err"
	KeyDoctorSumDBReadErr    Key = "doctor.sum_db_read_err"
	KeyDoctorSumDBOK         Key = "doctor.sum_db_ok"
	KeyDoctorURIsUnmapped    Key = "doctor.uris_unmapped"
	KeyDoctorURIsOK          Key = "doctor.uris_ok"
	KeyDoctorSumDBMissing    Key = "doctor.sum_db_missing"
	KeyDoctorConvDBCorrupt   Key = "doctor.conv_db_corrupt"
	KeyDoctorConvDBOK        Key = "doctor.conv_db_ok"
	KeyDoctorCustOK          Key = "doctor.cust_ok"
	KeyDoctorIgnoreOK        Key = "doctor.ignore_ok"
	KeyDoctorIgnoreErr       Key = "doctor.ignore_err"
	KeyDoctorIgnoreMissing   Key = "doctor.ignore_missing"
	KeyDoctorRemoteErr       Key = "doctor.remote_err"
	KeyDoctorRemoteOK        Key = "doctor.remote_ok"
	KeyDoctorNoOrigin        Key = "doctor.no_origin"
	KeyDoctorRepoNotCloned   Key = "doctor.repo_not_cloned"

	// man command
	KeyManUsageHeader Key = "man.usage_header"
	KeyManFlagRaw     Key = "man.flag.raw"
	KeyManArgsErr     Key = "man.args_err"
	KeyManViewerErr   Key = "man.viewer_err"

	// ui command
	KeyUIUsageHeader     Key = "ui.usage_header"
	KeyUIFlagPort        Key = "ui.flag.port"
	KeyUIFlagNoOpen      Key = "ui.flag.no_open"
	KeyUIInvalidPort     Key = "ui.invalid_port"
	KeyUIArgsErr         Key = "ui.args_err"
	KeyUIListening       Key = "ui.listening"
	KeyUIOpenBrowserWarn Key = "ui.open_browser_warn"
	KeyUIShuttingDown    Key = "ui.shutting_down"

	// internal/safety
	KeyDaemonActivePID       Key = "daemon.active_pid"
	KeyDaemonActivePort      Key = "daemon.active_port"

	// internal/syncer
	KeySyncVerifyProcessErr  Key = "sync.verify_process_err"
	KeySyncAntigravityRunning Key = "sync.antigravity_running"
	KeySyncCreateBackupErr   Key = "sync.create_backup_err"
	KeySyncUUIDNotFound      Key = "sync.uuid_not_found"
	KeySyncUUIDAmbiguous     Key = "sync.uuid_ambiguous"
	KeySyncPruneWithOnlyErr  Key = "sync.prune_with_only_err"
	KeySyncBrainOversized    Key = "sync.brain_oversized"
	KeySyncReasonNew         Key = "sync.reason.new"
	KeySyncReasonForced      Key = "sync.reason.forced"
	KeySyncReasonLocalDBNoSum Key = "sync.reason.local_db_no_summary"
	KeySyncReasonRemoteNewer Key = "sync.reason.remote_newer"
	KeySyncReasonLocalNewer  Key = "sync.reason.local_newer"
	KeySyncReasonSameDateSteps Key = "sync.reason.same_date_more_steps"
	KeySyncReasonMetaChanged   Key = "sync.reason.meta_changed"
	KeySyncReasonProjectMerged Key = "sync.reason.project_merged"
	KeySyncReasonUnchanged     Key = "sync.reason.unchanged"
	KeySyncReasonRemoteSteps Key = "sync.reason.remote_more_steps"
	KeySyncReasonKeepLocal   Key = "sync.reason.keep_local"
	KeySyncReasonPruned      Key = "sync.reason.pruned"

	// internal/customizations
	KeyCustSkippedOversized  Key = "cust.skipped_oversized"
	KeyCustReasonNewFile     Key = "cust.reason.new_file"
	KeyCustReasonReadErr     Key = "cust.reason.read_err"
	KeyCustReasonUnchanged   Key = "cust.reason.unchanged"
	KeyCustReasonForced      Key = "cust.reason.forced"
	KeyCustReasonRemoteNewer Key = "cust.reason.remote_newer"
	KeyCustReasonLocalNewer  Key = "cust.reason.local_newer"
	KeyCustReasonPruned      Key = "cust.reason.pruned"

	// internal/projects
	KeyProjReasonLocalNewer Key = "proj.reason.local_newer"

	// progress spinner phases
	KeyProgressGitPrepare           Key = "progress.git_prepare"
	KeyProgressGitPull              Key = "progress.git_pull"
	KeyProgressGitCommit            Key = "progress.git_commit"
	KeyProgressGitPush              Key = "progress.git_push"
	KeyProgressScanLocal            Key = "progress.scan_local"
	KeyProgressScanRepo             Key = "progress.scan_repo"
	KeyProgressPushStarting         Key = "progress.push_starting"
	KeyProgressPushExporting        Key = "progress.push_exporting"
	KeyProgressPushPruning          Key = "progress.push_pruning"
	KeyProgressPushCustomizations   Key = "progress.push_customizations"
	KeyProgressPushProjects         Key = "progress.push_projects"
	KeyProgressPullStarting         Key = "progress.pull_starting"
	KeyProgressPullPlanning         Key = "progress.pull_planning"
	KeyProgressCreatingBackup       Key = "progress.creating_backup"
	KeyProgressPullProjects         Key = "progress.pull_projects"
	KeyProgressPullImporting        Key = "progress.pull_importing"
	KeyProgressPullMergingDB        Key = "progress.pull_merging_db"
	KeyProgressPullPruning          Key = "progress.pull_pruning"
	KeyProgressPullCustomizations   Key = "progress.pull_customizations"
	KeyProgressStatusStarting       Key = "progress.status_starting"
	KeyProgressStatusCustomizations Key = "progress.status_customizations"
	KeyProgressExportStarting       Key = "progress.export_starting"
	KeyProgressExportingMD          Key = "progress.exporting_md"
	KeyProgressRestoringBackup      Key = "progress.restoring_backup"
	KeyProgressCheckingSummaries    Key = "progress.checking_summaries"
	KeyProgressCheckingConvDBs      Key = "progress.checking_conv_dbs"
	KeyProgressCheckingRemote       Key = "progress.checking_remote"
	KeyProgressMergeStarting        Key = "progress.merge_starting"
	KeyProgressMergePlanning        Key = "progress.merge_planning"
	KeyProgressMergeConvs           Key = "progress.merge_convs"
	KeyProgressMergeProjects        Key = "progress.merge_projects"
)

// Translator renders localized messages using a concrete Locale catalog.
type Translator struct {
	locale  Locale
	catalog map[Key]string
}

// New constructs a Translator for locale (resolving LocaleAuto via OS locale detection).
func New(locale Locale) *Translator {
	if locale == LocaleAuto || locale == "" {
		locale = DetectSystemLocale()
	}
	switch locale {
	case LocaleEs:
		return &Translator{locale: LocaleEs, catalog: catalogEs}
	default:
		return &Translator{locale: LocaleEn, catalog: catalogEn}
	}
}

// Default returns an English Translator.
func Default() *Translator {
	return &Translator{locale: LocaleEn, catalog: catalogEn}
}

// Locale returns the concrete locale active in this Translator.
func (t *Translator) Locale() Locale {
	if t == nil {
		return LocaleEn
	}
	return t.locale
}

// T formats the message identified by key with optional printf arguments.
func (t *Translator) T(key Key, args ...any) string {
	var tmpl string
	var ok bool
	if t != nil && t.catalog != nil {
		tmpl, ok = t.catalog[key]
	}
	if !ok {
		tmpl, ok = catalogEn[key]
	}
	if !ok {
		return string(key)
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}
