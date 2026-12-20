package watchdog

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: OnConfigure extracts watchdog routes from JSON config tree
// PREVENTS: Config delivery produces empty or wrong route store

func TestParseConfigBasic(t *testing.T) {
	// Mimics the JSON produced by ResolveBGPTree + ToMap for a peer with one watchdog update block.
	// Peers are keyed by name with remote.ip inside.
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "127.0.0.1", "as": "65533"}},
				"update": {
					"default": {
						"attribute": {
							"origin": "igp",
							"next-hop": "1.2.3.4",
							"local-preference": "100"
						},
						"nlri": {
							"ipv4/unicast": {
								"operation": "add", "ipv4-prefix": ["77.77.77.77/32"]
							}
						},
						"watchdog": {
							"name": "dnsr",
							"withdraw": "true"
						}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	// Pool key is the remote IP, not the peer name.
	pools, ok := peerPools["127.0.0.1"]
	if !ok {
		t.Fatal("no pools for 127.0.0.1")
	}

	pool := pools.getPool("dnsr")
	if pool == nil {
		t.Fatal("no pool named dnsr")
		return
	}

	routes := pool.Routes()
	if len(routes) != 1 {
		t.Fatalf("route count = %d, want 1", len(routes))
	}

	entry := routes[0]
	if entry.Key != "77.77.77.77/32#0" {
		t.Errorf("Key = %q, want 77.77.77.77/32#0", entry.Key)
	}

	// Verify announce command contains expected attributes (long-form keywords via shared.FormatAnnounceCommand)
	wantAnnounce := "update text origin igp local-preference 100 nhop 1.2.3.4 nlri add 77.77.77.77/32"
	if entry.AnnounceCmd != wantAnnounce {
		t.Errorf("AnnounceCmd:\n  got  %q\n  want %q", entry.AnnounceCmd, wantAnnounce)
	}

	wantWithdraw := "update text nlri del 77.77.77.77/32"
	if entry.WithdrawCmd != wantWithdraw {
		t.Errorf("WithdrawCmd:\n  got  %q\n  want %q", entry.WithdrawCmd, wantWithdraw)
	}
}

// VALIDATES: Routes with withdraw flag start as not-initially-announced
// PREVENTS: Withdrawn routes sent prematurely on session up

func TestParseConfigWithdrawFlag(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "10.0.0.1"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
						"watchdog": {"name": "dns", "withdraw": "true"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pools := peerPools["10.0.0.1"]
	pool := pools.getPool("dns")
	routes := pool.Routes()

	// Route should exist but NOT be announced for any peer
	if routes[0].announced["10.0.0.1"] {
		t.Error("withdraw=true route should not be initially announced")
	}
}

// VALIDATES: Multiple peers with different watchdog groups
// PREVENTS: Cross-peer route contamination

func TestParseConfigMultiplePeers(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "10.0.0.1"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
						"watchdog": {"name": "dns"}
					}
				}
			},
			"peer2": {
				"connection": {"remote": {"ip": "10.0.0.2"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "10.0.0.2"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.1.0/24"]}},
						"watchdog": {"name": "web"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	if len(peerPools) != 2 {
		t.Fatalf("peer count = %d, want 2", len(peerPools))
	}

	// Pools keyed by remote IP
	if peerPools["10.0.0.1"].getPool("dns") == nil {
		t.Error("10.0.0.1 missing dns pool")
	}
	if peerPools["10.0.0.1"].getPool("web") != nil {
		t.Error("10.0.0.1 should not have web pool")
	}

	if peerPools["10.0.0.2"].getPool("web") == nil {
		t.Error("10.0.0.2 missing web pool")
	}
}

// VALIDATES: Update blocks without watchdog are skipped
// PREVENTS: Non-watchdog routes captured by plugin

func TestParseConfigSkipsNonWatchdog(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "10.0.0.1"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}}
					},
					"default#1": {
						"attribute": {"origin": "igp", "next-hop": "10.0.0.1"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.1.0/24"]}},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pools := peerPools["10.0.0.1"]
	if pools == nil {
		t.Fatal("no pools for 10.0.0.1")
		return
	}

	pool := pools.getPool("dns")
	if pool == nil {
		t.Fatal("missing dns pool")
		return
	}

	routes := pool.Routes()
	if len(routes) != 1 {
		t.Errorf("route count = %d, want 1 (only watchdog route)", len(routes))
	}
}

// VALIDATES: Multiple NLRI prefixes in same update block
// PREVENTS: Only first prefix captured, rest lost

func TestParseConfigMultiplePrefixes(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {
							"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24", "10.0.1.0/24"]}
						},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["10.0.0.1"].getPool("dns")
	routes := pool.Routes()
	if len(routes) != 2 {
		t.Fatalf("route count = %d, want 2", len(routes))
	}
}

