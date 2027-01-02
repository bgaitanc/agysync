<script setup lang="ts">
import { useToast } from '../composables/useToast';

const { toasts, remove } = useToast();
</script>

<template>
  <div class="toast-stack" aria-live="polite">
    <div
      v-for="item in toasts"
      :key="item.id"
      class="toast"
      :class="`toast-${item.kind}`"
      @click="remove(item.id)"
    >
      {{ item.message }}
    </div>
  </div>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  right: 18px;
  bottom: 18px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 1200;
  max-width: 380px;
}
.toast {
  padding: 10px 14px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border);
  background: var(--bg-elevated);
  color: var(--text);
  box-shadow: var(--shadow-lg);
  font-size: 13px;
  cursor: pointer;
}
.toast-ok { border-left: 4px solid var(--green); }
.toast-warn { border-left: 4px solid var(--yellow); }
.toast-error { border-left: 4px solid var(--red); }
.toast-info { border-left: 4px solid var(--cyan); }
</style>
