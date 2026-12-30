package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	xproxy "golang.org/x/net/proxy"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/traffic"
)

// proxyView is what the UI receives: the address is always masked.
type proxyView struct {
	ID             int64      `json:"id"`
	Label          string     `json:"label"`
	Address        string     `json:"address"`
	Enabled        bool       `json:"enabled"`
	Active         bool       `json:"active"`
	LastCheckAt    *time.Time `json:"last_check_at,omitempty"`
	LastCheckOK    *bool      `json:"last_check_ok,omitempty"`
	LastCheckError string     `json:"last_check_error,omitempty"`
	ExitIP         string     `json:"exit_ip,omitempty"`
}

// maskProxyAddr hides the credentials of a proxy URL and never returns the raw
// value. Unparseable input degrades to a fixed placeholder.
func maskProxyAddr(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "***"
	}
	out := u.Scheme + "://***@" + u.Hostname()
	if port := u.Port(); port != "" {
		out += ":" + port
	}
	return out
}

// scrubProxyError removes the proxy credentials and address from an error text
// before it is stored or returned.
func scrubProxyError(raw string, err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if u, perr := url.Parse(strings.TrimSpace(raw)); perr == nil {
		for _, secret := range []string{raw, u.Host, u.User.String()} {
			if secret != "" {
				msg = strings.ReplaceAll(msg, secret, "")
			}
		}
		if pw, ok := u.User.Password(); ok && pw != "" {
			msg = strings.ReplaceAll(msg, pw, "")
		}
		msg = strings.ReplaceAll(msg, u.User.Username(), "")
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		msg = "the check failed"
	}
	return msg
}

func proxyViews(list []*db.PoolProxy) []proxyView {
	out := make([]proxyView, 0, len(list))
	for _, p := range list {
		out = append(out, proxyView{
			ID: p.ID, Label: p.Label, Address: maskProxyAddr(p.Address),
			Enabled: p.Enabled, Active: p.Active,
			LastCheckAt: p.LastCheckAt, LastCheckOK: p.LastCheckOK,
			LastCheckError: p.LastCheckError, ExitIP: p.ExitIP,
		})
	}
	return out
}

// proxyList returns every saved proxy with its masked address.
func (s *Server) proxyList(w http.ResponseWriter, _ *http.Request) {
	list, err := s.m.pg.ListProxies()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"proxies": proxyViews(list), "max": db.ProxyPoolMax})
}

