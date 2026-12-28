"use client";

import * as React from "react";

import Link from "next/link";

import { CoinsIcon, RefreshCwIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { modelCost, priceFor, priceRows } from "@/lib/model-prices";
import type { LLMContextShares, LLMContextSummary } from "@/lib/types";

// Approved periods. 0 means all time, which the endpoint reads as "no day filter".
const PERIODS = [7, 30, 90, 0];

// Tokens are counted in millions, so a plain number is unreadable. Keep one
// decimal and a short suffix.
function compact(n: number): string {
  if (!Number.isFinite(n)) return "0";
  const abs = Math.abs(n);
  if (abs >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`;
  if (abs >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (abs >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(Math.round(n));
}

// Money is small per task and large per month, so keep cents below 10 and
// whole dollars above.
function usd(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "$0";
  return n < 10 ? `$${n.toFixed(3)}` : `$${n.toFixed(2)}`;
}

function percent(x: number): string {
  if (!Number.isFinite(x) || x <= 0) return "0 %";
  return `${(x * 100).toFixed(1)} %`;
}

function periodLabel(days: number): string {
  switch (days) {
    case 7:
      return t("Last 7 days");
    case 30:
      return t("Last 30 days");
    case 90:
      return t("Last 90 days");
    default:
      return t("All time");
  }
}

// Sums the per-group section shares, weighted by each group's input tokens, so
// the card shows one prompt composition for the whole period.
function weightedShares(data: LLMContextSummary): LLMContextShares | null {
  let weight = 0;
  const acc: LLMContextShares = {
    system_static: 0,
    system_dynamic: 0,
    tools: 0,
    messages_user: 0,
    messages_assistant: 0,
    messages_other: 0,
    tool_result_subset: 0,
  };
  for (const g of data.by_worker_model) {
    const w = g.input_tokens_total;
    if (!(w > 0) || !g.shares) continue;
    weight += w;
    acc.system_static += g.shares.system_static * w;
    acc.system_dynamic += g.shares.system_dynamic * w;
    acc.tools += g.shares.tools * w;
    acc.messages_user += g.shares.messages_user * w;
    acc.messages_assistant += g.shares.messages_assistant * w;
    acc.messages_other += g.shares.messages_other * w;
    acc.tool_result_subset += g.shares.tool_result_subset * w;
  }
  if (weight <= 0) return null;
  for (const k of Object.keys(acc) as (keyof LLMContextShares)[]) acc[k] = acc[k] / weight;
  return acc;
}

// CostCard shows where the input tokens went, from the context telemetry every
// model call writes. It reports token counts only: the price belongs to the
// model provider, so ARES does not turn counts into money.
export function CostCard() {
  const [days, setDays] = React.useState(30);
  const [data, setData] = React.useState<LLMContextSummary | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const latestRequest = React.useRef(0);

  const refresh = React.useCallback(async (period: number) => {
    const request = ++latestRequest.current;
    setLoading(true);
    try {
      const next = await api.llmContextSummary(period, 8);
      if (request !== latestRequest.current) return;
      if (!next || !Array.isArray(next.by_worker_model)) throw new Error(t("Invalid network response."));
      setData(next);
      setError(null);
    } catch (e) {
      if (request !== latestRequest.current) return;
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (request === latestRequest.current) setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void refresh(days);
    return () => {
      latestRequest.current += 1;
    };
  }, [refresh, days]);

  const groups = data?.by_worker_model ?? [];
  const tasks = data?.top_tasks ?? [];
  // A model with no rate in the price table adds tokens but no cost, so the
  // card tracks them apart and says so instead of showing a wrong total.
  const totals = groups.reduce(
    (a, g) => {
      const price = priceFor(g.model);
      const cost = price ? modelCost(price, g.input_tokens_total, g.cache_read_total, g.output_tokens_total) : 0;
      return {
        calls: a.calls + g.calls,
        input: a.input + g.input_tokens_total,
        output: a.output + g.output_tokens_total,
        cached: a.cached + g.cache_read_total,
        cost: a.cost + cost,
        unpriced: a.unpriced + (price ? 0 : g.input_tokens_total),
      };
    },
    { calls: 0, input: 0, output: 0, cached: 0, cost: 0, unpriced: 0 },
  );
  const cacheRatio = totals.input > 0 ? totals.cached / totals.input : 0;
  const shares = data ? weightedShares(data) : null;
  const shareRows: [string, number][] = shares
    ? [
        [t("System (static)"), shares.system_static],
        [t("System (dynamic)"), shares.system_dynamic],
        [t("Tools"), shares.tools],
        [t("Messages (user)"), shares.messages_user],
        [t("Messages (assistant)"), shares.messages_assistant],
        [t("Messages (other)"), shares.messages_other],
      ]
    : [];

  return (
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <CoinsIcon className="size-4" />
          {t("LLM cost · context telemetry")}
        </CardTitle>
        <CardDescription>
          {t(
            "Where the input tokens go. Every model call records the size of its prompt, split by section, and the tokens the provider reported. Telemetry is on by default; set ARTEX_CONTEXT_TELEMETRY=0 to stop recording.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="text-muted-foreground text-xs">{t("Period")}</span>
            <Select value={String(days)} onValueChange={(v) => setDays(Number(v))}>
              <SelectTrigger className="h-8 w-40" aria-label={t("Period")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {PERIODS.map((p) => (
                  <SelectItem key={p} value={String(p)}>
                    {periodLabel(p)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Button variant="outline" size="sm" onClick={() => void refresh(days)} disabled={loading}>
            <RefreshCwIcon data-icon="inline-start" className={loading ? "animate-spin" : undefined} />
            {t("Refresh")}
          </Button>
        </div>

        {error !== null && (
          <p className="text-destructive text-xs" role="alert">
            {t("Failed to read the cost data: {error}", { error })}
          </p>
        )}

        {data !== null && !data.enabled && (
          <p className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-600 dark:text-amber-400">
            {t(
              "Telemetry is off: set ARTEX_CONTEXT_TELEMETRY=1 in .env and restart to record new calls. Rows already recorded stay visible.",
            )}
          </p>
        )}

        {data !== null && groups.length === 0 && !error && (
          <p className="text-muted-foreground text-xs">{t("No calls recorded in this period.")}</p>
        )}

        {groups.length > 0 && (
          <>
            <dl className="grid grid-cols-2 gap-3 sm:grid-cols-5">
              <div className="rounded-md border border-border/70 px-3 py-2">
                <dt className="text-muted-foreground text-xs">{t("Input tokens")}</dt>
                <dd className="font-mono text-sm">{compact(totals.input)}</dd>
              </div>
              <div className="rounded-md border border-border/70 px-3 py-2">
                <dt className="text-muted-foreground text-xs">{t("Output tokens")}</dt>
                <dd className="font-mono text-sm">{compact(totals.output)}</dd>
              </div>
              <div className="rounded-md border border-border/70 px-3 py-2">
                <dt className="text-muted-foreground text-xs">{t("Calls")}</dt>
                <dd className="font-mono text-sm">{totals.calls.toLocaleString()}</dd>
              </div>
              <div className="rounded-md border border-border/70 px-3 py-2">
                <dt className="text-muted-foreground text-xs">{t("Cache hit")}</dt>
                <dd className="font-mono text-sm">{percent(cacheRatio)}</dd>
              </div>
              <div className="rounded-md border border-border/70 px-3 py-2">
                <dt className="text-muted-foreground text-xs">{t("Estimated cost")}</dt>
                <dd className="font-mono text-sm">{usd(totals.cost)}</dd>
              </div>
            </dl>

            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="text-muted-foreground border-b text-left text-xs">
                    <th className="py-1.5 pr-3 font-normal">{t("Worker and model")}</th>
                    <th className="py-1.5 pr-3 text-right font-normal">{t("Calls")}</th>
                    <th className="py-1.5 pr-3 text-right font-normal">{t("Input tokens")}</th>
                    <th className="py-1.5 pr-3 text-right font-normal">{t("Share of input")}</th>
                    <th className="py-1.5 pr-3 text-right font-normal">{t("Cache hit")}</th>
                    <th className="py-1.5 pr-3 text-right font-normal">{t("Avg input per call")}</th>
                    <th className="py-1.5 text-right font-normal">{t("Cost")}</th>
                  </tr>
                </thead>
                <tbody>
                  {groups.map((g) => (
                    <tr key={`${g.worker}|${g.model}`} className="border-border/50 border-b last:border-0">
                      <td className="max-w-[16rem] truncate py-1.5 pr-3" title={`${g.worker} · ${g.model}`}>
                        <span className="text-muted-foreground">{g.worker}</span> · <span className="font-mono text-xs">{g.model}</span>
                      </td>
                      <td className="py-1.5 pr-3 text-right font-mono text-xs">{g.calls.toLocaleString()}</td>
                      <td className="py-1.5 pr-3 text-right font-mono text-xs">{compact(g.input_tokens_total)}</td>
                      <td className="py-1.5 pr-3 text-right font-mono text-xs">
                        {percent(totals.input > 0 ? g.input_tokens_total / totals.input : 0)}
                      </td>
                      <td className="py-1.5 pr-3 text-right font-mono text-xs">{percent(g.cache_read_ratio)}</td>
                      <td className="py-1.5 pr-3 text-right font-mono text-xs">
                        {compact(g.calls > 0 ? g.input_tokens_total / g.calls : 0)}
                      </td>
                      <td className="py-1.5 text-right font-mono text-xs">
                        {(() => {
                          const price = priceFor(g.model);
                          if (!price) return <span title={t("No rate for this model")}>—</span>;
                          return usd(modelCost(price, g.input_tokens_total, g.cache_read_total, g.output_tokens_total));
                        })()}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {shareRows.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <p className="text-xs font-medium">{t("Section shares (prompt size)")}</p>
                {shareRows.map(([label, value]) => (
                  <div key={label} className="flex items-center gap-2">
                    <span className="text-muted-foreground w-52 shrink-0 text-xs">{label}</span>
                    <div className="bg-muted h-2 flex-1 overflow-hidden rounded-full">
                      <div className="bg-primary h-full" style={{ width: `${Math.min(100, Math.max(0, value * 100))}%` }} />
                    </div>
                    <span className="w-16 text-right font-mono text-xs">{percent(value)}</span>
                  </div>
                ))}
              </div>
            )}

            {tasks.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <p className="text-xs font-medium">{t("Top tasks by input tokens")}</p>
                <ul className="flex flex-col gap-1">
                  {tasks.map((task) => (
                    <li key={task.task_id} className="flex items-center justify-between gap-2 text-sm">
                      <Link
                        href={`/function/tasks/detail?id=${encodeURIComponent(task.task_id)}`}
                        className="text-primary max-w-[12rem] truncate hover:underline"
                      >
                        {t("Task")} #{task.task_id}
                      </Link>
                      <span className="text-muted-foreground flex items-center gap-3 font-mono text-xs">
                        <span>{compact(task.input_tokens_total)}</span>
                        <span>{percent(task.cache_read_ratio)}</span>
                        <span>{task.calls.toLocaleString()}</span>
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </>
        )}

        <div className="flex flex-col gap-1.5 border-t pt-3">
          <p className="text-muted-foreground text-xs">
            {t(
              "The cost is an estimate: it uses the rates below, per 1M tokens in US dollars, as published by the model provider. Your invoice stays the source of truth, and a provider price change needs a code update.",
            )}
          </p>
          {totals.unpriced > 0 && (
            <p className="text-xs text-amber-600 dark:text-amber-400">
              {t("No rate for some models: {tokens} input tokens are left out of the total.", {
                tokens: compact(totals.unpriced),
              })}
            </p>
          )}
          <ul className="text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 font-mono text-[11px]">
            {priceRows().map((p) => (
              <li key={p.label}>
                {p.label}: ${p.input} / ${p.cached} / ${p.output}
              </li>
            ))}
          </ul>
        </div>
      </CardContent>
    </Card>
  );
}
