import { computed, ref } from 'vue';

export type ThemePreference = 'system' | 'light' | 'dark';
export type ResolvedTheme = 'light' | 'dark';

const STORAGE_KEY = 'color-scheme';
const LEGACY_KEY = 'agysync-theme';

const preference = ref<ThemePreference>('system');
const systemDark = ref<boolean>(false);

let mediaQuery: MediaQueryList | null = null;
let listenersAttached = false;

const resolvedTheme = computed<ResolvedTheme>(() => {
  if (preference.value === 'light' || preference.value === 'dark') {
    return preference.value;
  }
  return systemDark.value ? 'dark' : 'light';
});

function readStoredPreference(): ThemePreference {
  try {
    const val = window.localStorage.getItem(STORAGE_KEY);
    if (val === 'light' || val === 'dark') return val;
    const legacy = window.localStorage.getItem(LEGACY_KEY);
    if (legacy === 'light' || legacy === 'dark') {
      window.localStorage.setItem(STORAGE_KEY, legacy);
      window.localStorage.removeItem(LEGACY_KEY);
      return legacy;
    }
  } catch {
    // Ignore storage restrictions.
  }
  return 'system';
}

function applyMeta(pref: ThemePreference) {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
  if (!meta) return;
  meta.content = pref === 'system' ? 'light dark' : pref;
}

function setPreference(next: ThemePreference) {
  preference.value = next;
  applyMeta(next);
  try {
    if (next === 'system') {
      window.localStorage.removeItem(STORAGE_KEY);
    } else {
      window.localStorage.setItem(STORAGE_KEY, next);
    }
  } catch {
    // Ignore storage restrictions.
  }
}

function toggleTheme() {
  const target: ResolvedTheme = resolvedTheme.value === 'dark' ? 'light' : 'dark';
  const currentSystem: ResolvedTheme = systemDark.value ? 'dark' : 'light';
  if (target === currentSystem) {
    setPreference('system');
  } else {
    setPreference(target);
  }
}

function onMediaChange(e: MediaQueryListEvent) {
  systemDark.value = e.matches;
}

function onStorageChange(e: StorageEvent) {
  if (e.key !== STORAGE_KEY && e.key !== null) return;
  const next: ThemePreference =
    e.newValue === 'light' || e.newValue === 'dark' ? e.newValue : 'system';
  preference.value = next;
  applyMeta(next);
}

function initTheme(): () => void {
  mediaQuery = window.matchMedia?.('(prefers-color-scheme: dark)') ?? null;
  systemDark.value = mediaQuery?.matches ?? false;
  preference.value = readStoredPreference();
  applyMeta(preference.value);

  if (!listenersAttached) {
    mediaQuery?.addEventListener('change', onMediaChange);
    window.addEventListener('storage', onStorageChange);
    listenersAttached = true;
  }

  return () => {
    if (listenersAttached) {
      mediaQuery?.removeEventListener('change', onMediaChange);
      window.removeEventListener('storage', onStorageChange);
      listenersAttached = false;
    }
  };
}

export function useTheme() {
  return {
    preference,
    systemDark,
    resolvedTheme,
    setPreference,
    toggleTheme,
    initTheme,
  };
}
