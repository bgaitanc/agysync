<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue';
import { apiClient } from './lib/api/client';
import type { Locale, ViewName } from './lib/api/types';
import { useI18n } from './composables/useI18n';
import { useEvents } from './composables/useEvents';
import { useAntigravityStatus } from './composables/useAntigravityStatus';
import AppShell from './components/AppShell.vue';
import ProgressModal from './components/ProgressModal.vue';
import ToastContainer from './components/ToastContainer.vue';
import InitWizard from './views/InitWizard.vue';
import DashboardView from './views/DashboardView.vue';
import ProjectsView from './views/ProjectsView.vue';
import ExportView from './views/ExportView.vue';
import IgnoreView from './views/IgnoreView.vue';
import BackupsView from './views/BackupsView.vue';
import DoctorView from './views/DoctorView.vue';
import SettingsView from './views/SettingsView.vue';
import HelpView from './views/HelpView.vue';

const VALID_VIEWS: ViewName[] = [
  'dashboard',
  'projects',
  'export',
  'ignore',
  'backups',
  'doctor',
  'settings',
  'help',
];

const { setLocale } = useI18n();
const { ensureConnected, disconnect } = useEvents();
const { running, start: startAgyPoll, stop: stopAgyPoll } = useAntigravityStatus();

const currentView = ref<ViewName>('dashboard');
const version = ref('dev');
const goos = ref('');
const goarch = ref('');
const configPath = ref('');
const configExists = ref(true);
const ready = ref(false);
const darkMode = ref(false);

function applyTheme(dark: boolean) {
  darkMode.value = dark;
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  try {
    window.localStorage.setItem('agysync-theme', dark ? 'dark' : 'light');
  } catch {
    // Ignore storage restriction.
  }
}

function toggleTheme() {
  applyTheme(!darkMode.value);
}

function changeLocale(loc: Locale) {
  setLocale(loc);
}

function navigate(view: ViewName) {
  currentView.value = view;
  window.location.hash = view;
}

function syncViewFromHash() {
  const hash = window.location.hash.replace('#', '') as ViewName;
  if (VALID_VIEWS.includes(hash)) {
    currentView.value = hash;
  }
}

async function refreshMeta() {
  const meta = await apiClient.getMeta();
  version.value = meta.version;
  goos.value = meta.goos;
  goarch.value = meta.goarch;
  configPath.value = meta.config_path;
  configExists.value = meta.config_exists;
  return meta;
}

async function handleInitialized() {
  try {
    await refreshMeta();
  } catch {
    configExists.value = true;
  }
  currentView.value = 'dashboard';
  window.location.hash = 'dashboard';
  startAgyPoll();
}

onMounted(async () => {
  const saved = (() => {
    try {
      return window.localStorage.getItem('agysync-theme');
    } catch {
      return null;
    }
  })();
  if (saved === 'dark' || saved === 'light') {
    applyTheme(saved === 'dark');
  } else {
    applyTheme(window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false);
  }

  syncViewFromHash();
  window.addEventListener('hashchange', syncViewFromHash);

  try {
    const meta = await refreshMeta();
    setLocale(meta.locale === 'es' ? 'es' : 'en');
  } finally {
    ready.value = true;
  }

  ensureConnected();
  if (configExists.value) {
    startAgyPoll();
  }
});

onUnmounted(() => {
  window.removeEventListener('hashchange', syncViewFromHash);
  disconnect();
  stopAgyPoll();
});
</script>

<template>
  <AppShell
    :current-view="currentView"
    :version="version"
    :running="running"
    :dark-mode="darkMode"
    :config-exists="configExists"
    @navigate="navigate"
    @toggle-theme="toggleTheme"
    @change-locale="changeLocale"
  >
    <div v-if="!ready" class="empty-state">…</div>
    <HelpView
      v-else-if="currentView === 'help'"
      :version="version"
      :goos="goos"
      :goarch="goarch"
      :config-path="configPath"
      :config-exists="configExists"
    />
    <InitWizard v-else-if="!configExists" @initialized="handleInitialized" />
    <DashboardView
      v-else-if="currentView === 'dashboard'"
      :running="running"
      @navigate="navigate"
    />
    <ProjectsView
      v-else-if="currentView === 'projects'"
      :running="running"
    />
    <ExportView v-else-if="currentView === 'export'" />
    <IgnoreView
      v-else-if="currentView === 'ignore'"
      @navigate="navigate"
    />
    <BackupsView
      v-else-if="currentView === 'backups'"
      :running="running"
    />
    <DoctorView
      v-else-if="currentView === 'doctor'"
      @navigate="navigate"
    />
    <SettingsView v-else-if="currentView === 'settings'" />
  </AppShell>

  <ProgressModal />
  <ToastContainer />
</template>
