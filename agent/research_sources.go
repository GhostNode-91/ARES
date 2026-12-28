package agent

import (
	"strings"

	"github.com/Autumn-27/artex/researchsources"
)

// researchSourcesBlock is a code-owned rule appended to every agent prompt.
//
// The sandbox proxy and the target gate accept the public vulnerability databases
// whatever the task scope says (researchsources). The prompt still has to say so:
// a worker reads "operate only within the authorized scope" and refuses to open a
// CVE page for the CVE it just found, because the page is not in the scope. The
// block is appended after the editable body, so a prompt edit cannot remove it.
func researchSourcesBlock() string {
	domains := strings.Join(researchsources.Domains(), ", ")
	if domains == "" {
		return ""
	}
	return "\n\n**Reference lookups outside the scope**: the public vulnerability databases (" + domains + ") are allowed for reading CVE details, advisories and version documentation even when they are not in the task scope. The sandbox proxy accepts them and the target gate asks no approval for them. Use them to check a CVE, a version or an advisory. They are reference sources, not targets: never scan, probe or exploit them, and never add them to the scope."
}
