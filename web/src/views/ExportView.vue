<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId } from 'vue';
import { apiClient } from '../lib/api/client';
import type { ConvBrief, ExportMarkdownResult } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useEvents } from '../composables/useEvents';
import { useToast } from '../composables/useToast';
import { formatLocalDateTime } from '../lib/formatDate';
import FolderPickerModal from '../components/FolderPickerModal.vue';
import StatusBadge from '../components/StatusBadge.vue';

const STORAGE_KEY = 'agysync-last-export-dir';

const { t, locale } = useI18n();
const { activeJob, onJobDone } = useEvents();
const toast = useToast();

const outDirId = useId();
const outDirHintId = useId();
const searchInputId = useId();
const projectFilterId = useId();

const conversations = ref<ConvBrief[]>([]);
const loading = ref(false);
const errorMsg = ref('');
const copyStatus = ref('');

const outDir = ref('');
const includeThinking = ref(false);
const noIgnore = ref(false);
const pickerOpen = ref(false);

const searchQuery = ref('');
const projectFilter = ref('');
const selectedIds = ref<Set<string>>(new Set());

const lastResult = ref<ExportMarkdownResult | null>(null);

const projectOptions = computed<string[]>(() => {
  const names = new Set<string>();
  for (const c of conversations.value) {
    if (c.project_name) names.add(c.project_name);
  }
  return Array.from(names).sort((a, b) => a.localeCompare(b));
});

const filteredConversations = computed<ConvBrief[]>(() => {
  const q = searchQuery.value.trim().toLowerCase();
  const pf = projectFilter.value;
  return conversations.value.filter((c) => {
    if (pf && (c.project_name || '') !== pf) return false;
    if (!q) return true;
    return (
      (c.title || '').toLowerCase().includes(q) ||
      (c.project_name || '').toLowerCase().includes(q) ||
      c.id.toLowerCase().includes(q)
    );
  });
});

const allVisibleSelected = computed(() => {
  if (!filteredConversations.value.length) return false;
  return filteredConversations.value.every((c) => selectedIds.value.has(c.id));
});

const canExport = computed(() => outDir.value.trim().length > 0 && !activeJob.value);

function fmtDate(raw: string) {
  return formatLocalDateTime(raw, locale.value);
}

function saveLastDir(dir: string) {
  try {
    window.localStorage.setItem(STORAGE_KEY, dir);
  } catch {
    // Ignore storage restriction.
  }
}

async function refresh() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.listConversations();
    conversations.value = res.conversations ?? [];
    const valid = new Set(conversations.value.map((c) => c.id));
    const pruned = new Set([...selectedIds.value].filter((id) => valid.has(id)));
    if (pruned.size !== selectedIds.value.size) selectedIds.value = pruned;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

function toggleRow(id: string) {
  const next = new Set(selectedIds.value);
  if (next.has(id)) {
    next.delete(id);
  } else {
    next.add(id);
  }
  selectedIds.value = next;
}

function selectVisible() {
  const next = new Set(selectedIds.value);
  for (const c of filteredConversations.value) {
    next.add(c.id);
  }
  selectedIds.value = next;
}

function toggleAllVisible() {
  if (allVisibleSelected.value) {
    const next = new Set(selectedIds.value);
    for (const c of filteredConversations.value) {
      next.delete(c.id);
    }
    selectedIds.value = next;
  } else {
    selectVisible();
  }
}

function clearSelection() {
  selectedIds.value = new Set();
}

function handlePickFolder(path: string) {
  outDir.value = path;
  pickerOpen.value = false;
  saveLastDir(path);
}

