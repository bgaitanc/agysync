<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { apiClient } from '../lib/api/client';
import {
  ApiError,
  type ConvBrief,
  type PullReport,
  type PushReport,
  type RunningProcessInfo,
  type StatusReport,
  type ViewName,
} from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useEvents } from '../composables/useEvents';
import { useToast } from '../composables/useToast';
import StatusBadge from '../components/StatusBadge.vue';
import ConfirmDialog from '../components/ConfirmDialog.vue';

const props = defineProps<{
  running: RunningProcessInfo | null;
}>();

const emit = defineEmits<{
  navigate: [view: ViewName];
}>();

const { t } = useI18n();
const { onJobDone, activeJob } = useEvents();
const toast = useToast();

const status = ref<StatusReport | null>(null);
const loading = ref(false);
const errorMsg = ref('');
const gitAuthHint = ref(false);
const noIgnore = ref(false);
const activeTab = ref<'only_local' | 'only_repo' | 'local_newer' | 'repo_newer'>('only_local');

// Sync options
const optForce = ref(false);
const optPrune = ref(false);
const optPruneIgnored = ref(false);
const optNoGitPush = ref(false);
const optIncludeThinking = ref(false);
const optRefreshHub = ref(false);
const optNoBackup = ref(false);
const commitMsg = ref('');

// Preview / confirmation state
const pushPreview = ref<PushReport | null>(null);
const pullPreview = ref<PullReport | null>(null);
const confirmOpen = ref(false);
const pendingAction = ref<'push' | 'pull'>('push');

const staleTotal = computed(() => {
  if (!status.value) return 0;
  return (
    status.value.stale_ignored_convs +
    status.value.stale_ignored_projects +
    status.value.stale_ignored_cust
  );
});

const activeList = computed<ConvBrief[]>(() => {
  if (!status.value) return [];
  return status.value[activeTab.value] ?? [];
});

async function refresh() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.getStatus(noIgnore.value);
    status.value = res.report;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

function buildPushOpts(pretend: boolean) {
  return {
    pretend,
    force: optForce.value,
    prune: optPrune.value,
    prune_ignored: optPruneIgnored.value,
    no_ignore: noIgnore.value,
    no_git_push: optNoGitPush.value,
    include_thinking: optIncludeThinking.value,
    commit_message: commitMsg.value.trim() || undefined,
  };
}

function buildPullOpts(pretend: boolean) {
  return {
    pretend,
    force_overwrite: optForce.value,
    prune: optPrune.value,
    prune_ignored: optPruneIgnored.value,
    no_ignore: noIgnore.value,
    refresh_hub_cache: optRefreshHub.value,
    no_backup: optNoBackup.value,
  };
}

async function simulate(action: 'push' | 'pull') {
  errorMsg.value = '';
  gitAuthHint.value = false;
  pushPreview.value = null;
  pullPreview.value = null;
  try {
    if (action === 'push') {
      const res = await apiClient.push(buildPushOpts(true));
      pushPreview.value = res.report ?? null;
    } else {
      const res = await apiClient.pull(buildPullOpts(true));
      pullPreview.value = res.report ?? null;
    }
  } catch (err) {
    handleError(err);
  }
}

function requestRun(action: 'push' | 'pull') {
  if (optPrune.value || optPruneIgnored.value) {
    pendingAction.value = action;
    confirmOpen.value = true;
    return;
  }
  void executeRun(action);
}

async function executeRun(action: 'push' | 'pull') {
  confirmOpen.value = false;
  errorMsg.value = '';
  gitAuthHint.value = false;
  pushPreview.value = null;
  pullPreview.value = null;
  try {
    if (action === 'push') {
      await apiClient.push(buildPushOpts(false));
    } else {
      await apiClient.pull(buildPullOpts(false));
    }
  } catch (err) {
    handleError(err);
  }
}

