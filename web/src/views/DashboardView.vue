<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId } from 'vue';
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
import { handleTablistKeydown } from '../composables/useTablist';
import StatusBadge from '../components/StatusBadge.vue';
import ConfirmDialog from '../components/ConfirmDialog.vue';

type DiffTab = 'only_local' | 'only_repo' | 'local_newer' | 'repo_newer';
const DIFF_TABS: readonly DiffTab[] = ['only_local', 'only_repo', 'local_newer', 'repo_newer'];

const props = defineProps<{
  running: RunningProcessInfo | null;
}>();

const emit = defineEmits<{
  navigate: [view: ViewName];
}>();

const { t } = useI18n();
const { onJobDone, activeJob } = useEvents();
const toast = useToast();

const commitMsgId = useId();
const searchInputId = useId();
const panelId = useId();

const status = ref<StatusReport | null>(null);
const loading = ref(false);
const errorMsg = ref('');
const gitAuthHint = ref(false);
const noIgnore = ref(false);
const activeTab = ref<DiffTab>('only_local');
const searchQuery = ref('');

// Direction-scoped selection sets
const selectedPushIds = ref<Set<string>>(new Set());
const selectedPullIds = ref<Set<string>>(new Set());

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

const filteredActiveList = computed<ConvBrief[]>(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return activeList.value;
  return activeList.value.filter(
    (item) =>
      (item.title || '').toLowerCase().includes(q) || item.id.toLowerCase().includes(q)
  );
});

const activeTabLabel = computed(() => {
  switch (activeTab.value) {
    case 'only_local': return t('dashboard.tabOnlyLocal');
    case 'only_repo': return t('dashboard.tabOnlyRepo');
    case 'local_newer': return t('dashboard.tabLocalNewer');
    case 'repo_newer': return t('dashboard.tabRepoNewer');
  }
});

const isPushTab = computed(
  () => activeTab.value === 'only_local' || activeTab.value === 'local_newer'
);

const currentSelection = computed(() =>
  isPushTab.value ? selectedPushIds.value : selectedPullIds.value
);

const hasAnySelection = computed(
  () => selectedPushIds.value.size > 0 || selectedPullIds.value.size > 0
);

const allVisibleSelected = computed(() => {
  if (!filteredActiveList.value.length) return false;
  return filteredActiveList.value.every((item) => currentSelection.value.has(item.id));
});

function onTabKeydown(event: KeyboardEvent) {
  handleTablistKeydown(event, DIFF_TABS, activeTab.value, (next) => {
    activeTab.value = next;
  });
}

function toggleItemSelection(id: string) {
  const next = new Set(currentSelection.value);
  if (next.has(id)) {
    next.delete(id);
  } else {
    next.add(id);
  }
  if (isPushTab.value) {
    selectedPushIds.value = next;
  } else {
    selectedPullIds.value = next;
  }
}

function toggleAllVisible() {
  const next = new Set(currentSelection.value);
  if (allVisibleSelected.value) {
    for (const item of filteredActiveList.value) {
      next.delete(item.id);
    }
  } else {
    for (const item of filteredActiveList.value) {
      next.add(item.id);
    }
  }
  if (isPushTab.value) {
    selectedPushIds.value = next;
  } else {
    selectedPullIds.value = next;
  }
}

function clearPushSelection() {
  selectedPushIds.value = new Set();
}

function clearPullSelection() {
  selectedPullIds.value = new Set();
}

function pruneStaleSelections(rep: StatusReport) {
  const pushValid = new Set<string>([
    ...(rep.only_local ?? []).map((c) => c.id),
    ...(rep.local_newer ?? []).map((c) => c.id),
  ]);
  const pullValid = new Set<string>([
    ...(rep.only_repo ?? []).map((c) => c.id),
    ...(rep.repo_newer ?? []).map((c) => c.id),
  ]);
  const nextPush = new Set([...selectedPushIds.value].filter((id) => pushValid.has(id)));
  const nextPull = new Set([...selectedPullIds.value].filter((id) => pullValid.has(id)));
  if (nextPush.size !== selectedPushIds.value.size) selectedPushIds.value = nextPush;
  if (nextPull.size !== selectedPullIds.value.size) selectedPullIds.value = nextPull;
}

