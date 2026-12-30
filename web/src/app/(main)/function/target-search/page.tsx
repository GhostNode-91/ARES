"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import { Bot, CopyIcon, ExternalLinkIcon, KeyRoundIcon, RadarIcon, SearchIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { Company, CompanyScopeRule, TargetSearchConfig, TargetSearchResponse, TargetSearchResult } from "@/lib/types";
import { useActiveCompanyID } from "@/stores/company/company-store";

// Query fragments the operator can append with one click. Shodan's search
// syntax is passed through unchanged, and toggling a fragment only edits the
// query text: nothing is scanned or contacted here.
const QUICK_FILTER_GROUPS: { label: string; filters: { label: string; token: string }[] }[] = [
  {
    label: "Services",
    filters: [
      { label: "HTTP", token: "port:80,443" },
      { label: "SSH", token: "port:22" },
      { label: "RDP", token: "port:3389" },
      { label: "SMB", token: "port:445" },
    ],
  },
  {
    label: "Databases",
    filters: [
      { label: "MySQL", token: "product:MySQL" },
      { label: "PostgreSQL", token: "product:PostgreSQL" },
      { label: "MongoDB", token: "product:MongoDB" },
      { label: "Redis", token: "product:Redis" },
      { label: "Elasticsearch", token: "product:Elastic" },
      { label: "SQL Server", token: "product:\"Microsoft SQL Server\"" },
    ],
  },
  {
    label: "Exposed files",
    filters: [
      { label: "SQL dumps", token: 'http.title:"Index of" sql' },
      { label: ".env files", token: 'http.title:"Index of" .env' },
      { label: ".git folders", token: 'http.title:"Index of" .git' },
    ],
  },
  {
    label: "Admin panels",
    filters: [
      { label: "phpMyAdmin", token: 'http.title:"phpMyAdmin"' },
      { label: "Adminer", token: 'http.title:"Adminer"' },
      { label: "Jenkins", token: 'http.title:"Dashboard [Jenkins]"' },
      { label: "Grafana", token: 'http.title:"Grafana"' },
      { label: "Kibana", token: 'http.title:"Kibana"' },
      { label: "MinIO", token: 'http.title:"MinIO"' },
    ],
  },
  {
    label: "Network devices",
    filters: [
      { label: "Fortinet", token: "product:Fortinet" },
      { label: "Cisco ASA", token: 'product:"Cisco ASA"' },
      { label: "Pulse Secure", token: 'product:"Pulse Secure"' },
      { label: "Cameras", token: 'product:"Hikvision IP Camera"' },
      { label: "Web screenshots", token: "has_screenshot:true" },
    ],
  },
  {
    label: "Cloud & Active Directory",
    filters: [
      { label: "AWS", token: "cloud.provider:Amazon" },
      { label: "Azure", token: "cloud.provider:Azure" },
      { label: "Google Cloud", token: "cloud.provider:Google" },
      { label: "DigitalOcean", token: "cloud.provider:DigitalOcean" },
      // Domain controllers answer Kerberos, LDAP and SMB together.
      { label: "Active Directory", token: "port:88,389,445 os:Windows" },
      { label: "Kerberos", token: "port:88 kerberos" },
      { label: "LDAP", token: "port:389 ldap" },
      { label: "Windows RDP", token: "port:3389 os:Windows" },
    ],
  },
  {
    label: "Region & risk",
    filters: [
      { label: "France", token: "country:FR" },
      { label: "Quebec", token: "country:CA region:QC" },
      // Shodan spells this filter has_vuln, singular: has_vulns:true matches nothing.
      { label: "Known CVEs", token: "has_vuln:true" },
      { label: "Quebec + CVEs", token: "country:CA region:QC has_vuln:true" },
      // Crypto: Bitcoin nodes answer the peer port, Ethereum nodes expose their
      // JSON-RPC product, and crypto services put the word in the page title.
      { label: "Crypto (Bitcoin nodes)", token: "port:8333 bitcoin" },
      { label: "Ethereum nodes", token: "product:ethereum" },
      { label: "Crypto sites", token: 'http.title:"crypto"' },
    ],
  },
];

const rowKey = (r: TargetSearchResult) => `${r.ip}:${r.port}:${r.transport}`;

function formatSeen(s?: string): string {
  if (!s) return "—";
  return s.slice(0, 19).replace("T", " ");
}

