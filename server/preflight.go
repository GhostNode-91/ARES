package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/artex/sandbox"
)

// Automatic pre-flight check of a task's targets.
//
// Runs before the first planning round, inside the task's own worker container
// and through its approved egress scope. No LLM call is made here: pure TCP
// reachability costs zero tokens. A host no port answers on is marked dead in
// task_preflight, its exact scope row is removed, and a hint tells the planner
// to skip it. Hosts that are not granted egress are never probed (the proxy
// would refuse them, and a refusal must not look like a dead host).
//
// Set ARTEX_PREFLIGHT=off to disable the check.

// preflightDefaultPorts is probed when the goal or scope names a host without a
// port: the usual exposed services, so an SSH-only host is not called dead.
var preflightDefaultPorts = []int{80, 443, 8080, 8443, 22, 445, 3389, 21, 25, 3306, 5432, 6379, 9200, 27017}

type preflightTarget struct {
	Host  string
	Ports []int
	// DefaultPorts is true when no port was declared for this host and the
	// probe used the default port list. Such a host is never declared dead:
	// a closed default port does not prove the declared service is down.
	DefaultPorts bool
}

type preflightProbeInput struct {
	Host  string `json:"h"`
	Ports []int  `json:"p"`
}

type preflightProbeResult struct {
	Host    string            `json:"h"`
	Open    []int             `json:"open"`
	Banners map[string]string `json:"banners"`
}

// preflightProbeScript connects to every (host, port) pair in parallel (8
// threads) and returns JSON: [{"h":host,"open":[ports],"banners":{"443":"..."}}].
// In a sandboxed worker the network is internal and every connection must go
// through the task's egress proxy (SOCKS5, ALL_PROXY in the environment), which
// enforces the same scope as the task; a direct socket has no route and would
// make every host look dead. 2 s connect timeout, 1.5 s banner read. It never
// fails the whole run for one host: an unreachable host simply comes back with
// an empty "open" list.
const preflightProbeScript = `
import os, sys, json, socket, ssl
from concurrent.futures import ThreadPoolExecutor

HTTP_PORTS = (80, 8080, 8000, 8888)
TLS_PORTS = (443, 8443)

def proxy_addr():
    for key in ("ALL_PROXY", "all_proxy", "SOCKS5_PROXY", "socks5_proxy"):
        v = os.environ.get(key, "").strip()
        if v.lower().startswith("socks5://") or v.lower().startswith("socks5h://"):
            rest = v.split("://", 1)[1].split("/", 1)[0]
            if "@" in rest:
                rest = rest.rsplit("@", 1)[1]
            if rest.startswith("["):
                h, _, p = rest[1:].partition("]")
                p = p.lstrip(":")
            elif ":" in rest:
                h, p = rest.rsplit(":", 1)
            else:
                h, p = rest, "1080"
            try:
                return h, int(p or 1080)
            except Exception:
                pass
    return None

def dial(host, port):
    px = proxy_addr()
    if not px:
        return socket.create_connection((host, port), timeout=2.0)
    s = socket.create_connection(px, timeout=2.0)
    try:
        s.settimeout(2.0)
        s.sendall(b"\x05\x01\x00")
        g = s.recv(2)
        if len(g) < 2 or g[0] != 5 or g[1] != 0:
            raise OSError("socks5 greeting refused")
        try:
            ip = socket.inet_pton(socket.AF_INET, host)
            addr = b"\x01" + ip
        except OSError:
            try:
                ip = socket.inet_pton(socket.AF_INET6, host)
                addr = b"\x04" + ip
            except OSError:
                hb = host.encode("idna")[:255]
                addr = b"\x03" + bytes([len(hb)]) + hb
        s.sendall(b"\x05\x01\x00" + addr + port.to_bytes(2, "big"))
        r = s.recv(4)
        if len(r) < 4 or r[0] != 5 or r[1] != 0:
            raise OSError("socks5 connect refused")
        if r[3] == 1:
            s.recv(6)
        elif r[3] == 4:
            s.recv(18)
        elif r[3] == 3:
            n = s.recv(1)
            if n:
                s.recv(n[0] + 2)
        return s
    except Exception:
        try:
            s.close()
        except Exception:
            pass
        raise

def probe_host(item):
    host = item["h"]
    opened = []
    banners = {}
    for port in item["p"]:
        try:
            s = dial(host, port)
        except Exception:
            continue
        opened.append(port)
        try:
            s.settimeout(1.5)
            if port in TLS_PORTS:
                ctx = ssl._create_unverified_context()
                s = ctx.wrap_socket(s, server_hostname=host)
                s.sendall(("HEAD / HTTP/1.0\r\nHost: %s\r\n\r\n" % host).encode())
            elif port in HTTP_PORTS:
                s.sendall(("HEAD / HTTP/1.0\r\nHost: %s\r\n\r\n" % host).encode())
            data = s.recv(256)
            if data:
                line = data.decode("utf-8", "replace").splitlines()[0].strip()
                if line:
                    banners[str(port)] = line[:160]
        except Exception:
            pass
        finally:
            try:
                s.close()
            except Exception:
                pass
    return {"h": host, "open": opened, "banners": banners}

data = json.loads(sys.argv[1])
with ThreadPoolExecutor(max_workers=8) as ex:
    out = list(ex.map(probe_host, data))
print(json.dumps(out))
`

