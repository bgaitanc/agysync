<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue';
import { apiClient } from '../lib/api/client';
import {
  ApiError,
  type CheckIgnoreReport,
  type IgnoreShowResult,
  type ViewName,
} from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import { useToast } from '../composables/useToast';
import StatusBadge from '../components/StatusBadge.vue';
import ConfirmDialog from '../components/ConfirmDialog.vue';

const emit = defineEmits<{
  navigate: [view: ViewName];
}>();

const { t, locale } = useI18n();
const toast = useToast();

const SNIPPETS = [
  '[ignore]',
  '[only:linux]',
  '[exclude:windows]',
  'project:',
  'conv:',
  'title:',
  'path:',
  'skill:',
  'file:',
  '!',
];

// Editor state
const activeLocal = ref(false);
const filePath = ref('');
const fileExists = ref(false);
const editingBlank = ref(false);
const savedContent = ref('');
const content = ref('');
const loadingFile = ref(false);
const saving = ref(false);
const saveError = ref('');
const errorLine = ref<number | null>(null);
const errorDetail = ref('');

const editorRef = ref<HTMLTextAreaElement | null>(null);
const gutterRef = ref<HTMLDivElement | null>(null);

// Confirmation dialogs
const resetConfirmOpen = ref(false);
const switchConfirmOpen = ref(false);
const pendingTabLocal = ref<boolean | null>(null);

// Effective rules state
const showResult = ref<IgnoreShowResult | null>(null);
const rulesExpanded = ref(false);

// Simulator state
const simOS = ref('');
const simMachine = ref('');
const simTags = ref('');
const simFilters = ref('');
const simIncludeAll = ref(false);
const simRunning = ref(false);
const simError = ref('');
const checkReport = ref<CheckIgnoreReport | null>(null);

const isDirty = computed(() => content.value !== savedContent.value);
const showEditor = computed(() => fileExists.value || editingBlank.value);

const lineCount = computed(() => {
  if (!content.value) return 1;
  return content.value.split('\n').length;
});

const lineNumbers = computed(() => {
  const n = lineCount.value;
  const arr = new Array<number>(n);
  for (let i = 0; i < n; i++) arr[i] = i + 1;
  return arr;
});

function syncGutterScroll() {
  if (editorRef.value && gutterRef.value) {
    gutterRef.value.scrollTop = editorRef.value.scrollTop;
  }
}

function clearSaveError() {
  saveError.value = '';
  errorLine.value = null;
  errorDetail.value = '';
}

async function loadFile(local: boolean) {
  loadingFile.value = true;
  clearSaveError();
  try {
    const res = await apiClient.readIgnore(local);
    activeLocal.value = res.local;
    filePath.value = res.path;
    fileExists.value = res.exists;
    savedContent.value = res.content;
    content.value = res.content;
    editingBlank.value = false;
  } catch (err) {
    saveError.value = err instanceof Error ? err.message : String(err);
  } finally {
    loadingFile.value = false;
  }
}

async function loadEffectiveRules() {
  try {
    showResult.value = await apiClient.showIgnore(false);
  } catch {
    // Syntax errors are surfaced when saving or simulating.
  }
}

function requestTabSwitch(local: boolean) {
  if (local === activeLocal.value) return;
  if (isDirty.value) {
    pendingTabLocal.value = local;
    switchConfirmOpen.value = true;
    return;
  }
  void loadFile(local);
}

function confirmTabSwitch() {
  switchConfirmOpen.value = false;
  const target = pendingTabLocal.value;
  pendingTabLocal.value = null;
  if (target !== null) {
    void loadFile(target);
  }
}

async function createFromTemplate(force: boolean) {
  resetConfirmOpen.value = false;
  saving.value = true;
  clearSaveError();
  try {
    const res = await apiClient.initIgnore({
      local: activeLocal.value,
      force,
      locale: locale.value,
    });
    filePath.value = res.path;
    fileExists.value = res.exists;
    savedContent.value = res.content;
    content.value = res.content;
    editingBlank.value = false;
    toast.push('ok', t('ignore.templateCreated'));
    await loadEffectiveRules();
  } catch (err) {
    saveError.value = err instanceof Error ? err.message : String(err);
  } finally {
    saving.value = false;
  }
}

function startBlank() {
  editingBlank.value = true;
  content.value = '';
  savedContent.value = '';
  clearSaveError();
  void nextTick(() => editorRef.value?.focus());
}

