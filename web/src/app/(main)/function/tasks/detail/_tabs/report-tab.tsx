"use client";

import * as React from "react";

import Link from "next/link";

import { CheckIcon, ChevronDownIcon, ChevronRightIcon, CopyIcon, DownloadIcon, FileIcon, FileTextIcon, FolderIcon, FolderOpenIcon } from "lucide-react";
import { toast } from "sonner";

import { Markdown } from "@/components/markdown";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import type { WorkspaceEntry } from "@/lib/types";
import { copyText } from "@/lib/utils";

// The report is generated from the findings. The files a worker wrote (a
// RAPPORT-<host> folder, raw tool output, uploads) live in the task directory of
// the server, <data dir>/tasks/<task id>/<run>/; this card lists them with the
// path, so the operator can find them without a shell, and links to the workspace
// page that can open or download each one.
function TaskFilesCard({ taskId }: { taskId: string }) {
  const base = `tasks/${taskId}`;
  const [folders, setFolders] = React.useState<WorkspaceEntry[]>([]);
  const [loaded, setLoaded] = React.useState(false);
  const [failed, setFailed] = React.useState(false);
  const [open, setOpen] = React.useState<Record<string, boolean>>({});
  const [children, setChildren] = React.useState<Record<string, WorkspaceEntry[]>>({});
  const [lootBusy, setLootBusy] = React.useState<"essentials" | "full" | null>(null);
  const [bundleBusy, setBundleBusy] = React.useState(false);
  const [loot, setLoot] = React.useState<{
    filename: string;
    path: string;
    data_path: string;
    host_path: string;
    bytes: number;
    files: number;
    skipped: number;
    sha256: string;
  } | null>(null);

  const exportLoot = async (mode: "essentials" | "full") => {
    setLootBusy(mode);
    try {
      const out = await api.exportTaskLoot(taskId, mode);
      setLoot(out);
      toast.success(t("Loot exported to {path}", { path: out.host_path }));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setLootBusy(null);
    }
  };

  const exportBundle = async () => {
    const passphrase = window.prompt(
      t("Passphrase to encrypt the task bundle (leave empty for an unencrypted bundle)"),
      "",
    );
    if (passphrase === null) return;
    setBundleBusy(true);
    try {
      const out = await api.exportTaskBundle(taskId, passphrase);
      toast.success(t("Task bundle exported to {path}", { path: out.host_path }));
      await api.workspaceDownload(out.path);
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setBundleBusy(false);
    }
  };

  const loadFolder = React.useCallback((path: string) => {
    setOpen((prev) => ({ ...prev, [path]: true }));
    setChildren((prev) => {
      if (prev[path]) return prev;
      api
        .workspaceList(path)
        .then((r) => setChildren((cur) => (cur[path] ? cur : { ...cur, [path]: r.entries })))
        .catch(() => setChildren((cur) => (cur[path] ? cur : { ...cur, [path]: [] })));
      return prev;
    });
  }, []);

  React.useEffect(() => {
    let active = true;
    setLoaded(false);
    setFailed(false);
    setChildren({});
    setOpen({});
    api
      .workspaceList(base)
      .then((r) => {
        if (!active) return;
        const dirs = r.entries.filter((e) => e.dir).sort((a, b) => b.mtime - a.mtime);
        setFolders(dirs);
        setLoaded(true);
        // Open the newest run: it usually holds the report the operator looks for.
        if (dirs[0]) loadFolder(dirs[0].path);
      })
      .catch(() => {
        if (!active) return;
        setFolders([]);
        setFailed(true);
        setLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [base, loadFolder]);

  const toggle = (path: string) => {
    if (open[path]) {
      setOpen((prev) => ({ ...prev, [path]: false }));
      return;
    }
    loadFolder(path);
  };

  const copyPath = async (path: string) => {
    const ok = await copyText(`data/${path}`);
    if (ok) toast.success(t("Copied"));
    else toast.error(t("Copy failed; please select the text and copy it manually"));
  };

  let body: React.ReactNode;
  if (!loaded) {
    body = <div className="text-muted-foreground py-6 text-center text-sm">{t("Loading…")}</div>;
  } else if (folders.length === 0) {
    body = (
      <div className="text-muted-foreground flex flex-col items-center justify-center gap-2 rounded-md border border-dashed py-10 text-sm">
        <FolderIcon className="size-8 opacity-40" />
        {failed ? t("Could not read the task directory") : t("This task has not written any files yet")}
      </div>
    );
  } else {
    body = (
      <div className="flex flex-col divide-y rounded-md border">
        {folders.map((folder) => {
          const isOpen = open[folder.path] ?? false;
          const items = children[folder.path];
          return (
            <div key={folder.path} className="flex flex-col">
              <div className="flex flex-wrap items-center gap-2 px-3 py-2">
                <button
                  type="button"
                  onClick={() => toggle(folder.path)}
                  className="flex min-w-0 items-center gap-2 text-left"
                  title={isOpen ? t("Hide files") : t("Show files")}
                >
                  {isOpen ? <ChevronDownIcon className="size-4 shrink-0" /> : <ChevronRightIcon className="size-4 shrink-0" />}
                  <FolderOpenIcon className="size-4 shrink-0 text-blue-500" />
                  <span className="truncate font-mono text-sm">{folder.name}</span>
                </button>
                <span className="text-muted-foreground truncate font-mono text-xs" title={`data/${folder.path}`}>
                  data/{folder.path}
                </span>
                <div className="ml-auto flex items-center gap-1">
                  <Button variant="ghost" size="sm" onClick={() => copyPath(folder.path)} title={t("Copy")}>
                    <CopyIcon className="size-3.5" />
                  </Button>
                  <Button variant="outline" size="sm" asChild>
                    <Link href={`/function/workspace?path=${encodeURIComponent(folder.path)}`}>{t("Open in workspace")}</Link>
                  </Button>
                </div>
              </div>
              {isOpen && (
                <div className="bg-muted/20 border-t px-3 py-1.5">
                  {items === undefined ? (
                    <span className="text-muted-foreground text-xs">{t("Loading…")}</span>
                  ) : items.length === 0 ? (
                    <span className="text-muted-foreground text-xs">{t("No files in this folder")}</span>
                  ) : (
                    <ul className="flex flex-col">
                      {items.map((item) => (
                        <li key={item.path}>
                          <Link
                            href={`/function/workspace?path=${encodeURIComponent(item.path)}`}
                            className="hover:bg-accent flex items-center gap-2 rounded px-1 py-1 text-xs"
                          >
                            {item.dir ? (
                              <FolderIcon className="size-3.5 shrink-0 text-blue-500" />
                            ) : (
                              <FileIcon className="text-muted-foreground size-3.5 shrink-0" />
                            )}
                            <span className="truncate font-mono">{item.name}</span>
                            {!item.dir && <span className="text-muted-foreground ml-auto shrink-0">{formatBytes(item.size)}</span>}
                          </Link>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-sm">
          <FolderOpenIcon className="size-4" /> {t("Task files on this machine")}
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-2">
        <p className="text-muted-foreground text-xs">
          {t("The report above is generated from the findings. The files the task wrote are stored on the server under data/tasks/{id}/ and are listed here.", { id: taskId })}
        </p>
        <div className="flex flex-col gap-2 rounded-md border bg-muted/20 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="outline" disabled={lootBusy !== null} onClick={() => exportLoot("essentials")}>
              <DownloadIcon className="size-3.5" />
              {lootBusy === "essentials" ? t("Exporting…") : t("Export loot (essential)")}
            </Button>
            <Button size="sm" variant="ghost" disabled={lootBusy !== null} onClick={() => exportLoot("full")}>
              <DownloadIcon className="size-3.5" />
              {lootBusy === "full" ? t("Exporting…") : t("Full archive (ZIP)")}
            </Button>
            <Button size="sm" variant="outline" disabled={bundleBusy} onClick={() => void exportBundle()}>
              <DownloadIcon className="size-3.5" />
              {bundleBusy ? t("Exporting…") : t("Export task bundle (.ares-task)")}
            </Button>
            <span className="text-muted-foreground text-xs">
              {t("Creates a ZIP in data/exports/ with manifest, reports, credentials, assets and worker files.")}
            </span>
          </div>
          <p className="text-amber-600 text-xs dark:text-amber-400">
            {t("The archive contains credentials and extracted target data in clear text: keep it encrypted/offline and rotate real passwords after the test.")}
          </p>
          <p className="text-muted-foreground text-xs">
            {t("The task bundle (.ares-task) carries target, scope, graph, findings, credentials and handoff context so another ARES user can import and continue it paused.")}
          </p>
          {loot && (
            <div className="flex flex-wrap items-center gap-2 rounded border bg-background px-2 py-1.5 text-xs">
              <span className="truncate font-mono" title={loot.data_path}>
                {loot.host_path}
              </span>
              <span className="text-muted-foreground">
                {formatBytes(loot.bytes)} · {loot.files} files
                {loot.skipped > 0 ? ` · ${loot.skipped} skipped` : ""}
              </span>
              <Button size="sm" variant="outline" className="ml-auto" onClick={() => api.workspaceDownload(loot.path)}>
                <DownloadIcon className="size-3.5" /> {t("Download")}
              </Button>
            </div>
          )}
        </div>
        {body}
      </CardContent>
    </Card>
  );
}

export function ReportTab({ taskId }: { taskId: string }) {
  const [report, setReport] = React.useState<string>("");
  const [loading, setLoading] = React.useState(true);
  const [copied, setCopied] = React.useState(false);

  React.useEffect(() => {
    let active = true;
    setLoading(true);
    api
      .report(taskId)
      .then((text) => {
        if (active) setReport(text);
      })
      .catch(() => {
        if (active) setReport("");
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [taskId]);

  async function copy() {
    if (!report) return;
    const ok = await copyText(report);
    if (ok) {
      setCopied(true);
      toast.success(t("Markdown copied"));
      setTimeout(() => setCopied(false), 1500);
    } else {
      toast.error(t("Copy failed; please select the text and copy it manually"));
    }
  }

  let content: React.ReactNode;
  if (loading) {
    content = (
      <div className="flex flex-col items-center justify-center gap-2 rounded-md border border-dashed py-16 text-muted-foreground text-sm">
        <FileTextIcon className="size-8 opacity-40" />
        {t("Loading…")}
      </div>
    );
  } else if (report) {
    content = (
      <div className="max-h-[60vh] overflow-auto rounded-md border bg-muted/20 p-4">
        <Markdown text={report} />
      </div>
    );
  } else {
    content = (
      <div className="flex flex-col items-center justify-center gap-2 rounded-md border border-dashed py-16 text-muted-foreground text-sm">
        <FileTextIcon className="size-8 opacity-40" />
        {t("No report yet")}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader className="flex-row items-center justify-between">
          <CardTitle className="flex items-center gap-2 text-sm">
            <FileTextIcon className="size-4" /> {t("Penetration test report (Markdown)")}
          </CardTitle>
          <div className="flex gap-2">
            {report && (
              <Button size="sm" variant="outline" onClick={copy}>
                {copied ? <CheckIcon /> : <CopyIcon />} {t("Copy")}
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent>{content}</CardContent>
      </Card>
      <TaskFilesCard taskId={taskId} />
    </div>
  );
}
