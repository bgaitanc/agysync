<script setup lang="ts">
import { nextTick, onMounted, ref, useId, watch } from 'vue';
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

const languageId = useId();
const machineNameId = useId();
const machineHintId = useId();
const agyDirId = useId();
const cfgDirId = useId();
const newRootNameId = useId();
const newRootPathId = useId();
const remoteUrlId = useId();
const branchId = useId();
const repoPathId = useId();

const stepHeadingRef = ref<HTMLHeadingElement | null>(null);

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

watch(step, async () => {
  await nextTick();
  stepHeadingRef.value?.focus({ preventScroll: true });
});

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

      <nav :aria-label="t('init.stepsLabel')">
        <ol class="steps">
          <li
            v-for="(label, idx) in [t('init.step1'), t('init.step2'), t('init.step3'), t('init.step4')]"
            :key="idx"
          >
            <button
              type="button"
              class="step-pill"
              :class="{ active: step === idx + 1, done: step > idx + 1 }"
              :aria-current="step === idx + 1 ? 'step' : undefined"
              @click="step = idx + 1"
            >
              <span>{{ idx + 1 }}.</span> {{ label }}
            </button>
          </li>
        </ol>
      </nav>

      <div v-if="errorMsg" class="banner banner-error" role="alert">{{ errorMsg }}</div>
      <div v-if="loading" class="empty-state">{{ t('status.loading') }}</div>

      <template v-else>
        <!-- Step 1: Identity -->
        <div v-if="step === 1" class="stack">
          <h2 ref="stepHeadingRef" tabindex="-1">{{ t('init.step1') }}</h2>
          <div class="field">
            <label :for="languageId">{{ t('init.language') }}</label>
            <select :id="languageId" v-model="language" class="select" @change="setLocale(language)">
              <option value="en">English (en)</option>
              <option value="es">Español (es)</option>
            </select>
          </div>
          <div class="field">
            <label :for="machineNameId">{{ t('init.machineName') }}</label>
            <span :id="machineHintId" class="muted text-xs">{{ t('init.machineHint') }}</span>
            <input
              :id="machineNameId"
              v-model="machineName"
              class="input"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              :aria-describedby="machineHintId"
            />
          </div>
        </div>

        <!-- Step 2: Paths & Roots -->
        <div v-if="step === 2" class="stack">
          <h2 ref="stepHeadingRef" tabindex="-1">{{ t('init.step2') }}</h2>
          <div class="field">
            <label :for="agyDirId">{{ t('init.antigravityDir') }}</label>
            <div class="field-row">
              <input
                :id="agyDirId"
                v-model="antigravityDir"
                class="input mono"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
              />
              <button
                type="button"
                class="btn"
                :aria-label="t('init.browseDirAria', { key: 'antigravity_dir' })"
                @click="openPicker('agy', antigravityDir)"
              >
                {{ t('status.browse') }}
              </button>
            </div>
          </div>
          <div class="field">
            <label :for="cfgDirId">{{ t('init.configDir') }}</label>
            <div class="field-row">
              <input
                :id="cfgDirId"
                v-model="configDir"
                class="input mono"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
              />
              <button
                type="button"
                class="btn"
                :aria-label="t('init.browseDirAria', { key: 'config_dir' })"
                @click="openPicker('cfg', configDir)"
              >
                {{ t('status.browse') }}
              </button>
            </div>
          </div>

          <div class="stack-sm">
            <h3>{{ t('init.detectedRoots') }}</h3>
            <p class="muted text-xs">{{ t('init.rootsHint') }}</p>
            <div v-for="(r, i) in roots" :key="i" class="field-row">
              <input
                v-model="r.name"
                class="input mono max-w-xs"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                :aria-label="t('init.rootNamePlaceholder')"
              />
              <input
                v-model="r.path"
                class="input mono"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                :aria-label="t('init.rootPathPlaceholder')"
              />
              <button
                type="button"
                class="btn btn-sm"
                :aria-label="t('init.browseRootAria', { name: r.name || String(i + 1) })"
                @click="openPicker(i, r.path)"
              >
                …
              </button>
              <button
                type="button"
                class="btn btn-sm icon-btn"
                :aria-label="t('init.removeRootAria', { name: r.name || String(i + 1) })"
                @click="removeRoot(i)"
              >
                <span aria-hidden="true">✕</span>
              </button>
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
                :aria-label="t('init.browseDirAria', { key: 'roots' })"
                @click="openPicker('newRoot', '')"
              >
                …
              </button>
              <button type="submit" class="btn btn-sm">{{ t('status.add') }}</button>
            </form>
          </div>
        </div>

        <!-- Step 3: Git -->
        <div v-if="step === 3" class="stack">
          <h2 ref="stepHeadingRef" tabindex="-1">{{ t('init.step3') }}</h2>
          <div class="field">
            <label :for="remoteUrlId">{{ t('init.remoteUrl') }}</label>
            <input
              :id="remoteUrlId"
              v-model="remoteUrl"
              class="input mono"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              placeholder="git@github.com:user/repo.git"
            />
          </div>
          <div class="field">
            <label :for="branchId">{{ t('init.branch') }}</label>
            <input
              :id="branchId"
              v-model="branch"
              class="input mono"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
            />
          </div>
          <div class="field">
            <label :for="repoPathId">{{ t('init.repoPath') }}</label>
            <div class="field-row">
              <input
                :id="repoPathId"
                v-model="repoPath"
                class="input mono"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
              />
              <button
                type="button"
                class="btn"
                :aria-label="t('init.browseDirAria', { key: 'repo_path' })"
                @click="openPicker('repo', repoPath)"
              >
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
          <h2 ref="stepHeadingRef" tabindex="-1">{{ t('init.step4') }}</h2>
          <p class="muted">{{ t('init.reviewHint') }}</p>
          <div
            class="table-wrap"
            tabindex="0"
            role="region"
            :aria-label="t('init.reviewTableCaption')"
          >
            <table>
              <caption class="visually-hidden">{{ t('init.reviewTableCaption') }}</caption>
              <tbody>
                <tr><th scope="row">{{ t('init.language') }}</th><td class="mono">{{ language }}</td></tr>
                <tr><th scope="row">{{ t('init.machineName') }}</th><td class="mono">{{ machineName }}</td></tr>
                <tr><th scope="row">{{ t('init.antigravityDir') }}</th><td class="mono">{{ antigravityDir }}</td></tr>
                <tr><th scope="row">{{ t('init.configDir') }}</th><td class="mono">{{ configDir }}</td></tr>
                <tr><th scope="row">{{ t('init.repoPath') }}</th><td class="mono">{{ repoPath }}</td></tr>
                <tr><th scope="row">{{ t('init.remoteUrl') }}</th><td class="mono">{{ remoteUrl || '—' }}</td></tr>
                <tr><th scope="row">{{ t('init.branch') }}</th><td class="mono">{{ branch }}</td></tr>
              </tbody>
            </table>
          </div>
        </div>

        <div class="row section-divider">
          <button v-if="step > 1" type="button" class="btn" @click="step--">{{ t('status.back') }}</button>
          <div class="spacer" />
          <button v-if="step < 4" type="button" class="btn btn-primary" @click="step++">
            {{ t('status.next') }}
          </button>
          <button v-else type="button" class="btn btn-primary" :disabled="saving" @click="submit">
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
  list-style: none;
  margin: 0;
  padding: 0;
}
.step-pill {
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--border-control);
  background: var(--bg-muted);
  color: var(--text-muted);
  font-family: inherit;
  font-size: 0.78rem;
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
