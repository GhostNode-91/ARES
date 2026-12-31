package sandbox

import (
	"context"
	"testing"
)

// AllowAll accepts any public host name and any public IPv4 literal with no
// scope row, and still denies private, loopback and metadata addresses.
func TestAllowAllEgress(t *testing.T) {
	p, err := NewEgressPolicy("allow-all", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.AllowAll = true
	ctx := WithResolver(context.Background(), tableResolver(map[string][]string{
		"any.example.net": {"93.184.216.34"},
	}))
	for _, host := range []string{"any.example.net", "93.184.216.34"} {
		if _, err := p.ResolveAndCheck(ctx, host); err != nil {
			t.Fatalf("ResolveAndCheck(%s) = %v; want allowed", host, err)
		}
	}
	if err := p.CheckURL(ctx, "http://any.example.net/"); err != nil {
		t.Fatalf("CheckURL(name) = %v; want allowed", err)
	}
	if err := p.CheckURL(ctx, "http://93.184.216.34/"); err != nil {
		t.Fatalf("CheckURL(public IP) = %v; want allowed", err)
	}
	for _, host := range []string{"127.0.0.1", "10.0.0.7", "169.254.169.254"} {
		if _, err := p.ResolveAndCheck(ctx, host); err == nil {
			t.Fatalf("ResolveAndCheck(%s) = allowed; want denied", host)
		}
		if err := p.CheckURL(ctx, "http://"+host+"/"); err == nil {
			t.Fatalf("CheckURL(%s) = allowed; want denied", host)
		}
	}
}

// DenyAll refuses every target, including an operator-approved scope row and
// the packaged research sources.
func TestDenyAllEgress(t *testing.T) {
	p, err := NewEgressPolicy("deny-all", []string{"in-scope.example"}, []string{"93.184.216.34/32"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.DenyAll = true
	ctx := WithResolver(context.Background(), tableResolver(map[string][]string{
		"in-scope.example": {"93.184.216.34"},
		"nvd.nist.gov":     {"93.184.216.35"},
	}))
	for _, host := range []string{"in-scope.example", "93.184.216.34", "nvd.nist.gov", "127.0.0.1"} {
		if _, err := p.ResolveAndCheck(ctx, host); err == nil {
			t.Fatalf("ResolveAndCheck(%s) = allowed; want denied", host)
		}
		if err := p.CheckURL(ctx, "http://"+host+"/"); err == nil {
			t.Fatalf("CheckURL(%s) = allowed; want denied", host)
		}
	}
}
