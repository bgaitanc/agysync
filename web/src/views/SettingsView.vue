<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue';
import { apiClient } from '../lib/api/client';
import type { Config, Locale, RemoteMismatchInfo } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useToast } from '../composables/useToast';
import { useTheme, type ThemePreference } from '../composables/useTheme';
import FolderPickerModal from '../components/FolderPickerModal.vue';

const { t, setLocale } = useI18n();
const toast = useToast();
const { preference: themePref, systemDark, setPreference: setThemePref } = useTheme();

const machineNameId = useId();
const languageId = useId();
const colorModeId = useId();
const uiThemeId = useId();
const newTagId = useId();
const tagsHintId = useId();
const remoteUrlId = useId();
const branchId = useId();
const newRootNameId = useId();
const newRootPathId = useId();
const maxFileSizeId = useId();
const keepBackupsId = useId();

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

const systemThemeLabel = computed(() =>
  t('settings.uiThemeSystem', {
    current: systemDark.value ? t('settings.uiThemeDark') : t('settings.uiThemeLight'),
  })
);

function onUiThemeChange(event: Event) {
  const val = (event.target as HTMLSelectElement).value;
  if (val === 'light' || val === 'dark' || val === 'system') {
    setThemePref(val as ThemePreference);
  }
}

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
      <p v-if="configPath" class="muted mono mt-xs">
        {{ t('settings.configPath', { path: configPath }) }}
      </p>
    </div>

    <div v-if="errorMsg" class="banner banner-error" role="alert">{{ errorMsg }}</div>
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
            <label :for="machineNameId">machine_name</label>
            <div class="field-row">
              <input
                :id="machineNameId"
                v-model="cfg.machine_name"
                class="input mono"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
              />
              <button
                type="button"
                class="btn btn-sm"
                :aria-label="t('settings.saveKeyAria', { key: 'machine_name' })"
                @click="saveKey('machine_name', cfg.machine_name)"
              >
                {{ t('status.save') }}
              </button>
            </div>
          </div>
          <div class="field">
            <label :for="languageId">language</label>
            <select
              :id="languageId"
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
            <label :for="colorModeId">{{ t('settings.colorMode') }}</label>
            <select
              :id="colorModeId"
              :value="cfg.color || 'auto'"
              class="select"
              @change="saveKey('color', ($event.target as HTMLSelectElement).value)"
            >
              <option value="auto">auto</option>
              <option value="always">always</option>
              <option value="never">never</option>
            </select>
          </div>
          <div class="field">
            <label :for="uiThemeId">{{ t('settings.uiTheme') }}</label>
            <select
              :id="uiThemeId"
              :value="themePref"
              class="select"
              @change="onUiThemeChange"
            >
              <option value="system">{{ systemThemeLabel }}</option>
              <option value="light">{{ t('settings.uiThemeLight') }}</option>
              <option value="dark">{{ t('settings.uiThemeDark') }}</option>
            </select>
          </div>
        </div>

        <div class="field">
          <label :for="newTagId">{{ t('settings.tags') }}</label>
          <span :id="tagsHintId" class="muted text-xs">{{ t('settings.tagsHint') }}</span>
          <div v-if="cfg.tags?.length" class="row gap-sm mt-xs">
            <span v-for="tag in cfg.tags ?? []" :key="tag" class="chip chip-tag mono">
              {{ tag }}
              <button
                type="button"
                class="chip-clear"
                :aria-label="t('settings.removeTagAria', { tag })"
                @click="removeTag(tag)"
              >
                <span aria-hidden="true">✕</span>
              </button>
            </span>
          </div>
          <form class="field-row max-w-md mt-sm" @submit.prevent="addTag">
            <input
              :id="newTagId"
              v-model="newTag"
              class="input mono"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              :aria-describedby="tagsHintId"
              :placeholder="t('settings.addTag')"
            />
            <button type="submit" class="btn btn-sm">{{ t('status.add') }}</button>
          </form>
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
          <label :for="`dir-${item.key}`" class="mono">{{ item.key }}</label>
          <div class="field-row">
            <input :id="`dir-${item.key}`" :value="item.val" class="input mono" readonly />
            <button
              type="button"
              class="btn btn-sm"
              :aria-label="t('settings.browseKeyAria', { key: item.key })"
              @click="openPicker(item.key, item.val)"
            >
              {{ t('status.browse') }}
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :aria-label="t('settings.resetKeyAria', { key: item.key })"
              @click="unsetKey(item.key)"
            >
              {{ t('status.reset') }}
            </button>
          </div>
        </div>
      </section>

      <!-- Git -->
      <section class="card stack">
        <h2>{{ t('settings.gitSection') }}</h2>
        <div class="field">
          <label :for="remoteUrlId" class="mono">remote_url</label>
          <div class="field-row">
            <input
              :id="remoteUrlId"
              v-model="cfg.remote_url"
              class="input mono"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
            />
            <button
              type="button"
              class="btn btn-sm"
              :aria-label="t('settings.saveKeyAria', { key: 'remote_url' })"
              @click="saveKey('remote_url', cfg.remote_url)"
            >
              {{ t('status.save') }}
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :aria-label="t('settings.resetKeyAria', { key: 'remote_url' })"
              @click="unsetKey('remote_url')"
            >
              {{ t('status.reset') }}
            </button>
          </div>
        </div>
        <div class="field max-w-sm">
          <label :for="branchId" class="mono">branch</label>
          <div class="field-row">
            <input
              :id="branchId"
              v-model="cfg.branch"
              class="input mono"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
            />
            <button
              type="button"
              class="btn btn-sm"
              :aria-label="t('settings.saveKeyAria', { key: 'branch' })"
              @click="saveKey('branch', cfg.branch)"
            >
              {{ t('status.save') }}
            </button>
          </div>
        </div>
      </section>

      <!-- Portable Roots -->
      <section class="card stack">
        <h2>{{ t('settings.rootsSection') }}</h2>
        <div
          class="table-wrap"
          tabindex="0"
          role="region"
          :aria-label="t('settings.rootsTableCaption')"
        >
          <table>
            <caption class="visually-hidden">{{ t('settings.rootsTableCaption') }}</caption>
            <thead>
              <tr>
                <th scope="col">{{ t('settings.colRootName') }}</th>
                <th scope="col">{{ t('settings.colRootPath') }}</th>
                <th scope="col"><span class="visually-hidden">{{ t('settings.colActions') }}</span></th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="[name, path] in rootEntries" :key="name">
                <td class="mono">{{ name }}</td>
                <td class="mono">{{ path }}</td>
                <td class="text-right nowrap">
                  <button
                    type="button"
                    class="btn btn-sm"
                    :aria-label="t('settings.browseKeyAria', { key: `roots.${name}` })"
                    @click="openPicker(`roots.${name}`, path)"
                  >
                    {{ t('status.browse') }}
                  </button>
                  <button
                    type="button"
                    class="btn btn-sm ml-xs"
                    :aria-label="t('settings.removeRootAria', { name })"
                    @click="unsetKey(`roots.${name}`)"
                  >
                    {{ t('status.remove') }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <form class="field-row" @submit.prevent="addRoot">
          <label :for="newRootNameId" class="visually-hidden">{{ t('init.rootNamePlaceholder') }}</label>
          <input
            :id="newRootNameId"
            v-model="newRootName"
            class="input mono max-w-xs"
            autocorrect="off"
            autocapitalize="none"
            spellcheck="false"
            :placeholder="t('init.rootNamePlaceholder')"
          />
          <label :for="newRootPathId" class="visually-hidden">{{ t('init.rootPathPlaceholder') }}</label>
          <input
            :id="newRootPathId"
            v-model="newRootPath"
            class="input mono"
            autocorrect="off"
            autocapitalize="none"
            spellcheck="false"
            :placeholder="t('init.rootPathPlaceholder')"
          />
          <button
            type="button"
            class="btn btn-sm"
            :aria-label="t('settings.browseKeyAria', { key: 'roots' })"
            @click="openPicker('__new_root__', '')"
          >
            …
          </button>
          <button type="submit" class="btn btn-primary btn-sm">{{ t('status.add') }}</button>
        </form>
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

        <div class="form-grid max-w-xl">
          <div class="field">
            <label :for="maxFileSizeId">{{ t('settings.maxFileSizeMB') }}</label>
            <div class="field-row">
              <input :id="maxFileSizeId" v-model.number="cfg.sync.max_file_size_mb" type="number" min="1" class="input" />
              <button
                type="button"
                class="btn btn-sm"
                :aria-label="t('settings.saveKeyAria', { key: 'sync.max_file_size_mb' })"
                @click="saveKey('sync.max_file_size_mb', String(cfg.sync.max_file_size_mb))"
              >
                {{ t('status.save') }}
              </button>
            </div>
          </div>
          <div class="field">
            <label :for="keepBackupsId">{{ t('settings.keepBackups') }}</label>
            <div class="field-row">
              <input :id="keepBackupsId" v-model.number="cfg.sync.keep_pre_sync_backups" type="number" min="1" class="input" />
              <button
                type="button"
                class="btn btn-sm"
                :aria-label="t('settings.saveKeyAria', { key: 'sync.keep_pre_sync_backups' })"
                @click="saveKey('sync.keep_pre_sync_backups', String(cfg.sync.keep_pre_sync_backups))"
              >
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
</style>
