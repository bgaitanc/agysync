<script setup lang="ts">
import { computed } from 'vue';
import { useEvents } from '../composables/useEvents';
import { useI18n } from '../composables/useI18n';

const { activeJob, progress, warnings, canceling, cancelActiveJob } = useEvents();
const { t } = useI18n();

const showModal = computed(() => activeJob.value !== null && activeJob.value.op !== 'doctor');

const percent = computed(() => {
  if (!progress.value || !progress.value.total || progress.value.total <= 0) return null;
  const p = Math.round(((progress.value.current ?? 0) / progress.value.total) * 100);
  return Math.max(0, Math.min(100, p));
});
</script>

<template>
  <div v-if="showModal && activeJob" class="modal-backdrop">
    <div class="modal" role="dialog" aria-modal="true">
      <div class="modal-header">
        <h2>{{ t('progress.title') }} — <span class="mono">{{ activeJob.op }}</span></h2>
      </div>
      <div class="modal-body stack-sm">
        <p>
          {{ progress?.message || t('status.loading') }}
          <span v-if="progress?.total" class="muted mono">
            ({{ progress.current }}/{{ progress.total }})
          </span>
        </p>

        <div class="progress-track">
          <div
            class="progress-bar"
            :class="{ indeterminate: percent === null }"
            :style="percent !== null ? { width: percent + '%' } : undefined"
          />
        </div>

        <div v-if="warnings.length" class="warnings-box">
          <strong>{{ t('progress.warnings') }} ({{ warnings.length }})</strong>
          <ul>
            <li v-for="(w, i) in warnings" :key="i" class="mono">{{ w.message }}</li>
          </ul>
        </div>
      </div>
      <div class="modal-footer">
        <button class="btn btn-danger" :disabled="canceling" @click="cancelActiveJob">
          {{ canceling ? t('progress.canceling') : t('progress.cancelBtn') }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.progress-track {
  width: 100%;
  height: 10px;
  background: var(--bg-muted);
  border-radius: 999px;
  overflow: hidden;
  border: 1px solid var(--border);
}
.progress-bar {
  height: 100%;
  background: var(--accent);
  transition: width 0.2s ease;
}
.progress-bar.indeterminate {
  width: 35%;
  animation: slide 1.2s infinite ease-in-out;
}
@keyframes slide {
  0% { transform: translateX(-100%); }
  100% { transform: translateX(300%); }
}
.warnings-box {
  margin-top: 8px;
  padding: 10px;
  background: var(--yellow-soft);
  border-radius: var(--radius-sm);
  font-size: 12px;
  max-height: 140px;
  overflow-y: auto;
}
.warnings-box ul {
  margin: 6px 0 0 18px;
  padding: 0;
}
</style>
