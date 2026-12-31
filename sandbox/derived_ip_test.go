package sandbox

import (
	"context"
	"testing"
)

// A literal IP that an in-scope host name resolves to is that same host: the
// proxy accepts it without a CIDR row, so an agent never has to widen scope
// for the IP of a host the operator already named.
func TestLiteralIPOfScopeDomainAllowed(t *testing.T) {
	p, err := NewEgressPolicy("derived-ip", []string{"admin.allowed.example"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithResolver(context.Background(), tableResolver(map[string][]string{
		"admin.allowed.example": {"93.184.216.34"},
	}))
	if ip, err := p.ResolveAndCheck(ctx, "93.184.216.34"); err != nil || ip.String() != "93.184.216.34" {
		t.Fatalf("ResolveAndCheck(derived IP) = %v, %v; want allowed", ip, err)
	}
	if err := p.CheckURL(ctx, "http://93.184.216.34/"); err != nil {
		t.Fatalf("CheckURL(derived IP) = %v; want allowed", err)
	}
	if _, err := p.ResolveAndCheck(ctx, "93.184.216.99"); err == nil {
		t.Fatal("ResolveAndCheck(other public IP) = allowed; want denied")
	}
}

// A private or metadata address stays denied even when an in-scope name
// resolves to it.
func TestLiteralIPDerivedMetadataDenied(t *testing.T) {
	p, err := NewEgressPolicy("derived-ip", []string{"odd.allowed.example"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithResolver(context.Background(), tableResolver(map[string][]string{
		"odd.allowed.example": {"169.254.169.254", "10.0.0.7"},
	}))
	for _, ip := range []string{"169.254.169.254", "10.0.0.7"} {
		if _, err := p.ResolveAndCheck(ctx, ip); err == nil {
			t.Fatalf("ResolveAndCheck(%s) = allowed; want denied", ip)
		}
	}
}

// An approved CIDR row still allows its literal IPs directly.
func TestLiteralIPInScopeCIDRStillAllowed(t *testing.T) {
	p, err := NewEgressPolicy("derived-ip", nil, []string{"203.0.113.7/32"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ResolveAndCheck(context.Background(), "203.0.113.7"); err != nil {
		t.Fatalf("ResolveAndCheck(scoped IP) = %v; want allowed", err)
	}
}
