// Shared display formatters (sizes, token counts, durations, timestamps), so every
// page renders the same value the same way.

import { intlLocale } from "@/i18n";

const BYTE_UNITS = ["B", "KB", "MB", "GB"] as const;

/** Human file size: 512 B, 1.5 KB, 3.2 MB, 2.0 GB. Missing or non-positive sizes render as `empty` (default "0 B"). */
export function formatBytes(bytes: number | null | undefined, { empty = "0 B" }: { empty?: string } = {}): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes <= 0) return empty;
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < BYTE_UNITS.length - 1) {
    value /= 1024;
    unit++;
  }
  return unit === 0 ? `${value} B` : `${value.toFixed(1)} ${BYTE_UNITS[unit]}`;
}

/** Compact token count: 950, 1.2k, 25k, 123.5k, 12.5M (one decimal, a trailing ".0" dropped). */
export function formatTokens(n: number): string {
  const oneDecimal = (v: number) => v.toFixed(1).replace(/\.0$/, "");
  // From 999,950 the "k" value would round up to "1000k", so switch to "M" there.
  if (n >= 999_950) return `${oneDecimal(n / 1_000_000)}M`;
  if (n >= 1000) return `${oneDecimal(n / 1000)}k`;
  return String(n);
}

export type CostCurrency = "USD" | "EUR" | "CNY";

const COST_SYMBOLS: Record<CostCurrency, string> = { USD: "$", EUR: "€", CNY: "¥" };

// Reference FX rates from the USD base (1 USD = X EUR / X CNY). Updated from
// /api/settings by useCostCurrency; costs are stored in USD (profile prices must
// be entered in USD) and converted here for display.
let FX_USD_EUR = 0.92;
let FX_USD_CNY = 7.2;

export function setFxRates(usdEur: number, usdCny: number) {
  if (Number.isFinite(usdEur) && usdEur > 0) FX_USD_EUR = usdEur;
  if (Number.isFinite(usdCny) && usdCny > 0) FX_USD_CNY = usdCny;
}

/** Cost in the selected currency, e.g. $4.75, €4.37, ¥34.20. Input is USD. */
export function formatCost(
  value: number | null | undefined,
  currency: CostCurrency = "USD",
  { empty = "—" }: { empty?: string } = {},
): string {
  if (value == null || !Number.isFinite(value)) return empty;
  const symbol = COST_SYMBOLS[currency] ?? "$";
  const converted = currency === "EUR" ? value * FX_USD_EUR : currency === "CNY" ? value * FX_USD_CNY : value;
  if (converted !== 0 && Math.abs(converted) < 0.01) return `${symbol}${converted.toFixed(4)}`;
  return `${symbol}${converted.toFixed(2)}`;
}

/** Cost in EUR (kept for existing call sites). */
export function formatCostEur(value: number | null | undefined, { empty = "—" }: { empty?: string } = {}): string {
  return formatCost(value, "EUR", { empty });
}

/** Elapsed time from milliseconds: 42s, 3m05s, 2h07m. */
export function formatDurationMs(ms: number): string {
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m${String(s % 60).padStart(2, "0")}s`;
  const h = Math.floor(m / 60);
  return `${h}h${String(m % 60).padStart(2, "0")}m`;
}

/** Run duration from seconds: 42s, 3m05s, 2h07m, 1d 3h. */
export function formatDurationSeconds(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return "—";
  const total = Math.floor(sec);
  const d = Math.floor(total / 86400);
  const h = Math.floor((total % 86400) / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${String(m).padStart(2, "0")}m`;
  if (m > 0) return `${m}m ${String(s).padStart(2, "0")}s`;
  return `${s}s`;
}

/**
 * Task run duration in seconds. Uses first_run_at when the task really started
 * (not created_at), now while running, completed_at when finished, else the
 * last activity. 0 when it never ran.
 */
export function taskDurationSeconds(
  task: {
    created_unix?: number;
    first_run_unix?: number;
    completed_unix?: number;
    last_activity_unix?: number;
    downtime_seconds?: number;
    status?: string;
  },
  nowSec: number,
): number {
  const start = task.first_run_unix && task.first_run_unix > 0 ? task.first_run_unix : (task.created_unix ?? 0);
  if (!start) return 0;
  const end =
    task.status === "running"
      ? nowSec
      : task.completed_unix && task.completed_unix > 0
        ? task.completed_unix
        : (task.last_activity_unix ?? 0);
  const span = Math.max(0, end - start);
  // Backend downtime is excluded for running and terminal tasks; paused tasks
  // already stop at their last activity so they must not double-subtract it.
  const subtract = task.status === "running" || task.status === "done" || task.status === "failed" || task.status === "timeout";
  return subtract ? Math.max(0, span - (task.downtime_seconds ?? 0)) : span;
}

/**
 * Short local timestamp: "11-26 14:03:22" (month-day hour:minute:second in the UI locale).
 * `seconds: false` drops the seconds, `year: true` prefixes a 2-digit year, and a
 * missing value renders as `empty`.
 */
export function formatShortDateTime(
  value: string | number | null | undefined,
  { seconds = true, year = false, empty = "" }: { seconds?: boolean; year?: boolean; empty?: string } = {},
): string {
  if (value == null || value === "") return empty;
  return new Date(value).toLocaleString(intlLocale, {
    ...(year ? { year: "2-digit" as const } : {}),
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    ...(seconds ? { second: "2-digit" as const } : {}),
  });
}
