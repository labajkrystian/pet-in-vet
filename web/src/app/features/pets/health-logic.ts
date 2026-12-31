export type DueState = 'overdue' | 'soon' | 'ok' | 'none';

/** Days before the due date a vaccine counts as "due soon" (reminder lead time, BR-92). */
export const DUE_SOON_DAYS = 7;

export function todayIso(now = new Date()): string {
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return `${now.getFullYear()}-${m}-${d}`;
}

function dayNumber(iso: string): number {
  const [y, m, d] = iso.split('-').map(Number);
  return Date.UTC(y, m - 1, d) / 86_400_000;
}

export function dueState(nextDueOn: string | undefined, today: string): DueState {
  if (!nextDueOn) return 'none';
  const diff = dayNumber(nextDueOn) - dayNumber(today);
  if (diff < 0) return 'overdue';
  return diff <= DUE_SOON_DAYS ? 'soon' : 'ok';
}

export function formatKg(grams: number): string {
  return `${(grams / 1000).toFixed(grams % 100 === 0 ? 1 : 2)} kg`;
}

export interface ChartPoint {
  x: number;
  y: number;
  label: string;
}

export const CHART_W = 600;
export const CHART_H = 240;
const PAD = { l: 48, r: 16, t: 16, b: 32 };

/** Maps entries (any order) to SVG coordinates, oldest first. */
export function chartPoints(entries: { measuredOn: string; weightGrams: number }[]): ChartPoint[] {
  const sorted = [...entries].sort((a, b) => a.measuredOn.localeCompare(b.measuredOn));
  if (!sorted.length) return [];
  const xs = sorted.map((e) => dayNumber(e.measuredOn));
  const ys = sorted.map((e) => e.weightGrams);
  const minX = Math.min(...xs);
  const maxX = Math.max(...xs);
  let minY = Math.min(...ys);
  let maxY = Math.max(...ys);
  if (minY === maxY) {
    minY = Math.max(0, minY - 500);
    maxY += 500;
  }
  const w = CHART_W - PAD.l - PAD.r;
  const h = CHART_H - PAD.t - PAD.b;
  return sorted.map((e, i) => ({
    x: PAD.l + (maxX === minX ? w / 2 : ((xs[i] - minX) / (maxX - minX)) * w),
    y: PAD.t + h - ((ys[i] - minY) / (maxY - minY)) * h,
    label: `${e.measuredOn}: ${formatKg(e.weightGrams)}`,
  }));
}
