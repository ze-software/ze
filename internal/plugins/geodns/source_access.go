// Design: docs/architecture/dns/geodns.md -- Server
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: server.go -- answerQuery enforces the compiled policy before zone lookup

package geodns

import (
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// geodnsOpenPolicy admits every source when neither allow-from nor deny-from is
// configured.
var geodnsOpenPolicy = mustBuildGeoDNSOpenPolicy()

func mustBuildGeoDNSOpenPolicy() *sourceaccess.Policy {
	p, err := sourceaccess.Build("service geodns", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: geodns: open access policy: " + err.Error())
	}
	return p
}

// geodnsAccess holds the compiled source access policy and configured member
// counts. Only the immutable policy reaches the query path.
type geodnsAccess struct {
	policy     *sourceaccess.Policy
	allowCount int
	denyCount  int
}

func defaultGeoDNSAccess() *geodnsAccess {
	return &geodnsAccess{policy: geodnsOpenPolicy}
}

func (a *geodnsAccess) compiled() *sourceaccess.Policy {
	if a == nil {
		return nil
	}
	return a.policy
}

func (a *geodnsAccess) counts() (allow, deny int) {
	if a == nil {
		return 0, 0
	}
	return a.allowCount, a.denyCount
}

func buildGeoDNSAccess(block map[string]any, groups policygroup.Lookup) (*geodnsAccess, error) {
	allow := sourceaccess.Members(block, "allow-from")
	deny := sourceaccess.Members(block, "deny-from")
	p, err := sourceaccess.Build("service geodns", allow, deny, groups)
	if err != nil {
		return nil, err
	}
	return &geodnsAccess{policy: p, allowCount: len(allow), denyCount: len(deny)}, nil
}
