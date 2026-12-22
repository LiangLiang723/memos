// Reserve the last slot for the menu only when some actions would overflow.
export function visibleToolbarCount(total: number, available: number, button: number, gap: number): number {
  if (button <= 0 || available <= 0) return 0;
  const slots = Math.floor((available + gap) / (button + gap));
  return slots >= total ? total : Math.max(0, slots - 1);
}