// proxyCreate saves one proxy. It is never activated by adding.
func (s *Server) proxyCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Label   string `json:"label"`
		Address string `json:"address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid JSON body")
		return
	}
	addr := strings.TrimSpace(req.Address)
	if _, err := traffic.ValidateProxyURL(addr); err != nil {
		writeErr(w, 400, "invalid proxy address (use http://, https:// or socks5:// with a host)")
		return
	}
	label := strings.TrimSpace(req.Label)
	if len(label) > 80 {
		label = label[:80]
	}
	id, err := s.m.pg.AddProxy(label, addr)
	if err != nil {
		writeErr(w, proxyPoolStatus(err), err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

// proxyImport accepts one proxy per line: "address" or "label|address".
// Blank lines, comment lines, invalid addresses and duplicates are skipped.
func (s *Server) proxyImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid JSON body")
		return
	}
	added, skipped, full := 0, 0, false
	for _, line := range strings.Split(req.Text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		label, addr := "", line
		if i := strings.Index(line, "|"); i >= 0 {
			label, addr = strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		}
		if _, err := traffic.ValidateProxyURL(addr); err != nil {
			skipped++
			continue
		}
		if len(label) > 80 {
			label = label[:80]
		}
		if _, err := s.m.pg.AddProxy(label, addr); err != nil {
			if errors.Is(err, db.ErrProxyPoolFull) {
				full = true
				break
			}
			skipped++
			continue
		}
		added++
	}
	writeJSON(w, 200, map[string]any{"added": added, "skipped": skipped, "pool_full": full})
}

// proxyCheck dials through one proxy and records the exit IP.
func (s *Server) proxyCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := proxyID(r)
	if !ok {
		writeErr(w, 400, "invalid proxy id")
		return
	}
	p, err := s.m.pg.ProxyByID(id)
	if err != nil {
		writeErr(w, proxyPoolStatus(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	exitIP, checkErr := checkProxyExit(ctx, p.Address)
	msg := scrubProxyError(p.Address, checkErr)
	if err := s.m.pg.RecordProxyCheck(id, checkErr == nil, exitIP, msg); err != nil {
		log.Printf("[proxy-pool] record check %d: %v", id, err)
	}
	writeJSON(w, 200, map[string]any{"ok": checkErr == nil, "exit_ip": exitIP, "error": msg})
}

// proxyActivate makes one proxy the global egress proxy. The traffic MITM and
// the capture-off path (bash env / WebFetch) pick it up like a hand-typed one.
func (s *Server) proxyActivate(w http.ResponseWriter, r *http.Request) {
	id, ok := proxyID(r)
	if !ok {
		writeErr(w, 400, "invalid proxy id")
		return
	}
	p, err := s.m.pg.ProxyByID(id)
	if err != nil {
		writeErr(w, proxyPoolStatus(err), err.Error())
		return
	}
	if !p.Enabled {
		writeErr(w, 409, db.ErrProxyPoolDisabled.Error())
		return
	}
	if err := s.m.SetGlobalProxy(p.Address); err != nil {
		writeErr(w, 400, scrubProxyError(p.Address, err))
		return
	}
	if err := s.m.pg.SetProxyActive(id); err != nil {
		_ = s.m.pg.ClearProxyActive()
		writeErr(w, proxyPoolStatus(err), err.Error())
		return
	}
	s.rebuildAgentsForEgress()
	s.proxyList(w, r)
}

// proxyUpdate toggles one proxy on or off.
func (s *Server) proxyUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := proxyID(r)
	if !ok {
		writeErr(w, 400, "invalid proxy id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid JSON body")
		return
	}
	if req.Enabled == nil {
		writeErr(w, 400, "nothing to update")
		return
	}
	if err := s.m.pg.SetProxyEnabled(id, *req.Enabled); err != nil {
		writeErr(w, proxyPoolStatus(err), err.Error())
		return
	}
	s.proxyList(w, r)
}

// proxyDelete removes one saved proxy.
func (s *Server) proxyDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := proxyID(r)
	if !ok {
		writeErr(w, 400, "invalid proxy id")
		return
	}
	if err := s.m.pg.DeleteProxy(id); err != nil {
		writeErr(w, proxyPoolStatus(err), err.Error())
		return
	}
	s.proxyList(w, r)
}

func proxyID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func proxyPoolStatus(err error) int {
	switch {
	case errors.Is(err, db.ErrProxyPoolNotFound):
		return 404
	case errors.Is(err, db.ErrProxyPoolActive), errors.Is(err, db.ErrProxyPoolDisabled),
		errors.Is(err, db.ErrProxyPoolFull), errors.Is(err, db.ErrProxyPoolDuplicate):
		return 409
	}
	return 500
}

// rebuildAgentsForEgress rebuilds the agents so a new global proxy reaches the
// capture-off path (bash env / WebFetch).
func (s *Server) rebuildAgentsForEgress() {
	s.cfgMu.Lock()
	cfg, on := s.llmCfg, s.llmOn
	s.cfgMu.Unlock()
	if !on {
		return
	}
	if err := s.applyLLM(cfg); err != nil {
		log.Printf("[proxy-pool] agent rebuild after proxy change: %v", err)
	}
}

// checkProxyExit fetches an echo service through raw and returns the exit IP.
func checkProxyExit(ctx context.Context, raw string) (string, error) {
	u, err := traffic.ValidateProxyURL(raw)
	if err != nil {
		return "", err
	}
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   true,
	}
	if u.Scheme == "socks5" {
		tr.DialContext = socks5DialContext(u)
	} else {
		tr.Proxy = http.ProxyURL(u)
	}
	client := &http.Client{Transport: tr, Timeout: 20 * time.Second}
	var lastErr error
	for _, target := range []string{"https://api.ipify.org", "https://icanhazip.com", "https://ifconfig.me/ip"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		ip := strings.TrimSpace(string(body))
		if resp.StatusCode == http.StatusOK && net.ParseIP(ip) != nil {
			return ip, nil
		}
		lastErr = errors.New("the exit check did not return an IP address")
	}
	if lastErr == nil {
		lastErr = errors.New("no exit check endpoint answered")
	}
	return "", lastErr
}

// socks5DialContext builds an x/net proxy dialer that honours the context.
func socks5DialContext(u *url.URL) func(ctx context.Context, network, addr string) (net.Conn, error) {
	var auth *xproxy.Auth
	if u.User != nil {
		pw, _ := u.User.Password()
		auth = &xproxy.Auth{User: u.User.Username(), Password: pw}
	}
	var dialer xproxy.Dialer = xproxy.Direct
	if auth != nil {
		if d, err := xproxy.SOCKS5("tcp", u.Host, auth, xproxy.Direct); err == nil {
			dialer = d
		}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		type result struct {
			conn net.Conn
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			c, err := dialer.Dial(network, addr)
			ch <- result{c, err}
		}()
		select {
		case r := <-ch:
			return r.conn, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
