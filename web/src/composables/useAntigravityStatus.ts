import { ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type { RunningProcessInfo } from '../lib/api/types';

const running = ref<RunningProcessInfo | null>(null);
let timer: number | null = null;
let activeIntervalMs = 4000;
let runningPoll = false;
let visibilityAttached = false;

export function useAntigravityStatus() {
  async function refresh() {
    try {
      const res = await apiClient.getAntigravityStatus();
      running.value = res.running ?? null;
    } catch {
      // Keep last known value if transient error occurs.
    }
  }

  function startTimer() {
    if (timer !== null) return;
    timer = window.setInterval(() => {
      void refresh();
    }, activeIntervalMs);
  }

  function stopTimer() {
    if (timer !== null) {
      window.clearInterval(timer);
      timer = null;
    }
  }

  function onVisibilityChange() {
    if (!runningPoll) return;
    if (document.visibilityState === 'hidden') {
      stopTimer();
    } else {
      void refresh();
      startTimer();
    }
  }

  function start(intervalMs = 4000) {
    activeIntervalMs = intervalMs;
    runningPoll = true;
    if (!visibilityAttached) {
      document.addEventListener('visibilitychange', onVisibilityChange);
      visibilityAttached = true;
    }
    if (document.visibilityState !== 'hidden') {
      void refresh();
      startTimer();
    }
  }

  function stop() {
    runningPoll = false;
    stopTimer();
    if (visibilityAttached) {
      document.removeEventListener('visibilitychange', onVisibilityChange);
      visibilityAttached = false;
    }
  }

  return {
    running,
    refresh,
    start,
    stop,
  };
}
