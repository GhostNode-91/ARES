"use client";

import * as React from "react";

import { CopyIcon, RefreshCwIcon, SmartphoneIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { NetworkInfo } from "@/lib/types";

// PhoneAccessCard lists the addresses a phone or a tablet on the same network
// can open ARES with. ARES runs in a container, so it cannot read the machine's
// network card: the list comes from the address this page was opened with and
// from ARTEX_BIND_ADDR, and the card says so when neither gives a usable one.
export function PhoneAccessCard() {
  const [info, setInfo] = React.useState<NetworkInfo | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [copied, setCopied] = React.useState<string | null>(null);
  const latestRequest = React.useRef(0);

  const refresh = React.useCallback(async () => {
    const request = ++latestRequest.current;
    setLoading(true);
    try {
      const next = await api.systemNetwork();
      if (request !== latestRequest.current) return;
      if (!next || !Array.isArray(next.urls)) throw new Error(t("Invalid network response."));
      setInfo(next);
      setError(null);
    } catch (e) {
      if (request !== latestRequest.current) return;
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (request === latestRequest.current) setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void refresh();
    return () => {
      latestRequest.current += 1;
    };
  }, [refresh]);

  const copy = (url: string) => {
    navigator.clipboard
      .writeText(url)
      .then(() => {
        setCopied(url);
        toast.success(t("Address copied"));
      })
      .catch(() => toast.error(t("Copy failed: {error}", { error: t("the browser refused access to the clipboard") })));
  };

  const urls = info?.urls ?? [];

  return (
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <SmartphoneIcon className="size-4" />
          {t("Phone access")}
        </CardTitle>
        <CardDescription>
          {t(
            "Open this ARES from a phone or a tablet on the same Wi-Fi. Add the page to the home screen to use it like an app. These addresses do not work from outside your network: that needs a tunnel or a VPN.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {error !== null && (
          <p className="text-destructive text-xs" role="alert">
            {t("Failed to read the network addresses: {error}", { error })}
          </p>
        )}
        {urls.length > 0 && (
          <ul className="flex flex-col gap-2">
            {urls.map((url) => (
              <li
                key={url}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/70 px-2.5 py-2"
              >
                <span className="min-w-0 truncate font-mono text-sm" title={url}>
                  {url}
                </span>
                <Button variant="outline" size="sm" onClick={() => copy(url)} aria-label={t("Copy the address {url}", { url })}>
                  <CopyIcon data-icon="inline-start" />
                  {copied === url ? t("Copied") : t("Copy")}
                </Button>
              </li>
            ))}
          </ul>
        )}
        {info !== null && info.wildcard && (
          <p className="text-muted-foreground text-xs" role="status">
            {t(
              "ARES answers on every network interface, so it follows the machine's address when it changes. From the phone, open the machine's current address with port {port}: any address of this machine works.",
              { port: info.port },
            )}
          </p>
        )}
        {info !== null && !info.configured && !info.wildcard && (
          <p className="text-muted-foreground text-xs" role="status">
            {t(
              "ARES runs in a container and cannot read this machine's network address, so it shows ARTEX_BIND_ADDR from .env. Set it to the machine's network address, restart the container, and the address appears here.",
            )}
          </p>
        )}
        <div className="flex items-center justify-between gap-4">
          <span className="text-muted-foreground text-xs">{t("This page reads the addresses each time it opens.")}</span>
          <Button variant="outline" size="sm" onClick={() => void refresh()} disabled={loading}>
            <RefreshCwIcon data-icon="inline-start" className={loading ? "animate-spin" : undefined} />
            {t("Refresh")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
