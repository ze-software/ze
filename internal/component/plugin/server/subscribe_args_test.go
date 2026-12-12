// Design: docs/architecture/api/commands.md -- the subscription grammar is the leaves ze-cli-subscribe-cmd declares
// Related: subscribe.go -- ParseSubscription reads those leaves

package server

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/subscribe/yang" // Registers ze-cli-subscribe-cmd, whose leaves are read here.
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
)

// cmdRequestSubscribe is the command whose leaves a subscription is read from.
const cmdRequestSubscribe = "request subscribe"

// parseSubscriptionLine binds words to the leaves of request subscribe, as
// every route does before it calls the handler, then parses the subscription
// from the bound leaves. A line the model refuses answers the model's refusal:
// it never reaches the handler.
func parseSubscriptionLine(t *testing.T, words []string) (*Subscription, error) {
	t.Helper()
	validated, err := command.ValidateModelArgs(cmdRequestSubscribe, words, nil)
	if err != nil {
		return nil, err
	}
	return ParseSubscription(validated)
}

// TestSubscriptionReadsTheDeclaredLeaves proves every spelling the grammar
// allows reaches the same subscription through the leaves.
//
// VALIDATES: the bare namespace, the namespace after its keyword, the implied
// bgp namespace beside a peer, the plugin filter and the direction are each
// read from the leaf the model bound.
// PREVENTS: the handler scanning the typed words for keywords of its own, so
// the grammar the model declares and the one the handler reads drift apart.
func TestSubscriptionReadsTheDeclaredLeaves(t *testing.T) {
	cases := []struct {
		name      string
		words     []string
		namespace string
		event     string
		direction events.Direction
		peer      string
		plugin    string
	}{
		{"bare namespace", []string{"bgp", "event", "update"}, "bgp", "update", events.DirBoth, "", ""},
		{"keyed namespace", []string{"namespace", "bgp-rib", "event", "cache"}, "bgp-rib", "cache", events.DirBoth, "", ""},
		{"peer implies bgp", []string{"peer", "192.0.2.1", "event", "state"}, "bgp", "state", events.DirBoth, "192.0.2.1", ""},
		{"peer then namespace", []string{"peer", "!edge1", "bgp", "event", "update", "direction", "sent"}, "bgp", "update", events.DirSent, "!edge1", ""},
		{"plugin filter", []string{"plugin", "rib-cache", "bgp-rib", "event", "cache"}, "bgp-rib", "cache", events.DirBoth, "", "rib-cache"},
		{"direction first", []string{"direction", "received", "bgp", "event", "update"}, "bgp", "update", events.DirReceived, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sub, err := parseSubscriptionLine(t, tc.words)
			require.NoError(t, err, "%q", tc.words)
			assert.Equal(t, tc.namespace, sub.Namespace.String())
			assert.Equal(t, tc.event, sub.EventType.String())
			assert.Equal(t, tc.direction, sub.Direction)
			assert.Equal(t, tc.plugin, sub.PluginFilter)
			if tc.peer == "" {
				assert.Nil(t, sub.PeerFilter)
				return
			}
			require.NotNil(t, sub.PeerFilter)
			assert.Equal(t, tc.peer, sub.PeerFilter.Selector)
		})
	}
}

// TestSubscriptionRefusesWordsItDoesNotDeclare proves a word the grammar does
// not declare is refused rather than dropped, and that peer and plugin are
// one choice.
//
// VALIDATES: a second bare word beside the namespace and a bare word beside a
// keyed namespace are refused with a problem naming the word, whichever of the
// dispatcher's leftover judgment or the parser meets it first; peer with
// plugin is refused with a problem, a why and the usage as the fix.
// PREVENTS: `request subscribe bgp event update sent` subscribing to both
// directions while the operator asked for one, because the stray word was
// ignored.
func TestSubscriptionRefusesWordsItDoesNotDeclare(t *testing.T) {
	for _, tc := range []struct {
		name  string
		words []string
		stray string
	}{
		{"second bare word", []string{"bgp", "event", "update", "sent"}, "sent"},
		{"bare word beside keyed namespace", []string{"namespace", "bgp", "event", "update", "extra"}, "extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub, err := parseSubscriptionLine(t, tc.words)
			require.Error(t, err, "%q answered %+v", tc.words, sub)
			refusal, isOperatorError := errors.AsType[*opererr.Error](err)
			require.True(t, isOperatorError, "%q refused with %T: %v", tc.words, err, err)
			assert.Contains(t, refusal.Problem(), tc.stray, "the refusal names the word the grammar does not take")
			assert.NotEmpty(t, refusal.Why())
			assert.NotEmpty(t, refusal.Fix())
		})
	}

	t.Run("peer and plugin", func(t *testing.T) {
		words := []string{"peer", "*", "plugin", "rib-cache", "bgp", "event", "update"}
		sub, err := parseSubscriptionLine(t, words)
		require.Error(t, err, "%q answered %+v", words, sub)
		refusal, isOperatorError := errors.AsType[*opererr.Error](err)
		require.True(t, isOperatorError, "refused with %T: %v", err, err)
		assert.Equal(t, "a subscription takes peer or plugin, not both", refusal.Problem())
		assert.NotEmpty(t, refusal.Why())
		assert.Equal(t, "request subscribe "+subscriptionUsage, refusal.Fix())
	})
}
