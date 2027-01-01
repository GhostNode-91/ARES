"use client";

import Link from "next/link";

import { BookOpenIcon, ClockIcon, ExternalLinkIcon, ShieldCheckIcon, SmartphoneIcon, ZapIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";

const RECOMMENDED_LLM_URL = "https://docs.venice.ai/models/deepseek-v4-1-flash-1214-unrestricted";

export default function GuidePage() {
  return (
    <div className="p-4 md:p-6">
      <div className="mb-4">
        <h1 className="flex items-center gap-2 font-semibold text-xl">
          <BookOpenIcon className="size-5" />
          {t("How to use ARES")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t("The short path from zero to a running, evidenced scan — no prior pentest experience needed.")}
        </p>
        <p className="mt-1 font-medium text-primary text-sm italic">{t("Your pentest starts with one sentence.")}</p>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card className="border-primary/30 bg-primary/5 lg:col-span-2">
          <CardHeader>
            <CardTitle className="text-base">{t("ARES — The Smirk")}</CardTitle>
            <CardDescription>{t("The character behind the platform: calm, arrogant, and always one sentence ahead.")}</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-wrap items-center gap-5">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              src="/ares-v2/ARES-illustration.png"
              alt="ARES"
              className="max-h-72 w-auto rounded-md border object-contain"
            />
            <div className="min-w-64 flex-1 space-y-2 text-sm">
              <p className="font-medium italic">
                {t('"When they say their infrastructure is completely secure." 😏')}
              </p>
              <p className="text-muted-foreground">
                {t(
                  "ARES is the god of war with a quiet smile: you give him one sentence, he finds the way in, keeps every receipt, and comes back with RCE, admin panel access or the database.",
                )}
              </p>
              <p className="text-muted-foreground text-xs">
                {t("Your pentest starts with one sentence.")}
              </p>
            </div>
          </CardContent>
        </Card>

        <Card className="border-amber-400/50 bg-amber-400/5 lg:col-span-2">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <ClockIcon className="size-4" />
              {t("Golden scans — 3 to 4 hours")}
            </CardTitle>
            <CardDescription>
              {t(
                "No blabla: you point, you launch, you read the result. The scans worth running are the long ones.",
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="font-medium">
              {t(
                "A golden scan (scan d'or) lasts about 3 to 4 hours. That is where ARES most often lands a real result: RCE, control panel access, or a full SQL database dump.",
              )}
            </p>
            <p className="text-muted-foreground">
              {t(
                "Let the task run to completion. Stopping after a few minutes usually only gives surface reconnaissance — the deep findings, the ones that pay, come after hours of autonomous exploration.",
              )}
            </p>
            <p className="text-muted-foreground">
              {t(
                "Your API budget is what buys those hours: start the scan, leave it running, and come back to the evidence and the report.",
              )}
            </p>
            <div className="rounded-md border bg-background/60 p-3 text-xs">
              <p className="font-medium">{t("Real cost example (task 65)")}</p>
              <p className="text-muted-foreground">
                {t(
                  "422.2M input tokens (397.5M cached) + 4.3M output ≈ $4.60 at the promotional Venice rate or ≈ $9.30 at the standard rate. A golden scan of several hours costs a few dollars, not a fortune.",
                )}
              </p>
            </div>
          </CardContent>
        </Card>

        <Card className="border-emerald-500/40 bg-emerald-500/5 lg:col-span-2">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <ZapIcon className="size-4" />
              {t("Recommended LLM — DeepSeek V4.1 Flash 1214 Unrestricted on Venice AI")}
            </CardTitle>
            <CardDescription>
              {t(
                "The best capability/price pick for ARES: a strong tool-calling agent model with a huge context, tuned to reduce refusals on security prompts.",
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3 text-sm">
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
              <li>{t("1M-token context and 128K max output: fewer compactions and no forgetting across long pentest sessions.")}</li>
              <li>{t("Function calling, structured output, vision and adjustable reasoning (none / low / high / max): fits ARES planner and worker loops.")}</li>
              <li>{t("Very cheap per token on Venice: price shown $0.075 / 1M input and $0.30 / 1M output (standard $0.15 / $0.60 — check the live page).")}</li>
              <li>{t("Unrestricted community tune (OBLITERATUS) of DeepSeek V4.1 Flash: fewer refusals on security work, open weights, private / zero data retention.")}</li>
              <li>{t("OpenAI-compatible API: plug it directly into the LLM page with format openai.")}</li>
            </ul>
            <div className="rounded-md border bg-background/60 p-3 font-mono text-xs">
              <div>Format: openai</div>
              <div>Base URL: https://api.venice.ai/api/v1</div>
              <div>Model: deepseek-v4-1-flash-1214-unrestricted</div>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button asChild size="sm" variant="outline">
                <a href={RECOMMENDED_LLM_URL} target="_blank" rel="noreferrer">
                  <ExternalLinkIcon className="size-4" /> {t("Venice model documentation")}
                </a>
              </Button>
              <Button asChild size="sm" variant="outline">
                <Link href="/system/llm">
                  <ZapIcon className="size-4" /> {t("Configure it in LLM")}
                </Link>
              </Button>
            </div>
            <p className="text-muted-foreground text-xs">
              {t(
                "Note: a model's CVE or version claims are not proof. ARES workers capture real traffic and evidence for every finding — always check the evidence before reporting.",
              )}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("1. Launch a scan")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="text-muted-foreground">
              {t(
                "Use Scan express from the Dashboard or Tasks: choose 'I know my target' for a domain/URL/IP you are authorized to test, or 'Find a target (Shodan)' to let Rochester search Shodan and suggest hosts.",
              )}
            </p>
            <p className="text-muted-foreground">
              {t("The authorization checkbox is mandatory: only test systems you own or have written permission to test.")}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("2. Follow the run")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="text-muted-foreground">
              {t(
                "The planner splits the goal into intents and workers run real tools inside the sandbox. A golden scan runs 3 to 4 hours before it lands RCE, control panel access or a full SQL dump: let it run and watch progress on the Dashboard, the task detail page, or chat with Rochester from anywhere using the Phone tab.",
              )}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("3. Review findings with evidence")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="text-muted-foreground">
              {t(
                "Open Findings to read each vulnerability and its proof. The Traffic page holds the captured requests and responses; a finding without evidence is not ready to report.",
              )}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("4. Export your results")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="text-muted-foreground">
              {t(
                "Use the Export tab to choose the destination folder on the server and write the report (Markdown, CSV, JSON or evidence ZIP). Files also appear in Workspace for download.",
              )}
            </p>
            <Button asChild size="sm" variant="outline">
              <Link href="/function/export">{t("Open Export")}</Link>
            </Button>
          </CardContent>
        </Card>

        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle className="text-base">{t("Stop-loss, ROI and cost budget — how ARES protects your spend")}</CardTitle>
            <CardDescription>
              {t("Three layers stop a scan that spends tokens without producing enough value.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2 text-sm text-muted-foreground">
            <ul className="list-disc space-y-1 pl-5">
              <li>{t("Per-task cost budget (Overview): a hard cap you set yourself; at the limit ARES wraps up automatically.")}</li>
              <li>{t("Time ROI: 30 min with no medium/high/critical finding, or 60 min maximum without one.")}</li>
              <li>{t("Value stop-loss: $1.00 exploration floor + credits per finding (critical +$3.00, high +$1.00, medium +$0.30, low +$0.00), capped by your task budget or a $15.00 default safety ceiling (credits from real findings can exceed the old $2.50 cap); the stop-loss counts the current run (a revive starts a fresh window); after 40 min with no high/critical and the floor spent, the task wraps up.")}</li>
            </ul>
            <p>{t("Overview shows spent / allowed / credits / hard cap and the no-high/critical timer. Low and medium findings no longer reset the high/critical clock.")}</p>
            <p className="text-amber-600 dark:text-amber-400">
              {t("Golden scans (3–4 h) need headroom: raise the task budget or the hard cap, increase ARTEX_ROI_SL_NO_HIGH_AFTER (e.g. 3h), or disable stop-loss with ARTEX_ROI_SL_DISABLED=1. Defaults are tuned for fast ROI-protected scans.")}
            </p>
          </CardContent>
        </Card>

        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle className="text-base">{t("Hand off a scan to another ARES user — task bundle (.ares-task)")}</CardTitle>
            <CardDescription>
              {t("Continue a scan on another ARES instance without redoing the reconnaissance.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2 text-sm text-muted-foreground">
            <ol className="list-decimal space-y-1 pl-5">
              <li>{t("On the source ARES: Report tab → Export task bundle (.ares-task). Set a passphrase to encrypt it (scrypt + AES-256-GCM) — strongly recommended.")}</li>
              <li>{t("The bundle carries target/scope, assets, full exploration graph, findings, credentials and an automatic handoff brief (goals, open intents, facts, findings). Raw worker files stay in the loot ZIP.")}</li>
              <li>{t("On the recipient ARES: Tasks page → Import task, enter the passphrase. The task is created paused with all progress and a handoff hint.")}</li>
              <li>{t("The recipient confirms they are authorized to test the targets, reviews scope and credentials, then clicks Resume — the planner continues from the imported graph.")}</li>
            </ol>
            <p className="text-amber-600 dark:text-amber-400">
              {t("Bundles contain credentials and target data: send them encrypted, keep the passphrase on a separate channel, and rotate real passwords after the engagement.")}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <SmartphoneIcon className="size-4" />
              {t("5. Phone & safe defaults")}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="text-muted-foreground">
              {t(
                "For phone access, use the Phone tab: keep ARES on 127.0.0.1 and expose it through a Cloudflare Tunnel or Tailscale Funnel, then scan the QR code. Never open port 8787 directly on the internet.",
              )}
            </p>
            <p className="text-muted-foreground">
              {t(
                "Proxy mode (Proxy tab) defaults to allow-all public targets; private, loopback and metadata addresses stay blocked. Switch to Add by scope for strict scope-only egress.",
              )}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Recommended VPN — Mullvad")}</CardTitle>
            <CardDescription>
              {t("Protect your traffic and hide your real IP while you run scans or check them from your phone.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
              <li>{t("Flat €5/month, no email required — your account is a random number.")}</li>
              <li>{t("No activity logs (independently audited) and open-source apps.")}</li>
              <li>{t("Works on Linux, Windows, Android and iOS; keeps working with the ARES HTTPS tunnel on your phone.")}</li>
            </ul>
            <Button asChild size="sm" variant="outline">
              <a href="https://mullvad.net/" target="_blank" rel="noreferrer">
                <ExternalLinkIcon className="size-4" /> {t("mullvad.net")}
              </a>
            </Button>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Recommended password manager — Bitwarden")}</CardTitle>
            <CardDescription>
              {t("Store your ARES login password, API keys and test credentials encrypted — never reuse plain passwords.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
              <li>{t("Open-source, independently audited and end-to-end encrypted.")}</li>
              <li>{t("Free tier is enough for personal use; apps on Linux, Windows, Android, iOS and browsers.")}</li>
              <li>{t("Strong password generator, breach reports, secure notes and 2FA codes.")}</li>
              <li>{t("Can be self-hosted if you do not want the cloud; share team vaults when working together.")}</li>
              <li>{t("Use it for the ARES admin password, LLM API keys, Shodan key and credentials stored in ARES.")}</li>
            </ul>
            <Button asChild size="sm" variant="outline">
              <a href="https://bitwarden.com/" target="_blank" rel="noreferrer">
                <ExternalLinkIcon className="size-4" /> {t("bitwarden.com")}
              </a>
            </Button>
            <p className="text-muted-foreground text-xs">
              {t("Never share your ARES password in chat or screenshots; rotate it if it may have leaked.")}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Recommended messaging — Telegram")}</CardTitle>
            <CardDescription>
              {t("Talk to ARES from your phone and receive scan alerts on Telegram.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
              <li>{t("Follow scans from your phone: System → Chat bot lets you message ARES with a bot created via @BotFather; only the chat IDs/users you allow can use it.")}</li>
              <li>{t("Get alerts in System → Notify → Telegram (bot token + chat ID) when a scan finishes or finds something.")}</li>
              <li>{t("Official Telegram apps only. 1:1 Secret Chats are end-to-end encrypted; normal cloud chats and groups are not end-to-end encrypted by default.")}</li>
              <li>{t("Never send ARES passwords, LLM/API keys, raw target dumps or client data in clear. Keep the bot token secret and rotate it if it leaks.")}</li>
              <li>{t("Works alongside the ARES HTTPS tunnel and Mullvad on the phone. Only test targets you are authorized to test.")}</li>
            </ul>
            <Button asChild size="sm" variant="outline">
              <a href="https://telegram.org/" target="_blank" rel="noreferrer">
                <ExternalLinkIcon className="size-4" /> {t("telegram.org")}
              </a>
            </Button>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Recommended OS — Linux or Windows")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p className="text-muted-foreground">
              {t(
                "ARES is developed and tested on Linux (Ubuntu/Debian/Fedora) and Windows. Linux is the simplest host (native Docker, SSH, Tailscale/Cloudflare tunnel); on Windows use Docker Desktop with WSL2 and the docker-compose.desktop.yml overlay.",
              )}
            </p>
            <p className="text-muted-foreground">
              {t("macOS is not a primary target: it may work via Docker Desktop but is not officially recommended.")}
            </p>
          </CardContent>
        </Card>

        <Card className="border-amber-500/40 bg-amber-500/5 lg:col-span-2">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <ShieldCheckIcon className="size-4" />
              {t("Legal and safety rules")}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-1 text-muted-foreground text-sm">
            <p>{t("Only test targets you own or are explicitly authorized to test.")}</p>
            <p>{t("Stay inside the agreed scope and time window; stop the task when the engagement ends.")}</p>
            <p>{t("ARES is an assistant, not a lawyer: you remain responsible for what you launch.")}</p>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