function discardChanges() {
  content.value = savedContent.value;
  if (!fileExists.value) editingBlank.value = false;
  clearSaveError();
}

function insertSnippet(snippet: string) {
  const el = editorRef.value;
  const isSection = snippet.startsWith('[');
  const insertText = isSection ? snippet + '\n' : snippet;
  if (!el) {
    content.value += (content.value && !content.value.endsWith('\n') ? '\n' : '') + insertText;
    return;
  }
  const start = el.selectionStart ?? content.value.length;
  const end = el.selectionEnd ?? start;
  const before = content.value.slice(0, start);
  const after = content.value.slice(end);
  const prefix = isSection && before.length > 0 && !before.endsWith('\n') ? '\n' : '';
  const finalInsert = prefix + insertText;
  content.value = before + finalInsert + after;
  void nextTick(() => {
    el.focus();
    const pos = start + finalInsert.length;
    el.setSelectionRange(pos, pos);
    syncGutterScroll();
  });
}

function jumpToErrorLine() {
  const el = editorRef.value;
  const lineNum = errorLine.value;
  if (!el || !lineNum || lineNum < 1) return;
  const lines = content.value.split('\n');
  const clamped = Math.min(lineNum, lines.length);
  let start = 0;
  for (let i = 0; i < clamped - 1; i++) {
    start += lines[i].length + 1;
  }
  const end = start + (lines[clamped - 1]?.length ?? 0);
  el.focus();
  el.setSelectionRange(start, end);
  const lineHeight = parseFloat(window.getComputedStyle(el).lineHeight) || 20;
  el.scrollTop = Math.max(0, (clamped - 3) * lineHeight);
  syncGutterScroll();
}

async function saveFile(): Promise<boolean> {
  saving.value = true;
  clearSaveError();
  try {
    const res = await apiClient.saveIgnore(activeLocal.value, content.value);
    filePath.value = res.path;
    fileExists.value = true;
    editingBlank.value = false;
    savedContent.value = content.value;
    toast.push('ok', t('ignore.savedOk', { n: res.rule_count }));
    await loadEffectiveRules();
    return true;
  } catch (err) {
    if (err instanceof ApiError && err.code === 'ignore_parse_error') {
      errorLine.value = typeof err.line === 'number' ? err.line : null;
      errorDetail.value = err.detail || err.message;
      saveError.value = err.message;
    } else {
      saveError.value = err instanceof Error ? err.message : String(err);
    }
    return false;
  } finally {
    saving.value = false;
  }
}

async function saveAndSimulate() {
  const ok = await saveFile();
  if (ok) {
    await runSimulator();
  }
}

