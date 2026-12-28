package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	actool "github.com/Autumn-27/norma/tool"
)

// Shodan target search, exposed to the Rochester agent.
//
// The agent reads Shodan's public scan database to choose the best candidate
// target for an engagement. Shodan is the only destination: the tool never
// contacts a host it returns. The API key belongs to the operator and is stored
// sealed by the server; here it is read through a getter, so it never reaches the
// agent's prompt or the transcript.

// SetShodanKey wires the operator's stored Shodan API key into this ToolSet.
// nil = the tool reports that no key is configured.
func (t *ToolSet) SetShodanKey(fn func(context.Context) (string, error)) { t.shodanKey = fn }

// SetShodanCredits wires the saved query-credit balance into this ToolSet, so
// each search answer can say how much of the plan is left. The getter also
// charges the search that just ran: 1 credit for a filtered query or a page
// after the first, 0 for a plain keyword on page 1.
func (t *ToolSet) SetShodanCredits(fn func(context.Context, int) (int, error)) {
	t.shodanCredits = fn
}

// shodanCost mirrors the server's rule for what Shodan charges: a filter
// (name:value outside quotes) or a page after the first costs 1 query credit.
func shodanCost(query string, page int) int {
	if page > 1 {
		return 1
	}
	inQuote := false
	for _, r := range query {
		switch r {
		case '"':
			inQuote = !inQuote
		case ':':
			if !inQuote {
				return 1
			}
		}
	}
	return 0
}

const (
	shodanSearchURL   = "https://api.shodan.io/shodan/host/search"
	shodanTimeout     = 25 * time.Second
	shodanMaxPage     = 10
	shodanMaxQueryLen = 1024
)

// shodanRate keeps the agent to Shodan's limit of one request per second.
var shodanRate struct {
	mu   sync.Mutex
	last time.Time
}