// VALIDATES: Config with nhop self
// PREVENTS: Self next-hop not passed through to text command

func TestParseConfigNhopSelf(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "self"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["10.0.0.1"].getPool("dns")
	route := pool.Routes()[0]

	if route.AnnounceCmd != "update text origin igp nhop self nlri add 10.0.0.0/24" {
		t.Errorf("AnnounceCmd = %q, expected nhop self", route.AnnounceCmd)
	}
}

// VALIDATES: Bare IP addresses are normalized to CIDR notation
// PREVENTS: "invalid prefix: 77.77.77.77" from text command parser (ExaBGP migration produces bare IPs)

func TestParseConfigBareIPNormalized(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "127.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["77.77.77.77"]}},
						"watchdog": {"name": "dnsr", "withdraw": "true"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["127.0.0.1"].getPool("dnsr")
	route := pool.Routes()[0]

	// Bare IP must be normalized to /32
	if route.Key != "77.77.77.77/32#0" {
		t.Errorf("Key = %q, want 77.77.77.77/32#0", route.Key)
	}

	wantAnnounce := "update text origin igp nhop 1.2.3.4 nlri add 77.77.77.77/32"
	if route.AnnounceCmd != wantAnnounce {
		t.Errorf("AnnounceCmd:\n  got  %q\n  want %q", route.AnnounceCmd, wantAnnounce)
	}

	wantWithdraw := "update text nlri del 77.77.77.77/32"
	if route.WithdrawCmd != wantWithdraw {
		t.Errorf("WithdrawCmd:\n  got  %q\n  want %q", route.WithdrawCmd, wantWithdraw)
	}
}

// VALIDATES: Bare IPv6 addresses are normalized to /128
// PREVENTS: IPv6 host routes from ExaBGP migration fail text command parser

func TestParseConfigBareIPv6Normalized(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "::1"},
						"nlri": {"ipv6/unicast": {"operation": "add", "ipv6-prefix": ["2001:db8::1"]}},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["10.0.0.1"].getPool("dns")
	route := pool.Routes()[0]

	if route.Key != "2001:db8::1/128#0" {
		t.Errorf("Key = %q, want 2001:db8::1/128#0", route.Key)
	}
}

// VALIDATES: Config with all attributes
// PREVENTS: Attribute parsing regression

func TestParseConfigAllAttributes(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {
							"origin": "igp",
							"next-hop": "10.0.0.1",
							"local-preference": "200",
							"med": "50",
							"as-path": "65001 65002",
							"community": "65000:100 65000:200",
							"large-community": "65000:1:2",
							"extended-community": "target:65000:100"
						},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["10.0.0.1"].getPool("dns")
	route := pool.Routes()[0]

	want := "update text origin igp as-path [65001 65002] med 50 local-preference 200 community [65000:100 65000:200] large-community [65000:1:2] extended-community [0002fde800000064] nhop 10.0.0.1 nlri add 10.0.0.0/24"
	if route.AnnounceCmd != want {
		t.Errorf("AnnounceCmd:\n  got  %q\n  want %q", route.AnnounceCmd, want)
	}
}