// preflightTargets builds the host list to probe. Hosts come from the goal and
// description (with their declared ports) and from the task scope rows. The
// result keeps only hosts the task's granted egress covers: allowedDomains and
// allowedCIDRs are the approved scope the sandbox proxy enforces.
func preflightTargets(goal, description string, scopeRows []db.TaskScope, allowedDomains, allowedCIDRs []string) []preflightTarget {
	portsByHost := map[string]map[int]bool{}
	var order []string
	add := func(host string, port int) {
		host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
		if host == "" {
			return
		}
		if _, ok := portsByHost[host]; !ok {
			portsByHost[host] = map[int]bool{}
			order = append(order, host)
		}
		if port > 0 && port <= 65535 {
			portsByHost[host][port] = true
		}
	}
	for _, text := range []string{goal, description} {
		if strings.TrimSpace(text) == "" {
			continue
		}
		for _, tg := range goalTargets(text) {
			if tg.Kind == intercept.TargetCIDR {
				continue
			}
			add(tg.Host, tg.Port)
		}
	}
	for _, r := range scopeRows {
		switch r.Kind {
		case "subdomain", "root_domain":
			add(r.Domain, 0)
			if r.Domain == "" {
				add(r.Value, 0)
			}
		case "ip":
			h := r.Net
			if h == "" {
				h = r.Value
			}
			if i := strings.Index(h, "/"); i >= 0 {
				h = h[:i]
			}
			add(h, 0)
		case "cidr":
			if ip, ipnet, err := net.ParseCIDR(r.Net); err == nil {
				if ones, bits := ipnet.Mask.Size(); (bits == 32 && ones == 32) || (bits == 128 && ones == 128) {
					add(ip.String(), 0)
				}
			}
		}
	}
	granted := func(host string) bool {
		if ip := net.ParseIP(host); ip != nil {
			for _, c := range allowedCIDRs {
				if _, n, err := net.ParseCIDR(strings.TrimSpace(c)); err == nil && n.Contains(ip) {
					return true
				}
			}
			return false
		}
		for _, d := range allowedDomains {
			d = strings.ToLower(strings.TrimSpace(d))
			d = strings.TrimPrefix(strings.TrimPrefix(d, "*."), ".")
			if d != "" && (host == d || strings.HasSuffix(host, "."+d)) {
				return true
			}
		}
		return false
	}
	var out []preflightTarget
	for _, host := range order {
		if !granted(host) {
			continue
		}
		var ports []int
		for p := range portsByHost[host] {
			ports = append(ports, p)
		}
		sort.Ints(ports)
		defaultPorts := len(ports) == 0
		if defaultPorts {
			ports = append(ports, preflightDefaultPorts...)
		}
		out = append(out, preflightTarget{Host: host, Ports: ports, DefaultPorts: defaultPorts})
	}
	return out
}

