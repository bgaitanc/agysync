<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type { DoctorReport, ViewName } from '../lib/api/types';
import { useEvents } from '../composables/useEvents';
import { useI18n } from '../composables/useI18n';
import StatusBadge from '../components/StatusBadge.vue';

const emit = defineEmits<{
  navigate: [view: ViewName];
}>();

const { t } = useI18n();
const { activeJob, progress, doctorItems, canceling, cancelActiveJob, onJobDone } = useEvents();

const runningDoctor = computed(() => activeJob.value?.op === 'doctor');
const finalReport = ref<DoctorReport | null>(null);
const errorMsg = ref('');

async function run() {
  errorMsg.value = '';
  finalReport.value = null;
  try {
    await apiClient.runDoctor();
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

let offJob: (() => void) | null = null;
onMounted(() => {
  offJob = onJobDone((ev) => {
    if (ev.job.op !== 'doctor') return;
    if (ev.job.status === 'completed') {
      finalReport.value = (ev.result as DoctorReport) ?? null;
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
        <h1>{{ t('doctor.title') }}</h1>
        <p class="muted">{{ t('doctor.subtitle') }}</p>
      </div>
      <div class="spacer" />
      <button v-if="runningDoctor" type="button" class="btn btn-danger" :disabled="canceling" @click="cancelActiveJob">
        {{ t('progress.cancelBtn') }}
      </button>
      <button type="button" class="btn btn-primary" :disabled="Boolean(activeJob)" @click="run">
        {{ runningDoctor ? t('doctor.running') : t('doctor.runBtn') }}
      </button>
    </div>

    <div v-if="errorMsg" class="banner banner-error" role="alert">{{ errorMsg }}</div>

    <div v-if="runningDoctor && progress" class="banner banner-info">
      <span>
        {{ progress.message }}
        <span v-if="progress.total" class="mono">({{ progress.current }}/{{ progress.total }})</span>
      </span>
    </div>

    <div
      v-if="finalReport"
      class="banner"
      :class="
        finalReport.has_errors
          ? 'banner-error'
          : finalReport.has_warnings
            ? 'banner-warn'
            : 'banner-ok'
      "
    >
      <span>
        {{
          finalReport.has_errors
            ? t('doctor.hasErrors')
            : finalReport.has_warnings
              ? t('doctor.hasWarnings')
              : t('doctor.allGood')
        }}
      </span>
      <button
        v-if="finalReport.has_errors || finalReport.has_warnings"
        type="button"
        class="btn btn-sm"
        @click="emit('navigate', 'settings')"
      >
        {{ t('doctor.openSettings') }}
      </button>
    </div>

    <section class="card">
      <div v-if="!doctorItems.length && !runningDoctor" class="empty-state">
        {{ t('doctor.empty') }}
      </div>
      <div v-else class="stack-sm">
        <div v-for="(item, idx) in doctorItems" :key="idx" class="check-row">
          <StatusBadge
            :variant="item.severity"
            :label="item.severity.toUpperCase()"
          />
          <span class="mono check-id">{{ item.id }}</span>
          <span class="check-msg">{{ item.message }}</span>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.check-row {
  display: grid;
  grid-template-columns: 72px 130px 1fr;
  align-items: center;
  gap: 10px;
  padding: 8px 6px;
  border-bottom: 1px solid var(--border);
  font-size: 0.8125rem;
}
.check-row:last-child { border-bottom: none; }
.check-id { color: var(--text-muted); }
.check-msg { word-break: break-word; }
@media (max-width: 640px) {
  .check-row { grid-template-columns: 72px 1fr; }
  .check-id { display: none; }
}
</style>