function splitCommaList(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

async function runSimulator() {
  simRunning.value = true;
  simError.value = '';
  try {
    const tags = splitCommaList(simTags.value);
    const filters = splitCommaList(simFilters.value);
    const useCustom =
      simOS.value.trim() !== '' || simMachine.value.trim() !== '' || tags.length > 0;
    checkReport.value = await apiClient.checkIgnore({
      os: simOS.value.trim() || undefined,
      machine: simMachine.value.trim() || undefined,
      tags: useCustom ? tags : undefined,
      use_custom: useCustom,
      include_all: simIncludeAll.value,
      filters: filters.length ? filters : undefined,
    });
  } catch (err) {
    if (err instanceof ApiError && err.code === 'ignore_parse_error') {
      errorLine.value = typeof err.line === 'number' ? err.line : null;
      errorDetail.value = err.detail || err.message;
    }
    simError.value = err instanceof Error ? err.message : String(err);
  } finally {
    simRunning.value = false;
  }
}

function resetSimulatorEnv() {
  simOS.value = '';
  simMachine.value = '';
  simTags.value = '';
  simFilters.value = '';
  simError.value = '';
  void runSimulator();
}

function actionBadgeVariant(action: string): 'ok' | 'info' | 'warn' {
  if (action === 'include') return 'ok';
  if (action === 'out_of_scope') return 'info';
  return 'warn';
}

function baseFileName(p: string): string {
  const parts = p.split(/[\\/]/);
  return parts[parts.length - 1] || p;
}

onMounted(async () => {
  await Promise.all([loadFile(false), loadEffectiveRules()]);
  await runSimulator();
});
</script>

<template>
  <div class="stack">
    <div class="row">
      <div>
        <h1>{{ t('ignore.title') }}</h1>
        <p class="muted">{{ t('ignore.subtitle') }}</p>
      </div>
    </div>

    <!-- Editor Card -->
    <section class="card stack">
      <div class="tabs-row">
        <div class="tabs">
          <button
            class="tab"
            :class="{ active: !activeLocal }"
            @click="requestTabSwitch(false)"
          >
            {{ t('ignore.tabRepo') }}
            <span v-if="!activeLocal && isDirty" class="dirty-dot" :title="t('ignore.unsaved')">•</span>
          </button>
          <button
            class="tab"
            :class="{ active: activeLocal }"
            @click="requestTabSwitch(true)"
          >
            {{ t('ignore.tabLocal') }}
            <span v-if="activeLocal && isDirty" class="dirty-dot" :title="t('ignore.unsaved')">•</span>
          </button>
        </div>
        <div class="spacer" />
        <StatusBadge
          :variant="fileExists ? 'ok' : 'info'"
          :label="fileExists ? t('ignore.exists') : t('ignore.missing')"
        />
        <StatusBadge v-if="isDirty" variant="warn" :label="t('ignore.unsaved')" />
      </div>

      <p v-if="filePath" class="mono muted" style="font-size: 12px">{{ filePath }}</p>

      <div v-if="loadingFile" class="empty-state">{{ t('status.loading') }}</div>

      <div v-else-if="!showEditor" class="empty-state stack-sm" style="align-items: center">
        <h3>
          {{
            t('ignore.emptyTitle', {
              scope: activeLocal ? t('ignore.scopeLocal') : t('ignore.scopeRepo'),
            })
          }}
        </h3>
        <p class="muted" style="max-width: 480px">{{ t('ignore.emptyBody') }}</p>
        <div class="row" style="margin-top: 8px">
          <button class="btn btn-primary" :disabled="saving" @click="createFromTemplate(false)">
            {{ t('ignore.createTemplate') }}
          </button>
          <button class="btn" :disabled="saving" @click="startBlank">
            {{ t('ignore.startBlank') }}
          </button>
        </div>
      </div>

      <template v-else>
        <!-- Quick snippet bar -->
        <div class="row" style="gap: 6px">
          <span class="muted" style="font-size: 12px; font-weight: 600">{{ t('ignore.snippetsLabel') }}</span>
          <button
            v-for="sn in SNIPPETS"
            :key="sn"
            type="button"
            class="btn btn-sm mono"
            @click="insertSnippet(sn)"
          >
            {{ sn }}
          </button>
        </div>

        <!-- Structured parse error banner -->
        <div v-if="saveError" class="banner banner-error">
          <div class="stack-sm" style="gap: 3px">
            <strong v-if="errorLine !== null">
              {{ t('ignore.errorAtLine', { line: errorLine, detail: errorDetail }) }}
            </strong>
            <span class="mono" style="font-size: 12px">{{ saveError }}</span>
          </div>
          <button
            v-if="errorLine !== null"
            class="btn btn-sm"
            @click="jumpToErrorLine"
          >
            {{ t('ignore.jumpToLine', { line: errorLine }) }}
          </button>
        </div>

        <!-- Line-numbered editor -->
        <div class="editor-shell">
          <div ref="gutterRef" class="editor-gutter" aria-hidden="true">
            <div
              v-for="num in lineNumbers"
              :key="num"
              class="gutter-line"
              :class="{ 'gutter-error': errorLine === num }"
            >
              {{ num }}
            </div>
          </div>
          <textarea
            ref="editorRef"
            v-model="content"
            class="editor-textarea"
            spellcheck="false"
            autocomplete="off"
            autocapitalize="off"
            @scroll="syncGutterScroll"
          />
        </div>

        <div class="row">
          <span class="muted" style="font-size: 12px">
            {{ t('ignore.lineCount', { n: lineCount }) }}
          </span>
          <div class="spacer" />
          <button
            class="btn"
            :disabled="saving || !isDirty"
            @click="discardChanges"
          >
            {{ t('ignore.discardBtn') }}
          </button>
          <button
            class="btn"
            :disabled="saving || !fileExists"
            @click="resetConfirmOpen = true"
          >
            {{ t('ignore.resetTemplateBtn') }}
          </button>
          <button
            class="btn"
            :disabled="saving"
            @click="saveFile"
          >
            {{ t('ignore.saveBtn') }}
          </button>
          <button
            class="btn btn-primary"
            :disabled="saving"
            @click="saveAndSimulate"
          >
            {{ t('ignore.saveAndSimulateBtn') }}
          </button>
        </div>
      </template>
    </section>

    <!-- Effective rules collapsible card -->
    <section v-if="showResult" class="card stack-sm">
      <div class="row">
        <div>
          <h2>{{ t('ignore.effectiveTitle') }}</h2>
          <p class="muted" style="font-size: 12.5px">
            {{
              t('ignore.effectiveSummary', {
                os: showResult.env.os,
                machine: showResult.env.machine,
                tags: showResult.env.tags?.length ? showResult.env.tags.join(', ') : t('ignore.noTags'),
                n: showResult.rules.length,
              })
            }}
          </p>
        </div>
        <div class="spacer" />
        <button class="btn btn-sm" @click="rulesExpanded = !rulesExpanded">
          {{ rulesExpanded ? t('ignore.hideRules') : t('ignore.showRules') }}
        </button>
      </div>

      <template v-if="rulesExpanded">
        <div v-if="!showResult.rules.length" class="empty-state" style="padding: 16px">
          {{ t('ignore.noRules') }}
        </div>
        <div v-else class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ t('ignore.colSource') }}</th>
                <th>{{ t('ignore.colLine') }}</th>
                <th>{{ t('ignore.colSection') }}</th>
                <th>{{ t('ignore.colSelector') }}</th>
                <th>{{ t('ignore.colKind') }}</th>
                <th>{{ t('ignore.colPattern') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(r, idx) in showResult.rules" :key="r.source + ':' + r.line + ':' + idx">
                <td class="mono muted">{{ r.is_local ? 'local' : 'repo' }}</td>
                <td class="mono">{{ r.line }}</td>
                <td><StatusBadge :variant="r.section === 'ignore' ? 'warn' : 'info'" :label="r.section" /></td>
                <td class="mono muted">{{ r.expr_raw || '—' }}</td>
                <td class="mono">{{ r.negated ? '!' : '' }}{{ r.kind }}</td>
                <td class="mono">{{ r.pattern }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </section>

    <!-- Simulator Card -->
    <section class="card stack">
      <div class="row">
        <h2>{{ t('ignore.simTitle') }}</h2>
      </div>

      <div v-if="isDirty" class="banner banner-warn">
        <span>{{ t('ignore.simUnsavedWarn') }}</span>
        <button class="btn btn-sm btn-primary" :disabled="saving" @click="saveAndSimulate">
          {{ t('ignore.saveAndSimulateBtn') }}
        </button>
      </div>

      <div class="sim-grid">
        <div class="field">
          <label>{{ t('ignore.simOS') }}</label>
          <select v-model="simOS" class="select">
            <option value="">{{ t('ignore.simOSCurrent') }}</option>
            <option value="linux">linux</option>
            <option value="windows">windows</option>
            <option value="darwin">darwin</option>
            <option value="freebsd">freebsd</option>
          </select>
        </div>
        <div class="field">
          <label>{{ t('ignore.simMachine') }}</label>
          <input v-model="simMachine" class="input" :placeholder="showResult?.env.machine" />
        </div>
        <div class="field">
          <label>{{ t('ignore.simTags') }}</label>
          <input v-model="simTags" class="input" placeholder="work,laptop" />
        </div>
        <div class="field">
          <label>{{ t('ignore.simFilters') }}</label>
          <input v-model="simFilters" class="input" placeholder="project,skill" />
        </div>
      </div>

      <div class="row">
        <label class="toggle">
          <input v-model="simIncludeAll" type="checkbox" />
          <span>{{ t('ignore.simIncludeAll') }}</span>
        </label>
        <div class="spacer" />
        <button class="btn" :disabled="simRunning" @click="resetSimulatorEnv">
          {{ t('ignore.simResetEnv') }}
        </button>
        <button class="btn btn-primary" :disabled="simRunning" @click="runSimulator">
          {{ simRunning ? t('status.loading') : t('ignore.simRun') }}
        </button>
      </div>

      <div v-if="simError" class="banner banner-error">{{ simError }}</div>

      <div v-if="checkReport && checkReport.stale_ignored_in_repo > 0" class="banner banner-warn">
        <span>{{ t('ignore.staleWarn', { n: checkReport.stale_ignored_in_repo }) }}</span>
        <button class="btn btn-sm" @click="emit('navigate', 'dashboard')">
          {{ t('ignore.openDashboard') }}
        </button>
      </div>

      <div v-if="checkReport">
        <div v-if="!checkReport.items.length" class="empty-state">
          {{ t('ignore.simEmpty') }}
        </div>
        <div v-else class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ t('ignore.colKind') }}</th>
                <th>{{ t('ignore.colItem') }}</th>
                <th>{{ t('ignore.colPresence') }}</th>
                <th>{{ t('ignore.colDecision') }}</th>
                <th>{{ t('ignore.colRule') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="it in checkReport.items" :key="it.kind + ':' + it.id">
                <td class="mono muted">{{ it.kind }}</td>
                <td>
                  <div>{{ it.name || it.id }}</div>
                  <div v-if="it.name && it.name !== it.id" class="mono muted" style="font-size: 11.5px">
                    {{ it.id.length > 16 ? it.id.slice(0, 12) + '…' : it.id }}
                  </div>
                </td>
                <td>
                  <div class="row" style="gap: 4px">
                    <StatusBadge v-if="it.in_local" variant="info" :label="t('ignore.presenceLocal')" />
                    <StatusBadge v-if="it.in_repo" variant="pretend" :label="t('ignore.presenceRepo')" />
                  </div>
                </td>
                <td>
                  <StatusBadge :variant="actionBadgeVariant(it.action)" :label="it.action" />
                </td>
                <td class="mono muted" style="font-size: 12px">
                  <template v-if="it.rule">
                    {{ baseFileName(it.rule.source) }}:{{ it.rule.line }} ({{ it.rule.raw }})
                  </template>
                  <template v-else>—</template>
                  <div v-if="it.inherited_from" style="font-size: 11.5px">
                    {{ t('ignore.inheritedFrom', { src: it.inherited_from }) }}
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <ConfirmDialog
      :open="resetConfirmOpen"
      :title="t('ignore.resetConfirmTitle')"
      :body="t('ignore.resetConfirmBody')"
      :danger="true"
      @confirm="createFromTemplate(true)"
      @cancel="resetConfirmOpen = false"
    />

    <ConfirmDialog
      :open="switchConfirmOpen"
      :title="t('ignore.switchTabConfirmTitle')"
      :body="t('ignore.switchTabConfirmBody')"
      :danger="true"
      @confirm="confirmTabSwitch"
      @cancel="switchConfirmOpen = false"
    />
  </div>
</template>

<style scoped>
.tabs-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  border-bottom: 1px solid var(--border);
  padding-bottom: 10px;
}
.tabs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.tab {
  border: none;
  background: transparent;
  color: var(--text-muted);
  font-size: 13px;
  font-weight: 600;
  padding: 6px 12px;
  border-radius: var(--radius-sm);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.tab:hover { background: var(--bg-muted); color: var(--text); }
.tab.active {
  background: var(--accent-soft);
  color: var(--accent);
}
.dirty-dot {
  color: var(--yellow);
  font-size: 16px;
  line-height: 1;
}
.editor-shell {
  display: grid;
  grid-template-columns: 48px 1fr;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  overflow: hidden;
  background: var(--bg-elevated);
  height: 320px;
}
.editor-gutter {
  background: var(--bg-muted);
  border-right: 1px solid var(--border);
  padding: 10px 0;
  font-family: var(--font-mono);
  font-size: 12.5px;
  line-height: 20px;
  text-align: right;
  color: var(--text-muted);
  overflow: hidden;
  user-select: none;
}
.gutter-line {
  padding: 0 8px 0 4px;
  height: 20px;
}
.gutter-error {
  background: var(--red-soft);
  color: var(--red);
  font-weight: 700;
}
.editor-textarea {
  border: none;
  outline: none;
  resize: none;
  width: 100%;
  height: 100%;
  padding: 10px 12px;
  background: var(--bg-elevated);
  color: var(--text);
  font-family: var(--font-mono);
  font-size: 12.5px;
  line-height: 20px;
  white-space: pre;
  overflow: auto;
  tab-size: 2;
}
.sim-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
  gap: 12px;
}
</style>
