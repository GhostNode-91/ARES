package server

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// Network addresses a second device can use.
//
// The operator opens ARES on a phone or a tablet through the machine's LAN
// address, but nothing in the UI says which address that is: the setup lives in
// ARTEX_BIND_ADDR and in the compose port mapping only.
//
// ARES itself cannot find that address by asking the kernel: it runs in a
// container, so its own interfaces are the Docker bridges (172.x), not the
// machine's network card. Guessing there would print an address a phone cannot
// reach. So this endpoint reports two things it knows for certain:
//
//   - the host part of the request, which is the address that already works for
//     the browser making the call;
//   - ARTEX_BIND_ADDR from the environment, which is what the port mapping
//     publishes.
//
// Loopback and wildcard values are dropped: neither is an address a phone can
// use.

const bindAddrEnv = "ARTEX_BIND_ADDR"

// networkInfoDTO is the answer of GET /api/system/network.
type networkInfoDTO struct {
	Port int `json:"port"`
	// URLs are the http origins another device can open, without duplicates.
	URLs []string `json:"urls"`
	// BindAddress is the raw ARTEX_BIND_ADDR value, empty when unset.
	BindAddress string `json:"bind_address"`
	// Configured is false when ARTEX_BIND_ADDR is unset or is a loopback or
	// wildcard value, which means the endpoint has nothing useful to show.
	Configured bool `json:"configured"`
	// Wildcard is true when the port mapping publishes every interface
	// (0.0.0.0 or ::). ARES then answers on whatever address the machine has
	// today, so the operator only has to find that address, not set it here.
	Wildcard bool `json:"wildcard"`
}

// usableHost reports whether host is an address another device can dial.
func usableHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		// A DNS name is fine; "localhost" and the wildcard are not.
		return !strings.EqualFold(host, "localhost")
	}
	return !ip.IsLoopback() && !ip.IsUnspecified()
}

// requestPort returns the port the client used, so the URL the operator copies
// matches the one that already works in their browser.
func requestPort(r *http.Request) int {
	if _, port, err := net.SplitHostPort(r.Host); err == nil {
		if n, err := strconv.Atoi(port); err == nil && n > 0 {
			return n
		}
	}
	return 8787
}

// GET /api/system/network — the addresses an operator can open from another
// device on the same network.
func (s *Server) systemNetwork(w http.ResponseWriter, r *http.Request) {
	port := requestPort(r)
	portText := strconv.Itoa(port)
	out := networkInfoDTO{Port: port, URLs: []string{}}

	seen := map[string]bool{}
	add := func(host string) {
		if !usableHost(host) {
			return
		}
		url := "http://" + host + ":" + portText
		if seen[url] {
			return
		}
		seen[url] = true
		out.URLs = append(out.URLs, url)
	}

	// What the browser used: the address that is proven to work.
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	add(host)

	// What the port mapping publishes.
	bind := strings.TrimSpace(os.Getenv(bindAddrEnv))
	out.BindAddress = bind
	switch {
	case bind == "" || bind == "localhost":
	case net.ParseIP(bind) != nil && net.ParseIP(bind).IsUnspecified():
		out.Wildcard = true
	case usableHost(bind):
		out.Configured = true
		add(bind)
	}

	writeJSON(w, http.StatusOK, out)
}
