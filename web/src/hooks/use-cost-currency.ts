"use client";

import * as React from "react";

import { api } from "@/lib/api";
import type { CostCurrency } from "@/lib/format";

// useCostCurrency loads the operator's chosen display currency from /api/settings
// (USD by default: LLM providers bill in USD).
export function useCostCurrency(): CostCurrency {
  const [currency, setCurrency] = React.useState<CostCurrency>("USD");
  React.useEffect(() => {
    let alive = true;
    api
      .settings()
      .then((s) => {
        if (alive && (s.cost_currency === "USD" || s.cost_currency === "EUR" || s.cost_currency === "CNY")) {
          setCurrency(s.cost_currency);
        }
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, []);
  return currency;
}
