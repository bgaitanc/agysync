<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue';
import { useEvents } from '../composables/useEvents';
import { useI18n } from '../composables/useI18n';

const { activeJob, progress, warnings, canceling, cancelActiveJob } = useEvents();
const { t } = useI18n();
const titleId = useId();
const statusId = useId();
const dialogRef = ref<HTMLDialogElement | null>(null);

const showModal = computed(() => activeJob.value !== null && activeJob.value.op !== 'doctor');

const percent = computed(() => {
  if (!progress.value || !progress.value.total || progress.value.total <= 0) return null;
  const p = Math.round(((progress.value.current ?? 0) / progress.value.total) * 100);
  return Math.max(0, Math.min(100, p));
});

watch(
  showModal,
  async (visible) => {
    await nextTick();
    const el = dialogRef.value;
    if (!el) return;
    if (visible && !el.open) {
      el.showModal();
    } else if (!visible && el.open) {
      el.close();
      el.returnValue = '';
    }
  },
  { immediate: true }
);
</script>

<template>
  <dialog
    ref="dialogRef"
    class="dialog"
    closedby="none"
    :aria-labelledby="titleId"
    @cancel.prevent
  >
    <div v-if="activeJob" class="dialog-header">
      <h1 :id="titleId" class="dialog-title">
        {{ t('progress.title') }} — <span class="mono">{{ activeJob.op }}</span>
      </h1>
    </div>
    <div v-if="activeJob" class="dialog-body stack-sm">
      <p :id="statusId">
        {{ progress?.message || t('status.loading') }}
        <span v-if="progress?.total" class="muted mono">
          ({{ progress.current }}/{{ progress.total }})
        </span>
      </p>

      <progress
        class="progress-native"
        max="100"
        :value="percent ?? undefined"
        :aria-labelledby="statusId"
      />

      <div v-if="warnings.length" class="warnings-box">
        <strong>{{ t('progress.warnings') }} ({{ warnings.length }})</strong>
        <ul>
          <li v-for="(w, i) in warnings" :key="i" class="mono">{{ w.message }}</li>
        </ul>
      </div>
    </div>
    <div v-if="activeJob" class="dialog-footer">
      <button type="button" class="btn btn-danger" :disabled="canceling" @click="cancelActiveJob">
        {{ canceling ? t('progress.canceling') : t('progress.cancelBtn') }}
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.progress-native {
  appearance: none;
  display: block;
  width: 100%;
  height: 10px;
  border: 1px solid var(--border);
  border-radius: 999px;
  background: var(--bg-muted);
  overflow: clip;
  container-type: inline-size;
  --progress-indeterminate-size: 32%;
  --progress-indeterminate-duration: 1.4s;
}

@media (prefers-reduced-motion: reduce) {
  .progress-native {
    --progress-indeterminate-duration: 10s;
  }
}

.progress-native:indeterminate {
  --progress-bar-animation: progress-indeterminate var(--progress-indeterminate-duration) infinite linear;
}

.progress-native::-webkit-progress-bar {
  background: transparent;
}

.progress-native::-webkit-progress-value {
  background: var(--accent);
  border-radius: 999px;
  transition: inline-size 0.2s ease;
  animation: var(--progress-bar-animation, revert-rule);
}

.progress-native::-moz-progress-bar {
  background: var(--accent);
  border-radius: 999px;
  transition: inline-size 0.2s ease;
  animation: var(--progress-bar-animation, revert-rule);
}

@keyframes progress-indeterminate {
  from, to {
    inline-size: var(--progress-indeterminate-size);
    margin-right: auto;
  }
  from {
    translate: -100%;
  }
  to {
    translate: 100cqi;
  }
}

.warnings-box {
  margin-top: 8px;
  padding: 10px;
  background: var(--yellow-soft);
  border-radius: var(--radius-sm);
  font-size: 0.75rem;
  max-height: 140px;
  overflow-y: auto;
}
.warnings-box ul {
  margin: 6px 0 0 18px;
  padding: 0;
}
</style>