func shodanSearch(ctx context.Context, key, query string, page int) (map[string]any, error) {
	shodanRate.mu.Lock()
	if d := time.Second - time.Since(shodanRate.last); d > 0 {
		timer := time.NewTimer(d)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			shodanRate.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	shodanRate.last = time.Now()
	shodanRate.mu.Unlock()

	q := url.Values{}
	q.Set("key", key)
	q.Set("query", query)
	q.Set("page", strconv.Itoa(page))
	cctx, cancel := context.WithTimeout(ctx, shodanTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, shodanSearchURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("invalid Shodan request")
	}
	resp, err := (&http.Client{Timeout: shodanTimeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("Shodan is unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		msg := strings.TrimSpace(e.Error)
		if msg == "" {
			msg = fmt.Sprintf("Shodan answered HTTP %d", resp.StatusCode)
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, fmt.Errorf("Shodan rejected the saved API key: %s", msg)
		case http.StatusTooManyRequests:
			return nil, fmt.Errorf("Shodan rate limit reached, try again in a moment")
		}
		return nil, fmt.Errorf("Shodan error: %s", msg)
	}
	var raw struct {
		Total   int `json:"total"`
		Matches []struct {
			IP        string   `json:"ip_str"`
			Port      int      `json:"port"`
			Transport string   `json:"transport"`
			Product   string   `json:"product"`
			Version   string   `json:"version"`
			Org       string   `json:"org"`
			ISP       string   `json:"isp"`
			OS        string   `json:"os"`
			Hostnames []string `json:"hostnames"`
			Domains   []string `json:"domains"`
			Timestamp string   `json:"timestamp"`
			Vulns     any      `json:"vulns"`
			Location  *struct {
				CountryCode string `json:"country_code"`
				CountryName string `json:"country_name"`
				City        string `json:"city"`
			} `json:"location"`
			HTTP *struct {
				Title  string `json:"title"`
				Server string `json:"server"`
			} `json:"http"`
		} `json:"matches"`
	}
	// A page of has_vuln:true answers about 9 MB (CVE details per match), so the
	// body is decoded as a stream and never capped at the buffer size.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("unexpected Shodan response")
	}
	results := make([]map[string]any, 0, len(raw.Matches))
	for _, m := range raw.Matches {
		item := map[string]any{
			"ip":        m.IP,
			"port":      m.Port,
			"product":   m.Product,
			"version":   m.Version,
			"org":       m.Org,
			"isp":       m.ISP,
			"os":        m.OS,
			"last_seen": strings.Replace(strings.TrimSpace(m.Timestamp), "T", " ", 1),
		}
		if m.Transport != "" {
			item["transport"] = m.Transport
		}
		if len(m.Hostnames) > 0 {
			item["hostnames"] = firstN(m.Hostnames, 3)
		}
		if len(m.Domains) > 0 {
			item["domains"] = firstN(m.Domains, 3)
		}
		if m.Location != nil {
			item["country"] = m.Location.CountryCode
			item["city"] = m.Location.City
		}
		if m.HTTP != nil {
			item["http_title"] = m.HTTP.Title
			item["http_server"] = m.HTTP.Server
		}
		if cves := shodanCVEs(m.Vulns); len(cves) > 0 {
			item["cves"] = cves
		}
		results = append(results, item)
	}
	return map[string]any{
		"total":   raw.Total,
		"page":    page,
		"pages":   minInt(shodanMaxPage, maxInt(1, (raw.Total+99)/100)),
		"query":   query,
		"results": results,
	}, nil
}

// shodanCVEs reads the vulns field: a map of CVE id to details, a list, or null.
func shodanCVEs(v any) []string {
	var out []string
	switch t := v.(type) {
	case map[string]any:
		for k := range t {
			out = append(out, k)
		}
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return firstN(out, 6)
}

func firstN(in []string, n int) []string {
	if len(in) > n {
		return in[:n]
	}
	return in
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// RochesterTools is the default tool set of the target-selection agent: it
// searches Shodan, then records the chosen hosts as company scope.
func (t *ToolSet) RochesterTools() []actool.CoreTool {
	return []actool.CoreTool{
		t.searchShodan(),
		t.addCompanyScope(),
		t.listCompanies(),
		t.listAssets(),
	}
}

// searchShodan is the agent tool: one page of a Shodan host search.
func (t *ToolSet) searchShodan() actool.CoreTool {
	return readTool(
		"search_shodan",
		"Search Shodan's public scan database to find candidate targets. Passive: Shodan is queried, no traffic goes to the hosts found.\n"+
			"Use any Shodan filter in `query`: org:\"Acme\", ssl:\"acme.com\", ssl.cert.subject.CN, product:nginx, port:443, country:FR, city:Paris, asn:AS12345, net:203.0.113.0/24, http.title:\"login\", http.status:200, os:\"Windows\", hostname:example.com, has_vuln:true (singular, `has_vulns` matches nothing), vuln:CVE-2021-44228.\n"+
			"One page = 100 results. Every filtered search, and every page after the first, costs 1 query credit of the operator's plan; pages are 1 to 10. Ask for the account plan if credits may be short.",
		obj(map[string]any{
			"query": str("Shodan query with filters, e.g. org:\"Acme\" product:fortinet country:FR has_vuln:true"),
			"page":  map[string]any{"type": "integer", "description": "result page, 1 to 10 (default 1)", "minimum": 1, "maximum": shodanMaxPage},
		}, "query"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Query string `json:"query"`
				Page  int    `json:"page"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			query := strings.TrimSpace(a.Query)
			if query == "" {
				return actool.Errorf("query is required"), nil
			}
			if len(query) > shodanMaxQueryLen {
				return actool.Errorf(fmt.Sprintf("query is longer than %d characters", shodanMaxQueryLen)), nil
			}
			page := a.Page
			if page < 1 {
				page = 1
			}
			if page > shodanMaxPage {
				return actool.Errorf(fmt.Sprintf("page must be between 1 and %d", shodanMaxPage)), nil
			}
			if t.shodanKey == nil {
				return actool.Errorf("search_shodan is not available here: no Shodan key source is configured"), nil
			}
			key, err := t.shodanKey(ctx)
			if err != nil {
				return actool.Errorf("could not read the Shodan API key: " + err.Error()), nil
			}
			if strings.TrimSpace(key) == "" {
				return actool.Errorf("no Shodan API key is saved. Ask the operator to paste one on the Target Search page (Functions → Target Search), then try again."), nil
			}
			out, err := shodanSearch(ctx, key, query, page)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			// Tell the agent what is left of the plan: 1 credit per filtered search
			// or page past the first. Free when the counter is not wired.
			if t.shodanCredits != nil {
				if left, err := t.shodanCredits(ctx, shodanCost(query, page)); err == nil {
					out["query_credits_left"] = left
				}
			}
			return jsonResult(out)
		},
	)
}
