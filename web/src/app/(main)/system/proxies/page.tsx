"use client";

import * as React from "react";

import { CheckCircle2Icon, PlusIcon, Trash2Icon, UploadIcon, XCircleIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { ProxyEntry } from "@/lib/types";

function lastCheck(p: ProxyEntry): React.ReactNode {
  if (!p.last_check_at) {
    return <span className="text-muted-foreground">{t("Never checked")}</span>;
  }
  const when = new Date(p.last_check_at).toLocaleString();
  if (p.last_check_ok) {
    return (
      <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400">
        <CheckCircle2Icon className="size-3.5" />
        {t("OK")} · {when}
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 text-destructive" title={p.last_check_error}>
      <XCircleIcon className="size-3.5" />
      <span className="max-w-[22ch] truncate">{p.last_check_error || t("Failed")}</span>
    </span>
  );
}

export default function ProxiesPage() {
  const [proxies, setProxies] = React.useState<ProxyEntry[]>([]);
  const [max, setMax] = React.useState(100);
  const [loading, setLoading] = React.useState(true);
  const [busy, setBusy] = React.useState<number | null>(null);
  const [addOpen, setAddOpen] = React.useState(false);
  const [importOpen, setImportOpen] = React.useState(false);
  const [label, setLabel] = React.useState("");
  const [address, setAddress] = React.useState("");
  const [importText, setImportText] = React.useState("");

  const apply = React.useCallback((list: ProxyEntry[], cap?: number) => {
    setProxies(list);
    if (cap) setMax(cap);
  }, []);

  const load = React.useCallback(() => {
    api
      .proxyPool()
      .then((r) => apply(r.proxies, r.max))
      .catch((e) => toast.error(t("Load failed: {error}", { error: (e as Error).message })))
      .finally(() => setLoading(false));
  }, [apply]);

  React.useEffect(load, [load]);

  const add = () => {
    const addr = address.trim();
    if (!addr) {
      toast.error(t("Enter a proxy address"));
      return;
    }
    api
      .createProxy({ label: label.trim(), address: addr })
      .then(() => {
        setAddress("");
        setLabel("");
        setAddOpen(false);
        toast.success(t("Proxy added (not active)"));
        load();
      })
      .catch((e) => toast.error(t("Add failed: {error}", { error: (e as Error).message })));
  };

  const runImport = () => {
    api
      .importProxies(importText)
      .then((r) => {
        setImportOpen(false);
        setImportText("");
        toast.success(
          t("Imported {added} proxies, skipped {skipped}", { added: r.added, skipped: r.skipped }),
        );
        load();
      })
      .catch((e) => toast.error(t("Import failed: {error}", { error: (e as Error).message })));
  };

  const check = (p: ProxyEntry) => {
    setBusy(p.id);
    api
      .checkProxy(p.id)
      .then((r) => {
        if (r.ok) toast.success(t("Proxy reachable, exit IP {ip}", { ip: r.exit_ip }));
        else toast.error(t("Check failed: {error}", { error: r.error }));
        load();
      })
      .catch((e) => toast.error(t("Check failed: {error}", { error: (e as Error).message })))
      .finally(() => setBusy(null));
  };

  const activate = (p: ProxyEntry) => {
    setBusy(p.id);
    api
      .activateProxy(p.id)
      .then((r) => {
        apply(r.proxies, r.max);
        toast.success(t("Active proxy switched"));
      })
      .catch((e) => toast.error(t("Activation failed: {error}", { error: (e as Error).message })))
      .finally(() => setBusy(null));
  };

  const toggle = (p: ProxyEntry, on: boolean) => {
    api
      .setProxyEnabled(p.id, on)
      .then((r) => apply(r.proxies, r.max))
      .catch((e) => toast.error(t("Update failed: {error}", { error: (e as Error).message })));
  };

  const remove = (p: ProxyEntry) => {
    if (!window.confirm(t("Delete this proxy?"))) return;
    api
      .deleteProxy(p.id)
      .then((r) => apply(r.proxies, r.max))
      .catch((e) => toast.error(t("Delete failed: {error}", { error: (e as Error).message })));
  };

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-4 p-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center justify-between gap-2">
            <span>{t("Proxies")}</span>
            <span className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" onClick={() => setImportOpen(true)}>
                <UploadIcon /> {t("Import")}
              </Button>
              <Button size="sm" onClick={() => setAddOpen(true)} disabled={proxies.length >= max}>
                <PlusIcon /> {t("Add")}
              </Button>
            </span>
          </CardTitle>
          <CardDescription>
            {t(
              "Saved outbound proxies for all target traffic. Only one is active. The active proxy cannot be disabled or deleted, and a disabled proxy cannot be activated. Addresses are always shown masked.",
            )}
            {" "}
            {t("{used} of {max} used", { used: proxies.length, max })}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {loading ? (
            <p className="text-muted-foreground text-sm">{t("Loading…")}</p>
          ) : proxies.length === 0 ? (
            <p className="text-muted-foreground text-sm">
              {t("No proxy saved yet. Adding a proxy does not activate it.")}
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("Label")}</TableHead>
                  <TableHead>{t("Address")}</TableHead>
                  <TableHead>{t("Enabled")}</TableHead>
                  <TableHead>{t("Last check")}</TableHead>
                  <TableHead>{t("Exit IP")}</TableHead>
                  <TableHead className="text-right">{t("Actions")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {proxies.map((p) => (
                  <TableRow key={p.id}>
                    <TableCell className="font-medium">
                      <span className="inline-flex items-center gap-2">
                        {p.label || t("Untitled")}
                        {p.active ? <Badge>{t("Active")}</Badge> : null}
                      </span>
                    </TableCell>
                    <TableCell className="font-mono text-xs">{p.address}</TableCell>
                    <TableCell>
                      <Switch
                        checked={p.enabled}
                        disabled={p.active}
                        onCheckedChange={(v) => toggle(p, v)}
                        aria-label={t("Enabled")}
                      />
                    </TableCell>
                    <TableCell className="text-xs">{lastCheck(p)}</TableCell>
                    <TableCell className="font-mono text-xs">{p.exit_ip || "—"}</TableCell>
                    <TableCell className="text-right">
                      <span className="inline-flex gap-1">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy === p.id}
                          onClick={() => check(p)}
                        >
                          {t("Check")}
                        </Button>
                        <Button
                          variant={p.active ? "secondary" : "default"}
                          size="sm"
                          disabled={p.active || !p.enabled || busy === p.id}
                          onClick={() => activate(p)}
                        >
                          {p.active ? t("Activated") : t("Activate")}
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          disabled={p.active}
                          onClick={() => remove(p)}
                          aria-label={t("Delete")}
                        >
                          <Trash2Icon />
                        </Button>
                      </span>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Add proxy")}</DialogTitle>
            <DialogDescription>
              {t("http, https or socks5, with optional username and password in the URL.")}
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="proxy-label">{t("Label")}</Label>
              <Input
                id="proxy-label"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder={t("Residential 1")}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="proxy-address">{t("Address")}</Label>
              <Input
                id="proxy-address"
                value={address}
                onChange={(e) => setAddress(e.target.value)}
                placeholder="http://user:pass@host:port"
                autoComplete="off"
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>
              {t("Cancel")}
            </Button>
            <Button onClick={add}>{t("Add")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={importOpen} onOpenChange={setImportOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Import proxies")}</DialogTitle>
            <DialogDescription>
              {t(
                "One proxy per line: the address alone, or label|address. Blank lines, comments and duplicates are skipped.",
              )}
            </DialogDescription>
          </DialogHeader>
          <Textarea
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            rows={8}
            className="font-mono text-xs"
            placeholder={"residential-1|http://user:pass@host:6969\nsocks5://host:1080"}
          />
          <DialogFooter>
            <Button variant="outline" onClick={() => setImportOpen(false)}>
              {t("Cancel")}
            </Button>
            <Button onClick={runImport}>{t("Import")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
