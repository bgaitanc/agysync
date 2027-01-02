<script setup lang="ts">
import { computed } from 'vue';
import type { Locale, RunningProcessInfo, ViewName } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import StatusBadge from './StatusBadge.vue';

const props = defineProps<{
  currentView: ViewName;
  version: string;
  running: RunningProcessInfo | null;
  darkMode: boolean;
  configExists: boolean;
}>();

const emit = defineEmits<{
  navigate: [view: ViewName];
  toggleTheme: [];
  changeLocale: [loc: Locale];
}>();

const { t, locale } = useI18n();

const navItems = computed<Array<{ id: ViewName; label: string; icon: string }>>(() => [
  { id: 'dashboard', label: t('nav.dashboard'), icon: '⇄' },
  { id: 'projects', label: t('nav.projects'), icon: '▤' },
  { id: 'backups', label: t('nav.backups'), icon: '⟲' },
  { id: 'doctor', label: t('nav.doctor'), icon: '✓' },
  { id: 'settings', label: t('nav.settings'), icon: '⚙' },
]);

const agyLabel = computed(() => {
  if (!props.running) return t('status.agyClosed');
  if (props.running.reason_kind === 'port') {
    return t('status.agyRunningPort', { port: props.running.http_port });
  }
  return t('status.agyRunning', { pid: props.running.pid });
});
</script>

<template>
  <div class="shell">
    <aside class="sidebar">
      <div class="brand">
        <div class="brand-mark">A</div>
        <div>
          <div class="brand-title">{{ t('appName') }}</div>
          <div class="brand-sub">{{ t('appSubtitle') }}</div>
        </div>
      </div>

      <nav v-if="configExists" class="nav">
        <button
          v-for="item in navItems"
          :key="item.id"
          class="nav-item"
          :class="{ active: currentView === item.id }"
          @click="emit('navigate', item.id)"
        >
          <span class="nav-icon">{{ item.icon }}</span>
          <span>{{ item.label }}</span>
        </button>
      </nav>

      <div class="sidebar-footer">
        <div class="version mono">{{ version }}</div>
        <div class="row" style="gap: 6px">
          <button
            class="btn btn-sm"
            :class="{ 'btn-primary': locale === 'en' }"
            @click="emit('changeLocale', 'en')"
          >
            EN
          </button>
          <button
            class="btn btn-sm"
            :class="{ 'btn-primary': locale === 'es' }"
            @click="emit('changeLocale', 'es')"
          >
            ES
          </button>
          <button class="btn btn-sm" @click="emit('toggleTheme')">
            {{ darkMode ? t('status.themeLight') : t('status.themeDark') }}
          </button>
        </div>
      </div>
    </aside>

    <div class="main">
      <header class="topbar">
        <div class="spacer" />
        <StatusBadge
          :variant="running ? 'running' : 'closed'"
          :label="agyLabel"
        />
      </header>
      <main class="content">
        <slot />
      </main>
    </div>
  </div>
</template>

<style scoped>
.shell {
  display: grid;
  grid-template-columns: 232px 1fr;
  min-height: 100vh;
}
.sidebar {
  background: var(--bg-elevated);
  border-right: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  padding: 16px 12px;
  gap: 18px;
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 2px 6px;
}
.brand-mark {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  background: var(--accent);
  color: #ffffff;
  font-weight: 800;
  font-size: 18px;
  display: flex;
  align-items: center;
  justify-content: center;
}
[data-theme="dark"] .brand-mark { color: #0b1615; }
.brand-title { font-weight: 750; font-size: 15px; line-height: 1.1; }
.brand-sub { font-size: 11.5px; color: var(--text-muted); }
.nav {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border-radius: var(--radius-sm);
  border: none;
  background: transparent;
  color: var(--text);
  cursor: pointer;
  font-size: 13.5px;
  font-weight: 500;
  text-align: left;
  transition: background 0.12s;
}
.nav-item:hover { background: var(--bg-muted); }
.nav-item.active {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 650;
}
.nav-icon { width: 18px; text-align: center; font-size: 15px; }
.sidebar-footer {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 10px 6px 2px;
  border-top: 1px solid var(--border);
}
.version { font-size: 11.5px; color: var(--text-muted); }
.main {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.topbar {
  height: 52px;
  padding: 0 22px;
  display: flex;
  align-items: center;
  border-bottom: 1px solid var(--border);
  background: var(--bg-elevated);
}
.content {
  padding: 22px;
  max-width: 1160px;
  width: 100%;
  margin: 0 auto;
}
@media (max-width: 780px) {
  .shell { grid-template-columns: 1fr; }
  .sidebar { border-right: none; border-bottom: 1px solid var(--border); }
  .nav { flex-direction: row; flex-wrap: wrap; }
}
</style>
