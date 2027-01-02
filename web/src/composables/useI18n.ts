import { computed, ref } from 'vue';
import en from '../lib/i18n/en';
import es from '../lib/i18n/es';
import type { Locale } from '../lib/api/types';

const locale = ref<Locale>('en');

const catalogs = { en, es } as const;

function lookup(obj: Record<string, unknown>, path: string): string | undefined {
  const parts = path.split('.');
  let cur: unknown = obj;
  for (const p of parts) {
    if (cur && typeof cur === 'object' && p in cur) {
      cur = (cur as Record<string, unknown>)[p];
    } else {
      return undefined;
    }
  }
  return typeof cur === 'string' ? cur : undefined;
}

export function useI18n() {
  const messages = computed(() => catalogs[locale.value] ?? en);

  function setLocale(next: Locale) {
    locale.value = next === 'es' ? 'es' : 'en';
    document.documentElement.lang = locale.value;
  }

  function t(key: string, params?: Record<string, string | number>): string {
    const raw =
      lookup(messages.value as unknown as Record<string, unknown>, key) ??
      lookup(en as unknown as Record<string, unknown>, key) ??
      key;
    if (!params) return raw;
    return raw.replace(/\{(\w+)\}/g, (_, k: string) =>
      k in params ? String(params[k]) : `{${k}}`
    );
  }

  return {
    locale,
    setLocale,
    t,
  };
}
