"use client";

import * as React from "react";

import { DownloadIcon, FolderOpenIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";

const EXPORTS: { kind: string; label: string; description: string }[] = [
  {
    kind: "findings-md",
    label: "Findings report (Markdown)",
    description: "One combined Markdown report with every vulnerability and its evidence.",
  },
  {
    kind: "findings-html",
    label: "Findings report (HTML → PDF)",
    description: "Styled self-contained report; open it in a browser and print to PDF.",
  },
  {
    kind: "findings-zip",
    label: "Findings + evidence (ZIP)",
    description: "One Markdown report per vulnerability plus the captured request/response evidence.",
  },
  {
    kind: "findings-csv",
    label: "Findings table (CSV)",
    description: "Spreadsheet-friendly table of all findings, opens in Excel.",
  },
  {
    kind: "findings-json",
    label: "Findings (JSON)",
    description: "Machine-readable findings for scripts or another tool.",
  },
  {
    kind: "tasks-json",
    label: "Tasks (JSON)",
    description: "The list of tasks with their status, description and goal.",
  },
];

export default function ExportPage() {
  const [dir, setDir] = React.useState("exports");
  const [dirInput, setDirInput] = React.useState("exports");
  const [loading, setLoading] = React.useState(true);
  const [saving, setSaving] = React.useState(false);
  const [busy, setBusy] = React.useState<string | null>(null);
  const [last, setLast] = React.useState<{ label: string; host_path: string; data_path: string; bytes: number } | null>(
    null,
  );

  React.useEffect(() => {
    api
      .settings()
      .then((s) => {
        const saved = s.export_dir ?? "exports";
        setDir(saved);
        setDirInput(saved);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, []);

  const saveDir = async () => {
    setSaving(true);
    try {
      const s = await api.setSettings({ export_dir: dirInput.trim() || "exports" });
      const saved = s.export_dir ?? "exports";
      setDir(saved);
      setDirInput(saved);
      toast.success(t("Export folder saved"));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  const runExport = async (kind: string, label: string) => {
    setBusy(kind);
    try {
      const out = await api.exportData({ kind, dir: dirInput.trim() || dir });
      setLast({ label, host_path: out.host_path, data_path: out.data_path, bytes: out.bytes });
      toast.success(t("Exported to {path}", { path: out.host_path }));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="p-4 md:p-6">
      <div className="mb-4">
        <h1 className="flex items-center gap-2 font-semibold text-xl">
          <DownloadIcon className="size-5" />
          {t("Export")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t("Choose where ARES writes exported files on the server, then export your reports and data.")}
        </p>
      </div>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <FolderOpenIcon className="size-4" />
            {t("Export folder")}
          </CardTitle>
          <CardDescription>
            {t("Folder relative to the ARES data directory. It is created automatically; files also appear in Workspace.")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-64 flex-1 space-y-1.5">
              <Label htmlFor="export-dir" className="font-normal text-muted-foreground text-sm">
                {t("Folder (relative to /app/data)")}
              </Label>
              <Input
                id="export-dir"
                placeholder="exports"
                value={dirInput}
                onChange={(e) => setDirInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") void saveDir();
                }}
                disabled={loading || saving}
              />
            </div>
            <Button onClick={() => void saveDir()} disabled={loading || saving}>
              {saving ? t("Saving…") : t("Save folder")}
            </Button>
          </div>
          <div className="rounded-md border bg-muted/40 p-3 font-mono text-xs">
            <div>{t("Container path")} : /app/data/{dir}</div>
            <div>{t("Host path (Docker checkout)")} : ./data/{dir}</div>
          </div>
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-base">{t("Export data")}</CardTitle>
          <CardDescription>
            {t("Files are written into the folder above with a timestamp. No browser download is needed.")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          {EXPORTS.map((item) => (
            <div
              key={item.kind}
              className="flex flex-wrap items-start justify-between gap-3 rounded-md border p-3 text-sm"
            >
              <div className="min-w-0 flex-1">
                <p className="font-medium">{t(item.label)}</p>
                <p className="text-muted-foreground text-xs">{t(item.description)}</p>
              </div>
              <Button
                size="sm"
                variant="outline"
                disabled={busy !== null || loading}
                onClick={() => void runExport(item.kind, t(item.label))}
              >
                <DownloadIcon className="size-4" />
                {busy === item.kind ? t("Exporting…") : t("Export")}
              </Button>
            </div>
          ))}
        </CardContent>
      </Card>

      {last && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Last export")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-1 text-sm">
            <p className="font-medium">{last.label}</p>
            <p className="font-mono text-xs">{last.host_path}</p>
            <p className="text-muted-foreground text-xs">
              {last.data_path} · {(last.bytes / 1024).toFixed(1)} KB
            </p>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
