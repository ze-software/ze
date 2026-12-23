package bgpconfig

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
)

// TestGroupMD5PasswordTooLongIsRefused loads parityConfig with an 81-octet
// TCP MD5 password on one of its two groups at a time.
//
// VALIDATES: the load refuses the password a static peer inherits from its
// group, and the one on a dynamic group, with the length and no password.
// PREVENTS: a password no socket takes passing the configuration because it is
// written on a group and not on the peer.
func TestGroupMD5PasswordTooLongIsRefused(t *testing.T) {
	const written = "password ixp-secret;"
	require.Equal(t, 2, strings.Count(parityConfig, written), "precondition: one password on each group")
	long := strings.Repeat("k", 81)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	// The dynamic group is the first of the two in parityConfig.
	dynamicGroup := strings.Replace(parityConfig, written, "password "+long+";", 1)
	first := strings.Index(parityConfig, written) + len(written)
	staticGroup := parityConfig[:first] + strings.Replace(parityConfig[first:], written, "password "+long+";", 1)
	for owner, text := range map[string]string{"dynamic group": dynamicGroup, "static group": staticGroup} {
		t.Run(owner, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse(text)
			require.NoError(t, err)
			_, _, err = peersAndDynamicGroups(tree)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "81 octets")
			assert.NotContains(t, err.Error(), long, "the refusal prints the password")
		})
	}
}

// parityConfig declares one static peer and one dynamic group whose blocks state
// the same thing, under a bgp level that states policy for both.
//
// Every leaf here is one an IXP route server sets, and each was reported dropped
// on the dynamic path on 2026-08-13: the filter chains, MD5, BFD, capture, the
// community send list, as-override, route-reflector-client, cluster-id,
// accept-srv6-prefix-sid, link-local, the local-as options, the process
// bindings, and the timers with their RFC 4271 Section 4.2 and RFC 9687 validation.
const parityConfig = `
bgp {
	router-id 1.2.3.4;


	filter {
		import { filters [ MEMBERS ]; final accept; }
	}

	session {
		asn { local 65000; }
	}

	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.1.0.0/16; }
			local  { ip 10.0.0.1; accept true; }
			md5 { password ixp-secret; }
			ttl { max 2; }
			bfd { mode single-hop; }
		}
		session {
			asn { local 65010; local-options [ no-prepend replace-as ]; }
			router-id 5.6.7.8;
			as-override true;
			route-reflector-client true;
			cluster-id 8.8.8.8;
			accept-srv6-prefix-sid true;
			accept-origin-validation-state true;
			send-origin-validation-state true;
			link-local fe80::1;
			community { send [ standard large ]; }
			family {
				ipv4/unicast {
					mode enable;
					prefix { maximum 10000; }
				}
			}
			capability { route-refresh enable; }
		}
		timer {
			receive-hold-time 90;
			keepalive 30;
			connect-retry 7;
		}
		filter {
			import { filters [ MEMBERS ]; final accept; }
		}
		bus {
			send { allow [ bgp:update bgp:state bgp:refresh ]; }
		}
	}

	group static-twin {
		connection {
			local  { ip 10.0.0.1; accept true; }
			md5 { password ixp-secret; }
			ttl { max 2; }
			bfd { mode single-hop; }
		}
		session {
			asn { local 65010; local-options [ no-prepend replace-as ]; }
			router-id 5.6.7.8;
			as-override true;
			route-reflector-client true;
			cluster-id 8.8.8.8;
			accept-srv6-prefix-sid true;
			accept-origin-validation-state true;
			send-origin-validation-state true;
			link-local fe80::1;
			community { send [ standard large ]; }
			family {
				ipv4/unicast {
					mode enable;
					prefix { maximum 10000; }
				}
			}
			capability { route-refresh enable; }
		}
		timer {
			receive-hold-time 90;
			keepalive 30;
			connect-retry 7;
		}
		filter {
			import { filters [ MEMBERS ]; final accept; }
		}
		bus {
			send { allow [ bgp:update bgp:state bgp:refresh ]; }
		}

		peer member {
			connection {
				remote { ip 10.0.0.2; connect false; }
			}
			session {
				asn { remote 65020; }
			}
		}
	}
}
policy {
	prefix-list MEMBERS-LIST {
		entry rfc1918 {
			prefix 10.0.0.0/8;
			le 32;
		}
	}
	statement MEMBERS {
		rule allow {
			when { prefix-list MEMBERS-LIST; }
			action accept;
		}
		default deny;
	}
	loop-detection LOOPS {
		allow-own-as 2;
		cluster-id 9.9.9.9;
	}
}
`

