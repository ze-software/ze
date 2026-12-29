// Design: docs/architecture/testing/ci-format.md -- compiled plugin observers.
// Related: gr_member_as_change_fixture.go -- the first observer registered here.
// Related: gr_member_as_change_late_fixture.go -- the second one.
// Related: gr_member_idle_fixture.go -- the third one.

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
	const late = "plugin/gr-dynamic-member-as-change-late-peer"
	Register(late, func(ctx context.Context, _ []string) error {
		return Observe(ctx, late, &sdk.Registration{}, grMemberASChangeLatePeer)
	}, StopsDaemon)
	const idle = "plugin/gr-dynamic-member-idle"
	Register(idle, func(ctx context.Context, _ []string) error {
		return Observe(ctx, idle, &sdk.Registration{}, grMemberIdle)
	}, StopsDaemon)
	const purge = "plugin/gr-manual-purge-before-end-of-rib"
	Register(purge, func(ctx context.Context, _ []string) error {
		return Observe(ctx, purge, &sdk.Registration{}, grManualPurge)
	}, StopsDaemon)
}
