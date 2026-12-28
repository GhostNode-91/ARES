package server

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
)

// Target search (Shodan).
//
// A passive, operator-driven lookup of internet hosts through the Shodan API.
// Shodan only reads its own crawl database: this feature never sends traffic to
// a searched host. Found targets become usable in a task only after the
// operator adds them to a company scope (POST /api/companies/{id}/scope), which
// is the same operator-approved path as any manually entered scope rule.
//
// The API key is stored as the sealed setting "shodan_api_key" and never
// returned to the browser; only a short hint and the account plan are exposed.

const (
	// shodanMaxBodyBytes bounds one Shodan answer. One page of has_vuln:true is
	// about 9 MB, so the bound is well above that.
	shodanMaxBodyBytes = 64 << 20
	settingShodanKey   = "shodan_api_key"
	// settingShodanCredits keeps the last credit reading and this month's usage
	// count, so the operator sees what is left without spending a request each
	// time the page opens.
	settingShodanCredits = "shodan_credits"
	shodanAPIBase        = "https://api.shodan.io"
	shodanHTTPTimeout  = 25 * time.Second
	shodanMaxPage      = 10 // 100 results per page; page 2+ costs 1 query credit each
	shodanMaxQueryLen  = 1024
)

// shodanLimiter enforces the API rate limit of 1 request per second.
type shodanLimiter struct {
	mu   sync.Mutex
	last time.Time
}

func (l *shodanLimiter) wait(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := time.Second - time.Since(l.last); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	l.last = time.Now()
	return nil
}

var shodanRate shodanLimiter

// shodanError is an error reported by the Shodan API with its HTTP status.
type shodanError struct {
	status int
	msg    string
}

func (e *shodanError) Error() string { return e.msg }

// shodanGet calls a Shodan API path and decodes the JSON answer into out. The
// key is sent as a query parameter, so the returned error never carries a URL
// or a transport error string that could contain it.
func shodanGet(ctx context.Context, key, path string, params url.Values, out any) error {
	if err := shodanRate.wait(ctx); err != nil {
		return &shodanError{status: http.StatusGatewayTimeout, msg: "request cancelled"}
	}
	q := url.Values{}
	for k, v := range params {
		q[k] = v
	}
	q.Set("key", key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, shodanAPIBase+path+"?"+q.Encode(), nil)
	if err != nil {
		return &shodanError{status: http.StatusBadGateway, msg: "invalid Shodan request"}
	}
	client := &http.Client{Timeout: shodanHTTPTimeout}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return &shodanError{status: http.StatusGatewayTimeout, msg: "Shodan request timed out"}
		}
		return &shodanError{status: http.StatusBadGateway, msg: "Shodan is unreachable"}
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
		return &shodanError{status: resp.StatusCode, msg: msg}
	}
	// A search that matches banners with many CVEs is large: one page of
	// has_vuln:true answers about 9 MB, because every match carries the details
	// of each CVE. Read the body as a stream, so the size of the answer never
	// truncates the JSON.
	dec := json.NewDecoder(io.LimitReader(resp.Body, shodanMaxBodyBytes))
	if err := dec.Decode(out); err != nil {
		return &shodanError{status: http.StatusBadGateway, msg: "unexpected Shodan response"}
	}
	return nil
}

type shodanInfo struct {
	Plan         string `json:"plan"`
	QueryCredits int    `json:"query_credits"`
	ScanCredits  int    `json:"scan_credits"`
}

type targetSearchConfigDTO struct {
	Configured   bool   `json:"configured"`
	KeyHint      string `json:"key_hint,omitempty"`
	Valid        bool   `json:"valid"`
	Plan         string `json:"plan,omitempty"`
	QueryCredits int    `json:"query_credits"`
	ScanCredits  int    `json:"scan_credits"`
	// QueriesThisMonth counts the searches ARTEX sent this month; each one costs
	// 1 query credit. CreditsCheckedAt is when Shodan last confirmed the balance.
	QueriesThisMonth int    `json:"queries_this_month"`
	CreditsCheckedAt string `json:"credits_checked_at,omitempty"`
	Error            string `json:"error,omitempty"`
}

// shodanCreditState is the saved counter: the last balance Shodan reported and
// how many searches ARTEX ran in the current month.
type shodanCreditState struct {
	Plan         string    `json:"plan,omitempty"`
	QueryCredits int       `json:"query_credits"`
	ScanCredits  int       `json:"scan_credits"`
	CheckedAt    time.Time `json:"checked_at"`
	Month        string    `json:"month,omitempty"`
	Queries      int       `json:"queries"`
}

// shodanMonth is the Shodan billing month key; credits renew at its start.
func shodanMonth() string { return time.Now().UTC().Format("2006-01") }

// shodanCreditSnapshot reads the saved counter. A new month resets the local
// usage count but keeps the last reported balance until Shodan answers again.
func (s *Server) shodanCreditSnapshot() shodanCreditState {
	if s.m.pg == nil {
		return shodanCreditState{}
	}
	raw, ok, err := s.m.pg.GetSetting(settingShodanCredits)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return shodanCreditState{}
	}
	var st shodanCreditState
	if json.Unmarshal([]byte(raw), &st) != nil {
		return shodanCreditState{}
	}
	if st.Month != shodanMonth() {
		st.Month = shodanMonth()
		st.Queries = 0
	}
	return st
}