// Shodan credit balance is stamped in UTC; show it in the operator's time.
function formatChecked(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

export default function TargetSearchPage() {
  const activeCompanyID = useActiveCompanyID();
  const router = useRouter();

  const [cfg, setCfg] = React.useState<TargetSearchConfig | null>(null);
  const [loadingCfg, setLoadingCfg] = React.useState(true);
  const [keyInput, setKeyInput] = React.useState("");
  const [savingKey, setSavingKey] = React.useState(false);
  const [keyError, setKeyError] = React.useState<string | null>(null);

  const [query, setQuery] = React.useState("");
  const [page, setPage] = React.useState(1);
  const [searching, setSearching] = React.useState(false);
  const [resp, setResp] = React.useState<TargetSearchResponse | null>(null);
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  // Shodan marks many results with the "honeypot" tag, but the tag filter
  // itself is reserved to Corporate API plans. Hide those rows on our side.
  const [hideHoneypots, setHideHoneypots] = React.useState(true);

  const [asking, setAsking] = React.useState(false);

  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [companyId, setCompanyId] = React.useState<string>("");
  const [adding, setAdding] = React.useState(false);

  const loadConfig = React.useCallback(async () => {
    setLoadingCfg(true);
    try {
      setCfg(await api.targetSearchConfig());
    } catch (e) {
      setKeyError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoadingCfg(false);
    }
  }, []);

  React.useEffect(() => {
    void loadConfig();
    api
      .companies()
      .then((list) => {
        setCompanies(list);
        if (list.length > 0) {
          const preferred = list.find((c) => c.id === activeCompanyID) ?? list[0];
          setCompanyId(String(preferred.id));
        }
      })
      .catch(() => setCompanies([]));
  }, [loadConfig, activeCompanyID]);

  const saveKey = async () => {
    const key = keyInput.trim();
    if (key === "") return;
    setSavingKey(true);
    setKeyError(null);
    try {
      const next = await api.setTargetSearchKey({ api_key: key });
      setCfg(next);
      setKeyInput("");
      toast.success(t("Shodan API key saved"));
    } catch (e) {
      setKeyError(e instanceof Error ? e.message : String(e));
    } finally {
      setSavingKey(false);
    }
  };

  const clearKey = async () => {
    if (!window.confirm(t("Remove the stored Shodan API key?"))) return;
    try {
      setCfg(await api.setTargetSearchKey({ clear: true }));
      setResp(null);
      toast.success(t("Shodan API key removed"));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
  };

  const runSearch = async (targetPage: number) => {
    const q = query.trim();
    if (q === "") {
      toast.error(t("Enter a Shodan query"));
      return;
    }
    setSearching(true);
    try {
      const next = await api.targetSearch({ query: q, page: targetPage });
      setResp(next);
      setPage(next.page);
      setSelected(new Set());
      // Refresh the credit counter without showing the key form again.
      void api.targetSearchConfig().then(setCfg).catch(() => undefined);
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setSearching(false);
    }
  };

  const toggleFilter = (token: string) => {
    setQuery((current) => {
      if (current.includes(token)) {
        return current.replace(token, "").replace(/\s+/g, " ").trim();
      }
      return current.trim() === "" ? token : `${current.trim()} ${token}`;
    });
  };

  const results = resp?.results ?? [];
  const visibleResults = React.useMemo(
    () => (hideHoneypots ? results.filter((r) => !r.tags.includes("honeypot")) : results),
    [results, hideHoneypots],
  );
  const hiddenHoneypots = results.length - visibleResults.length;
  const pageCount = resp ? Math.min(10, Math.max(1, Math.ceil(resp.total / 100))) : 1;
  const keyConfigured = Boolean(cfg?.configured);
  const keyUsable = keyConfigured && cfg?.valid !== false;
  // Warn before the plan runs dry: 100 credits a month go fast with paging.
  const creditsLow = keyUsable && (cfg?.query_credits ?? 0) <= 10;
  const selectedRows = visibleResults.filter((r) => selected.has(rowKey(r)));
  const selectedIPs = Array.from(new Set(selectedRows.map((r) => r.ip)));

  const toggleRow = (key: string) => {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  const toggleAll = (checked: boolean) => {
    setSelected(checked ? new Set(visibleResults.map(rowKey)) : new Set());
  };

  const copyIPs = async () => {
    if (selectedIPs.length === 0) return;
    try {
      await navigator.clipboard.writeText(selectedIPs.join("\n"));
      toast.success(t("Copied {count} addresses", { count: selectedIPs.length }));
    } catch {
      toast.error(t("Copy failed"));
    }
  };

  // Hands the search over to Rochester: he owns target selection and the
  // create_target_task tool, so he can turn chosen hosts into a running task.
  const askRochester = async () => {
    if (asking) return;
    setAsking(true);
    try {
      const c = await api.createConversation("rochester");
      const q = query.trim();
      let message =
        "Find the best targets for me with the saved Shodan API key. Add the hosts you choose to a new task and start it.";
      if (q !== "") message += ` Start from this Shodan query: \`${q}\`.`;
      await api.sendConversationMessage(c.id, message);
      router.push(`/chat?c=${c.id}`);
    } catch (e) {
      toast.error(t("Could not start the Rochester chat: {error}", { error: e instanceof Error ? e.message : String(e) }));
      setAsking(false);
    }
  };

  const addToScope = async () => {
    if (!companyId) {
      toast.error(t("Create a company first, under Assets"));
      return;
    }
    if (selectedIPs.length === 0) return;
    const scope: CompanyScopeRule[] = selectedIPs.map((ip) => ({ kind: "ip", value: ip }));
    setAdding(true);
    try {
      const out = await api.addCompanyScope(Number(companyId), scope, "Approved from Shodan target search");
      const company = companies.find((c) => String(c.id) === companyId);
      toast.success(
        t("Added {added} of {count} addresses to {company}", {
          added: out.added,
          count: selectedIPs.length,
          company: company?.name ?? t("the company"),
        }),
      );
      if (out.invalid > 0) {
        toast.warning(t("{count} addresses were refused", { count: out.invalid }));
      }
      setSelected(new Set());
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      setAdding(false);
    }
  };

  return (
    <div className="p-4 md:p-6">
      <div className="mb-4">
        <h1 className="flex items-center gap-2 font-semibold text-xl">
          <RadarIcon className="size-5" />
          {t("Target Search")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t("Find hosts in Shodan's public scan database. Shodan is only queried: no traffic goes to the found hosts.")}
        </p>
      </div>

      <Card className="mb-4">
        <CardHeader className="flex flex-row items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            <KeyRoundIcon className="size-4" />
            {t("Shodan API key")}
          </CardTitle>
          {keyConfigured && (
            <Button variant="ghost" size="sm" onClick={clearKey}>
              <Trash2Icon className="size-4" />
              {t("Remove")}
            </Button>
          )}
        </CardHeader>
        <CardContent className="space-y-3">
          {loadingCfg ? (
            <p className="text-muted-foreground text-sm">{t("Loading…")}</p>
          ) : (
            <>
              <div className="flex flex-wrap items-end gap-2">
                <div className="min-w-64 flex-1 space-y-1.5">
                  <Label htmlFor="shodan-key" className="font-normal text-muted-foreground text-sm">
                    {keyConfigured
                      ? t("Configured (key ending in …{hint}). Leave empty to keep it.", { hint: cfg?.key_hint ?? "????" })
                      : t("Enter your Shodan API key")}
                  </Label>
                  <Input
                    id="shodan-key"
                    type="password"
                    autoComplete="off"
                    placeholder={keyConfigured ? t("Configured (leave empty to keep)") : "api.shodan.io key"}
                    value={keyInput}
                    onChange={(e) => setKeyInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") void saveKey();
                    }}
                  />
                </div>
                <Button onClick={saveKey} disabled={savingKey || keyInput.trim() === ""}>
                  {savingKey ? t("Checking…") : keyConfigured ? t("Replace key") : t("Save key")}
                </Button>
              </div>
              {keyError && <p className="text-destructive text-sm">{keyError}</p>}
              {keyUsable && (
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2 text-sm">
                    <Badge variant="secondary">{t("Plan: {plan}", { plan: cfg?.plan || "—" })}</Badge>
                    <Badge variant={creditsLow ? "destructive" : "secondary"}>
                      {t("Query credits left: {count}", { count: cfg?.query_credits ?? 0 })}
                    </Badge>
                    <Badge variant="outline">
                      {t("Searches this month: {count}", { count: cfg?.queries_this_month ?? 0 })}
                    </Badge>
                    <a
                      className="inline-flex items-center gap-1 text-xs underline"
                      href="https://help.shodan.io/the-basics/credit-types-explained"
                      target="_blank"
                      rel="noreferrer"
                    >
                      {t("How Shodan credits work")}
                      <ExternalLinkIcon className="size-3" />
                    </a>
                  </div>
                  <p className="text-muted-foreground text-xs">
                    {t("1 filtered search, or a page after the first, = 1 query credit = 100 results. Credits renew at the start of each month.")}
                    {cfg?.credits_checked_at
                      ? ` ${t("Balance checked: {time}.", { time: formatChecked(cfg.credits_checked_at) })}`
                      : ""}
                  </p>
                  {creditsLow && (
                    <p className="text-destructive text-sm">
                      {t("Few query credits left: keep the queries tight and stay on page 1.")}
                    </p>
                  )}
                </div>
              )}
              {keyConfigured && cfg?.error && !cfg.valid && (
                <p className="text-destructive text-sm">{t("Shodan did not accept the saved key: {error}", { error: cfg.error })}</p>
              )}
              <p className="text-muted-foreground text-xs">
                {t("The key is stored encrypted on the server and is never sent to the browser. Get a key at account.shodan.io.")}
              </p>
            </>
          )}
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <SearchIcon className="size-4" />
            {t("Search")}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap gap-2">
            <Input
              className="min-w-64 flex-1"
              placeholder='org:"Example Inc" country:FR port:443'
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") void runSearch(1);
              }}
              disabled={!keyUsable}
            />
            <Button onClick={() => runSearch(1)} disabled={!keyUsable || searching}>
              <SearchIcon className="size-4" />
              {searching ? t("Searching…") : t("Search")}
            </Button>
            <Button variant="secondary" onClick={askRochester} disabled={!keyUsable || asking}>
              <Bot className="size-4" />
              {asking ? t("Opening…") : t("Ask Rochester")}
            </Button>
          </div>
          <div className="space-y-2">
            {QUICK_FILTER_GROUPS.map((group) => (
              <div key={group.label} className="flex flex-wrap items-center gap-1.5">
                <span className="w-32 shrink-0 text-muted-foreground text-xs">{t(group.label)}</span>
                {group.filters.map((f) => (
                  <Button
                    key={f.token}
                    variant={query.includes(f.token) ? "secondary" : "outline"}
                    size="sm"
                    className="h-7 text-xs"
                    onClick={() => toggleFilter(f.token)}
                    disabled={!keyUsable}
                  >
                    {t(f.label)}
                  </Button>
                ))}
              </div>
            ))}
          </div>
          {!keyUsable && !loadingCfg && (
            <p className="text-muted-foreground text-sm">{t("Add a Shodan API key above to search.")}</p>
          )}
          <p className="text-muted-foreground text-xs">
            {t("Rochester opens a chat, finds the targets and can create and start a task with them.")}
          </p>
          <p className="text-muted-foreground text-xs">
            {t("Use Shodan's normal filter syntax. Examples:")} <code>org:"Acme"</code>, <code>ssl:"acme.com"</code>,{" "}
            <code>product:nginx</code>, <code>country:FR</code>, <code>has_vuln:true</code>.
          </p>
        </CardContent>
      </Card>

      {resp && (
        <Card>
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
            <CardTitle className="text-base">
              {t("{total} results", { total: resp.total.toLocaleString() })}
              <span className="ml-2 font-normal text-muted-foreground text-sm">
                {t("page {page} of {pages}", { page: page, pages: pageCount })}
              </span>
            </CardTitle>
            <div className="flex items-center gap-2">
              <Button variant="outline" size="sm" onClick={() => runSearch(page - 1)} disabled={searching || page <= 1}>
                {t("Previous")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => runSearch(page + 1)}
                disabled={searching || page >= pageCount}
              >
                {t("Next")}
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground text-sm">
                {t("{count} selected", { count: selected.size })}
              </span>
              <label className="flex cursor-pointer items-center gap-1.5 text-sm">
                <Checkbox
                  checked={hideHoneypots}
                  onCheckedChange={(v) => {
                    setHideHoneypots(v === true);
                    setSelected(new Set());
                  }}
                />
                {t("Hide honeypots")}
                {hiddenHoneypots > 0 && (
                  <span className="text-muted-foreground text-xs">
                    ({t("{count} hidden", { count: hiddenHoneypots })})
                  </span>
                )}
              </label>
              <div className="flex-1" />
              <Select value={companyId} onValueChange={setCompanyId}>
                <SelectTrigger className="w-56" size="sm">
                  <SelectValue placeholder={t("Company")} />
                </SelectTrigger>
                <SelectContent>
                  {companies.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button variant="outline" size="sm" onClick={copyIPs} disabled={selected.size === 0}>
                <CopyIcon className="size-4" />
                {t("Copy addresses")}
              </Button>
              <Button size="sm" onClick={addToScope} disabled={adding || selected.size === 0 || companies.length === 0}>
                {adding ? t("Adding…") : t("Add to company scope")}
              </Button>
            </div>

            <div className="overflow-x-auto rounded-md border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-10">
                      <Checkbox
                        checked={visibleResults.length > 0 && selected.size === visibleResults.length}
                        onCheckedChange={(v) => toggleAll(v === true)}
                        aria-label={t("Select all")}
                      />
                    </TableHead>
                    <TableHead>{t("Host")}</TableHead>
                    <TableHead>{t("Organization")}</TableHead>
                    <TableHead>{t("Product")}</TableHead>
                    <TableHead>{t("Country")}</TableHead>
                    <TableHead>{t("Last seen")}</TableHead>
                    <TableHead>{t("CVEs")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleResults.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7} className="text-muted-foreground text-center">
                        {results.length > 0
                          ? t("All hosts on this page are marked as honeypots. Untick Hide honeypots to show them.")
                          : t("No host matches this query.")}
                      </TableCell>
                    </TableRow>
                  ) : (
                    visibleResults.map((r) => {
                      const key = rowKey(r);
                      return (
                        <TableRow key={key} data-state={selected.has(key) ? "selected" : undefined}>
                          <TableCell>
                            <Checkbox
                              checked={selected.has(key)}
                              onCheckedChange={() => toggleRow(key)}
                              aria-label={t("Select {host}", { host: r.ip })}
                            />
                          </TableCell>
                          <TableCell className="font-mono text-xs">
                            <div className="flex items-center gap-1">
                              <span>
                                {r.ip}:{r.port}
                              </span>
                              <Button variant="ghost" size="icon" className="size-6" asChild>
                                <a
                                  href={`https://www.shodan.io/host/${encodeURIComponent(r.ip)}`}
                                  target="_blank"
                                  rel="noreferrer"
                                  aria-label={t("Open in Shodan")}
                                >
                                  <ExternalLinkIcon className="size-3.5" />
                                </a>
                              </Button>
                            </div>
                            {r.hostnames.length > 0 && (
                              <div className="text-muted-foreground">{r.hostnames.slice(0, 3).join(", ")}</div>
                            )}
                            {r.title && <div className="text-muted-foreground truncate">{r.title}</div>}
                          </TableCell>
                          <TableCell className="max-w-48">
                            <div className="truncate">{r.org || r.isp || "—"}</div>
                            {r.os && <div className="text-muted-foreground text-xs">{r.os}</div>}
                          </TableCell>
                          <TableCell className="max-w-40">
                            <div className="truncate">{r.product || "—"}</div>
                            {r.version && <div className="text-muted-foreground text-xs">{r.version}</div>}
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-xs">
                            {r.country_code || "—"}
                            {r.city && <span className="text-muted-foreground"> · {r.city}</span>}
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-xs">{formatSeen(r.last_seen)}</TableCell>
                          <TableCell>
                            {r.vulns.length === 0 ? (
                              <span className="text-muted-foreground text-xs">—</span>
                            ) : (
                              <div className="flex max-w-48 flex-wrap gap-1">
                                {r.vulns.slice(0, 4).map((cve) => (
                                  <Badge key={cve} variant="destructive" className="text-[10px]">
                                    {cve}
                                  </Badge>
                                ))}
                                {r.vulns.length > 4 && (
                                  <span className="text-muted-foreground text-xs">+{r.vulns.length - 4}</span>
                                )}
                              </div>
                            )}
                          </TableCell>
                        </TableRow>
                      );
                    })
                  )}
                </TableBody>
              </Table>
            </div>

            <p className="text-muted-foreground text-xs">
              {t(
                "Adding addresses writes operator-approved scope rules for the company. It does not scan or contact the hosts.",
              )}
            </p>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