// TestParseConfigRefusesAnAttributeThatDoesNotParse proves a watchdog route
// attribute that does not parse fails the config rather than vanishing.
//
// VALIDATES: an extended-community, med, local-preference or origin value
// that does not parse is reported, naming the peer, the watchdog and the value.
// PREVENTS: the route being announced without the attribute its config gave it.
func TestParseConfigRefusesAnAttributeThatDoesNotParse(t *testing.T) {
	cases := map[string]string{
		"extended-community": `"extended-community": "bogus:1:2"`,
		"med":                `"med": "fifty"`,
		"local-preference":   `"local-preference": "-1"`,
		"origin":             `"origin": "sideways"`,
	}
	for name, attr := range cases {
		t.Run(name, func(t *testing.T) {
			jsonData := `{"bgp": {"peer": {"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {"default": {
					"attribute": {` + attr + `},
					"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
					"watchdog": {"name": "dns"}
				}}
			}}}}`
			_, err := parseConfig(jsonData)
			if err == nil {
				t.Fatalf("parseConfig accepted %s", attr)
			}
			for _, want := range []string{"peer 10.0.0.1 watchdog dns", name} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}

// TestParseConfigGroupAndPeerBothHaveWatchdog verifies both group-level and peer-level
// watchdog routes are collected when both levels have update blocks.
//
// VALIDATES: Group watchdog routes and peer watchdog routes are both present.
// PREVENTS: Peer update block shadowing group watchdog when both levels set.
func TestParseConfigGroupAndPeerBothHaveWatchdog(t *testing.T) {
	// Group has watchdog route 10.0.0.0/24 in pool "health".
	// Peer has its own watchdog route 20.0.0.0/24 in pool "dns".
	// Both should be collected.
	jsonData := `{
		"bgp": {
			"group": {
				"test-group": {
					"update": {
						"default": {
							"attribute": {"origin": "igp", "next-hop": "1.1.1.1"},
							"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
							"watchdog": {"name": "health"}
						}
					},
					"peer": {
						"peer1": {
							"connection": {"remote": {"ip": "10.0.0.1"}},
							"update": {
								"default": {
									"attribute": {"origin": "igp", "next-hop": "2.2.2.2"},
									"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["20.0.0.0/24"]}},
									"watchdog": {"name": "dns"}
								}
							}
						}
					}
				}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pools, ok := peerPools["10.0.0.1"]
	if !ok {
		t.Fatal("no pools for 10.0.0.1")
	}

	// Both pools should be present.
	healthPool := pools.getPool("health")
	if healthPool == nil {
		t.Fatal("missing 'health' pool from group-level watchdog")
		return
	}
	if len(healthPool.Routes()) != 1 {
		t.Fatalf("health pool: want 1 route, got %d", len(healthPool.Routes()))
	}

	dnsPool := pools.getPool("dns")
	if dnsPool == nil {
		t.Fatal("missing 'dns' pool from peer-level watchdog")
		return
	}
	if len(dnsPool.Routes()) != 1 {
		t.Fatalf("dns pool: want 1 route, got %d", len(dnsPool.Routes()))
	}
}

// VALIDATES: PoolEntry stores the Route struct alongside pre-computed commands (AC-13, AC-14)
// PREVENTS: MED override path has no Route to clone

func TestPoolEntryStoresRoute(t *testing.T) {
	// Config with MED attribute
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {
							"origin": "igp",
							"next-hop": "1.2.3.4",
							"med": "100"
						},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["10.0.0.1"].getPool("dns")
	entry := pool.Routes()[0]

	// Route must be stored
	if entry.Route.Family != family.IPv4Unicast {
		t.Errorf("Route.Family = %q, want ipv4/unicast", entry.Route.Family)
	}
	if entry.Route.Prefix != "10.0.0.0/24" {
		t.Errorf("Route.Prefix = %q, want 10.0.0.0/24", entry.Route.Prefix)
	}
	if entry.Route.NextHop != "1.2.3.4" {
		t.Errorf("Route.NextHop = %q, want 1.2.3.4", entry.Route.NextHop)
	}
	if entry.Route.MED == nil || *entry.Route.MED != 100 {
		t.Errorf("Route.MED = %v, want 100", entry.Route.MED)
	}
}

// VALIDATES: PoolEntry stores Route even when no MED in config
// PREVENTS: Nil Route when config has no MED attribute

func TestPoolEntryStoresRouteNoMED(t *testing.T) {
	jsonData := `{
		"bgp": {
			"peer": {
			"peer1": {
				"connection": {"remote": {"ip": "10.0.0.1"}},
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
						"watchdog": {"name": "dns"}
					}
				}
			}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pool := peerPools["10.0.0.1"].getPool("dns")
	entry := pool.Routes()[0]

	if entry.Route.Family != family.IPv4Unicast {
		t.Errorf("Route.Family = %q, want ipv4/unicast", entry.Route.Family)
	}
	if entry.Route.MED != nil {
		t.Errorf("Route.MED = %v, want nil", entry.Route.MED)
	}
}

// TestParseConfigGroupWatchdogPeerNoUpdate verifies group watchdog is inherited
// when the peer has no update block at all.
//
// VALIDATES: Group watchdog routes apply to peers without their own updates.
// PREVENTS: Group-level watchdog silently ignored for peers without update blocks.
func TestParseConfigGroupWatchdogPeerNoUpdate(t *testing.T) {
	jsonData := `{
		"bgp": {
			"group": {
				"test-group": {
					"update": {
						"default": {
							"attribute": {"origin": "igp", "next-hop": "1.1.1.1"},
							"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
							"watchdog": {"name": "health"}
						}
					},
					"peer": {
						"peer1": {
							"connection": {"remote": {"ip": "10.0.0.1"}}
						}
					}
				}
			}
		}
	}`

	peerPools, err := parseConfig(jsonData)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}

	pools, ok := peerPools["10.0.0.1"]
	if !ok {
		t.Fatal("no pools for 10.0.0.1 -- group watchdog not inherited")
	}

	healthPool := pools.getPool("health")
	if healthPool == nil {
		t.Fatal("missing 'health' pool from group-level watchdog")
		return
	}
	if len(healthPool.Routes()) != 1 {
		t.Fatalf("health pool: want 1 route, got %d", len(healthPool.Routes()))
	}
}

// TestParseConfigGlobalWatchdogInherited verifies global bgp.update watchdog
// blocks apply to standalone and grouped peers, accumulate with group and peer
// update blocks, and refuse duplicates and invalid global watchdog entries.
//
// VALIDATES: Global watchdog routes are inherited by standalone and grouped peers, accumulate with lower levels, and enforce duplicate and entry validation.
// PREVENTS: Global bgp { update { ... watchdog { ... } } } blocks being silently ignored by bgp-watchdog.
func TestParseConfigGlobalWatchdogInherited(t *testing.T) {
	const (
		globalPool   = "global-wd"
		globalPrefix = "10.0.10.0/24"
		globalKey    = "10.0.10.0/24#0"
		peer1IP      = "10.0.0.1"
		peer2IP      = "10.0.0.2"
	)

	t.Run("standalone and grouped peers without update blocks", func(t *testing.T) {
		jsonData := `{
			"bgp": {
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
						"watchdog": {"name": "global-wd"}
					}
				},
				"peer": {
					"peer1": {
						"connection": {"remote": {"ip": "10.0.0.1"}}
					}
				},
				"group": {
					"test-group": {
						"peer": {
							"peer2": {
								"connection": {"remote": {"ip": "10.0.0.2"}}
							}
						}
					}
				}
			}
		}`

		peerPools, err := parseConfig(jsonData)
		if err != nil {
			t.Fatalf("parseConfig: %v", err)
		}

		for _, addr := range []string{peer1IP, peer2IP} {
			pools, ok := peerPools[addr]
			if !ok {
				t.Fatalf("no pools for %s -- global watchdog not inherited", addr)
			}
			pool := pools.getPool(globalPool)
			if pool == nil {
				t.Fatalf("%s missing %q pool from global watchdog", addr, globalPool)
				return
			}
			routes := pool.Routes()
			if len(routes) != 1 {
				t.Fatalf("%s %s pool: want 1 route, got %d", addr, globalPool, len(routes))
			}
			if routes[0].Key != globalKey {
				t.Errorf("%s %s route key = %q, want %q", addr, globalPool, routes[0].Key, globalKey)
			}
		}
	})

	t.Run("accumulates with group and peer update blocks", func(t *testing.T) {
		jsonData := `{
			"bgp": {
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
						"watchdog": {"name": "global-wd"}
					}
				},
				"peer": {
					"peer1": {
						"connection": {"remote": {"ip": "10.0.0.1"}},
						"update": {
							"default": {
								"attribute": {"origin": "igp", "next-hop": "1.1.1.1"},
								"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.20.0/24"]}},
								"watchdog": {"name": "peer1-wd"}
							}
						}
					}
				},
				"group": {
					"test-group": {
						"update": {
							"default": {
								"attribute": {"origin": "igp", "next-hop": "2.2.2.2"},
								"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.30.0/24"]}},
								"watchdog": {"name": "group-wd"}
							}
						},
						"peer": {
							"peer2": {
								"connection": {"remote": {"ip": "10.0.0.2"}},
								"update": {
									"default": {
										"attribute": {"origin": "igp", "next-hop": "3.3.3.3"},
										"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.40.0/24"]}},
										"watchdog": {"name": "peer2-wd"}
									}
								}
							}
						}
					}
				}
			}
		}`

		peerPools, err := parseConfig(jsonData)
		if err != nil {
			t.Fatalf("parseConfig: %v", err)
		}

		wantByPeer := map[string]map[string]string{
			peer1IP: {
				globalPool: globalKey,
				"peer1-wd": "10.0.20.0/24#0",
			},
			peer2IP: {
				globalPool: globalKey,
				"group-wd": "10.0.30.0/24#0",
				"peer2-wd": "10.0.40.0/24#0",
			},
		}
		for addr, wantPools := range wantByPeer {
			pools, ok := peerPools[addr]
			if !ok {
				t.Fatalf("no pools for %s", addr)
			}
			for poolName, wantKey := range wantPools {
				pool := pools.getPool(poolName)
				if pool == nil {
					t.Fatalf("%s missing %q pool", addr, poolName)
					return
				}
				routes := pool.Routes()
				if len(routes) != 1 {
					t.Fatalf("%s %s pool: want 1 route, got %d", addr, poolName, len(routes))
				}
				if routes[0].Key != wantKey {
					t.Errorf("%s %s route key = %q, want %q", addr, poolName, routes[0].Key, wantKey)
				}
			}
		}
	})

	t.Run("duplicate route between global and group refused", func(t *testing.T) {
		jsonData := `{
			"bgp": {
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
						"watchdog": {"name": "global-wd"}
					}
				},
				"group": {
					"test-group": {
						"update": {
							"default": {
								"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
								"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
								"watchdog": {"name": "global-wd"}
							}
						},
						"peer": {
							"peer1": {
								"connection": {"remote": {"ip": "10.0.0.1"}}
							}
						}
					}
				}
			}
		}`

		_, err := parseConfig(jsonData)
		if err == nil {
			t.Fatal("parseConfig accepted duplicate route between global and group update blocks")
		}
		for _, want := range []string{"duplicate", globalPrefix} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %q", err, want)
			}
		}
	})

	t.Run("duplicate route between global and peer refused", func(t *testing.T) {
		jsonData := `{
			"bgp": {
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
						"watchdog": {"name": "global-wd"}
					}
				},
				"peer": {
					"peer1": {
						"connection": {"remote": {"ip": "10.0.0.1"}},
						"update": {
							"default": {
								"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
								"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
								"watchdog": {"name": "global-wd"}
							}
						}
					}
				}
			}
		}`

		_, err := parseConfig(jsonData)
		if err == nil {
			t.Fatal("parseConfig accepted duplicate route between global and peer update blocks")
		}
		for _, want := range []string{"duplicate", globalPrefix} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %q", err, want)
			}
		}
	})

	t.Run("unknown family in global watchdog refused", func(t *testing.T) {
		jsonData := `{
			"bgp": {
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"bogus/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
						"watchdog": {"name": "global-wd"}
					}
				},
				"peer": {
					"peer1": {
						"connection": {"remote": {"ip": "10.0.0.1"}}
					}
				}
			}
		}`

		_, err := parseConfig(jsonData)
		if err == nil {
			t.Fatal("parseConfig accepted unknown family in global watchdog update block")
		}
		for _, want := range []string{"unknown address family", "bogus/unicast"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %q", err, want)
			}
		}
	})

	t.Run("invalid withdraw value in global watchdog refused", func(t *testing.T) {
		jsonData := `{
			"bgp": {
				"update": {
					"default": {
						"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
						"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.10.0/24"]}},
						"watchdog": {"name": "global-wd", "withdraw": "maybe"}
					}
				},
				"peer": {
					"peer1": {
						"connection": {"remote": {"ip": "10.0.0.1"}}
					}
				}
			}
		}`

		_, err := parseConfig(jsonData)
		if err == nil {
			t.Fatal("parseConfig accepted invalid withdraw value in global watchdog update block")
		}
		for _, want := range []string{"invalid withdraw value", "maybe"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %q", err, want)
			}
		}
	})
}

// VALIDATES: a watchdog route's as-path reads each member with asn.Parse, so
// every RFC 5396 notation is accepted, and a member that is no AS number
// refuses the route.
// PREVENTS: an asdot member refused, or a bad member dropped so the route is
// announced with a shorter path than its config gave it.
func TestBuildRouteFromAttrsASPath(t *testing.T) {
	route, err := buildRouteFromAttrs(map[string]any{"as-path": "65001 1.10,4200000000"})
	if err != nil {
		t.Fatalf("as-path with asplain and asdot members: %v", err)
	}
	want := []uint32{65001, 65546, 4200000000}
	if len(route.ASPath) != len(want) {
		t.Fatalf("as-path = %v, want %v", route.ASPath, want)
	}
	for i := range want {
		if route.ASPath[i] != want[i] {
			t.Fatalf("as-path = %v, want %v", route.ASPath, want)
		}
	}

	_, err = buildRouteFromAttrs(map[string]any{"as-path": "65001 peer 65002"})
	if err == nil {
		t.Fatal("as-path with a member that is no AS number was accepted")
	}
	if !strings.Contains(err.Error(), `member "peer" is not an AS number`) {
		t.Fatalf("error %q does not name the refused member", err)
	}
}
