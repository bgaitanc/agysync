<script setup lang="ts">
import { ref, watch } from 'vue';
import { apiClient } from '../lib/api/client';
import type { BrowseResult } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';

const props = defineProps<{
  open: boolean;
  initialPath?: string;
}>();

const emit = defineEmits<{
  select: [path: string];
  close: [];
}>();

const { t } = useI18n();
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

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      showHidden.value = false;
      void load(props.initialPath || '');
    }
  }
);

watch(showHidden, () => {
  if (props.open) {
    void load(currentPath.value);
  }
});

function useCurrent() {
  const chosen = manualPath.value.trim() || currentPath.value;
  if (chosen) emit('select', chosen);
}
</script>

<template>
  <div v-if="open" class="modal-backdrop" @click.self="emit('close')">
    <div class="modal modal-lg" role="dialog" aria-modal="true">
      <div class="modal-header">
        <h2>{{ t('folderPicker.title') }}</h2>
        <button class="btn btn-ghost btn-sm" @click="emit('close')">✕</button>
      </div>
      <div class="modal-body stack-sm">
        <div class="field-row">
          <input
            v-model="manualPath"
            class="input mono"
            @keyup.enter="load(manualPath)"
          />
          <button class="btn" @click="load(manualPath)">Go</button>
        </div>

        <div class="row">
          <button
            v-if="result?.parent"
            class="btn btn-sm"
            @click="load(result.parent)"
          >
            ↑ {{ t('folderPicker.up') }}
          </button>
          <button
            v-if="result?.home_dir"
            class="btn btn-sm"
            @click="load(result.home_dir)"
          >
            {{ t('folderPicker.home') }}
          </button>
          <button
            v-if="result?.gemini_dir"
            class="btn btn-sm"
            @click="load(result.gemini_dir)"
          >
            {{ t('folderPicker.gemini') }}
          </button>
          <button
            v-for="drv in result?.drives ?? []"
            :key="drv"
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

        <div v-if="errorMsg" class="banner banner-error">{{ errorMsg }}</div>

        <div class="dir-list">
          <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>
          <div v-else-if="!result?.entries.length" class="empty-state">
            {{ t('folderPicker.empty') }}
          </div>
          <button
            v-for="entry in result?.entries ?? []"
            :key="entry.path"
            class="dir-item"
            :class="{ hidden: entry.hidden }"
            @click="load(entry.path)"
          >
            <span class="dir-icon">📁</span>
            <span class="mono">{{ entry.name }}</span>
          </button>
        </div>
      </div>
      <div class="modal-footer">
        <button class="btn" @click="emit('close')">{{ t('status.cancel') }}</button>
        <button class="btn btn-primary" :disabled="!currentPath" @click="useCurrent">
          {{ t('folderPicker.selectCurrent') }}
        </button>
      </div>
    </div>
  </div>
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
  font-size: 13px;
}
.dir-item:last-child { border-bottom: none; }
.dir-item:hover { background: var(--bg-muted); }
.dir-item.hidden { color: var(--text-muted); }
.dir-icon { font-size: 14px; }
</style>