func (s *Server) saveShodanCredits(st shodanCreditState) {
	if s.m.pg == nil {
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = s.m.pg.SetSetting(settingShodanCredits, string(raw))
}

// shodanSearchCost returns 1 when Shodan charges a query credit: the query
// holds a filter (a name:value token outside quotes), or a page after the first
// is asked for. A plain keyword on page 1 is free.
func shodanSearchCost(query string, page int) int {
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

// chargeShodanSearch counts a search against this month and refreshes the
// balance from api-info (which costs no credit). If api-info fails the saved
// balance is lowered by the cost, so the counter never overstates what is left.
func (s *Server) chargeShodanSearch(ctx context.Context, cost int) int {
	st := s.shodanCreditSnapshot()
	st.Month = shodanMonth()
	st.Queries += cost
	st.QueryCredits -= cost
	if key, err := s.storedShodanKey(); err == nil && key != "" {
		var info shodanInfo
		if err := shodanGet(ctx, key, "/api-info", nil, &info); err == nil {
			st.Plan = info.Plan
			st.QueryCredits = info.QueryCredits
			st.ScanCredits = info.ScanCredits
			st.CheckedAt = time.Now().UTC()
		}
	}
	s.saveShodanCredits(st)
	return st.QueryCredits
}

// shodanCreditsLeft returns the saved query-credit balance, and charges the
// search that just ran when cost is above zero. The Rochester agent calls it
// through a getter, so its searches are counted too.
func (s *Server) shodanCreditsLeft(ctx context.Context, cost int) (int, error) {
	if cost > 0 {
		return s.chargeShodanSearch(ctx, cost), nil
	}
	return s.shodanCreditSnapshot().QueryCredits, nil
}

// writeShodanErr maps a Shodan failure to an HTTP status without echoing the key.
func writeShodanErr(w http.ResponseWriter, err error) {
	if se, ok := err.(*shodanError); ok {
		switch se.status {
		case http.StatusUnauthorized, http.StatusForbidden:
			writeErr(w, http.StatusBadRequest, "Shodan rejected the API key: "+se.msg)
		case http.StatusTooManyRequests:
			writeErr(w, http.StatusTooManyRequests, "Shodan rate limit reached, try again in a moment")
		case http.StatusGatewayTimeout:
			writeErr(w, http.StatusGatewayTimeout, se.msg)
		default:
			writeErr(w, http.StatusBadGateway, "Shodan error: "+se.msg)
		}
		return
	}
	writeErr(w, http.StatusBadGateway, "Shodan request failed")
}

// storedShodanKey returns the saved key, or "" when none is set.
func (s *Server) storedShodanKey() (string, error) {
	if s.m.pg == nil {
		return "", nil
	}
	v, ok, err := s.m.pg.GetSetting(settingShodanKey)
	if err != nil || !ok {
		return "", err
	}
	return strings.TrimSpace(v), nil
}

// shodanInfoFor calls api-info for key and builds the config DTO.
func (s *Server) shodanInfoFor(ctx context.Context, key string) targetSearchConfigDTO {
	cfg := targetSearchConfigDTO{Configured: true}
	if len(key) >= 4 {
		cfg.KeyHint = key[len(key)-4:]
	}
	var info shodanInfo
	if err := shodanGet(ctx, key, "/api-info", nil, &info); err != nil {
		cfg.Error = err.Error()
		return cfg
	}
	cfg.Valid = true
	cfg.Plan = info.Plan
	cfg.QueryCredits = info.QueryCredits
	cfg.ScanCredits = info.ScanCredits
	st := s.shodanCreditSnapshot()
	st.Plan = info.Plan
	st.QueryCredits = info.QueryCredits
	st.ScanCredits = info.ScanCredits
	st.CheckedAt = time.Now().UTC()
	st.Month = shodanMonth()
	s.saveShodanCredits(st)
	cfg.QueriesThisMonth = st.Queries
	cfg.CreditsCheckedAt = st.CheckedAt.Format(time.RFC3339)
	return cfg
}

// GET /api/target-search/config
func (s *Server) targetSearchConfig(w http.ResponseWriter, r *http.Request) {
	if s.m.pg == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	key, err := s.storedShodanKey()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if key == "" {
		writeJSON(w, 200, targetSearchConfigDTO{})
		return
	}
	writeJSON(w, 200, s.shodanInfoFor(r.Context(), key))
}

// PUT /api/target-search/config — saves the Shodan API key after Shodan accepts
// it. clear=true removes the stored key.
func (s *Server) targetSearchSaveKey(w http.ResponseWriter, r *http.Request) {
	if s.m.pg == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	var req struct {
		APIKey string `json:"api_key"`
		Clear  bool   `json:"clear"`
	}
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	if req.Clear {
		if err := s.m.pg.SetSetting(settingShodanKey, ""); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, targetSearchConfigDTO{})
		return
	}
	key := strings.TrimSpace(req.APIKey)
	if key == "" {
		writeErr(w, http.StatusBadRequest, "api_key is required")
		return
	}
	if len(key) > 128 || strings.ContainsAny(key, " \t\r\n") {
		writeErr(w, http.StatusBadRequest, "api_key is not a valid Shodan API key")
		return
	}
	if isMaskedSecret(key) {
		writeErr(w, http.StatusBadRequest, "api_key is required")
		return
	}
	cfg := s.shodanInfoFor(r.Context(), key)
	if !cfg.Valid {
		writeErr(w, http.StatusBadRequest, "Shodan rejected the API key: "+cfg.Error)
		return
	}
	if err := s.m.pg.SetSetting(settingShodanKey, key); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, cfg)
}

