export function handleTablistKeydown<T extends string>(
  event: KeyboardEvent,
  tabs: readonly T[],
  active: T,
  onSelect: (next: T) => void,
  focusTab?: (id: T) => void
): void {
  const idx = tabs.indexOf(active);
  if (idx === -1) return;
  let nextIdx = -1;
  switch (event.key) {
    case 'ArrowRight':
      nextIdx = (idx + 1) % tabs.length;
      break;
    case 'ArrowLeft':
      nextIdx = (idx - 1 + tabs.length) % tabs.length;
      break;
    case 'Home':
      nextIdx = 0;
      break;
    case 'End':
      nextIdx = tabs.length - 1;
      break;
    default:
      return;
  }
  event.preventDefault();
  const next = tabs[nextIdx];
  onSelect(next);
  if (focusTab) {
    focusTab(next);
  } else {
    const container = event.currentTarget as HTMLElement | null;
    const buttons = container?.querySelectorAll<HTMLButtonElement>('[role="tab"]');
    const btn = buttons?.[nextIdx];
    if (btn) {
      btn.focus();
      btn.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
  }
}
