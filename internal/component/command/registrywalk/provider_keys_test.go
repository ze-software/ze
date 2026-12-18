// Design: docs/architecture/api/commands.md — per-command declarations: protocol providers and their `| limit` keys
// Related: registry_walk_test.go — allLimits and providerLimits, the walk this test judges
// Related: census_kinds_test.go — the census that reads provider keys through the walk

package registrywalk

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// TestRegistryWalkReportsProviderKeys asserts that the walk the census reads
// reports every `| limit` key every registered protocol provider adds, once,
// with the kind the provider declares, under the provider's command and
// protocol, read from the provider registry and never from a list here; that
// every provider key the walk reports comes from a registered provider; and
// that no provider key is reported as a key of the command itself.
//
// VALIDATES: spec-show-rib-14 AC-11: allLimits holds each key of (show rib,
// bgp) with its kind, keyed by command and protocol, so
// TestCensusKindsTableCoversEveryKey refuses a provider key with no row and
// TestCensusKindsJudgeAsTheirHandlers finds each provider row.
// PREVENTS: a provider key no census row judges because the walk cannot see
// it, and a provider key read as the command's own, which would let the
// command's default selector, leftover-word redirect or family check name a
// key only one protocol's line takes.
func TestRegistryWalkReportsProviderKeys(t *testing.T) {
	walk := readRegistryWalk(t)
	limits := walk.allLimits(t)

	// The bgp provider is the one whose keys the census moved here; it must
	// be registered with keys, or the walk would be judged over nothing.
	bgp, found := command.ProtocolProviderFor("show rib", "bgp")
	if !found {
		t.Fatal("the bgp provider of show rib is not registered: the composition root is not linked")
	}
	if len(bgp.Keys) == 0 {
		t.Fatal("the bgp provider of show rib declares no | limit key")
	}

	providers := command.ProtocolProviders()
	for i := range providers {
		provider := &providers[i]
		path := normalizePath(provider.Command)
		for _, declared := range provider.Keys {
			key := strings.ToLower(declared.Key)
			at := censusKey(path, provider.Protocol, key)
			reported := 0
			for _, limit := range limits {
				if limit.command != path {
					continue
				}
				if limit.protocol != provider.Protocol {
					continue
				}
				if limit.key != key {
					continue
				}
				reported++
				if limit.kind != declared.Kind {
					t.Errorf("%s: the walk reports kind %q, the provider declares %q", at, limit.kind, declared.Kind)
				}
				if limit.channel != channelProvider {
					t.Errorf("%s: the walk reports channel %s, want provider", at, limit.channel)
				}
			}
			if reported != 1 {
				t.Errorf("%s: the walk reports the provider's key %d times, want once", at, reported)
			}
		}
		for _, own := range walk.limitsAt(path) {
			if own.protocol != "" {
				t.Errorf("%s: limitsAt reports provider %s's key %s among the command's own keys", path, own.protocol, own.key)
				continue
			}
			for _, declared := range provider.Keys {
				if strings.EqualFold(own.key, declared.Key) {
					t.Errorf("%s: key %s of provider %s is reported as the command's own key", path, own.key, provider.Protocol)
				}
			}
		}
	}

	for _, limit := range limits {
		if limit.protocol == "" {
			if limit.channel == channelProvider {
				t.Errorf("%s: a provider-channel key carries no protocol", censusKey(limit.command, "", limit.key))
			}
			continue
		}
		at := censusKey(limit.command, limit.protocol, limit.key)
		if censusKey(limit.command, "", limit.key) == at {
			t.Errorf("%s: a provider key shares the census key of the command's own key", at)
		}
		provider, registered := command.ProtocolProviderFor(limit.command, limit.protocol)
		if !registered {
			t.Errorf("%s: the walk reports a key of a provider the registry does not hold", at)
			continue
		}
		declares := slices.ContainsFunc(provider.Keys, func(declared command.ProviderKey) bool {
			return strings.EqualFold(declared.Key, limit.key)
		})
		if !declares {
			t.Errorf("%s: the walk reports a key the provider does not declare", at)
		}
	}
}
