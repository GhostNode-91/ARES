"use client";

import * as React from "react";

import { CopyIcon, ShieldCheckIcon, SmartphoneIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { qrMatrix } from "@/lib/qr";

function QrCode({ text }: { text: string }) {
  const matrix = React.useMemo(() => {
    try {
      return qrMatrix(text);
    } catch {
      return null;
    }
  }, [text]);
  if (!matrix) {
    return (
      <p className="text-destructive max-w-56 text-sm">
        {t("This URL is too long for the built-in QR code generator. Copy it instead.")}
      </p>
    );
  }
  const n = matrix.length;
  const quiet = 4;
  const view = n + quiet * 2;
  return (
    <svg
      width={220}
      height={220}
      viewBox={`0 0 ${view} ${view}`}
      role="img"
      aria-label={t("QR code for {url}", { url: text })}
      shapeRendering="crispEdges"
      className="shrink-0 rounded-md border bg-white"
    >
      <rect width={view} height={view} fill="#fff" />
      {matrix.flatMap((row, y) =>
        row.map((dark, x) =>
          dark ? <rect key={`${x}-${y}`} x={x + quiet} y={y + quiet} width={1} height={1} fill="#000" /> : null,
        ),
      )}
    </svg>
  );
}

function CodeBlock({ code }: { code: string }) {
  const copy = () => {
    navigator.clipboard
      .writeText(code)
      .then(() => toast.success(t("Copied")))
      .catch(() => toast.error(t("Copy failed")));
  };
  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-md border bg-muted/40 p-3 pr-10 font-mono text-xs">{code}</pre>
      <Button variant="ghost" size="icon" className="absolute top-1.5 right-1.5 size-7" onClick={copy} aria-label={t("Copy")}>
        <CopyIcon className="size-3.5" />
      </Button>
    </div>
  );
}

export default function PhonePage() {
  const [publicUrl, setPublicUrl] = React.useState("");
  const [urlInput, setUrlInput] = React.useState("");
  const [loading, setLoading] = React.useState(true);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    api
      .settings()
      .then((s) => {
        const url = s.public_url ?? "";
        setPublicUrl(url);
        setUrlInput(url);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, []);

  const saveUrl = async () => {
    const next = urlInput.trim();
    setSaving(true);
    try {
      const s = await api.setSettings({ public_url: next });
      const saved = s.public_url ?? next;
      setPublicUrl(saved);
      setUrlInput(saved);
      toast.success(saved ? t("Public URL saved") : t("Public URL cleared"));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  const copyUrl = () => {
    if (!publicUrl) return;
    navigator.clipboard
      .writeText(publicUrl)
      .then(() => toast.success(t("Address copied")))
      .catch(() => toast.error(t("Copy failed")));
  };

  return (
    <div className="p-4 md:p-6">
      <div className="mb-4">
        <h1 className="flex items-center gap-2 font-semibold text-xl">
          <SmartphoneIcon className="size-5" />
          {t("Phone access")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t(
            "Follow a running scan from your phone through a secure outbound tunnel. ARES stays bound to this machine: no port is opened on your router, and it works from any network, even with Mullvad active on the phone.",
          )}
        </p>
      </div>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-base">{t("Your public HTTPS URL")}</CardTitle>
          <CardDescription>
            {t(
              "Paste the HTTPS URL your tunnel gives you. The QR code is generated locally and can be scanned from anywhere.",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-64 flex-1 space-y-1.5">
              <Label htmlFor="public-url" className="font-normal text-muted-foreground text-sm">
                {t("Tunnel URL (https://…)")}
              </Label>
              <Input
                id="public-url"
                placeholder="https://artex.yourdomain.com"
                value={urlInput}
                onChange={(e) => setUrlInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") void saveUrl();
                }}
                disabled={loading || saving}
              />
            </div>
            <Button onClick={() => void saveUrl()} disabled={loading || saving}>
              {saving ? t("Saving…") : t("Save URL")}
            </Button>
          </div>

          {publicUrl && (
            <div className="flex flex-wrap items-start gap-5">
              <QrCode text={publicUrl} />
              <div className="min-w-64 flex-1 space-y-2">
                <p className="text-muted-foreground text-sm">
                  {t("Scan this QR code with your phone camera. It opens ARES from anywhere once the tunnel is running.")}
                </p>
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-2.5 py-2">
                  <span className="min-w-0 truncate font-mono text-sm" title={publicUrl}>
                    {publicUrl}
                  </span>
                  <Button variant="outline" size="sm" onClick={copyUrl} aria-label={t("Copy the address {url}", { url: publicUrl })}>
                    <CopyIcon className="size-4" />
                    {t("Copy")}
                  </Button>
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <ShieldCheckIcon className="size-4" />
            {t("Recommended setup — Cloudflare Tunnel (works with Mullvad)")}
          </CardTitle>
          <CardDescription>
            {t(
              "ARES only makes an outbound connection to Cloudflare, so the phone can stay on Mullvad VPN while opening the HTTPS tunnel URL.",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4 text-sm">
          <div className="space-y-1.5">
            <p className="font-medium">{t("1. Create a tunnel in Cloudflare Zero Trust and copy its token.")}</p>
            <p className="text-muted-foreground">
              {t("In the tunnel's Public Hostname settings, point the service to")} <code>http://artex:8787</code>.
            </p>
          </div>
          <div className="space-y-1.5">
            <p className="font-medium">{t("2. Add the token to .env on the machine running ARES, then start the tunnel:")}</p>
            <CodeBlock
              code={`CLOUDFLARE_TUNNEL_TOKEN=your-token-here

docker compose --profile tunnel up -d`}
            />
          </div>
          <div className="space-y-1.5">
            <p className="font-medium">{t("3. Paste the tunnel's HTTPS URL in the field above.")}</p>
            <p className="text-muted-foreground">
              {t("The QR code then opens ARES from any Wi-Fi or mobile data, forever (the tunnel restarts automatically with Docker).")}
            </p>
          </div>
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-base">{t("No domain? — Tailscale Funnel")}</CardTitle>
          <CardDescription>
            {t("Gives you a free stable HTTPS URL on your tailnet; the phone can still use Mullvad to reach it.")}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 text-sm">
          <p className="text-muted-foreground">{t("Run this once on the machine that runs ARES:")}</p>
          <CodeBlock
            code={`curl -fsSL https://tailscale.com/install.sh | sh
sudo tailscale up
sudo tailscale funnel --bg 8787`}
          />
          <p className="text-muted-foreground">
            {t("Copy the https://….ts.net address it prints and paste it in the field above.")}
          </p>
        </CardContent>
      </Card>

      <p className="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-amber-700 text-xs dark:text-amber-400">
        {t(
          "Never set ARTEX_BIND_ADDR=0.0.0.0 and never forward port 8787 on your router: keep ARES on 127.0.0.1 and reach it only through the tunnel. Use a strong ARES password (and Cloudflare Access if available).",
        )}
      </p>
    </div>
  );
}
