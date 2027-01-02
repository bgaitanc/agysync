import { ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type { RunningProcessInfo } from '../lib/api/types';

const running = ref<RunningProcessInfo | null>(null);
let timer: number | null = null;

export function useAntigravityStatus() {
  async function refresh() {
    try {
      const res = await apiClient.getAntigravityStatus();
      running.value = res.running ?? null;
    } catch {
      // Keep last known value if transient error occurs.
    }
  }

  function start(intervalMs = 4000) {
    if (timer !== null) return;
    void refresh();
    timer = window.setInterval(() => {
      void refresh();
    }, intervalMs);
  }

  function stop() {
    if (timer !== null) {
      window.clearInterval(timer);
      timer = null;
    }
  }

  return {
    running,
    refresh,
    start,
    stop,
  };
}