async function startExport() {
  const dir = outDir.value.trim();
  if (!dir) return;
  errorMsg.value = '';
  saveLastDir(dir);
  try {
    await apiClient.exportMarkdown({
      out_dir: dir,
      only_uuids: selectedIds.value.size > 0 ? Array.from(selectedIds.value) : undefined,
      include_thinking: includeThinking.value,
      no_ignore: noIgnore.value,
    });
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

function legacyCopy(text: string): boolean {
  const previousFocus = document.activeElement as HTMLElement | null;
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.readOnly = true;
  ta.className = 'visually-hidden';
  document.body.appendChild(ta);
  ta.select();
  try {
    return document.execCommand('copy');
  } finally {
    ta.remove();
    previousFocus?.focus({ preventScroll: true });
  }
}

async function copyText(text: string) {
  copyStatus.value = '';
  let ok = false;
  try {
    await navigator.clipboard.writeText(text);
    ok = true;
  } catch {
    ok = legacyCopy(text);
  }
  const msg = ok ? t('export.copied') : t('export.copyFailed');
  copyStatus.value = msg;
  toast.push(ok ? 'ok' : 'warn', msg);
}

let offJob: (() => void) | null = null;
onMounted(() => {
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY);
    if (saved) outDir.value = saved;
  } catch {
    // Ignore storage restriction.
  }
  void refresh();

  offJob = onJobDone((ev) => {
    if (ev.job.op !== 'export_markdown') return;
    if (ev.job.status === 'completed') {
      lastResult.value = (ev.result as ExportMarkdownResult) ?? null;
      toast.push('ok', t('progress.completed'));
    } else if (ev.job.status === 'canceled') {
      toast.push('warn', t('progress.canceled'));
    } else if (ev.job.status === 'failed') {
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
        <h1>{{ t('export.title') }}</h1>
        <p class="muted">{{ t('export.subtitle') }}</p>
      </div>
      <div class="spacer" />
      <button type="button" class="btn" :disabled="loading" @click="refresh">
        {{ loading ? t('status.loading') : t('status.refresh') }}
      </button>
    </div>

    <div v-if="errorMsg" class="banner banner-error" role="alert">{{ errorMsg }}</div>

    <!-- Settings Card -->
    <section class="card stack">
      <div class="field">
        <label :for="outDirId">{{ t('export.outDirLabel') }}</label>
        <span :id="outDirHintId" class="muted text-xs">{{ t('export.rememberHint') }}</span>
        <div class="field-row">
          <input
            :id="outDirId"
            v-model="outDir"
            class="input mono"
            autocorrect="off"
            autocapitalize="none"
            spellcheck="false"
            :aria-describedby="outDirHintId"
            :placeholder="t('export.outDirPlaceholder')"
          />
          <button type="button" class="btn" @click="pickerOpen = true">
            {{ t('status.browse') }}
          </button>
        </div>
      </div>

      <div class="row gap-lg">
        <label class="toggle">
          <input v-model="includeThinking" type="checkbox" />
          <span>{{ t('export.includeThinking') }}</span>
        </label>
        <label class="toggle">
          <input v-model="noIgnore" type="checkbox" />
          <span>{{ t('export.noIgnore') }}</span>
        </label>
        <div class="spacer" />
        <button type="button" class="btn btn-primary" :disabled="!canExport" @click="startExport">
          {{
            selectedIds.size > 0
              ? t('export.exportSelected', { n: selectedIds.size })
              : t('export.exportAll', { n: conversations.length })
          }}
        </button>
      </div>
    </section>

    <!-- Export Result Card -->
    <section v-if="lastResult" class="card stack-sm">
      <div class="row">
        <StatusBadge variant="ok" :label="t('export.resultTitle')" />
        <span>
          {{ t('export.resultSummary', { n: lastResult.count, dir: lastResult.out_dir }) }}
        </span>
        <span class="visually-hidden" role="status">{{ copyStatus }}</span>
        <div class="spacer" />
        <button
          v-if="lastResult.files.length > 1"
          type="button"
          class="btn btn-sm"
          @click="copyText(lastResult.files.join('\n'))"
        >
          {{ t('export.copyAll') }}
        </button>
      </div>

      <ul v-if="lastResult.files.length" class="file-list">
        <li v-for="file in lastResult.files" :key="file" class="file-row">
          <span class="mono file-path">{{ file }}</span>
          <button
            type="button"
            class="btn btn-sm"
            :aria-label="t('export.copyPathAria', { path: file })"
            @click="copyText(file)"
          >
            {{ t('export.copyPath') }}
          </button>
        </li>
      </ul>
    </section>

    <!-- Conversations Selector Card -->
    <section class="card stack">
      <div class="row">
        <h2>{{ t('export.listTitle') }}</h2>
        <span v-if="selectedIds.size > 0" class="chip">
          {{ t('export.selectedCount', { n: selectedIds.size }) }}
          <button
            type="button"
            class="chip-clear"
            :aria-label="t('export.clearSelection')"
            @click="clearSelection"
          >
            <span aria-hidden="true">✕</span>
          </button>
        </span>
      </div>

      <search class="row">
        <label :for="searchInputId" class="visually-hidden">
          {{ t('export.searchLabel') }}
        </label>
        <input
          :id="searchInputId"
          v-model="searchQuery"
          type="search"
          class="input max-w-md"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          :placeholder="t('export.searchPlaceholder')"
        />
        <label :for="projectFilterId" class="visually-hidden">
          {{ t('export.projectFilterLabel') }}
        </label>
        <select :id="projectFilterId" v-model="projectFilter" class="select max-w-sm">
          <option value="">{{ t('export.allProjects') }}</option>
          <option v-for="p in projectOptions" :key="p" :value="p">{{ p }}</option>
        </select>
        <div class="spacer" />
        <button type="button" class="btn btn-sm" :disabled="!filteredConversations.length" @click="selectVisible">
          {{ t('export.selectVisible') }}
        </button>
        <button type="button" class="btn btn-sm" :disabled="selectedIds.size === 0" @click="clearSelection">
          {{ t('export.clearSelection') }}
        </button>
      </search>

      <div v-if="loading && !conversations.length" class="empty-state">
        {{ t('status.loading') }}
      </div>
      <div v-else-if="!filteredConversations.length" class="empty-state">
        {{ t('export.empty') }}
      </div>
      <div
        v-else
        class="table-wrap"
        tabindex="0"
        role="region"
        :aria-label="t('export.tableCaption')"
      >
        <table>
          <caption class="visually-hidden">{{ t('export.tableCaption') }}</caption>
          <thead>
            <tr>
              <th scope="col" class="col-check">
                <input
                  type="checkbox"
                  :checked="allVisibleSelected"
                  :aria-label="t('export.selectVisible')"
                  @change="toggleAllVisible"
                />
              </th>
              <th scope="col">{{ t('export.colTitle') }}</th>
              <th scope="col">{{ t('export.colProject') }}</th>
              <th scope="col">{{ t('export.colSteps') }}</th>
              <th scope="col">{{ t('export.colUpdated') }}</th>
              <th scope="col">{{ t('export.colID') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="conv in filteredConversations" :key="conv.id">
              <td class="col-check">
                <input
                  type="checkbox"
                  :checked="selectedIds.has(conv.id)"
                  :aria-label="t('export.selectConversation', { name: conv.title || conv.id.slice(0, 8) })"
                  @change="toggleRow(conv.id)"
                />
              </td>
              <td>{{ conv.title || t('status.untitled') }}</td>
              <td class="mono muted">{{ conv.project_name || t('export.noProject') }}</td>
              <td class="muted">{{ conv.step_count }}</td>
              <td class="muted nowrap">
                <time
                  :datetime="fmtDate(conv.last_modified_time).dateTime || undefined"
                  :title="fmtDate(conv.last_modified_time).utcIso || undefined"
                >
                  {{ fmtDate(conv.last_modified_time).display }}
                </time>
              </td>
              <td class="mono muted">{{ conv.id.slice(0, 8) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <FolderPickerModal
      :open="pickerOpen"
      :initial-path="outDir"
      @select="handlePickFolder"
      @close="pickerOpen = false"
    />
  </div>
</template>

<style scoped>
.file-list {
  list-style: none;
  margin: 4px 0 0;
  padding: 0;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  max-height: 240px;
  overflow-y: auto;
}
.file-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 10px;
  border-bottom: 1px solid var(--border);
}
.file-row:last-child { border-bottom: none; }
.file-path {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 0.75rem;
}
</style>
