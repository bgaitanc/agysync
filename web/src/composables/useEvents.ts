import { ref } from 'vue';
import { apiClient } from '../lib/api/client';
import type {
  DoctorCheckItem,
  JobInfo,
  ProgressEvent,
  SSEEvent,
  WarningEvent,
} from '../lib/api/types';

type JobCompletionHandler = (ev: {
  job: JobInfo;
  result?: unknown;
  error?: string;
  hintCode?: string;
}) => void;

const activeJob = ref<JobInfo | null>(null);
const progress = ref<ProgressEvent | null>(null);
const warnings = ref<WarningEvent[]>([]);
const doctorItems = ref<DoctorCheckItem[]>([]);
const connected = ref(false);
const canceling = ref(false);

const listeners = new Set<JobCompletionHandler>();
let unsubscribe: (() => void) | null = null;

export function resetJobFeedback() {
  progress.value = null;
  warnings.value = [];
  canceling.value = false;
}

export function useEvents() {
  function ensureConnected() {
    if (unsubscribe) return;
    unsubscribe = apiClient.subscribeEvents((ev: SSEEvent) => {
      switch (ev.type) {
        case 'connected': {
          connected.value = true;
          const p = ev.payload as { active_job?: JobInfo | null } | undefined;
          activeJob.value = p?.active_job?.status === 'running' ? p.active_job : null;
          break;
        }
        case 'job_started': {
          const info = ev.payload as JobInfo;
          activeJob.value = info;
          progress.value = null;
          warnings.value = [];
          canceling.value = false;
          if (info.op === 'doctor') {
            doctorItems.value = [];
          }
          break;
        }
        case 'job_progress': {
          progress.value = ev.payload as ProgressEvent;
          break;
        }
        case 'job_warning': {
          warnings.value.push(ev.payload as WarningEvent);
          break;
        }
        case 'doctor_item': {
          doctorItems.value.push(ev.payload as DoctorCheckItem);
          break;
        }
        case 'job_completed': {
          const p = ev.payload as { job: JobInfo; result?: unknown };
          activeJob.value = null;
          canceling.value = false;
          for (const fn of listeners) {
            fn({ job: p.job, result: p.result });
          }
          break;
        }
        case 'job_canceled': {
          const p = ev.payload as { job: JobInfo };
          activeJob.value = null;
          canceling.value = false;
          for (const fn of listeners) {
            fn({ job: p.job });
          }
          break;
        }
        case 'job_failed': {
          const p = ev.payload as { job: JobInfo; error?: string; hint_code?: string };
          activeJob.value = null;
          canceling.value = false;
          for (const fn of listeners) {
            fn({ job: p.job, error: p.error, hintCode: p.hint_code });
          }
          break;
        }
      }
    });
  }

  function disconnect() {
    if (unsubscribe) {
      unsubscribe();
      unsubscribe = null;
    }
    connected.value = false;
  }

  function onJobDone(handler: JobCompletionHandler): () => void {
    listeners.add(handler);
    return () => listeners.delete(handler);
  }

  async function cancelActiveJob() {
    if (!activeJob.value) return;
    canceling.value = true;
    try {
      await apiClient.cancelJob(activeJob.value.id);
    } catch {
      canceling.value = false;
    }
  }

  return {
    activeJob,
    progress,
    warnings,
    doctorItems,
    connected,
    canceling,
    ensureConnected,
    disconnect,
    onJobDone,
    cancelActiveJob,
  };
}
