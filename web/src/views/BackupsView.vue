<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type { BackupSummary, RunningProcessInfo } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useEvents } from '../composables/useEvents';
import { useToast } from '../composables/useToast';
import ConfirmDialog from '../components/ConfirmDialog.vue';

defineProps<{
  running: RunningProcessInfo | null;
}>();

const { t } = useI18n();
const { activeJob, onJobDone } = useEvents();
const toast = useToast();

const backups = ref<BackupSummary[]>([]);
const backupDir = ref('');
const keepCreated = ref(false);
const loading = ref(true);
const errorMsg = ref('');
const targetToRestore = ref<string | null>(null);

async function load() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.listBackups();
    backups.value = res.backups ?? [];
    backupDir.value = res.backup_dir;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

async function confirmRestore() {
  const ts = targetToRestore.value;
  targetToRestore.value = null;
  if (!ts) return;
  errorMsg.value = '';
  try {
    await apiClient.restoreBackup(ts, keepCreated.value);
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

let offJob: (() => void) | null = null;
onMounted(() => {
  void load();
  offJob = onJobDone((ev) => {
    if (ev.job.op !== 'restore_backup') return;
    if (ev.job.status === 'completed') {
      const p = ev.result as { backup_path?: string } | undefined;
      toast.push('ok', t('backups.restoredOk', { path: p?.backup_path ?? '' }));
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
        <h1>{{ t('backups.title') }}</h1>
        <p class="muted">{{ t('backups.subtitle') }}</p>
        <p v-if="backupDir" class="muted mono" style="margin-top: 4px">
          {{ t('backups.dirLabel', { dir: backupDir }) }}
        </p>
      </div>
      <div class="spacer" />
      <button class="btn" :disabled="loading" @click="load">{{ t('status.refresh') }}</button>
    </div>

    <div v-if="running" class="banner banner-warn">{{ t('backups.lockedWarn') }}</div>
    <div v-if="errorMsg" class="banner banner-error">{{ errorMsg }}</div>

    <section class="card stack">
      <label class="toggle">
        <input v-model="keepCreated" type="checkbox" />
        <span>{{ t('backups.keepCreated') }}</span>
      </label>

      <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>
      <div v-else-if="!backups.length" class="empty-state">{{ t('backups.empty') }}</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{{ t('backups.colTimestamp') }}</th>
              <th>{{ t('backups.colDate') }}</th>
              <th>{{ t('backups.colFiles') }}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in backups" :key="b.timestamp">
              <td class="mono"><strong>{{ b.timestamp }}</strong></td>
              <td class="muted">{{ new Date(b.created_at).toISOString().replace('T', ' ').slice(0, 19) }} UTC</td>
              <td>{{ b.file_count }}</td>
              <td style="text-align: right">
                <button
                  class="btn btn-sm btn-primary"
                  :disabled="Boolean(running) || Boolean(activeJob)"
                  @click="targetToRestore = b.timestamp"
                >
                  {{ t('backups.restore') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <ConfirmDialog
      :open="targetToRestore !== null"
      :title="t('backups.confirmTitle', { ts: targetToRestore ?? '' })"
      :body="t('backups.confirmBody', { ts: targetToRestore ?? '' })"
      :danger="true"
      @confirm="confirmRestore"
      @cancel="targetToRestore = null"
    />
  </div>
</template>
