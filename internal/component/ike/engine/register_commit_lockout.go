// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: a commit that gives a tunnel its own session
// Related: tunnel_hold_session.go -- refuseTunnelOverSession, the check registered here

package engine

import (
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func init() {
	// Without the check a plain commit could cut the session that makes it, and nothing
	// would say so. A refused registration is a programmer error, so it stops the process.
	if err := sourceaccess.RegisterCommitCheck(sourceaccess.CommitCheck{
		Name:  "ipsec-tunnel-traffic",
		Roots: []string{configRootVPN, policy.RootName},
		Judge: refuseTunnelOverSession,
	}); err != nil {
		panic("BUG: ike: commit lockout check registration refused: " + err.Error())
	}
}
