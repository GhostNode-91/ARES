"use client";

import * as React from "react";

import { api } from "@/lib/api";
import { type CostCurrency, setFxRates } from "@/lib/format";

// useCostCurrency loads the display currency and FX rates from /api/settings
// (USD base; costs are stored in USD and converted for display).
export function useCostCurrency(): CostCurrency {
  const [currency, setCurrency] = React.useState<CostCurrency>("USD");
  const [, setTick] = React.useState(0);
  React.useEffect(() => {
    let alive = true;
    api
      .settings()
      .then((s) => {
        if (!alive) return;
        setFxRates(s.fx_usd_eur ?? 0.92, s.fx_usd_cny ?? 7.2);
        if (s.cost_currency === "USD" || s.cost_currency === "EUR" || s.cost_currency === "CNY") {
          setCurrency(s.cost_currency);
        }
        setTick((t) => t + 1);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, []);
  return currency;
}
