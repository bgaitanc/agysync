import { ref } from 'vue';

export interface ToastItem {
  id: number;
  kind: 'info' | 'ok' | 'warn' | 'error';
  message: string;
}

const toasts = ref<ToastItem[]>([]);
let nextId = 1;

export function useToast() {
  function push(kind: ToastItem['kind'], message: string, durationMs = 4500) {
    const id = nextId++;
    toasts.value.push({ id, kind, message });
    window.setTimeout(() => {
      remove(id);
    }, durationMs);
  }

  function remove(id: number) {
    toasts.value = toasts.value.filter((item) => item.id !== id);
  }

  return {
    toasts,
    push,
    remove,
  };
}
