// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: definition_notice.go -- DefinitionPublisher, DefinitionTx, NotifyDefinitionsChanged

package filterapi_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type testDefConfig struct {
	version string
	peers   []string
	groups  []string
}

// VALIDATES: spec-bgp-export-policy-reload-readvertise AC-1 and AC-5 for
// filterapi.DefinitionPublisher and DefinitionTx: boot Publish emits nothing
// and queues no commit notice; reload Publish emits phase "apply" synchronously
// and queues a commit notice; Committed emits phase "commit" once with exact
// refs and optional peers/groups; Rollback emits phase "rollback" synchronously
// and clears the pending commit notice; emit failure restores the previous
// config and clears pending commit state.
// PREVENTS: a rolled-back reload leaking a commit-phase re-advertisement, a
// double commit emitting twice, or synchronous Apply/Rollback watermarks
// regressing.
func TestDefinitionPublisherCommitAndRollback(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	const testPlugin = "bgp-filter-test"
	const filterRef = "bgp-filter-test:egress"

	t.Run("boot apply commit idempotence and rollback", func(t *testing.T) {
		t.Parallel()

		notifier := &filterapitest.Notifier{}
		var active testDefConfig
		pub := filterapi.NewScopedDefinitionPublisher(notifier, testPlugin,
			func(before, after testDefConfig) filterapi.DefinitionChange {
				if before.version == after.version {
					return filterapi.DefinitionChange{}
				}
				return filterapi.DefinitionChange{
					Filters: []string{"egress", "egress"},
					Peers:   after.peers,
					Groups:  after.groups,
				}
			},
			func(cfg testDefConfig) { active = cfg },
		)

		boot := testDefConfig{version: "v1"}
		require.NoError(t, pub.Publish(ctx, boot))
		assert.Equal(t, boot, active)
		assert.Empty(t, notifier.Events(), "boot install must emit nothing")

		require.NoError(t, pub.Committed(ctx))
		assert.Empty(t, notifier.Events(), "boot must queue no pending commit")

		// Reload with scoped peers and groups: Publish emits apply synchronously,
		// Committed emits commit once with normalized refs/peers/groups.
		reload := testDefConfig{
			version: "v2",
			peers:   []string{"192.0.2.2", "192.0.2.1", "192.0.2.1"},
			groups:  []string{"ix", "ix"},
		}
		require.NoError(t, pub.Publish(ctx, reload))
		assert.Equal(t, reload, active)
		assert.Equal(t, []bgpevents.FilterDefinitionChanged{
			{
				Refs:  []string{filterRef},
				Phase: bgpevents.FilterDefinitionPhaseApply,
			},
		}, notifier.Events())

		require.NoError(t, pub.Committed(ctx))
		assert.Equal(t, []bgpevents.FilterDefinitionChanged{
			{
				Refs:  []string{filterRef},
				Phase: bgpevents.FilterDefinitionPhaseApply,
			},
			{
				Refs:   []string{filterRef},
				Phase:  bgpevents.FilterDefinitionPhaseCommit,
				Peers:  []string{"192.0.2.1", "192.0.2.2"},
				Groups: []string{"ix"},
			},
		}, notifier.Events())

		// Second Committed is a no-op.
		require.NoError(t, pub.Committed(ctx))
		assert.Len(t, notifier.Events(), 2)

		// Tentative apply followed by rollback emits apply then rollback and
		// clears pending commit so a subsequent Committed emits nothing.
		candidate := testDefConfig{version: "v3", peers: []string{"192.0.2.9"}}
		require.NoError(t, pub.Publish(ctx, candidate))
		assert.Equal(t, candidate, active)
		require.NoError(t, pub.PublishRollback(ctx, reload))
		assert.Equal(t, reload, active)
		require.NoError(t, pub.Committed(ctx))

		events := notifier.Events()
		require.Len(t, events, 4)
		assert.Equal(t, bgpevents.FilterDefinitionChanged{
			Refs:  []string{filterRef},
			Phase: bgpevents.FilterDefinitionPhaseApply,
		}, events[2])
		assert.Equal(t, bgpevents.FilterDefinitionChanged{
			Refs:  []string{filterRef},
			Phase: bgpevents.FilterDefinitionPhaseRollback,
		}, events[3])
	})

	t.Run("emit failure restores before and clears pending commit", func(t *testing.T) {
		t.Parallel()

		notifier := &filterapitest.Notifier{}
		var active string
		pub := filterapi.NewDefinitionPublisher(notifier, testPlugin,
			func(before, after string) []string {
				if before == after {
					return nil
				}
				return []string{"egress"}
			},
			func(cfg string) { active = cfg },
		)

		require.NoError(t, pub.Publish(ctx, "v1"))

		// First emit fails; restore emit succeeds with phase "rollback".
		notifier.FailNext(1)
		err := pub.Publish(ctx, "v2")
		require.ErrorIs(t, err, filterapitest.ErrNoticeRefused)
		require.NotErrorIs(t, err, sdk.ErrRunningConfigLost)
		assert.Equal(t, "v1", active, "failed emit must restore before")

		require.NoError(t, pub.Committed(ctx))
		assert.Equal(t, []bgpevents.FilterDefinitionChanged{
			{
				Refs:  []string{filterRef},
				Phase: bgpevents.FilterDefinitionPhaseRollback,
			},
		}, notifier.Events())

		// Both apply and restore emits fail: returns RunningConfigLost wrapping
		// ErrDefinitionNoticeLost, clears pending commit, and repays owed ref on
		// repair rollback without queuing a commit notice.
		notifier.FailNext(2)
		err = pub.Publish(ctx, "v2")
		require.ErrorIs(t, err, sdk.ErrRunningConfigLost)
		require.ErrorIs(t, err, filterapi.ErrDefinitionNoticeLost)
		assert.Equal(t, "v1", active)

		require.NoError(t, pub.Committed(ctx))
		assert.Len(t, notifier.Events(), 1, "failed publish must queue no commit notice")

		require.NoError(t, pub.PublishRollback(ctx, "v1"))
		require.NoError(t, pub.Committed(ctx))
		assert.Equal(t, []bgpevents.FilterDefinitionChanged{
			{
				Refs:  []string{filterRef},
				Phase: bgpevents.FilterDefinitionPhaseRollback,
			},
			{
				Refs:  []string{filterRef},
				Phase: bgpevents.FilterDefinitionPhaseRollback,
			},
		}, notifier.Events())
	})

	t.Run("definition tx bridges sdk ConfigTx apply rollback and committed", func(t *testing.T) {
		t.Parallel()

		notifier := &filterapitest.Notifier{}
		var active string
		parse := func(sections []sdk.ConfigSection) (string, bool, error) {
			if len(sections) == 0 {
				return "", false, nil
			}
			return sections[0].Data, true, nil
		}
		pub := filterapi.NewDefinitionPublisher(notifier, testPlugin,
			func(before, after string) []string {
				if before == after {
					return nil
				}
				return []string{"egress"}
			},
			func(cfg string) { active = cfg },
		)
		tx := filterapi.NewDefinitionTx("", parse, pub, func(cfg string) error {
			return pub.Publish(ctx, cfg)
		})

		require.NoError(t, tx.Configure([]sdk.ConfigSection{{Root: "policy", Data: "v1"}}))
		require.NoError(t, tx.Committed(ctx))
		assert.Empty(t, notifier.Events())

		require.NoError(t, tx.Verify([]sdk.ConfigSection{{Root: "policy", Data: "v2"}}))
		require.NoError(t, tx.Apply())
		require.NoError(t, tx.Rollback())
		require.NoError(t, tx.Committed(ctx))
		assert.Equal(t, "v1", active)
		assert.Equal(t, []bgpevents.FilterDefinitionChanged{
			{Refs: []string{filterRef}, Phase: bgpevents.FilterDefinitionPhaseApply},
			{Refs: []string{filterRef}, Phase: bgpevents.FilterDefinitionPhaseRollback},
		}, notifier.Events())

		require.NoError(t, tx.Verify([]sdk.ConfigSection{{Root: "policy", Data: "v3"}}))
		require.NoError(t, tx.Apply())
		require.NoError(t, tx.Committed(ctx))
		assert.Equal(t, "v3", active)
		events := notifier.Events()
		require.Len(t, events, 4)
		assert.Equal(t, bgpevents.FilterDefinitionChanged{
			Refs:  []string{filterRef},
			Phase: bgpevents.FilterDefinitionPhaseApply,
		}, events[2])
		assert.Equal(t, bgpevents.FilterDefinitionChanged{
			Refs:  []string{filterRef},
			Phase: bgpevents.FilterDefinitionPhaseCommit,
		}, events[3])

		// Unchanged apply emits nothing on Apply or Committed.
		require.NoError(t, tx.Verify([]sdk.ConfigSection{{Root: "policy", Data: "v3"}}))
		require.NoError(t, tx.Apply())
		require.NoError(t, tx.Committed(ctx))
		assert.Len(t, notifier.Events(), 4)
	})

	t.Run("legacy NotifyDefinitionsChanged keeps empty phase", func(t *testing.T) {
		t.Parallel()

		notifier := &filterapitest.Notifier{}
		require.NoError(t, filterapi.NotifyDefinitionsChanged(ctx, notifier, testPlugin, []string{"egress"}))
		assert.Equal(t, []bgpevents.FilterDefinitionChanged{
			{Refs: []string{filterRef}},
		}, notifier.Events())

		notifier.FailNext(1)
		err := filterapi.NotifyDefinitionsChanged(ctx, notifier, testPlugin, []string{"egress"})
		if !errors.Is(err, filterapitest.ErrNoticeRefused) {
			t.Fatalf("error %v, want ErrNoticeRefused", err)
		}
	})
}
