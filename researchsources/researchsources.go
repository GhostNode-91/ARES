// Package researchsources lists the public vulnerability databases a task may
// read.
//
// A sandbox task builds findings from public CVE data: the CVE record, the NVD
// entry, the OSV advisory, the GitHub advisory, the EUVD entry, the CISA KEV
// catalog and the EPSS score. Those sites are read-only reference pages, not
// targets: they hold no data about the audited scope and they answer the same
// way for everyone. Reading them needs no operator decision, so every task's
// egress allowlist accepts them even when the task scope is empty or its
// scope rows are still waiting for approval.
//
// The list stays narrow on purpose. A domain entry covers the domain and its
// subdomains (sandbox/policy.go), so an entry is a whole site: github.com is in
// the list because the GitHub advisory database lives there, and that also
// covers the code hosting of the same site.
//
// ARTEX_RESEARCH_SOURCES replaces the list when it is set to a comma-separated
// list of domains, and removes it when it is set to "off" or "none" (then only
// the approved scope grants egress).
package researchsources

import (
	"os"
	"strings"
)

// defaults are the sites the packaged list covers.
var defaults = []string{
	"cve.org",                   // CVE Program records (MITRE)
	"www.cve.org",               // canonical CVE record site
	"cve.mitre.org",             // legacy MITRE CVE records
	"cveawg.mitre.org",          // CVE Services API (MITRE)
	"nvd.nist.gov",              // NVD
	"osv.dev",                   // OSV.dev
	"github.com",                // GitHub Advisory Database
	"raw.githubusercontent.com", // GitHub raw source and advisory files
	"euvd.enisa.europa.eu",      // EUVD
	"www.cisa.gov",              // CISA KEV catalog
	"first.org",                 // EPSS (first.org/epss)
	"socradar.com",              // SOCRadar CVE
	"cvedetails.com",            // CVE Details
	"vuldb.com",                 // VulDB
	"cvefeed.io",                // CVEfeed
	"exploit-db.com",            // Exploit-DB
	"packetstormsecurity.com",   // Packet Storm advisories
	"snyk.io",                   // Snyk vulnerability DB
	"security.snyk.io",          // Snyk vulnerability DB (host)
	"advisories.gitlab.com",     // GitLab advisories
	"security-tracker.debian.org", // Debian security tracker
	"ubuntu.com",                // Ubuntu CVE tracker
	"access.redhat.com",         // Red Hat CVE pages
	"msrc.microsoft.com",        // Microsoft security advisories
	"learn.microsoft.com",       // Microsoft docs / advisories
	"support.microsoft.com",     // Microsoft KB / advisories
	"rdap.org",                  // RDAP bootstrap (WHOIS over HTTPS)
	"rdap.arin.net",             // ARIN RDAP
	"rdap.db.ripe.net",          // RIPE NCC RDAP
	"rdap.apnic.net",            // APNIC RDAP
	"rdap.lacnic.net",           // LACNIC RDAP
	"rdap.afrinic.net",          // AFRINIC RDAP
}

// envName overrides the list. It is read on every call, so a task picks up a
// changed value at its next tool call.
const envName = "ARTEX_RESEARCH_SOURCES"

// Domains returns the domains an egress allowlist always accepts. The caller
// owns the returned slice.
func Domains() []string {
	if raw, ok := os.LookupEnv(envName); ok {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "", "off", "none":
			// "off" and "none" disable the list. An empty value is treated like
			// unset, so a blank variable in a compose file keeps the defaults.
			if strings.TrimSpace(raw) != "" {
				return nil
			}
		default:
			return splitList(raw)
		}
	}
	return append([]string(nil), defaults...)
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		part = strings.TrimPrefix(part, "*.")
		part = strings.TrimPrefix(part, ".")
		part = strings.TrimSuffix(part, ".")
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
