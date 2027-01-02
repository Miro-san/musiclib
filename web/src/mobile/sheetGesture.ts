/**
 * Pure gesture arbitration rules for Mobile V5.3 bottom sheets.
 * Ensures downward pull-to-dismiss only engages when scrolled to top (or
 * dragging the top grabber handle), never steals horizontal swipes, and never
 * fights internal vertical scrolling.
 */

export const SHEET_PULL_START_THRESHOLD_PX = 6;
export const SHEET_DISMISS_DISTANCE_PX = 88;
export const SHEET_DISMISS_FLICK_DISTANCE_PX = 40;
export const SHEET_DISMISS_VELOCITY_PX_PER_MS = 0.45;
export const SHEET_MAX_DRAG_PX = 360;

export type SheetPullDecisionInput = {
  scrollTop: number;
  startedOnHandle: boolean;
  dx: number;
  dy: number;
};

export function shouldStartSheetPull(input: SheetPullDecisionInput): boolean {
  if (input.dy <= SHEET_PULL_START_THRESHOLD_PX) return false;
  if (!input.startedOnHandle && input.scrollTop > 0) return false;
  return input.dy > Math.abs(input.dx) * 1.2;
}

export function computeSheetPullOffset(dy: number): number {
  if (dy <= 0) return 0;
  return Math.min(SHEET_MAX_DRAG_PX, dy);
}

export function shouldDismissSheet(input: {
  dy: number;
  velocityPxPerMs: number;
}): boolean {
  if (input.dy >= SHEET_DISMISS_DISTANCE_PX) return true;
  if (
    input.dy >= SHEET_DISMISS_FLICK_DISTANCE_PX &&
    input.velocityPxPerMs >= SHEET_DISMISS_VELOCITY_PX_PER_MS
  ) {
    return true;
  }
  return false;
}