type shodanSearchResult struct {
	IP          string   `json:"ip"`
	Port        int      `json:"port"`
	Transport   string   `json:"transport"`
	Product     string   `json:"product,omitempty"`
	Version     string   `json:"version,omitempty"`
	Org         string   `json:"org,omitempty"`
	ISP         string   `json:"isp,omitempty"`
	OS          string   `json:"os,omitempty"`
	CountryCode string   `json:"country_code,omitempty"`
	CountryName string   `json:"country_name,omitempty"`
	City        string   `json:"city,omitempty"`
	Hostnames   []string `json:"hostnames"`
	Domains     []string `json:"domains"`
	LastSeen    string   `json:"last_seen,omitempty"`
	Title       string   `json:"title,omitempty"`
	Vulns       []string `json:"vulns"`
	Tags        []string `json:"tags"`
}

// POST /api/target-search/search — runs a Shodan host search. Reads only
// Shodan's database; nothing is sent to the found hosts.
func (s *Server) targetSearchRun(w http.ResponseWriter, r *http.Request) {
	if s.m.pg == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	var req struct {
		Query string `json:"query"`
		Page  int    `json:"page"`
	}
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeErr(w, http.StatusBadRequest, "query is required")
		return
	}
	if len(query) > shodanMaxQueryLen {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("query is longer than %d characters", shodanMaxQueryLen))
		return
	}
	if strings.ContainsAny(query, "\x00\r\n") {
		writeErr(w, http.StatusBadRequest, "query contains a control character")
		return
	}
	page := req.Page
	if page < 1 {
		page = 1
	}
	if page > shodanMaxPage {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("page must be between 1 and %d", shodanMaxPage))
		return
	}
	key, err := s.storedShodanKey()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if key == "" {
		writeErr(w, http.StatusBadRequest, "no Shodan API key is configured")
		return
	}
	var resp struct {
		Total   int `json:"total"`
		Matches []struct {
			IPStr     string   `json:"ip_str"`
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
			Tags      []string `json:"tags"`
			Vulns     any      `json:"vulns"`
			Location  *struct {
				CountryCode string `json:"country_code"`
				CountryName string `json:"country_name"`
				City        string `json:"city"`
			} `json:"location"`
			HTTP *struct {
				Title string `json:"title"`
			} `json:"http"`
		} `json:"matches"`
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("page", strconv.Itoa(page))
	if err := shodanGet(r.Context(), key, "/shodan/host/search", params, &resp); err != nil {
		writeShodanErr(w, err)
		return
	}
	out := make([]shodanSearchResult, 0, len(resp.Matches))
	for _, m := range resp.Matches {
		item := shodanSearchResult{
			IP:        m.IPStr,
			Port:      m.Port,
			Transport: m.Transport,
			Product:   m.Product,
			Version:   m.Version,
			Org:       m.Org,
			ISP:       m.ISP,
			OS:        m.OS,
			LastSeen:  m.Timestamp,
			Hostnames: nonNilStrings(m.Hostnames),
			Domains:   nonNilStrings(m.Domains),
			Tags:      nonNilStrings(m.Tags),
			Vulns:     shodanVulnKeys(m.Vulns),
		}
		if m.Location != nil {
			item.CountryCode = m.Location.CountryCode
			item.CountryName = m.Location.CountryName
			item.City = m.Location.City
		}
		if m.HTTP != nil {
			item.Title = m.HTTP.Title
		}
		out = append(out, item)
	}
	// Count what this search cost (0 for a plain keyword on page 1) and refresh
	// the saved balance from Shodan.
	left := s.chargeShodanSearch(r.Context(), shodanSearchCost(query, page))
	st := s.shodanCreditSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"total":              resp.Total,
		"page":               page,
		"query":              query,
		"results":            out,
		"query_credits_left": left,
		"queries_this_month": st.Queries,
	})
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// shodanVulnKeys reads the "vulns" field, which is usually a map of CVE id to
// details but may be a list or null.
func shodanVulnKeys(v any) []string {
	var out []string
	switch t := v.(type) {
	case map[string]any:
		out = make([]string, 0, len(t))
		for k := range t {
			out = append(out, k)
		}
		sort.Strings(out)
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	if len(out) > 20 {
		out = out[:20]
	}
	if out == nil {
		out = []string{}
	}
	return out
}
