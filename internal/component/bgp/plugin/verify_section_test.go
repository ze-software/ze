package plugin

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: BGP reads the contents of a delivered bgp section, which the
// server wraps in its root key, through ONE parser: the config verify and the
// operation decomposer both call parseBGPSection.
// PREVENTS: the wrapped section reaching PeersFromTree, which then finds no
// `peer` key and answers no peers, so reactor.VerifyPeerBFDProfiles passed
// every candidate and a commit that deleted a profile a peer names was
// accepted. Also prevents a non-empty object that lacks the bgp key being
// read as an empty tree, which would reach the peer reconcile as "no peers"
// and remove every peer.
func TestParseBGPSection(t *testing.T) {
	tree, err := parseBGPSection(`{"bgp":{"peer":{"peer1":{}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tree["peer"]; !ok {
		t.Fatalf("unwrapped tree %v has no peer key", tree)
	}

	tree, err = parseBGPSection(`{}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 0 {
		t.Fatalf("a deleted root answered %v, want an empty tree", tree)
	}

	refused := []struct {
		name string
		data string
		want string
	}{
		{"bgp value not an object", `{"bgp":"text"}`, "not an object"},
		{"object without the bgp key", `{"peer":{"peer1":{}}}`, "has no bgp key"},
		{"json null", `null`, "not an object"},
		{"empty string", ``, "unmarshal"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseBGPSection(tc.data)
			if err == nil {
				t.Fatalf("%q answered tree %v, want a refusal", tc.data, got)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%q refused with %q, want it to contain %q", tc.data, err, tc.want)
			}
		})
	}
}

// TestParseBGPPolicyLookupAndDynamicRanges proves the BGP plugin distinguishes
// an absent policy delivery (refused as undelivered) from a delivered empty
// policy root (refused as unknown address group), resolves dynamic group
// ranges regardless of section delivery order, accepts dormant none/empty-
// complement templates, and refuses host bits and empty groups alone.
//
// VALIDATES: AC-6, AC-7, AC-13, AC-17 on parseBGPPolicyLookup and
// verifyBGPDynamicGroupRanges.
// PREVENTS: an absent policy section silently substituting empty or skipping
// dynamic range validation during config verify.
func TestParseBGPPolicyLookupAndDynamicRanges(t *testing.T) {
	dynBGP, err := parseBGPSection(`{"bgp":{"group":{"branches":{"connection":{"remote":{"ip":"dynamic","range":["@branches"],"connect":"false"}}}}}}`)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("absent policy section refuses @group as undelivered", func(t *testing.T) {
		lookup, err := parseBGPPolicyLookup([]sdk.ConfigSection{{Root: configRootBGP, Data: `{}`}})
		if err != nil {
			t.Fatalf("unexpected lookup error: %v", err)
		}
		if lookup.Delivered() {
			t.Fatal("absent policy section must yield Delivered() == false")
		}
		err = verifyBGPDynamicGroupRanges(dynBGP, lookup)
		if err == nil || !strings.Contains(err.Error(), "policy section was not delivered") {
			t.Fatalf("err = %v, want undelivered policy refusal", err)
		}
	})

	t.Run("empty policy root refuses @group as unknown group", func(t *testing.T) {
		lookup, err := parseBGPPolicyLookup([]sdk.ConfigSection{{Root: policy.RootName, Data: `{}`}})
		if err != nil {
			t.Fatalf("unexpected lookup error: %v", err)
		}
		if !lookup.Delivered() {
			t.Fatal("empty delivered policy root must yield Delivered() == true")
		}
		err = verifyBGPDynamicGroupRanges(dynBGP, lookup)
		if err == nil || !strings.Contains(err.Error(), "no address group branches is defined") {
			t.Fatalf("err = %v, want unknown group refusal", err)
		}
	})

	t.Run("delivered policy resolves @branches and dormant templates", func(t *testing.T) {
		lookup, err := parseBGPPolicyLookup([]sdk.ConfigSection{
			{Root: configRootBGP, Data: `{}`},
			{Root: policy.RootName, Data: `{"policy":{"address-group":{"branches":{"cidr":["10.20.0.0/16","2001:db8:20::/48"]},"quarantine":{"cidr":["none"]},"empty":{}}}}`},
		})
		if err != nil {
			t.Fatalf("unexpected lookup error: %v", err)
		}
		if err := verifyBGPDynamicGroupRanges(dynBGP, lookup); err != nil {
			t.Fatalf("valid @branches refused: %v", err)
		}
		dormantBGP, err := parseBGPSection(`{"bgp":{"group":{"paused":{"connection":{"remote":{"ip":"dynamic","range":["@quarantine"],"connect":"false"}}}}}}`)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifyBGPDynamicGroupRanges(dormantBGP, lookup); err != nil {
			t.Fatalf("dormant @quarantine refused: %v", err)
		}
		emptyRefBGP, err := parseBGPSection(`{"bgp":{"group":{"bad":{"connection":{"remote":{"ip":"dynamic","range":["@empty"],"connect":"false"}}}}}}`)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifyBGPDynamicGroupRanges(emptyRefBGP, lookup); err == nil || !strings.Contains(err.Error(), "only empty address groups") {
			t.Fatalf("err = %v, want only empty address groups refusal", err)
		}
	})

	t.Run("malformed policy section refused", func(t *testing.T) {
		for _, bad := range []string{`null`, `{"policy":"text"}`, `{"other":{}}`} {
			if _, err := parseBGPPolicyLookup([]sdk.ConfigSection{{Root: policy.RootName, Data: bad}}); err == nil {
				t.Errorf("policy payload %q accepted, want error", bad)
			}
		}
	})
}
