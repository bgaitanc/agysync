<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import { useToast } from '../composables/useToast';
import { useI18n } from '../composables/useI18n';

const { toasts, announcement, remove, pause, resume } = useToast();
const { t } = useI18n();
const stackRef = ref<HTMLElement | null>(null);
const supportsAriaNotify = computed(() => typeof document !== 'undefined' && 'ariaNotify' in document);

watch(
  () => toasts.value.length,
  async (len) => {
    await nextTick();
    const el = stackRef.value;
    if (!el || !('showPopover' in el)) return;
    try {
      if (len > 0 && !el.matches(':popover-open')) {
        el.showPopover();
      } else if (len === 0 && el.matches(':popover-open')) {
        el.hidePopover();
      }
    } catch {
      // Fallback gracefully on older WebViews.
    }
  },
  { immediate: true }
);
</script>

<template>
  <div
    v-if="!supportsAriaNotify"
    class="visually-hidden"
    aria-live="polite"
    aria-atomic="true"
  >
    {{ announcement }}
  </div>

  <div
    ref="stackRef"
    popover="manual"
    class="toast-stack"
    role="region"
    :aria-label="t('status.notifications')"
  >
    <div
      v-for="item in toasts"
      :key="item.id"
      class="toast"
      :class="`toast-${item.kind}`"
      @mouseenter="pause(item.id)"
      @mouseleave="resume(item.id)"
      @focusin="pause(item.id)"
      @focusout="resume(item.id)"
    >
      <span class="toast-msg">{{ item.message }}</span>
      <button
        type="button"
        class="btn btn-ghost btn-sm icon-btn toast-close"
        :aria-label="t('status.dismissNotification')"
        @click="remove(item.id)"
      >
        <span aria-hidden="true">✕</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  inset: auto 18px 18px auto;
  margin: 0;
  padding: 0;
  border: none;
  background: transparent;
  overflow: visible;
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 1200;
  max-width: min(380px, calc(100vw - 36px));
}

.toast-stack[popover]:not(:popover-open) {
  display: none;
}

.toast {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 10px 10px 14px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border);
  background: var(--bg-elevated);
  color: var(--text);
  box-shadow: var(--shadow-lg);
  font-size: 0.8125rem;
}

.toast-msg {
  flex: 1;
  min-width: 0;
  overflow-wrap: break-word;
}

.toast-close {
  flex: none;
  color: var(--text-muted);
}

.toast-ok { border-left: 4px solid var(--green); }
.toast-warn { border-left: 4px solid var(--yellow); }
.toast-error { border-left: 4px solid var(--red); }
.toast-info { border-left: 4px solid var(--cyan); }

@media (prefers-reduced-motion: no-preference) {
  .toast-stack[popover] {
    opacity: 0;
    transition: opacity 0.16s ease, display 0.16s, overlay 0.16s;
    transition-behavior: allow-discrete;
  }
  .toast-stack[popover]:popover-open {
    opacity: 1;
  }
  @starting-style {
    .toast-stack[popover]:popover-open {
      opacity: 0;
    }
  }
}

@media (forced-colors: active) {
  .toast {
    border: 1px solid CanvasText;
  }
}
</style>
