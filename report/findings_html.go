package report

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
)

func esc(s string) string { return html.EscapeString(strings.TrimSpace(s)) }

// FindingsHTML renders a self-contained, print-friendly HTML report of the
// findings (the operator can print it to PDF from any browser).
func FindingsHTML(fs []*db.DBFinding, generatedAt time.Time) []byte {
	items := append([]*db.DBFinding(nil), fs...)
	sortFindingsForExport(items)

	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>ARES Findings Report</title><style>
body{font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;max-width:960px;margin:32px auto;padding:0 20px;color:#111827;line-height:1.45}
h1{font-size:24px;margin:0 0 4px}h2{font-size:18px;margin:24px 0 8px;border-bottom:1px solid #e5e7eb;padding-bottom:4px}
.meta{color:#6b7280;font-size:13px;margin-bottom:16px}.finding{border:1px solid #e5e7eb;border-radius:8px;padding:14px 16px;margin:12px 0;break-inside:avoid}
.sev{display:inline-block;border-radius:4px;padding:1px 7px;font-size:11px;font-weight:700;text-transform:uppercase;color:#fff}
.critical{background:#b91c1c}.high{background:#dc2626}.medium{background:#d97706}.low{background:#475569}.info{background:#6b7280}
pre{background:#f3f4f6;border-radius:6px;padding:10px;white-space:pre-wrap;word-break:break-word;font-size:12px}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace}.label{font-weight:600;color:#374151}
table{border-collapse:collapse;margin:10px 0}td,th{border:1px solid #e5e7eb;padding:4px 10px;font-size:13px;text-align:left}
@media print{body{margin:0;max-width:none}}
</style></head><body>`)
	b.WriteString(`<h1>ARES — Vulnerability Findings Report</h1>`)
	fmt.Fprintf(&b, `<div class="meta">Generated at %s · %d findings</div>`, esc(generatedAt.Format("2006-01-02 15:04:05")), len(items))

	counts := map[string]int{}
	for _, f := range items {
		counts[f.Severity]++
	}
	b.WriteString(`<table><tr><th>Critical</th><th>High</th><th>Medium</th><th>Low</th></tr><tr>`)
	for _, k := range []string{"critical", "high", "medium", "low"} {
		fmt.Fprintf(&b, `<td>%d</td>`, counts[k])
	}
	b.WriteString(`</tr></table>`)

	if len(items) == 0 {
		b.WriteString(`<p>No matching vulnerabilities.</p>`)
	} else {
		b.WriteString(`<h2>Vulnerability details</h2>`)
		for i, f := range items {
			sev := strings.ToLower(nz(f.Severity, "info"))
			if sev != "critical" && sev != "high" && sev != "medium" && sev != "low" {
				sev = "info"
			}
			fmt.Fprintf(&b, `<div class="finding"><h3>%d. <span class="sev %s">%s</span> %s</h3>`, i+1, sev, esc(strings.ToUpper(nz(f.Severity, "info"))), esc(findingTitle(f)))
			if f.VulnClass != "" {
				fmt.Fprintf(&b, `<p><span class="label">Class:</span> %s</p>`, esc(f.VulnClass))
			}
			fmt.Fprintf(&b, `<p><span class="label">Status:</span> %s · <span class="label">Report stage:</span> %s</p>`, esc(nz(f.Status, "pending")), esc(nz(f.ReportState, "none")))
			if desc := strings.TrimSpace(f.TaskDescription); desc != "" {
				fmt.Fprintf(&b, `<p><span class="label">Task:</span> %s</p>`, esc(desc))
			}
			if s := strings.TrimSpace(f.Summary); s != "" {
				fmt.Fprintf(&b, `<p>%s</p>`, esc(s))
			}
			if e := strings.TrimSpace(f.Evidence); e != "" {
				fmt.Fprintf(&b, `<p class="label">Evidence</p><pre>%s</pre>`, esc(e))
			}
			if r := strings.TrimSpace(f.Report); r != "" {
				fmt.Fprintf(&b, `<p class="label">Detailed report</p><pre>%s</pre>`, esc(r))
			}
			b.WriteString(`</div>`)
		}
	}
	b.WriteString(`</body></html>`)
	return []byte(b.String())
}
