<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type { Config, Locale, RemoteMismatchInfo } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useToast } from '../composables/useToast';
import FolderPickerModal from '../components/FolderPickerModal.vue';

const { t, setLocale } = useI18n();
const toast = useToast();

const cfg = ref<Config | null>(null);
const configPath = ref('');
const loading = ref(true);
const errorMsg = ref('');
const mismatch = ref<RemoteMismatchInfo | null>(null);

const newTag = ref('');
const newRootName = ref('');
const newRootPath = ref('');

const pickerOpen = ref(false);
const pickerInitial = ref('');
const pickerKey = ref('');

const rootEntries = computed(() =>
  Object.entries(cfg.value?.roots ?? {}).sort(([a], [b]) => a.localeCompare(b))
);

async function load() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.getConfig();
    cfg.value = res.config;
    configPath.value = res.config_path;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

async function saveKey(key: string, value: string) {
  errorMsg.value = '';
  try {
    const res = await apiClient.setConfig(key, value);
    cfg.value = res.config;
    if (key === 'remote_url') {
      mismatch.value = res.remote_mismatch ?? null;
    }
    if (key === 'language' && (res.config.language === 'en' || res.config.language === 'es')) {
      setLocale(res.config.language as Locale);
    }
    toast.push('ok', t('settings.savedMsg', { key }));
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

async function unsetKey(key: string) {
  errorMsg.value = '';
  try {
    const res = await apiClient.unsetConfig(key);
    cfg.value = res.config;
    if (key === 'remote_url') {
      mismatch.value = res.remote_mismatch ?? null;
    }
    toast.push('info', t('settings.removedMsg', { key }));
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

function addTag() {
  if (!cfg.value) return;
  const tag = newTag.value.trim().toLowerCase();
  if (!tag) return;
  const next = Array.from(new Set([...(cfg.value.tags ?? []), tag]));
  newTag.value = '';
  void saveKey('tags', next.join(','));
}

function removeTag(tag: string) {
  if (!cfg.value) return;
  const next = (cfg.value.tags ?? []).filter((x) => x !== tag);
  void saveKey('tags', next.join(','));
}

function addRoot() {
  const name = newRootName.value.trim();
  const path = newRootPath.value.trim();
  if (!name || !path) return;
  newRootName.value = '';
  newRootPath.value = '';
  void saveKey(`roots.${name}`, path);
}

function openPicker(key: string, initial: string) {
  pickerKey.value = key;
  pickerInitial.value = initial;
  pickerOpen.value = true;
}

function handlePicked(path: string) {
  pickerOpen.value = false;
  if (pickerKey.value === '__new_root__') {
    newRootPath.value = path;
    return;
  }
  void saveKey(pickerKey.value, path);
}

onMounted(load);
</script>

<template>
  <div class="stack">
    <div>
      <h1>{{ t('settings.title') }}</h1>
      <p class="muted">{{ t('settings.subtitle') }}</p>
      <p v-if="configPath" class="muted mono" style="margin-top: 4px">
        {{ t('settings.configPath', { path: configPath }) }}
      </p>
    </div>

    <div v-if="errorMsg" class="banner banner-error">{{ errorMsg }}</div>
    <div v-if="mismatch" class="banner banner-warn">
      {{
        t('settings.remoteMismatch', {
          repo: mismatch.repo_path,
          git: mismatch.git_url,
        })
      }}
    </div>

    <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>

    <template v-else-if="cfg">
      <!-- Identity -->
      <section class="card stack">
        <h2>{{ t('settings.identity') }}</h2>
        <div class="form-grid">
          <div class="field">
            <label>machine_name</label>
            <div class="field-row">
              <input v-model="cfg.machine_name" class="input mono" />
              <button class="btn btn-sm" @click="saveKey('machine_name', cfg.machine_name)">
                {{ t('status.save') }}
              </button>
            </div>
          </div>
          <div class="field">
            <label>language</label>
            <select
              :value="cfg.language || 'auto'"
              class="select"
              @change="saveKey('language', ($event.target as HTMLSelectElement).value)"
            >
              <option value="auto">auto</option>
              <option value="en">en</option>
              <option value="es">es</option>
            </select>
          </div>
          <div class="field">
            <label>{{ t('settings.colorMode') }}</label>
            <select
              :value="cfg.color || 'auto'"
              class="select"
              @change="saveKey('color', ($event.target as HTMLSelectElement).value)"
            >
              <option value="auto">auto</option>
              <option value="always">always</option>
              <option value="never">never</option>
            </select>
          </div>
        </div>

        <div class="field">
          <label>{{ t('settings.tags') }}</label>
          <div class="row" style="gap: 6px">
            <span v-for="tag in cfg.tags ?? []" :key="tag" class="chip mono">
              {{ tag }}
              <button class="chip-x" @click="removeTag(tag)">✕</button>
            </span>
          </div>
          <div class="field-row" style="max-width: 320px; margin-top: 6px">
            <input
              v-model="newTag"
              class="input mono"
              :placeholder="t('settings.addTag')"
              @keyup.enter="addTag"
            />
            <button class="btn btn-sm" @click="addTag">{{ t('status.add') }}</button>
          </div>
          <span class="muted" style="font-size: 12px">{{ t('settings.tagsHint') }}</span>
        </div>
      </section>

      <!-- Directories -->
      <section class="card stack">
        <h2>{{ t('settings.directories') }}</h2>
        <div
          v-for="item in [
            { key: 'gemini_dir', val: cfg.gemini_dir || '' },
            { key: 'antigravity_dir', val: cfg.antigravity_dir },
            { key: 'config_dir', val: cfg.config_dir },
            { key: 'repo_path', val: cfg.repo_path },
            { key: 'backup_dir', val: cfg.backup_dir },
          ]"
          :key="item.key"
          class="field"
        >
          <label class="mono">{{ item.key }}</label>
          <div class="field-row">
            <input :value="item.val" class="input mono" readonly />
            <button class="btn btn-sm" @click="openPicker(item.key, item.val)">
              {{ t('status.browse') }}
            </button>
            <button class="btn btn-sm" @click="unsetKey(item.key)">
              {{ t('status.reset') }}
            </button>
          </div>
        </div>
      </section>

      <!-- Git -->
      <section class="card stack">
        <h2>{{ t('settings.gitSection') }}</h2>
        <div class="field">
          <label class="mono">remote_url</label>
          <div class="field-row">
            <input v-model="cfg.remote_url" class="input mono" />
            <button class="btn btn-sm" @click="saveKey('remote_url', cfg.remote_url)">
              {{ t('status.save') }}
            </button>
            <button class="btn btn-sm" @click="unsetKey('remote_url')">
              {{ t('status.reset') }}
            </button>
          </div>
        </div>
        <div class="field" style="max-width: 260px">
          <label class="mono">branch</label>
          <div class="field-row">
            <input v-model="cfg.branch" class="input mono" />
            <button class="btn btn-sm" @click="saveKey('branch', cfg.branch)">
              {{ t('status.save') }}
            </button>
          </div>
        </div>
      </section>

      <!-- Portable Roots -->
      <section class="card stack">
        <h2>{{ t('settings.rootsSection') }}</h2>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Name</th>
                <th>Path</th>
                <th />
              </tr>
            </thead>
            <tbody>
              <tr v-for="[name, path] in rootEntries" :key="name">
                <td class="mono">{{ name }}</td>
                <td class="mono">{{ path }}</td>
                <td style="text-align: right; white-space: nowrap">
                  <button class="btn btn-sm" @click="openPicker(`roots.${name}`, path)">
                    {{ t('status.browse') }}
                  </button>
                  <button
                    class="btn btn-sm"
                    style="margin-left: 6px"
                    @click="unsetKey(`roots.${name}`)"
                  >
                    {{ t('status.remove') }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="field-row">
          <input
            v-model="newRootName"
            class="input mono"
            style="max-width: 160px"
            :placeholder="t('init.rootNamePlaceholder')"
          />
          <input
            v-model="newRootPath"
            class="input mono"
            :placeholder="t('init.rootPathPlaceholder')"
          />
          <button class="btn btn-sm" @click="openPicker('__new_root__', '')">…</button>
          <button class="btn btn-primary btn-sm" @click="addRoot">{{ t('status.add') }}</button>
        </div>
      </section>

      <!-- Sync options -->
      <section class="card stack">
        <h2>{{ t('settings.syncSection') }}</h2>
        <div class="stack-sm">
          <label class="toggle">
            <input
              type="checkbox"
              :checked="cfg.sync.include_step_outputs"
              @change="saveKey('sync.include_step_outputs', String(($event.target as HTMLInputElement).checked))"
            />
            <span>{{ t('settings.includeStepOutputs') }}</span>
          </label>
          <label class="toggle">
            <input
              type="checkbox"
              :checked="cfg.sync.include_thinking_in_md"
              @change="saveKey('sync.include_thinking_in_md', String(($event.target as HTMLInputElement).checked))"
            />
            <span>{{ t('settings.includeThinkingInMD') }}</span>
          </label>
          <label class="toggle">
            <input
              type="checkbox"
              :checked="cfg.sync.include_global_rules !== false"
              @change="saveKey('sync.include_global_rules', String(($event.target as HTMLInputElement).checked))"
            />
            <span>{{ t('settings.includeGlobalRules') }}</span>
          </label>
          <label class="toggle">
            <input
              type="checkbox"
              :checked="cfg.sync.include_global_skills !== false"
              @change="saveKey('sync.include_global_skills', String(($event.target as HTMLInputElement).checked))"
            />
            <span>{{ t('settings.includeGlobalSkills') }}</span>
          </label>
          <label class="toggle">
            <input
              type="checkbox"
              :checked="cfg.sync.include_plugins_manifest !== false"
              @change="saveKey('sync.include_plugins_manifest', String(($event.target as HTMLInputElement).checked))"
            />
            <span>{{ t('settings.includePluginsManifest') }}</span>
          </label>
          <label class="toggle">
            <input
              type="checkbox"
              :checked="cfg.sync.include_mcp_config === true"
              @change="saveKey('sync.include_mcp_config', String(($event.target as HTMLInputElement).checked))"
            />
            <span>{{ t('settings.includeMCPConfig') }}</span>
          </label>
        </div>

        <div class="form-grid" style="max-width: 440px">
          <div class="field">
            <label>{{ t('settings.maxFileSizeMB') }}</label>
            <div class="field-row">
              <input v-model.number="cfg.sync.max_file_size_mb" type="number" min="1" class="input" />
              <button class="btn btn-sm" @click="saveKey('sync.max_file_size_mb', String(cfg.sync.max_file_size_mb))">
                {{ t('status.save') }}
              </button>
            </div>
          </div>
          <div class="field">
            <label>{{ t('settings.keepBackups') }}</label>
            <div class="field-row">
              <input v-model.number="cfg.sync.keep_pre_sync_backups" type="number" min="1" class="input" />
              <button class="btn btn-sm" @click="saveKey('sync.keep_pre_sync_backups', String(cfg.sync.keep_pre_sync_backups))">
                {{ t('status.save') }}
              </button>
            </div>
          </div>
        </div>
      </section>
    </template>

    <FolderPickerModal
      :open="pickerOpen"
      :initial-path="pickerInitial"
      @select="handlePicked"
      @close="pickerOpen = false"
    />
  </div>
</template>

<style scoped>
.form-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
}
.chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: 999px;
  background: var(--cyan-soft);
  color: var(--cyan);
  font-size: 12px;
}
.chip-x {
  border: none;
  background: transparent;
  color: inherit;
  cursor: pointer;
  padding: 0;
  font-size: 11px;
}
</style>
