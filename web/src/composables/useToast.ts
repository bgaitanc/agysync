import { ref } from 'vue';

export interface ToastItem {
  id: number;
  kind: 'info' | 'ok' | 'warn' | 'error';
  message: string;
}

interface TimerState {
  timer: number | null;
  startedAt: number;
  remainingMs: number;
}

type AriaNotifyDocument = Document & {
  ariaNotify?: (message: string) => void;
};

const toasts = ref<ToastItem[]>([]);
const announcement = ref('');
const timers = new Map<number, TimerState>();
let nextId = 1;
let lastAnnouncement = '';

function notifyAT(message: string) {
  const doc = document as AriaNotifyDocument;
  if (typeof doc.ariaNotify === 'function') {
    doc.ariaNotify(message);
    return;
  }
  // Distinguish repeated identical messages so VoiceOver announces them.
  let next = message;
  if (next === lastAnnouncement) {
    next = `${next}\u00A0`;
  }
  lastAnnouncement = next;
  announcement.value = '';
  window.requestAnimationFrame(() => {
    announcement.value = next;
  });
}

function scheduleRemoval(id: number, durationMs: number) {
  const existing = timers.get(id);
  if (existing?.timer !== null && existing?.timer !== undefined) {
    window.clearTimeout(existing.timer);
  }
  const timer = window.setTimeout(() => {
    remove(id);
  }, durationMs);
  timers.set(id, {
    timer,
    startedAt: Date.now(),
    remainingMs: durationMs,
  });
}

function remove(id: number) {
  const state = timers.get(id);
  if (state?.timer !== null && state?.timer !== undefined) {
    window.clearTimeout(state.timer);
  }
  timers.delete(id);
  toasts.value = toasts.value.filter((item) => item.id !== id);
}

function pause(id: number) {
  const state = timers.get(id);
  if (!state || state.timer === null) return;
  window.clearTimeout(state.timer);
  const elapsed = Date.now() - state.startedAt;
  state.timer = null;
  state.remainingMs = Math.max(800, state.remainingMs - elapsed);
}

function resume(id: number) {
  const state = timers.get(id);
  if (!state || state.timer !== null) return;
  scheduleRemoval(id, state.remainingMs);
}

export function useToast() {
  function push(kind: ToastItem['kind'], message: string, durationMs = 4500) {
    const id = nextId++;
    toasts.value.push({ id, kind, message });
    notifyAT(message);
    scheduleRemoval(id, durationMs);
  }

  return {
    toasts,
    announcement,
    push,
    remove,
    pause,
    resume,
  };
}
