<script setup lang="ts">
defineProps<{
  variant: 'ok' | 'warn' | 'error' | 'info' | 'dup' | 'pretend' | 'running' | 'closed';
  label: string;
}>();
</script>

<template>
  <span class="badge" :class="`badge-${variant}`">{{ label }}</span>
</template>

<style scoped>
.badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 0.72rem;
  font-weight: 650;
  white-space: nowrap;
  letter-spacing: 0.01em;
}
.badge-ok, .badge-closed { background: var(--green-soft); color: var(--green); }
.badge-warn, .badge-dup, .badge-running { background: var(--yellow-soft); color: var(--yellow); }
.badge-error { background: var(--red-soft); color: var(--red); }
.badge-info { background: var(--cyan-soft); color: var(--cyan); }
.badge-pretend { background: var(--indigo-soft); color: var(--indigo); }
</style>
