// Design: docs/architecture/core-design.md -- Ingress Filter Pipeline, a denial withdraws the replaced route
// RFC: standards/rfc/short/rfc4271.md -- Section 9, a new route replaces the older one in Adj-RIB-In
// Related: register_denied_replacement.go -- fixture registration
package fixture

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The prefixes the denied-replacement .ci tests send from peer plain-peer:
// deniedReplacementPrefix is announced, accepted, then replaced by an UPDATE
// an ingress step denies; deniedReplacementControl is accepted after it, a
// FIFO fence that proves the replacement was judged first.
const (
	deniedReplacementPrefix  = "10.0.1.0/24"
	deniedReplacementControl = "10.0.0.0/24"
)

// deniedReplacementWithdraws waits for the peer's End-of-RIB and for the
// control route in `show rib | limit protocol bgp | received`, then refuses an answer that
// still lists the replaced prefix: RFC 4271 Section 9 makes the denied
// replacement withdraw the route it replaced.
func deniedReplacementWithdraws(ctx context.Context, _ []string) error {
	return observe09(ctx, "denied-replacement-withdraws", func(ctx context.Context, p *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, p, "plain-peer"); err != nil {
			return err
		}
		var rib string
		var readErr error
		if !Poll(ctx, 80, 250*time.Millisecond, func() bool {
			rib, readErr = ribReceivedText(ctx, p)
			return readErr == nil && strings.Contains(rib, `"`+deniedReplacementControl+`"`)
		}) {
			if readErr != nil {
				return readErr
			}
			return fmt.Errorf("show rib | limit protocol bgp | received never listed the control %s: %.400s", deniedReplacementControl, rib)
		}
		if strings.Contains(rib, `"`+deniedReplacementPrefix+`"`) {
			return fmt.Errorf("show rib | limit protocol bgp | received still lists %s after its replacement was denied: %.400s", deniedReplacementPrefix, rib)
		}
		writeStderrOK("OK: denied replacement withdrew " + deniedReplacementPrefix + ", control " + deniedReplacementControl + " held\n")
		return nil
	})
}
