// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: register_refused_replacement.go -- fixture registration
package fixture

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// refusedReplacementCommunities is how many communities the second version
// carries: 4 octets each, more than a 4,096-octet UPDATE holds.
const refusedReplacementCommunities = 1100

// refusedReplacementWithdraws announces 10.0.1.0/24, then a version of it that
// does not fit in an UPDATE, then 10.0.2.0/24. The peer's expectations read the
// wire: the first route, its withdrawal, the last route.
func refusedReplacementWithdraws(ctx context.Context, _ []string) error {
	return observe09(ctx, "announce-routes", func(ctx context.Context, p *sdk.Plugin) error {
		if err := fixture10WaitEOR(ctx, p, "peer1", 60); err != nil {
			return err
		}
		communities := make([]string, refusedReplacementCommunities)
		for i := range communities {
			communities[i] = "65000:" + strconv.Itoa(i+1)
		}
		const attributes = "update text origin igp local-preference 200 nhop 10.0.1.254 "
		for _, step := range []struct {
			name    string
			command string
			refused bool
		}{
			{name: "version 1", command: attributes + "nlri add 10.0.1.0/24"},
			{name: "version 2", command: attributes + "community [" + strings.Join(communities, " ") + "] nlri add 10.0.1.0/24", refused: true},
			{name: "next route", command: attributes + "nlri add 10.0.2.0/24"},
		} {
			announced, _, err := p.UpdateRoute(ctx, "*", step.command)
			if step.refused && err == nil {
				return fmt.Errorf("%s does not fit and was accepted: announced=%d", step.name, announced)
			}
			if !step.refused && err != nil {
				return fmt.Errorf("%s: %w", step.name, err)
			}
			if quiesced := dispatch09(ctx, p, "request quiesce"); !done09(quiesced) {
				return fmt.Errorf("%s quiesce: status=%s data=%s", step.name, quiesced.status, quiesced.text)
			}
		}
		return nil
	})
}
