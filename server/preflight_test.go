package server

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestPreflightTargetsKeepDeclaredPortsAndGrantedScopeOnly(t *testing.T) {
	scope := []db.TaskScope{
		{Kind: "ip", Net: "203.0.113.9/32"},
		{Kind: "subdomain", Domain: "app.example.com"},
		{Kind: "root_domain", Domain: "example.org"},
		{Kind: "cidr", Net: "198.51.100.0/24"},
		{Kind: "company", Value: "Acme"},
	}
	got := preflightTargets(
		"Test https://app.example.com:8443/login and 203.0.113.9:8080 for auth bypass",
		"",
		scope,
		[]string{"example.com", "example.org"},
		[]string{"203.0.113.9/32", "198.51.100.0/24"},
	)
	want := []preflightTarget{
		{Host: "app.example.com", Ports: []int{8443}},
		{Host: "203.0.113.9", Ports: []int{8080}},
		{Host: "example.org", Ports: preflightDefaultPorts, DefaultPorts: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %+v, want %+v", got, want)
	}
}

func TestPreflightTargetsSkipHostsOutsideGrantedScope(t *testing.T) {
	scope := []db.TaskScope{{Kind: "subdomain", Domain: "not-granted.example.net"}}
	got := preflightTargets("check https://not-granted.example.net/ and 192.0.2.5:80", "", scope, []string{"example.com"}, nil)
	if len(got) != 0 {
		t.Fatalf("targets = %+v, want none (hosts are outside the granted egress scope)", got)
	}
}

func TestPreflightRowsMarkClosedHostDeadAndParseNoise(t *testing.T) {
	out := "notice: something\n" + `[{"h":"dead.example.com","open":[],"banners":{}},{"h":"app.example.com","open":[443,80],"banners":{"443":"HTTP/1.1 200 OK"}}]` + "\n"
	results, err := parsePreflightOutput(out)
	if err != nil {
		t.Fatal(err)
	}
	targets := []preflightTarget{
		{Host: "dead.example.com", Ports: []int{80, 443}},
		{Host: "app.example.com", Ports: []int{80, 443}},
		{Host: "missing.example.com", Ports: []int{80}},
	}
	rows := preflightRows(results, targets)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2 (missing answer leaves no verdict)", rows)
	}
	if rows[0].Host != "dead.example.com" || rows[0].Status != "dead" || len(rows[0].OpenPorts) != 0 {
		t.Fatalf("dead row = %+v", rows[0])
	}
	if rows[1].Status != "alive" || !reflect.DeepEqual(rows[1].OpenPorts, []int{80, 443}) ||
		rows[1].Detail != "80; 443 HTTP/1.1 200 OK" {
		t.Fatalf("alive row = %+v", rows[1])
	}
	text := preflightHintText([]db.TaskPreflight{rows[1]}, []db.TaskPreflight{rows[0]}, nil, 1)
	for _, sub := range []string{"dead.example.com", "unreachable", "removed", "app.example.com", "reachable"} {
		if !strings.Contains(text, sub) {
			t.Fatalf("hint text %q lacks %q", text, sub)
		}
	}
}

func TestPreflightRowsMarkDefaultPortHostUnverified(t *testing.T) {
	results, err := parsePreflightOutput(`[{"h":"quiet.example.org","open":[],"banners":{}}]`)
	if err != nil {
		t.Fatal(err)
	}
	targets := []preflightTarget{
		{Host: "quiet.example.org", Ports: preflightDefaultPorts, DefaultPorts: true},
	}
	rows := preflightRows(results, targets)
	if len(rows) != 1 || rows[0].Status != "unverified" {
		t.Fatalf("rows = %+v, want one unverified row", rows)
	}
	text := preflightHintText(nil, nil, rows, 0)
	for _, sub := range []string{"quiet.example.org", "not verified", "scope kept"} {
		if !strings.Contains(text, sub) {
			t.Fatalf("hint text %q lacks %q", text, sub)
		}
	}
	if strings.Contains(text, "Do not spend work") || strings.Contains(text, "removed") {
		t.Fatalf("unverified hint must not drop the host: %q", text)
	}
}
