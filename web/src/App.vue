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
import SettingsView from './views/SettingsView.vue';
import DoctorView from './views/DoctorView.vue';
import BackupsView from './views/BackupsView.vue';
import ProjectsView from './views/ProjectsView.vue';

const { setLocale } = useI18n();
const { ensureConnected, disconnect } = useEvents();
const { running, start: startAgyPoll, stop: stopAgyPoll } = useAntigravityStatus();

const currentView = ref<ViewName>('dashboard');
const version = ref('dev');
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

function handleInitialized() {
  configExists.value = true;
  currentView.value = 'dashboard';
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

  const hash = window.location.hash.replace('#', '') as ViewName;
  if (['dashboard', 'settings', 'doctor', 'backups', 'projects'].includes(hash)) {
    currentView.value = hash;
  }

  try {
    const meta = await apiClient.getMeta();
    version.value = meta.version;
    configExists.value = meta.config_exists;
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
    <BackupsView
      v-else-if="currentView === 'backups'"
      :running="running"
    />
    <DoctorView
      v-else-if="currentView === 'doctor'"
      @navigate="navigate"
    />
    <SettingsView
      v-else-if="currentView === 'settings'"
    />
  </AppShell>

  <ProgressModal />
  <ToastContainer />
</template>
