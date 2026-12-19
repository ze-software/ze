// Design: docs/architecture/testing/ci-format.md -- compiled plugin observers.
// Related: gr_member_as_change_fixture.go -- the observer registered here.

package fixture

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	const name = "plugin/gr-dynamic-member-as-change"
	Register(name, func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, grMemberASChange)
	}, StopsDaemon)
}
