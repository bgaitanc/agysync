<script setup lang="ts">
import { useI18n } from '../composables/useI18n';

defineProps<{
  open: boolean;
  title: string;
  body: string;
  confirmLabel?: string;
  danger?: boolean;
}>();

const emit = defineEmits<{
  confirm: [];
  cancel: [];
}>();

const { t } = useI18n();
</script>

<template>
  <div v-if="open" class="modal-backdrop" @click.self="emit('cancel')">
    <div class="modal" role="dialog" aria-modal="true">
      <div class="modal-header">
        <h2>{{ title }}</h2>
        <button class="btn btn-ghost btn-sm" @click="emit('cancel')">✕</button>
      </div>
      <div class="modal-body">
        <p>{{ body }}</p>
        <slot />
      </div>
      <div class="modal-footer">
        <button class="btn" @click="emit('cancel')">{{ t('status.cancel') }}</button>
        <button
          class="btn"
          :class="danger ? 'btn-danger' : 'btn-primary'"
          @click="emit('confirm')"
        >
          {{ confirmLabel || t('status.confirm') }}
        </button>
      </div>
    </div>
  </div>
</template>
