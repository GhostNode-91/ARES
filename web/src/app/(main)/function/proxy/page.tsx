"use client";

import * as React from "react";

import { ShieldAlertIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";

type EgressMode = "allow_all" | "scope_only" | "deny_all";

const MODES: { value: EgressMode; title: string; description: string }[] = [
  {
    value: "allow_all",
    title: "Allow all (public)",
    description:
      "Every public host and IP is reachable without adding it to the task scope. Private, loopback, link-local and metadata addresses stay blocked.",
  },
  {
    value: "scope_only",
    title: "Add by scope",
    description:
      "Only operator-approved task/company scope and public research databases are reachable. New targets must be added to the task scope first.",
  },
  {
    value: "deny_all",
    title: "Deny all",
    description: "Every outbound connection from the sandbox is refused, including scope rows and research databases.",
  },
];

export default function ProxyPage() {
  const [mode, setMode] = React.useState<EgressMode | undefined>(undefined);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    api
      .settings()
      .then((s) => setMode(s.sandbox_egress_mode ?? "allow_all"))
      .catch(() => setMode("allow_all"));
  }, []);

  const saveMode = async (next: EgressMode) => {
    if (saving || mode === next) return;
    setSaving(true);
    try {
      const s = await api.setSettings({ sandbox_egress_mode: next });
      setMode(s.sandbox_egress_mode ?? next);
      toast.success(t("Sandbox proxy mode saved"));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="p-4 md:p-6">
      <div className="mb-4">
        <h1 className="flex items-center gap-2 font-semibold text-xl">
          <ShieldAlertIcon className="size-5" />
          {t("Proxy")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t("Choose how the sandbox egress proxy treats target connections for all tasks.")}
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Sandbox proxy mode")}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {MODES.map((m) => {
            const active = mode === m.value;
            return (
              <div
                key={m.value}
                className={`flex flex-wrap items-start justify-between gap-3 rounded-md border p-3 ${
                  active ? "border-primary" : ""
                }`}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2 font-medium">
                    {t(m.title)}
                    {active && <Badge variant="secondary">{t("Active")}</Badge>}
                  </div>
                  <p className="text-muted-foreground text-sm">{t(m.description)}</p>
                </div>
                <Button
                  size="sm"
                  variant={active ? "secondary" : "outline"}
                  disabled={saving || mode === undefined || active}
                  onClick={() => void saveMode(m.value)}
                >
                  {active ? t("Selected") : saving ? t("Saving…") : t("Select")}
                </Button>
              </div>
            );
          })}
          <p className="text-muted-foreground text-xs">
            {t(
              "Applies to all tasks and is picked up on the next planner/worker round. A task's own Allow all egress switch can still override allow-all/scope-only.",
            )}
          </p>
        </CardContent>
      </Card>
    </div>
  );
}
