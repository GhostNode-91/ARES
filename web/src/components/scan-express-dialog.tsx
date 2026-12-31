"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import { ZapIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";

type Mode = "target" | "find";

export function ScanExpressDialog() {
  const router = useRouter();
  const [open, setOpen] = React.useState(false);
  const [mode, setMode] = React.useState<Mode>("target");
  const [target, setTarget] = React.useState("");
  const [brief, setBrief] = React.useState("");
  const [authorized, setAuthorized] = React.useState(false);
  const [launching, setLaunching] = React.useState(false);

  const cleanTarget = target.trim();
  const cleanBrief = brief.trim();
  const canLaunch =
    !launching && (mode === "target" ? cleanTarget !== "" && authorized : cleanBrief !== "");

  const launch = async () => {
    if (!canLaunch) return;
    setLaunching(true);
    try {
      const message =
        mode === "target"
          ? [
              `Scan express — cible connue : \`${cleanTarget.replace(/\s+/g, " ")}\`.`,
              `Objectif : ${cleanBrief || "audit de sécurité standard (reconnaissance, surface d'attaque, vulnérabilités web)"}.`,
              "L'opérateur certifie avoir l'autorisation de tester cette cible et demande de lancer le scan tout de suite. Tu peux utiliser search_shodan seulement si c'est utile (pas obligatoire si la cible est déjà précise, attention aux crédits).",
              "Appelle ensuite create_target_task sans redemander de confirmation, avec cette cible (si c'est une URL, utilise son nom d'hôte) et une raison qui cite l'autorisation de l'opérateur via Scan express.",
            ].join("\n")
          : [
              "Scan express — trouver une cible :",
              `Brief : ${cleanBrief}`,
              "L'opérateur n'a pas fourni de cible : interroge Shodan, classe les candidats et présente une short-list avec preuves. Ne crée aucune tâche et ne lance aucun scan avant que l'opérateur ait choisi une cible et confirmé son autorisation.",
            ].join("\n");
      const conversation = await api.createConversation("rochester");
      await api.sendConversationMessage(conversation.id, message);
      setOpen(false);
      setTarget("");
      setBrief("");
      setAuthorized(false);
      setMode("target");
      router.push(`/chat?c=${conversation.id}`);
    } catch (e) {
      toast.error(t("Could not start the Rochester chat: {error}", { error: e instanceof Error ? e.message : String(e) }));
    } finally {
      setLaunching(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm">
          <ZapIcon className="size-4" />
          {t("Scan express")}
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ZapIcon className="size-4" />
            {t("Scan express")}
          </DialogTitle>
          <DialogDescription>
            {t("Rochester, the Shodan target-selection agent, prepares the task and starts the scan.")}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-2">
            <Button
              type="button"
              variant={mode === "target" ? "default" : "outline"}
              onClick={() => setMode("target")}
            >
              {t("I know my target")}
            </Button>
            <Button
              type="button"
              variant={mode === "find" ? "default" : "outline"}
              onClick={() => setMode("find")}
            >
              {t("Find a target (Shodan)")}
            </Button>
          </div>

          {mode === "target" ? (
            <>
              <div className="space-y-1.5">
                <Label htmlFor="scan-express-target">{t("Target")}</Label>
                <Input
                  id="scan-express-target"
                  placeholder="example.com, https://example.com, 203.0.113.10:8443"
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  disabled={launching}
                />
                <p className="text-muted-foreground text-xs">{t("Domain, URL, IP or host:port.")}</p>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="scan-express-brief">{t("Objective (optional)")}</Label>
                <Textarea
                  id="scan-express-brief"
                  rows={2}
                  placeholder={t("Web audit, reconnaissance, check a specific CVE…")}
                  value={brief}
                  onChange={(e) => setBrief(e.target.value)}
                  disabled={launching}
                />
                <p className="text-muted-foreground text-xs">
                  {t("Leave empty for a standard web security audit.")}
                </p>
              </div>

              <label className="flex cursor-pointer items-start gap-2 rounded-md border p-2.5 text-sm">
                <Checkbox
                  checked={authorized}
                  onCheckedChange={(checked) => setAuthorized(checked === true)}
                  disabled={launching}
                />
                <span>
                  <span className="font-medium">{t("I am authorized to test this target")}</span>
                  <span className="block text-muted-foreground text-xs">
                    {t("Required: you own the target or have written permission to test it.")}
                  </span>
                </span>
              </label>
            </>
          ) : (
            <div className="space-y-1.5">
              <Label htmlFor="scan-express-find">{t("What are you looking for?")}</Label>
              <Textarea
                id="scan-express-find"
                rows={3}
                placeholder={t("e.g. French bank with an exposed Fortinet VPN")}
                value={brief}
                onChange={(e) => setBrief(e.target.value)}
                disabled={launching}
              />
              <p className="text-muted-foreground text-xs">
                {t(
                  "Rochester searches Shodan, ranks candidates and shows a short list. No scan starts until you pick a target and confirm authorization.",
                )}
              </p>
              <p className="text-muted-foreground text-xs">
                {t("Each filtered Shodan search costs one query credit.")}
              </p>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)} disabled={launching}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void launch()} disabled={!canLaunch}>
            {launching ? <Spinner className="size-4" /> : <ZapIcon className="size-4" />}
            {launching ? t("Opening…") : t("Launch")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
