<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type { Config, Locale } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useToast } from '../composables/useToast';
import { useEvents } from '../composables/useEvents';
import FolderPickerModal from '../components/FolderPickerModal.vue';

const emit = defineEmits<{
  initialized: [cfg: Config];
}>();

const { t, setLocale } = useI18n();
const toast = useToast();
const { onJobDone } = useEvents();

const step = ref(1);
const loading = ref(true);
const saving = ref(false);
const errorMsg = ref('');

const language = ref<Locale>('en');
const machineName = ref('');
const antigravityDir = ref('');
const configDir = ref('');
const repoPath = ref('');
const remoteUrl = ref('');
const branch = ref('main');
const cloneNow = ref(true);
const roots = ref<Array<{ name: string; path: string }>>([]);
const newRootName = ref('');
const newRootPath = ref('');

const pickerOpen = ref(false);
const pickerInitial = ref('');
const pickerTarget = ref<'agy' | 'cfg' | 'repo' | 'newRoot' | number>('agy');

function openPicker(target: typeof pickerTarget.value, initial: string) {
  pickerTarget.value = target;
  pickerInitial.value = initial;
  pickerOpen.value = true;
}

function handlePicked(path: string) {
  pickerOpen.value = false;
  if (pickerTarget.value === 'agy') antigravityDir.value = path;
  else if (pickerTarget.value === 'cfg') configDir.value = path;
  else if (pickerTarget.value === 'repo') repoPath.value = path;
  else if (pickerTarget.value === 'newRoot') newRootPath.value = path;
  else if (typeof pickerTarget.value === 'number' && roots.value[pickerTarget.value]) {
    roots.value[pickerTarget.value].path = path;
  }
}

function addRoot() {
  const n = newRootName.value.trim();
  const p = newRootPath.value.trim();
  if (!n || !p) return;
  roots.value.push({ name: n, path: p });
  newRootName.value = '';
  newRootPath.value = '';
}

function removeRoot(idx: number) {
  roots.value.splice(idx, 1);
}