// parsePreflightOutput reads the probe script's JSON array, tolerating noise
// lines around it.
func parsePreflightOutput(stdout string) ([]preflightProbeResult, error) {
	start := strings.Index(stdout, "[")
	end := strings.LastIndex(stdout, "]")
	if start < 0 || end < start {
		return nil, fmt.Errorf("no JSON array in probe output")
	}
	var out []preflightProbeResult
	if err := json.Unmarshal([]byte(stdout[start:end+1]), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// preflightRows turns the probe answers into one row per probed target, in the
// target order. A target with no answer is left out: no verdict, no removal.
// A host whose ports came only from the default list and that answered on none
// of them is "unverified", not "dead": its scope row is kept.
func preflightRows(results []preflightProbeResult, targets []preflightTarget) []db.TaskPreflight {
	byHost := map[string]preflightProbeResult{}
	for _, r := range results {
		byHost[strings.ToLower(r.Host)] = r
	}
	defaultOnly := map[string]bool{}
	for _, tg := range targets {
		defaultOnly[tg.Host] = tg.DefaultPorts
	}
	var out []db.TaskPreflight
	for _, tg := range targets {
		res, ok := byHost[tg.Host]
		if !ok {
			continue
		}
		open := append([]int{}, res.Open...)
		sort.Ints(open)
		status := "dead"
		if len(open) > 0 {
			status = "alive"
		} else if defaultOnly[tg.Host] {
			status = "unverified"
		}
		var parts []string
		for _, p := range open {
			if b := strings.TrimSpace(res.Banners[strconv.Itoa(p)]); b != "" {
				parts = append(parts, fmt.Sprintf("%d %s", p, b))
			} else {
				parts = append(parts, strconv.Itoa(p))
			}
		}
		out = append(out, db.TaskPreflight{
			Host:      tg.Host,
			Status:    status,
			OpenPorts: open,
			Detail:    truncateRunes(strings.Join(parts, "; "), 300),
		})
	}
	return out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// preflightHintText is the note the planner reads on its first round.
func preflightHintText(alive, dead, unverified []db.TaskPreflight, removed int64) string {
	if len(alive) == 0 && len(dead) == 0 && len(unverified) == 0 {
		return ""
	}
	const maxRows = 25
	var b strings.Builder
	b.WriteString("Automatic pre-flight check (TCP reachability, run before any work):\n")
	for i, r := range dead {
		if i >= maxRows {
			break
		}
		fmt.Fprintf(&b, "- %s: unreachable, no declared port answers. Do not spend work on this host.\n", r.Host)
	}
	if removed > 0 {
		fmt.Fprintf(&b, "(%d dead host scope row(s) were removed from this task.)\n", removed)
	}
	for i, r := range unverified {
		if i >= maxRows {
			break
		}
		fmt.Fprintf(&b, "- %s: no answer on the default ports only (not verified, scope kept). Name its real port or check it before spending work.\n", r.Host)
	}
	for i, r := range alive {
		if i >= maxRows {
			break
		}
		fmt.Fprintf(&b, "- %s: reachable, open ports %v", r.Host, r.OpenPorts)
		if r.Detail != "" {
			fmt.Fprintf(&b, " (%s)", r.Detail)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// preflightTask runs the check for one task. Any failure is logged and the task
// continues unchanged: the pre-flight is a saving, never a gate.
func (s *Server) preflightTask(ctx context.Context, t *Task) {
	if t == nil || t.Store == nil || s.m == nil || s.m.pg == nil || s.engine == nil {
		return
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ARTEX_PREFLIGHT")), "off") {
		return
	}
	if s.sandboxMode != sandbox.ModeRequired || s.sandboxClient == nil {
		return
	}
	tid, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || tid <= 0 {
		return
	}
	info := taskSandboxRunInfo(s.m.pg, s.engine.sandboxDataDir, t.ID)
	if len(info.ScopeDomains) == 0 && len(info.ScopeCIDRs) == 0 {
		return
	}
	var scopeRows []db.TaskScope
	if as := s.m.Assets(); as != nil {
		scopeRows, _ = as.ListTaskScope(tid)
	}
	targets := preflightTargets(t.Goal, t.Description, scopeRows, info.ScopeDomains, info.ScopeCIDRs)
	if len(targets) == 0 {
		return
	}
	inputs := make([]preflightProbeInput, 0, len(targets))
	for _, tg := range targets {
		inputs = append(inputs, preflightProbeInput{Host: tg.Host, Ports: tg.Ports})
	}
	payload, err := json.Marshal(inputs)
	if err != nil {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	resp, err := s.sandboxClient.Exec(pctx, t.ID, sandbox.ExecRequest{
		Argv:         []string{"python3", "-c", preflightProbeScript, string(payload)},
		TimeoutMS:    75000,
		ScopeDomains: info.ScopeDomains,
		ScopeCIDRs:   info.ScopeCIDRs,
	})
	if err != nil {
		log.Printf("[preflight] task %s skipped: sandbox exec failed: %v", t.ID, err)
		return
	}
	if resp.ExitCode != 0 || resp.TimedOut {
		log.Printf("[preflight] task %s skipped: probe exit=%d timed_out=%v stderr=%s", t.ID, resp.ExitCode, resp.TimedOut, truncateRunes(resp.Stderr, 200))
		return
	}
	results, err := parsePreflightOutput(resp.Stdout)
	if err != nil {
		log.Printf("[preflight] task %s skipped: unreadable probe output: %v", t.ID, err)
		return
	}
	rows := preflightRows(results, targets)
	if len(rows) == 0 {
		return
	}
	if err := s.m.pg.SaveTaskPreflight(tid, rows); err != nil {
		log.Printf("[preflight] task %s: save results: %v", t.ID, err)
	}
	var dead []string
	var alive, deadRows, unverifiedRows []db.TaskPreflight
	for _, r := range rows {
		switch r.Status {
		case "dead":
			dead = append(dead, r.Host)
			deadRows = append(deadRows, r)
		case "unverified":
			unverifiedRows = append(unverifiedRows, r)
		default:
			alive = append(alive, r)
		}
	}
	var removed int64
	if len(dead) > 0 {
		if n, err := s.m.pg.DeleteTaskScopeHosts(tid, dead); err != nil {
			log.Printf("[preflight] task %s: drop dead scope rows: %v", t.ID, err)
		} else {
			removed = n
		}
	}
	if text := preflightHintText(alive, deadRows, unverifiedRows, removed); text != "" {
		if _, err := t.Store.AddNode(db.KindHint, map[string]any{"text": text}, 0, "active", "system", nil); err != nil {
			log.Printf("[preflight] task %s: write hint: %v", t.ID, err)
		}
	}
	summary := fmt.Sprintf("Pre-flight: %d target(s) checked, %d reachable, %d unreachable (removed from scope), %d unverified (default ports only, kept)", len(rows), len(alive), len(dead), len(unverifiedRows))
	s.engine.emitActivity(t, db.Activity{Worker: "system", Kind: "text", Summary: summary})
}
