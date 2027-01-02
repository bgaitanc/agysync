<script setup lang="ts">
import { nextTick, onUnmounted, ref, useId, watch } from 'vue';
import { apiClient } from '../lib/api/client';
import type { BrowseResult } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { attachDialogLightDismiss } from '../composables/useDialogLightDismiss';

const props = defineProps<{
  open: boolean;
  initialPath?: string;
}>();

const emit = defineEmits<{
  select: [path: string];
  close: [];
}>();

const { t } = useI18n();
const titleId = useId();
const pathInputId = useId();
const dialogRef = ref<HTMLDialogElement | null>(null);
let detachDismiss: (() => void) | null = null;
let closingFromProp = false;

const showHidden = ref(false);
const currentPath = ref('');
const manualPath = ref('');
const result = ref<BrowseResult | null>(null);
const loading = ref(false);
const errorMsg = ref('');

async function load(path: string) {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.browseDir(path, showHidden.value);
    result.value = res;
    currentPath.value = res.path;
    manualPath.value = res.path;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

function handleNativeClose() {
  const el = dialogRef.value;
  if (el) el.returnValue = '';
  if (!closingFromProp && props.open) {
    emit('close');
  }
  closingFromProp = false;
}

watch(
  () => props.open,
  async (isOpen) => {
    await nextTick();
    const el = dialogRef.value;
    if (!el) return;
    if (isOpen) {
      showHidden.value = false;
      if (!el.open) {
        el.showModal();
      }
      if (!detachDismiss) {
        detachDismiss = attachDialogLightDismiss(el, () => emit('close'));
      }
      void load(props.initialPath || '');
    } else if (el.open) {
      closingFromProp = true;
      el.close();
    }
  },
  { immediate: true }
);

watch(showHidden, () => {
  if (props.open) {
    void load(currentPath.value);
  }
});

onUnmounted(() => {
  detachDismiss?.();
  detachDismiss = null;
});

function useCurrent() {
  const chosen = manualPath.value.trim() || currentPath.value;
  if (chosen) emit('select', chosen);
}
</script>

<template>
  <dialog
    ref="dialogRef"
    class="dialog dialog-lg"
    closedby="any"
    :aria-labelledby="titleId"
    @close="handleNativeClose"
  >
    <div class="dialog-header">
      <h1 :id="titleId" class="dialog-title">{{ t('folderPicker.title') }}</h1>
      <button
        type="button"
        class="btn btn-ghost btn-sm icon-btn"
        :aria-label="t('status.close')"
        @click="emit('close')"
      >
        <span aria-hidden="true">✕</span>
      </button>
    </div>
    <div class="dialog-body stack-sm">
      <form class="field-row" @submit.prevent="load(manualPath)">
        <label :for="pathInputId" class="visually-hidden">
          {{ t('folderPicker.pathInputLabel') }}
        </label>
        <input
          :id="pathInputId"
          v-model="manualPath"
          class="input mono"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
        />
        <button type="submit" class="btn">{{ t('folderPicker.goBtn') }}</button>
      </form>

      <div class="row">
        <button
          v-if="result?.parent"
          type="button"
          class="btn btn-sm"
          @click="load(result.parent)"
        >
          <span aria-hidden="true">↑</span> {{ t('folderPicker.up') }}
        </button>
        <button
          v-if="result?.home_dir"
          type="button"
          class="btn btn-sm"
          @click="load(result.home_dir)"
        >
          {{ t('folderPicker.home') }}
        </button>
        <button
          v-if="result?.gemini_dir"
          type="button"
          class="btn btn-sm"
          @click="load(result.gemini_dir)"
        >
          {{ t('folderPicker.gemini') }}
        </button>
        <button
          v-for="drv in result?.drives ?? []"
          :key="drv"
          type="button"
          class="btn btn-sm mono"
          @click="load(drv)"
        >
          {{ drv }}
        </button>
        <div class="spacer" />
        <label class="toggle">
          <input v-model="showHidden" type="checkbox" />
          <span>{{ t('folderPicker.showHidden') }}</span>
        </label>
      </div>

      <div v-if="errorMsg" class="banner banner-error" role="alert">{{ errorMsg }}</div>

      <div class="dir-list">
        <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>
        <div v-else-if="!result?.entries.length" class="empty-state">
          {{ t('folderPicker.empty') }}
        </div>
        <button
          v-for="entry in result?.entries ?? []"
          :key="entry.path"
          type="button"
          class="dir-item"
          :class="{ hidden: entry.hidden }"
          @click="load(entry.path)"
        >
          <span class="dir-icon" aria-hidden="true">📁</span>
          <span class="mono">{{ entry.name }}</span>
        </button>
      </div>
    </div>
    <div class="dialog-footer">
      <button type="button" class="btn" @click="emit('close')">{{ t('status.cancel') }}</button>
      <button type="button" class="btn btn-primary" :disabled="!currentPath" @click="useCurrent">
        {{ t('folderPicker.selectCurrent') }}
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.dir-list {
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  max-height: 300px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}
.dir-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border: none;
  border-bottom: 1px solid var(--border);
  background: transparent;
  color: var(--text);
  text-align: left;
  cursor: pointer;
  font-size: 0.8125rem;
  font-family: inherit;
}
.dir-item:last-child { border-bottom: none; }
.dir-item:hover { background: var(--bg-muted); }
.dir-item.hidden { color: var(--text-muted); }
.dir-icon { font-size: 0.875rem; }
</style>