onMounted(async () => {
  try {
    const def = await apiClient.getInitDefaults();
    language.value = def.config.language === 'es' ? 'es' : 'en';
    machineName.value = def.config.machine_name;
    antigravityDir.value = def.config.antigravity_dir;
    configDir.value = def.config.config_dir;
    repoPath.value = def.config.repo_path;
    remoteUrl.value = def.config.remote_url || '';
    branch.value = def.config.branch || 'main';
    roots.value = Object.entries(def.config.roots || {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([name, path]) => ({ name, path }));
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
});

async function submit() {
  saving.value = true;
  errorMsg.value = '';
  const extraRoots: Record<string, string> = {};
  for (const r of roots.value) {
    if (r.name.trim() && r.path.trim()) {
      extraRoots[r.name.trim()] = r.path.trim();
    }
  }
  try {
    const res = await apiClient.init({
      language: language.value,
      machine_name: machineName.value.trim(),
      antigravity_dir: antigravityDir.value.trim(),
      config_dir: configDir.value.trim(),
      repo_path: repoPath.value.trim(),
      remote_url: remoteUrl.value.trim(),
      branch: branch.value.trim() || 'main',
      extra_roots: extraRoots,
      force: true,
      clone_repo: cloneNow.value && Boolean(remoteUrl.value.trim()),
    });
    setLocale(language.value);
    if (res.job) {
      const off = onJobDone((ev) => {
        if (ev.job.id !== res.job?.id) return;
        off();
        saving.value = false;
        if (ev.job.status === 'completed') {
          toast.push('ok', t('init.saved'));
          const payload = ev.result as { config?: Config } | undefined;
          if (payload?.config) emit('initialized', payload.config);
        } else if (ev.error) {
          errorMsg.value = ev.error;
        }
      });
      return;
    }
    saving.value = false;
    toast.push('ok', t('init.saved'));
    if (res.config) emit('initialized', res.config);
  } catch (err) {
    saving.value = false;
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}
</script>

<template>
  <div class="wizard-wrap">
    <div class="card stack">
      <div>
        <h1>{{ t('init.title') }}</h1>
        <p class="muted">{{ t('init.subtitle') }}</p>
      </div>

      <div class="steps">
        <button
          v-for="(label, idx) in [t('init.step1'), t('init.step2'), t('init.step3'), t('init.step4')]"
          :key="idx"
          class="step-pill"
          :class="{ active: step === idx + 1, done: step > idx + 1 }"
          @click="step = idx + 1"
        >
          <span>{{ idx + 1 }}.</span> {{ label }}
        </button>
      </div>

      <div v-if="errorMsg" class="banner banner-error">{{ errorMsg }}</div>
      <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>

      <template v-else>
        <!-- Step 1: Identity -->
        <div v-if="step === 1" class="stack">
          <div class="field">
            <label>{{ t('init.language') }}</label>
            <select v-model="language" class="select" @change="setLocale(language)">
              <option value="en">English (en)</option>
              <option value="es">Español (es)</option>
            </select>
          </div>
          <div class="field">
            <label>{{ t('init.machineName') }}</label>
            <input v-model="machineName" class="input" />
            <span class="muted" style="font-size: 12px">{{ t('init.machineHint') }}</span>
          </div>
        </div>

        <!-- Step 2: Paths & Roots -->
        <div v-if="step === 2" class="stack">
          <div class="field">
            <label>{{ t('init.antigravityDir') }}</label>
            <div class="field-row">
              <input v-model="antigravityDir" class="input mono" />
              <button class="btn" @click="openPicker('agy', antigravityDir)">
                {{ t('status.browse') }}
              </button>
            </div>
          </div>
          <div class="field">
            <label>{{ t('init.configDir') }}</label>
            <div class="field-row">
              <input v-model="configDir" class="input mono" />
              <button class="btn" @click="openPicker('cfg', configDir)">
                {{ t('status.browse') }}
              </button>
            </div>
          </div>

          <div class="stack-sm">
            <h3>{{ t('init.detectedRoots') }}</h3>
            <p class="muted" style="font-size: 12px">{{ t('init.rootsHint') }}</p>
            <div v-for="(r, i) in roots" :key="i" class="field-row">
              <input v-model="r.name" class="input mono" style="max-width: 150px" />
              <input v-model="r.path" class="input mono" />
              <button class="btn btn-sm" @click="openPicker(i, r.path)">…</button>
              <button class="btn btn-sm" @click="removeRoot(i)">✕</button>
            </div>
            <div class="field-row">
              <input
                v-model="newRootName"
                class="input mono"
                style="max-width: 150px"
                :placeholder="t('init.rootNamePlaceholder')"
              />
              <input
                v-model="newRootPath"
                class="input mono"
                :placeholder="t('init.rootPathPlaceholder')"
              />
              <button class="btn btn-sm" @click="openPicker('newRoot', '')">…</button>
              <button class="btn btn-sm" @click="addRoot">{{ t('status.add') }}</button>
            </div>
          </div>
        </div>

        <!-- Step 3: Git -->
        <div v-if="step === 3" class="stack">
          <div class="field">
            <label>{{ t('init.remoteUrl') }}</label>
            <input v-model="remoteUrl" class="input mono" placeholder="git@github.com:user/repo.git" />
          </div>
          <div class="field">
            <label>{{ t('init.branch') }}</label>
            <input v-model="branch" class="input mono" />
          </div>
          <div class="field">
            <label>{{ t('init.repoPath') }}</label>
            <div class="field-row">
              <input v-model="repoPath" class="input mono" />
              <button class="btn" @click="openPicker('repo', repoPath)">
                {{ t('status.browse') }}
              </button>
            </div>
          </div>
          <label v-if="remoteUrl.trim()" class="toggle">
            <input v-model="cloneNow" type="checkbox" />
            <span>{{ t('init.cloneNow') }}</span>
          </label>
        </div>

        <!-- Step 4: Review -->
        <div v-if="step === 4" class="stack-sm">
          <p class="muted">{{ t('init.reviewHint') }}</p>
          <table>
            <tbody>
              <tr><th>{{ t('init.language') }}</th><td class="mono">{{ language }}</td></tr>
              <tr><th>{{ t('init.machineName') }}</th><td class="mono">{{ machineName }}</td></tr>
              <tr><th>{{ t('init.antigravityDir') }}</th><td class="mono">{{ antigravityDir }}</td></tr>
              <tr><th>{{ t('init.configDir') }}</th><td class="mono">{{ configDir }}</td></tr>
              <tr><th>{{ t('init.repoPath') }}</th><td class="mono">{{ repoPath }}</td></tr>
              <tr><th>{{ t('init.remoteUrl') }}</th><td class="mono">{{ remoteUrl || '—' }}</td></tr>
              <tr><th>{{ t('init.branch') }}</th><td class="mono">{{ branch }}</td></tr>
            </tbody>
          </table>
        </div>

        <div class="row" style="padding-top: 8px; border-top: 1px solid var(--border)">
          <button v-if="step > 1" class="btn" @click="step--">{{ t('status.back') }}</button>
          <div class="spacer" />
          <button v-if="step < 4" class="btn btn-primary" @click="step++">
            {{ t('status.next') }}
          </button>
          <button v-else class="btn btn-primary" :disabled="saving" @click="submit">
            {{ t('init.finish') }}
          </button>
        </div>
      </template>
    </div>

    <FolderPickerModal
      :open="pickerOpen"
      :initial-path="pickerInitial"
      @select="handlePicked"
      @close="pickerOpen = false"
    />
  </div>
</template>

<style scoped>
.wizard-wrap {
  max-width: 720px;
  margin: 24px auto;
}
.steps {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.step-pill {
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--bg-muted);
  color: var(--text-muted);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.step-pill.active {
  background: var(--accent-soft);
  border-color: var(--accent);
  color: var(--accent);
}
.step-pill.done {
  color: var(--green);
}
</style>
