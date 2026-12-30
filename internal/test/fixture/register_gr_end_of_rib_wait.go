// Design: docs/architecture/testing/ci-format.md -- compiled plugin observers.
// Related: gr_end_of_rib_wait_fixture.go -- the observer registered here.

package fixture

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	const name = "plugin/gr-helper-keeps-stale-after-return"
	Register(name, func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, grKeepsStaleAfterReturn)
	}, StopsDaemon)
}