// TestDynamicGroupTemplateMatchesAStaticPeer parses one config holding a static
// peer and a dynamic group that state the same settings, and refuses any field
// on which the two disagree.
//
// VALIDATES: a dynamic group's template is built by the same parser and the same
// post-parse layers as a statically configured peer.
// PREVENTS: the defect CLASS. The dynamic group had its own parser and its own
// walk of the config tree, so a leaf read for a static peer and not for a group
// was dropped in silence. The four bugs of 2026-08-13 were each one such leaf,
// and the severe one is in this config: no import-policy assignment was
// reachable from the dynamic path at all, so an IXP route server applied NO
// import or export policy to any member -- no prefix filtering, no AS-path
// filtering, no community handling, no IRR validation.
//
// A leaf added to the peer parser and not to the group's makes this test fail on
// the field it lands in, which is the point: the next reader gets the field name
// rather than a report from an operator.
func TestDynamicGroupTemplateMatchesAStaticPeer(t *testing.T) {
	noInsertingPluginLoaded(t)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(parityConfig)
	require.NoError(t, err)

	peers, groups, err := peersAndDynamicGroups(tree)
	require.NoError(t, err)
	require.Len(t, groups, 1, "one dynamic group")
	require.Len(t, peers, 1, "one static peer")

	dyn, static := groups[0].Settings, peers[0]

	// What the two cannot agree on, and why. Everything else must match.
	diverge := map[string]string{
		"Name":           "the group's name against the peer's name",
		"GroupName":      "each belongs to the group it was declared in",
		"BusPath":        "the group's canonical bus path against the peer's canonical bus path",
		"BusGroupPath":   "a dynamic group is its own root container while a static peer belongs to a parent group",
		"BusSource":      "the config source location carries the group's or peer's canonical bus path",
		"GroupBusSource": "the inherited group bus source carries each group's canonical bus path",
		"Address":        "the group states `ip dynamic`; a member's address arrives with its connection",
		"PeerAS":         "RFC 4271 Section 4.2: a dynamic member's AS arrives in its OPEN",
		"IsDynamic":      "the flag that separates the two populations",
		"Connection":     "a dynamic group only ever accepts; the static peer's mode is its own",
	}

	dv, sv := reflect.ValueOf(*dyn), reflect.ValueOf(*static)
	typ := dv.Type()
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		if _, ok := diverge[name]; ok {
			continue
		}
		// A policy whose chain names a match instance carries the chain compiled
		// for it, built afresh for each peer and holding funcs, so no two compiles
		// compare equal. It is compiled from the policy's own refs and final
		// (Policy.WithLibrary), so the refs, the final, the in-process bindings
		// and whether a compiled chain is present are what can diverge.
		if staticPolicy, ok := reflect.TypeAssert[filterapi.Policy](sv.Field(i)); ok {
			dynPolicy, isPolicy := reflect.TypeAssert[filterapi.Policy](dv.Field(i))
			require.True(t, isPolicy, "PeerSettings.%s", name)
			assert.Equalf(t, staticPolicy.Library() != nil, dynPolicy.Library() != nil,
				"PeerSettings.%s: one side compiled a library chain and the other did not", name)
			assert.Equalf(t, staticPolicy.WithLibrary(nil), dynPolicy.WithLibrary(nil),
				"PeerSettings.%s differs between a static peer and a dynamic group configured identically.", name)
			continue
		}
		assert.Equalf(t, sv.Field(i).Interface(), dv.Field(i).Interface(),
			"PeerSettings.%s differs between a static peer and a dynamic group configured identically.\n"+
				"Both are parsed by reactor.parsePeerSettings and both walk peersAndDynamicGroups, so a "+
				"difference here means one path reads a leaf the other does not. Fix the parser or the "+
				"walk; do not special-case the field.", name)
	}
}

// TestDynamicGroupInheritsTheFilterChain is the severe case on its own, stated
// as the operator's outcome rather than as a struct comparison.
//
// VALIDATES: the bgp-level and group-level import and export chains reach a
// dynamic group's members, canonicalized and with the loop-detection default
// prepended, exactly as they reach a static peer.
// PREVENTS: an IXP route server accepting every member and filtering none of
// them. The config above states `filter import { filters [ MEMBERS ]; final accept; }` at two levels, and
// until 2026-08-13 a dynamic member's chain was empty.
func TestDynamicGroupInheritsTheFilterChain(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(parityConfig)
	require.NoError(t, err)

	_, groups, err := peersAndDynamicGroups(tree)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	dyn := groups[0].Settings

	names := make([]string, 0, len(dyn.ImportPolicy.Filters()))
	for _, ref := range dyn.ImportPolicy.Filters() {
		names = append(names, ref.Name)
	}

	// LOOPS first: prependDefaultFilters puts loop detection at the head of every
	// import chain (RFC 4271 Section 9). Then MEMBERS twice, once from the bgp
	// level and once from the group, because the chains accumulate. MEMBERS is
	// a match instance, which no filter plugin serves, so it keeps its plain
	// name.
	require.Equal(t, []string{"loop:LOOPS", "MEMBERS", "MEMBERS"}, names)

	// The loop-detection entry's own settings landed too, which is the layer that
	// reads the chain it was just given.
	assert.Equal(t, uint8(2), dyn.LoopAllowOwnAS, "allow-own-as from the loop-detection entry named in the chain")
	assert.Equal(t, uint32(0x09090909), dyn.LoopClusterID, "cluster-id from the same entry")
}

// TestDynamicGroupRefusesAHoldTimeTheStaticPathRefuses drives RFC 4271
// Section 4.2 timer validation from the dynamic-group entry point.
//
// RFC 4271 Section 4.2: "Hold Time ... MUST be either zero or at least three
// seconds."
//
// VALIDATES: the group's timers are validated by the same code as a peer's.
// PREVENTS: a dynamic group accepting a hold time the static path refuses. The
// group had its own timer parser, which read the four leaves and validated none
// of them, so `receive-hold-time 2` was accepted and advertised.
func TestDynamicGroupRefusesAHoldTimeTheStaticPathRefuses(t *testing.T) {
	_, err := reactor.ParseDynamicGroupTemplate("ix", map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "10.0.0.1"}},
		"session":    map[string]any{"asn": map[string]any{"local": "65000"}},
		"timer":      map[string]any{"receive-hold-time": "2"},
	}, 65000, 0x01020304)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "RFC 4271")
}
