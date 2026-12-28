package sandbox

import "testing"

// TestEgressPolicyAlwaysAllowsResearchSources checks that a task with no scope
// still reads the public vulnerability databases, and that the list does not
// open anything else.
func TestEgressPolicyAlwaysAllowsResearchSources(t *testing.T) {
	t.Setenv("ARTEX_RESEARCH_SOURCES", "")
	p, err := NewEgressPolicy("research", nil, nil, nil)
	if err != nil {
		t.Fatalf("NewEgressPolicy: %v", err)
	}
	for _, host := range []string{"cve.org", "nvd.nist.gov", "services.nvd.nist.gov", "osv.dev", "github.com", "euvd.enisa.europa.eu", "www.cisa.gov", "www.first.org", "socradar.com"} {
		if !p.domainAllowed(host) {
			t.Errorf("%s denied, want allowed", host)
		}
	}
	for _, host := range []string{"example.com", "nvd.nist.gov.attacker.test", "cisa.gov.example.test"} {
		if p.domainAllowed(host) {
			t.Errorf("%s allowed, want denied", host)
		}
	}
}

// TestResearchSourcesEnvOverrides checks that the operator can replace the list
// and turn it off.
func TestResearchSourcesEnvOverrides(t *testing.T) {
	t.Setenv("ARTEX_RESEARCH_SOURCES", "docs.example.test")
	p, err := NewEgressPolicy("research-env", nil, nil, nil)
	if err != nil {
		t.Fatalf("NewEgressPolicy: %v", err)
	}
	if !p.domainAllowed("docs.example.test") {
		t.Error("configured source denied, want allowed")
	}
	if p.domainAllowed("cve.org") {
		t.Error("default source allowed after override, want denied")
	}

	t.Setenv("ARTEX_RESEARCH_SOURCES", "off")
	p, err = NewEgressPolicy("research-off", nil, nil, nil)
	if err != nil {
		t.Fatalf("NewEgressPolicy: %v", err)
	}
	if p.domainAllowed("cve.org") {
		t.Error("source allowed with the list off, want denied")
	}
}
