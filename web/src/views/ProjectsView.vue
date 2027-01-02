<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId } from 'vue';
import { apiClient } from '../lib/api/client';
import type { MergeProjectsReport, ProjectListItem, RunningProcessInfo } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useEvents } from '../composables/useEvents';
import { useToast } from '../composables/useToast';
import StatusBadge from '../components/StatusBadge.vue';
import ConfirmDialog from '../components/ConfirmDialog.vue';

defineProps<{
  running: RunningProcessInfo | null;
}>();

const { t } = useI18n();
const { activeJob, onJobDone } = useEvents();
const toast = useToast();

const sourceFieldId = useId();
const targetFieldId = useId();
const newNameFieldId = useId();

const projects = ref<ProjectListItem[]>([]);
const loading = ref(true);
const errorMsg = ref('');

const sourceId = ref('');
const targetId = ref('');
const newName = ref('');
const noBackup = ref(false);
const noRepoCleanup = ref(false);
const preview = ref<MergeProjectsReport | null>(null);
const confirmOpen = ref(false);

const canPreview = computed(() => sourceId.value !== '' && targetId.value !== '' && sourceId.value !== targetId.value);

async function load() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.listProjects();
    projects.value = res.projects ?? [];
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

async function runPreview() {
  errorMsg.value = '';
  preview.value = null;
  if (sourceId.value === targetId.value) {
    errorMsg.value = t('projects.sameError');
    return;
  }
  try {
    const res = await apiClient.mergeProjects({
      source: sourceId.value,
      target: targetId.value,
      new_name: newName.value.trim() || undefined,
      pretend: true,
      no_backup: noBackup.value,
      no_repo_cleanup: noRepoCleanup.value,
    });
    preview.value = res.report ?? null;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

async function applyMerge() {
  confirmOpen.value = false;
  errorMsg.value = '';
  try {
    await apiClient.mergeProjects({
      source: sourceId.value,
      target: targetId.value,
      new_name: newName.value.trim() || undefined,
      pretend: false,
      no_backup: noBackup.value,
      no_repo_cleanup: noRepoCleanup.value,
    });
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

let offJob: (() => void) | null = null;
onMounted(() => {
  void load();
  offJob = onJobDone((ev) => {
    if (ev.job.op !== 'merge_projects') return;
    if (ev.job.status === 'completed') {
      const rep = ev.result as MergeProjectsReport | undefined;
      toast.push(
        'ok',
        t('projects.mergedOk', {
          n: rep?.moved_conversations?.length ?? 0,
          dst: rep?.target_new_name ?? targetId.value,
        })
      );
      preview.value = null;
      sourceId.value = '';
      targetId.value = '';
      newName.value = '';
      void load();
    } else if (ev.job.status === 'failed') {
      errorMsg.value = ev.error || t('progress.failed');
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
        <h1>{{ t('projects.title') }}</h1>
        <p class="muted">{{ t('projects.subtitle') }}</p>
      </div>
      <div class="spacer" />
      <button type="button" class="btn" :disabled="loading" @click="load">{{ t('status.refresh') }}</button>
    </div>

    <div v-if="running" class="banner banner-warn">{{ t('projects.runningWarn') }}</div>
    <div v-if="errorMsg" class="banner banner-error" role="alert">{{ errorMsg }}</div>

    <section class="card">
      <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>
      <div v-else-if="!projects.length" class="empty-state">{{ t('projects.empty') }}</div>
      <div
        v-else
        class="table-wrap"
        tabindex="0"
        role="region"
        :aria-label="t('projects.tableCaption')"
      >
        <table>
          <caption class="visually-hidden">{{ t('projects.tableCaption') }}</caption>
          <thead>
            <tr>
              <th scope="col">{{ t('projects.colID') }}</th>
              <th scope="col">{{ t('projects.colName') }}</th>
              <th scope="col">{{ t('projects.colConvs') }}</th>
              <th scope="col">{{ t('projects.colFolders') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in projects" :key="p.id">
              <td class="mono">{{ p.id }}</td>
              <td>
                <span class="fw-semibold">{{ p.name || t('status.untitled') }}</span>
                <StatusBadge
                  v-if="p.duplicate_folder"
                  variant="dup"
                  :label="t('projects.duplicate')"
                  class="ml-sm"
                />
              </td>
              <td class="muted">{{ t('projects.conversations', { n: p.conversation_count }) }}</td>
              <td class="mono muted">
                <div v-for="u in p.folder_uris ?? []" :key="u">{{ u }}</div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="projects.length >= 2" class="card stack">
      <h2>{{ t('projects.mergeTitle') }}</h2>
      <div class="form-grid">
        <div class="field">
          <label :for="sourceFieldId">{{ t('projects.source') }}</label>
          <select :id="sourceFieldId" v-model="sourceId" class="select" @change="preview = null">
            <option value="">—</option>
            <option v-for="p in projects" :key="p.id" :value="p.id">
              {{ p.name || p.id }} ({{ p.conversation_count }}) — {{ p.id }}
            </option>
          </select>
        </div>
        <div class="field">
          <label :for="targetFieldId">{{ t('projects.target') }}</label>
          <select :id="targetFieldId" v-model="targetId" class="select" @change="preview = null">
            <option value="">—</option>
            <option v-for="p in projects" :key="p.id" :value="p.id">
              {{ p.name || p.id }} ({{ p.conversation_count }}) — {{ p.id }}
            </option>
          </select>
        </div>
      </div>

      <div class="field max-w-md">
        <label :for="newNameFieldId">{{ t('projects.newName') }}</label>
        <input :id="newNameFieldId" v-model="newName" class="input" @input="preview = null" />
      </div>

      <div class="row gap-lg">
        <label class="toggle"><input v-model="noBackup" type="checkbox" /><span>{{ t('projects.noBackup') }}</span></label>
        <label class="toggle"><input v-model="noRepoCleanup" type="checkbox" /><span>{{ t('projects.noRepoCleanup') }}</span></label>
      </div>

      <div class="row">
        <button type="button" class="btn" :disabled="!canPreview" @click="runPreview">
          {{ t('projects.previewBtn') }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="!preview || Boolean(running) || Boolean(activeJob)"
          @click="confirmOpen = true"
        >
          {{ t('projects.applyBtn') }}
        </button>
        <span v-if="!preview" class="muted text-sm">
          {{ t('projects.previewHint') }}
        </span>
      </div>

      <div v-if="preview" class="preview-box stack-sm">
        <div class="row">
          <StatusBadge variant="pretend" label="PREVIEW" />
          <strong>
            {{
              t('projects.previewResult', {
                n: preview.moved_conversations?.length ?? 0,
                src: preview.source_name || preview.source_id,
                dst: preview.target_new_name || preview.target_id,
              })
            }}
          </strong>
        </div>
        <ul v-if="preview.moved_conversations?.length" class="list-compact mt-xs">
          <li v-for="mc in preview.moved_conversations" :key="mc.id">
            <span class="mono">{{ mc.id.slice(0, 8) }}</span> — {{ mc.title || t('status.untitled') }}
          </li>
        </ul>
      </div>
    </section>

    <ConfirmDialog
      :open="confirmOpen"
      :title="
        t('projects.confirmTitle', {
          src: preview?.source_name || preview?.source_id || '',
          dst: preview?.target_new_name || preview?.target_id || '',
        })
      "
      :body="t('projects.confirmBody', { n: preview?.moved_conversations?.length ?? 0 })"
      :danger="true"
      @confirm="applyMerge"
      @cancel="confirmOpen = false"
    />
  </div>
</template>

<style scoped>
.form-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 12px;
}
.preview-box {
  padding: 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  background: var(--bg-muted);
}
</style>
