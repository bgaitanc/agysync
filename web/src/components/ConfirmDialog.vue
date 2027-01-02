<script setup lang="ts">
import { nextTick, onUnmounted, ref, useId, watch } from 'vue';
import { useI18n } from '../composables/useI18n';
import { attachDialogLightDismiss } from '../composables/useDialogLightDismiss';

const props = defineProps<{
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
const titleId = useId();
const dialogRef = ref<HTMLDialogElement | null>(null);
let detachDismiss: (() => void) | null = null;
let closingFromProp = false;

function handleNativeClose() {
  const el = dialogRef.value;
  if (el) el.returnValue = '';
  if (!closingFromProp && props.open) {
    emit('cancel');
  }
  closingFromProp = false;
}

watch(
  () => props.open,
  async (isOpen) => {
    await nextTick();
    const el = dialogRef.value;
    if (!el) return;
    if (isOpen) {
      if (!el.open) {
        el.showModal();
      }
      if (!detachDismiss) {
        detachDismiss = attachDialogLightDismiss(el, () => emit('cancel'));
      }
    } else if (el.open) {
      closingFromProp = true;
      el.close();
    }
  },
  { immediate: true }
);

onUnmounted(() => {
  detachDismiss?.();
  detachDismiss = null;
});
</script>

<template>
  <dialog
    ref="dialogRef"
    class="dialog"
    closedby="any"
    :aria-labelledby="titleId"
    @close="handleNativeClose"
  >
    <div class="dialog-header">
      <h1 :id="titleId" class="dialog-title">{{ title }}</h1>
      <button
        type="button"
        class="btn btn-ghost btn-sm icon-btn"
        :aria-label="t('status.close')"
        @click="emit('cancel')"
      >
        <span aria-hidden="true">✕</span>
      </button>
    </div>
    <div class="dialog-body">
      <p>{{ body }}</p>
      <slot />
    </div>
    <div class="dialog-footer">
      <button
        type="button"
        class="btn"
        :autofocus="danger || undefined"
        @click="emit('cancel')"
      >
        {{ t('status.cancel') }}
      </button>
      <button
        type="button"
        class="btn"
        :class="danger ? 'btn-danger' : 'btn-primary'"
        :autofocus="!danger || undefined"
        @click="emit('confirm')"
      >
        {{ confirmLabel || t('status.confirm') }}
      </button>
    </div>
  </dialog>
</template>