async function refresh() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.getStatus(noIgnore.value);
    status.value = res.report;
    pruneStaleSelections(res.report);
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

function buildPushOpts(pretend: boolean) {
  const hasPushSel = selectedPushIds.value.size > 0;
  return {
    pretend,
    only_uuids: hasPushSel ? Array.from(selectedPushIds.value) : undefined,
    force: optForce.value,
    prune: hasPushSel ? false : optPrune.value,
    prune_ignored: hasPushSel ? false : optPruneIgnored.value,
    no_ignore: noIgnore.value,
    no_git_push: optNoGitPush.value,
    include_thinking: optIncludeThinking.value,
    commit_message: commitMsg.value.trim() || undefined,
  };
}

function buildPullOpts(pretend: boolean) {
  const hasPullSel = selectedPullIds.value.size > 0;
  return {
    pretend,
    only_uuids: hasPullSel ? Array.from(selectedPullIds.value) : undefined,
    force_overwrite: optForce.value,
    prune: hasPullSel ? false : optPrune.value,
    prune_ignored: hasPullSel ? false : optPruneIgnored.value,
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
  const hasDirSel =
    action === 'push' ? selectedPushIds.value.size > 0 : selectedPullIds.value.size > 0;
  if (!hasDirSel && (optPrune.value || optPruneIgnored.value)) {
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
      <button type="button" class="btn" :disabled="loading" @click="refresh">
        {{ loading ? t('status.loading') : t('status.refresh') }}
      </button>
    </div>

    <div v-if="running" class="banner banner-warn">
      <span>{{ t('dashboard.runningWarn') }}</span>
    </div>

    <div v-if="status && !status.repo_exists" class="banner banner-info">
      <span>{{ t('dashboard.repoMissing') }}</span>
    </div>

    <div v-if="gitAuthHint" class="banner banner-error" role="alert">
      <div class="stack-sm gap-xs">
        <strong>{{ t('common.gitAuthHintTitle') }}</strong>
        <span>{{ t('common.gitAuthHintBody') }}</span>
      </div>
    </div>
    <div v-else-if="errorMsg" class="banner banner-error" role="alert">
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
        <div class="stat-value stat-green">{{ status.synced_count }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.pendingPush') }}</div>
        <div class="stat-value stat-cyan">
          {{ (status.only_local?.length ?? 0) + (status.local_newer?.length ?? 0) }}
        </div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ t('dashboard.pendingPull') }}</div>
        <div class="stat-value stat-indigo">
          {{ (status.only_repo?.length ?? 0) + (status.repo_newer?.length ?? 0) }}
        </div>
      </div>
    </div>

    <div v-if="status?.customizations" class="banner banner-info">
      <div class="stack-sm gap-xs">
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
        <span
          v-if="status.filtered_convs || status.filtered_projects || status.filtered_skills || status.filtered_files"
          class="muted"
        >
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
      <button type="button" class="btn btn-sm" @click="emit('navigate', 'ignore')">
        {{ t('dashboard.openIgnoreRules') }}
      </button>
    </div>

    <div v-if="status?.unmapped_uris?.length" class="banner banner-warn">
      <div class="stack-sm gap-xs">
        <strong>{{ t('dashboard.unmappedTitle') }} ({{ status.unmapped_uris.length }})</strong>
        <ul class="list-compact">
          <li v-for="u in status.unmapped_uris" :key="u" class="mono">{{ u }}</li>
        </ul>
      </div>
      <button type="button" class="btn btn-sm" @click="emit('navigate', 'settings')">
        {{ t('dashboard.unmappedAction') }}
      </button>
    </div>

    <!-- Sync Actions Panel -->
    <section class="card stack">
      <div class="card-header mb-0">
        <h2>{{ t('dashboard.syncPanel') }}</h2>
      </div>

      <div class="options-grid">
        <label class="toggle"><input v-model="optForce" type="checkbox" /><span>{{ t('dashboard.optForce') }}</span></label>
        <label class="toggle" :title="hasAnySelection ? t('dashboard.pruneDisabledBySelection') : undefined">
          <input v-model="optPrune" type="checkbox" :disabled="hasAnySelection" />
          <span :class="{ muted: hasAnySelection }">{{ t('dashboard.optPrune') }}</span>
        </label>
        <label class="toggle" :title="hasAnySelection ? t('dashboard.pruneDisabledBySelection') : undefined">
          <input v-model="optPruneIgnored" type="checkbox" :disabled="hasAnySelection" />
          <span :class="{ muted: hasAnySelection }">{{ t('dashboard.optPruneIgnored') }}</span>
        </label>
        <label class="toggle"><input v-model="optNoGitPush" type="checkbox" /><span>{{ t('dashboard.optNoGitPush') }}</span></label>
        <label class="toggle"><input v-model="optIncludeThinking" type="checkbox" /><span>{{ t('dashboard.optIncludeThinking') }}</span></label>
        <label class="toggle"><input v-model="optRefreshHub" type="checkbox" /><span>{{ t('dashboard.optRefreshHub') }}</span></label>
        <label class="toggle"><input v-model="optNoBackup" type="checkbox" /><span>{{ t('dashboard.optNoBackup') }}</span></label>
      </div>

      <p v-if="hasAnySelection" class="muted text-xs">
        {{ t('dashboard.pruneDisabledBySelection') }}
      </p>

      <div v-if="hasAnySelection" class="row gap-md">
        <span v-if="selectedPushIds.size > 0" class="chip">
          {{ t('dashboard.selectedPush', { n: selectedPushIds.size }) }}
          <button
            type="button"
            class="chip-clear"
            :aria-label="`${t('dashboard.clearSelection')} (${t('dashboard.selectedPush', { n: selectedPushIds.size })})`"
            @click="clearPushSelection"
          >
            <span aria-hidden="true">✕</span>
          </button>
        </span>
        <span v-if="selectedPullIds.size > 0" class="chip">
          {{ t('dashboard.selectedPull', { n: selectedPullIds.size }) }}
          <button
            type="button"
            class="chip-clear"
            :aria-label="`${t('dashboard.clearSelection')} (${t('dashboard.selectedPull', { n: selectedPullIds.size })})`"
            @click="clearPullSelection"
          >
            <span aria-hidden="true">✕</span>
          </button>
        </span>
      </div>

      <div class="field max-w-xl">
        <label :for="commitMsgId">{{ t('dashboard.commitMsg') }}</label>
        <input
          :id="commitMsgId"
          v-model="commitMsg"
          class="input"
          :placeholder="t('dashboard.commitPlaceholder')"
        />
      </div>

      <div class="row">
        <button type="button" class="btn" :disabled="Boolean(activeJob)" @click="simulate('push')">
          {{ t('dashboard.simulate') }} Push{{ selectedPushIds.size ? ` (${selectedPushIds.size})` : '' }}
        </button>
        <button type="button" class="btn" :disabled="Boolean(activeJob)" @click="simulate('pull')">
          {{ t('dashboard.simulate') }} Pull{{ selectedPullIds.size ? ` (${selectedPullIds.size})` : '' }}
        </button>
        <div class="spacer" />
        <button type="button" class="btn btn-primary" :disabled="Boolean(activeJob)" @click="requestRun('push')">
          {{ t('dashboard.runPush') }}{{ selectedPushIds.size ? ` (${selectedPushIds.size})` : '' }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="Boolean(activeJob) || Boolean(running)"
          :title="running ? t('common.closeAgyFirst') : undefined"
          @click="requestRun('pull')"
        >
          {{ t('dashboard.runPull') }}{{ selectedPullIds.size ? ` (${selectedPullIds.size})` : '' }}
        </button>
      </div>

      <!-- Push Preview / Report -->
      <div v-if="pushPreview" class="preview-box">
        <div class="row mb-sm">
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
        <div class="row mb-sm">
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
        <p v-if="pullPreview.backup_path" class="muted mono mb-sm">
          {{ t('dashboard.pullBackupNote', { path: pullPreview.backup_path }) }}
        </p>
        <div
          v-if="pullPreview.actions?.length"
          class="table-wrap"
          tabindex="0"
          role="region"
          :aria-label="t('dashboard.pullTableCaption')"
        >
          <table>
            <caption class="visually-hidden">{{ t('dashboard.pullTableCaption') }}</caption>
            <thead>
              <tr>
                <th scope="col">{{ t('dashboard.colAction') }}</th>
                <th scope="col">{{ t('dashboard.colID') }}</th>
                <th scope="col">{{ t('dashboard.colTitle') }}</th>
                <th scope="col">{{ t('dashboard.colReason') }}</th>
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
      <div
        class="tabs tabs-bar"
        role="tablist"
        :aria-label="t('dashboard.tabsLabel')"
        @keydown="onTabKeydown"
      >
        <button
          :id="`${panelId}-tab-only_local`"
          type="button"
          class="tab"
          role="tab"
          :aria-selected="activeTab === 'only_local'"
          :tabindex="activeTab === 'only_local' ? 0 : -1"
          @click="activeTab = 'only_local'"
        >
          {{ t('dashboard.tabOnlyLocal') }} ({{ status.only_local?.length ?? 0 }})
        </button>
        <button
          :id="`${panelId}-tab-only_repo`"
          type="button"
          class="tab"
          role="tab"
          :aria-selected="activeTab === 'only_repo'"
          :tabindex="activeTab === 'only_repo' ? 0 : -1"
          @click="activeTab = 'only_repo'"
        >
          {{ t('dashboard.tabOnlyRepo') }} ({{ status.only_repo?.length ?? 0 }})
        </button>
        <button
          :id="`${panelId}-tab-local_newer`"
          type="button"
          class="tab"
          role="tab"
          :aria-selected="activeTab === 'local_newer'"
          :tabindex="activeTab === 'local_newer' ? 0 : -1"
          @click="activeTab = 'local_newer'"
        >
          {{ t('dashboard.tabLocalNewer') }} ({{ status.local_newer?.length ?? 0 }})
        </button>
        <button
          :id="`${panelId}-tab-repo_newer`"
          type="button"
          class="tab"
          role="tab"
          :aria-selected="activeTab === 'repo_newer'"
          :tabindex="activeTab === 'repo_newer' ? 0 : -1"
          @click="activeTab = 'repo_newer'"
        >
          {{ t('dashboard.tabRepoNewer') }} ({{ status.repo_newer?.length ?? 0 }})
        </button>
      </div>

      <div
        role="tabpanel"
        :aria-labelledby="`${panelId}-tab-${activeTab}`"
      >
        <search class="row mb-md">
          <label :for="searchInputId" class="visually-hidden">
            {{ t('dashboard.searchLabel') }}
          </label>
          <input
            :id="searchInputId"
            v-model="searchQuery"
            type="search"
            class="input max-w-md"
            autocorrect="off"
            autocapitalize="none"
            spellcheck="false"
            :placeholder="t('dashboard.searchPlaceholder')"
          />
          <div class="spacer" />
          <button
            v-if="filteredActiveList.length"
            type="button"
            class="btn btn-sm"
            @click="toggleAllVisible"
          >
            {{ allVisibleSelected ? t('dashboard.clearSelection') : t('dashboard.selectAllVisible') }}
          </button>
        </search>

        <div v-if="!filteredActiveList.length" class="empty-state">{{ t('dashboard.emptyList') }}</div>
        <div
          v-else
          class="table-wrap"
          tabindex="0"
          role="region"
          :aria-label="t('dashboard.tableCaption', { category: activeTabLabel })"
        >
          <table>
            <caption class="visually-hidden">
              {{ t('dashboard.tableCaption', { category: activeTabLabel }) }}
            </caption>
            <thead>
              <tr>
                <th scope="col" class="col-check">
                  <input
                    type="checkbox"
                    :checked="allVisibleSelected"
                    :aria-label="t('dashboard.selectAllVisible')"
                    @change="toggleAllVisible"
                  />
                </th>
                <th scope="col">{{ t('dashboard.colID') }}</th>
                <th scope="col">{{ t('dashboard.colTitle') }}</th>
                <th scope="col">{{ t('dashboard.colSteps') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in filteredActiveList" :key="item.id">
                <td class="col-check">
                  <input
                    type="checkbox"
                    :checked="currentSelection.has(item.id)"
                    :aria-label="t('dashboard.selectConversation', { name: item.title || item.id.slice(0, 8) })"
                    @change="toggleItemSelection(item.id)"
                  />
                </td>
                <td class="mono">{{ item.id.slice(0, 8) }}</td>
                <td>{{ item.title || t('status.untitled') }}</td>
                <td class="muted">{{ t('status.steps', { n: item.step_count }) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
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
</style>