function handleError(err: unknown) {
  if (err instanceof ApiError) {
    if (err.hintCode === 'git_auth_required') gitAuthHint.value = true;
    errorMsg.value = err.message;
  } else {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

let offJob: (() => void) | null = null;
onMounted(() => {
  void refresh();
  offJob = onJobDone((ev) => {
    if (ev.job.op !== 'push' && ev.job.op !== 'pull') return;
    if (ev.job.status === 'completed') {
      toast.push('ok', t('progress.completed'));
      if (ev.job.op === 'push') pushPreview.value = (ev.result as PushReport) ?? null;
      if (ev.job.op === 'pull') pullPreview.value = (ev.result as PullReport) ?? null;
      void refresh();
    } else if (ev.job.status === 'canceled') {
      toast.push('warn', t('progress.canceled'));
    } else if (ev.job.status === 'failed') {
      if (ev.hintCode === 'git_auth_required') gitAuthHint.value = true;
      errorMsg.value = ev.error || t('progress.failed');
      toast.push('error', t('progress.failed'));
    }
  });
});

onUnmounted(() => {
  if (offJob) offJob();
});
</script>

<template>
  <div class="stack">
    <div class="row">
      <div>
        <h1>{{ t('dashboard.title') }}</h1>
        <p class="muted">{{ t('dashboard.subtitle') }}</p>
      </div>
      <div class="spacer" />
      <label class="toggle">
        <input v-model="noIgnore" type="checkbox" @change="refresh" />
        <span>{{ t('dashboard.noIgnoreToggle') }}</span>
      </label>
      <button class="btn" :disabled="loading" @click="refresh">
        {{ loading ? t('status.loading') : t('status.refresh') }}
      </button>
    </div>

    <div v-if="running" class="banner banner-warn">
      <span>{{ t('dashboard.runningWarn') }}</span>
    </div>

    <div v-if="status && !status.repo_exists" class="banner banner-info">
      <span>{{ t('dashboard.repoMissing') }}</span>
    </div>

    <div v-if="gitAuthHint" class="banner banner-error">
      <div class="stack-sm" style="gap: 4px">
        <strong>{{ t('common.gitAuthHintTitle') }}</strong>
        <span>{{ t('common.gitAuthHintBody') }}</span>
      </div>
    </div>
    <div v-else-if="errorMsg" class="banner banner-error">
      <span>{{ errorMsg }}</span>
    </div>

    <!-- Summary Cards -->
    <div v-if="status" class="grid-stats">
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.localConvs') }}</div>
        <div class="stat-value">{{ status.local_count }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.repoConvs') }}</div>
        <div class="stat-value">{{ status.repo_count }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.synced') }}</div>
        <div class="stat-value" style="color: var(--green)">{{ status.synced_count }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.pendingPush') }}</div>
        <div class="stat-value" style="color: var(--cyan)">
          {{ (status.only_local?.length ?? 0) + (status.local_newer?.length ?? 0) }}
        </div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.pendingPull') }}</div>
        <div class="stat-value" style="color: var(--indigo)">
          {{ (status.only_repo?.length ?? 0) + (status.repo_newer?.length ?? 0) }}
        </div>
      </div>
    </div>

    <div v-if="status?.customizations" class="banner banner-info">
      <div class="stack-sm" style="gap: 4px">
        <strong>{{ t('dashboard.customizations') }}</strong>
        <span>
          {{
            t('dashboard.custDetail', {
              lr: status.customizations.local_rules?.length ?? 0,
              rr: status.customizations.repo_rules?.length ?? 0,
              ls: status.customizations.local_skills?.length ?? 0,
              rs: status.customizations.repo_skills?.length ?? 0,
              p: status.customizations.plugins_count,
              mcp: status.customizations.mcp_enabled ? t('status.enabled') : t('status.disabled'),
            })
          }}
        </span>
        <span v-if="status.filtered_convs || status.filtered_projects || status.filtered_skills || status.filtered_files" class="muted">
          {{
            t('dashboard.filteredSummary', {
              c: status.filtered_convs,
              p: status.filtered_projects,
              s: status.filtered_skills,
              f: status.filtered_files,
            })
          }}
        </span>
      </div>
    </div>

    <div v-if="staleTotal > 0" class="banner banner-warn">
      <span>{{ t('dashboard.staleIgnored', { n: staleTotal }) }}</span>
    </div>

    <div v-if="status?.unmapped_uris?.length" class="banner banner-warn">
      <div class="stack-sm" style="gap: 4px">
        <strong>{{ t('dashboard.unmappedTitle') }} ({{ status.unmapped_uris.length }})</strong>
        <ul style="margin: 2px 0 0 18px; padding: 0">
          <li v-for="u in status.unmapped_uris" :key="u" class="mono">{{ u }}</li>
        </ul>
      </div>
      <button class="btn btn-sm" @click="emit('navigate', 'settings')">
        {{ t('dashboard.unmappedAction') }}
      </button>
    </div>

    <!-- Sync Actions Panel -->
    <section class="card stack">
      <div class="card-header" style="margin-bottom: 0">
        <h2>{{ t('dashboard.syncPanel') }}</h2>
      </div>

      <div class="options-grid">
        <label class="toggle"><input v-model="optForce" type="checkbox" /><span>{{ t('dashboard.optForce') }}</span></label>
        <label class="toggle"><input v-model="optPrune" type="checkbox" /><span>{{ t('dashboard.optPrune') }}</span></label>
        <label class="toggle"><input v-model="optPruneIgnored" type="checkbox" /><span>{{ t('dashboard.optPruneIgnored') }}</span></label>
        <label class="toggle"><input v-model="optNoGitPush" type="checkbox" /><span>{{ t('dashboard.optNoGitPush') }}</span></label>
        <label class="toggle"><input v-model="optIncludeThinking" type="checkbox" /><span>{{ t('dashboard.optIncludeThinking') }}</span></label>
        <label class="toggle"><input v-model="optRefreshHub" type="checkbox" /><span>{{ t('dashboard.optRefreshHub') }}</span></label>
        <label class="toggle"><input v-model="optNoBackup" type="checkbox" /><span>{{ t('dashboard.optNoBackup') }}</span></label>
      </div>

      <div class="field" style="max-width: 440px">
        <label>{{ t('dashboard.commitMsg') }}</label>
        <input v-model="commitMsg" class="input" :placeholder="t('dashboard.commitPlaceholder')" />
      </div>

      <div class="row">
        <button class="btn" :disabled="Boolean(activeJob)" @click="simulate('push')">
          {{ t('dashboard.simulate') }} Push
        </button>
        <button class="btn" :disabled="Boolean(activeJob)" @click="simulate('pull')">
          {{ t('dashboard.simulate') }} Pull
        </button>
        <div class="spacer" />
        <button class="btn btn-primary" :disabled="Boolean(activeJob)" @click="requestRun('push')">
          {{ t('dashboard.runPush') }}
        </button>
        <button
          class="btn btn-primary"
          :disabled="Boolean(activeJob) || Boolean(running)"
          :title="running ? t('common.closeAgyFirst') : undefined"
          @click="requestRun('pull')"
        >
          {{ t('dashboard.runPull') }}
        </button>
      </div>

      <!-- Push Preview / Report -->
      <div v-if="pushPreview" class="preview-box">
        <div class="row" style="margin-bottom: 8px">
          <StatusBadge variant="pretend" :label="t('dashboard.previewTitle')" />
          <span>
            {{
              t('dashboard.pushSummary', {
                e: pushPreview.exported?.length ?? 0,
                s: pushPreview.skipped_unchanged?.length ?? 0,
                p: pushPreview.projects_exported,
              })
            }}
          </span>
        </div>
        <div v-if="pushPreview.exported?.length" class="mono muted">
          + {{ pushPreview.exported.join(', ') }}
        </div>
      </div>

      <!-- Pull Preview / Report -->
      <div v-if="pullPreview" class="preview-box">
        <div class="row" style="margin-bottom: 8px">
          <StatusBadge variant="ok" label="PULL" />
          <span>
            {{
              t('dashboard.pullSummary', {
                i: pullPreview.imported_count,
                u: pullPreview.updated_count,
                p: pullPreview.pruned_count,
                s: pullPreview.skipped_count,
              })
            }}
          </span>
        </div>
        <p v-if="pullPreview.backup_path" class="muted mono" style="margin-bottom: 8px">
          {{ t('dashboard.pullBackupNote', { path: pullPreview.backup_path }) }}
        </p>
        <div v-if="pullPreview.actions?.length" class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ t('dashboard.colAction') }}</th>
                <th>{{ t('dashboard.colID') }}</th>
                <th>{{ t('dashboard.colTitle') }}</th>
                <th>{{ t('dashboard.colReason') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="act in pullPreview.actions.filter((a) => a.action !== 'skip_unchanged')"
                :key="act.conversation_id + act.action"
              >
                <td><StatusBadge variant="info" :label="act.action" /></td>
                <td class="mono">{{ act.conversation_id.slice(0, 8) }}</td>
                <td>{{ act.title || t('status.untitled') }}</td>
                <td class="muted">{{ act.reason }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- Conversation diff lists -->
    <section v-if="status" class="card">
      <div class="tabs">
        <button
          class="tab"
          :class="{ active: activeTab === 'only_local' }"
          @click="activeTab = 'only_local'"
        >
          {{ t('dashboard.tabOnlyLocal') }} ({{ status.only_local?.length ?? 0 }})
        </button>
        <button
          class="tab"
          :class="{ active: activeTab === 'only_repo' }"
          @click="activeTab = 'only_repo'"
        >
          {{ t('dashboard.tabOnlyRepo') }} ({{ status.only_repo?.length ?? 0 }})
        </button>
        <button
          class="tab"
          :class="{ active: activeTab === 'local_newer' }"
          @click="activeTab = 'local_newer'"
        >
          {{ t('dashboard.tabLocalNewer') }} ({{ status.local_newer?.length ?? 0 }})
        </button>
        <button
          class="tab"
          :class="{ active: activeTab === 'repo_newer' }"
          @click="activeTab = 'repo_newer'"
        >
          {{ t('dashboard.tabRepoNewer') }} ({{ status.repo_newer?.length ?? 0 }})
        </button>
      </div>

      <div v-if="!activeList.length" class="empty-state">{{ t('dashboard.emptyList') }}</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{{ t('dashboard.colID') }}</th>
              <th>{{ t('dashboard.colTitle') }}</th>
              <th>{{ t('dashboard.colSteps') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in activeList" :key="item.id">
              <td class="mono">{{ item.id.slice(0, 8) }}</td>
              <td>{{ item.title || t('status.untitled') }}</td>
              <td class="muted">{{ t('status.steps', { n: item.step_count }) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <ConfirmDialog
      :open="confirmOpen"
      :title="t('dashboard.confirmPruneTitle')"
      :body="t('dashboard.confirmPruneBody')"
      :danger="true"
      @confirm="executeRun(pendingAction)"
      @cancel="confirmOpen = false"
    />
  </div>
</template>

<style scoped>
.options-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 8px 16px;
}
.preview-box {
  padding: 12px;
  background: var(--bg-muted);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
}
.tabs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--border);
  padding-bottom: 8px;
}
.tab {
  border: none;
  background: transparent;
  color: var(--text-muted);
  font-size: 13px;
  font-weight: 600;
  padding: 6px 12px;
  border-radius: var(--radius-sm);
  cursor: pointer;
}
.tab:hover { background: var(--bg-muted); color: var(--text); }
.tab.active {
  background: var(--accent-soft);
  color: var(--accent);
}
</style>
