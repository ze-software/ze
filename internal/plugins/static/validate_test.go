package static

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func buildStaticVerifySections(t *testing.T, cfg string) []sdk.ConfigSection {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(cfg, nil)
	require.NoError(t, err)
	reg := staticRegistrationForTest(t)
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), append([]string(nil), reg.WantsConfigRoots...))
	require.NoError(t, err)
	return sections
}

func staticRegistrationForTest(t *testing.T) struct{ WantsConfigRoots []string } {
	t.Helper()
	return struct{ WantsConfigRoots []string }{
		WantsConfigRoots: []string{pluginName, instanceRoot, "network", "routing", "bfd", "interface"},
	}
}

// VALIDATES: AC-2 and AC-3 -- static next-table verify validation refuses direct
// self-loops (default -> default, red -> red), exact-same-prefix cycles across
// instances (2-hop, 3-hop, lasso, IPv6, and masked host-bit aliases), and
// undeclared target instances with operator errors naming the cyclic prefix and
// participating instances, while accepting overlapping two-way next-table routes
// and acyclic chains.
// PREVENTS: exact-prefix next-table loops reaching Loc-RIB/FIB or overlapping
// asymmetric return routes being rejected as loops.
func TestNextTableCycleValidation(t *testing.T) {
	t.Run("refuses direct self-loop in default", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
static {
	table default {
		route 10.9.0.0/24 {
			next-table default;
		}
	}
}
`)
		err := verifyStaticConfig(sections)
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "10.9.0.0/24")
		assert.Contains(t, refusal.Problem(), "default")
		assert.Contains(t, refusal.Problem(), "self-loop")
	})

	t.Run("refuses direct self-loop in named instance", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
network {
	instance red {
		table 1001;
		static {
			route 10.9.0.0/24 {
				next-table red;
			}
		}
	}
}
`)
		err := verifyStaticConfig(sections)
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "10.9.0.0/24")
		assert.Contains(t, refusal.Problem(), "red")
		assert.Contains(t, refusal.Problem(), "self-loop")
	})

	t.Run("refuses two-instance exact-prefix cycle", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
network {
	instance red {
		table 1001;
		static {
			route 10.9.0.1/24 {
				next-table blue;
			}
		}
	}
	instance blue {
		table 1002;
		static {
			route 10.9.0.0/24 {
				next-table red;
			}
		}
	}
}
`)
		err := verifyStaticConfig(sections)
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "10.9.0.0/24")
		assert.Contains(t, refusal.Problem(), "blue")
		assert.Contains(t, refusal.Problem(), "red")
	})

	t.Run("refuses three-instance cycle including default and lasso", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
network {
	instance green {
		table 1003;
		static {
			route 10.9.0.0/24 {
				next-table red;
			}
		}
	}
	instance red {
		table 1001;
		static {
			route 10.9.0.0/24 {
				next-table blue;
			}
		}
	}
	instance blue {
		table 1002;
		static {
			route 10.9.0.0/24 {
				next-table default;
			}
		}
	}
}
static {
	table default {
		route 10.9.0.0/24 {
			next-table red;
		}
	}
}
`)
		err := verifyStaticConfig(sections)
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "10.9.0.0/24")
		assert.Contains(t, refusal.Problem(), "red")
		assert.Contains(t, refusal.Problem(), "blue")
		assert.Contains(t, refusal.Problem(), "default")
		assert.NotContains(t, refusal.Problem(), "green")
	})

	t.Run("refuses IPv6 exact-prefix cycle", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
network {
	instance red {
		table 1001;
		static {
			route 2001:db8:9::/48 {
				next-table blue;
			}
		}
	}
	instance blue {
		table 1002;
		static {
			route 2001:db8:9::/48 {
				next-table red;
			}
		}
	}
}
`)
		err := verifyStaticConfig(sections)
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "2001:db8:9::/48")
		assert.Contains(t, refusal.Problem(), "red")
		assert.Contains(t, refusal.Problem(), "blue")
	})

	t.Run("refuses unknown target network instance", func(t *testing.T) {
		sections := []sdk.ConfigSection{
			{
				Root: pluginName,
				Data: `{"static":{"table":{"default":{"route":{"10.9.0.0/24":{"next-table":"ghost"}}}}}}`,
			},
			{
				Root: "network",
				Data: `{}`,
			},
		}
		err := verifyStaticConfig(sections)
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "ghost")
	})

	t.Run("allows overlapping two-way next-table routes", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
network {
	instance red {
		table 1001;
		static {
			route 0.0.0.0/0 {
				next-table default;
			}
		}
	}
}
static {
	table default {
		route 10.1.0.0/24 {
			next-table red;
		}
	}
}
`)
		require.NoError(t, verifyStaticConfig(sections))
	})

	t.Run("allows acyclic same-prefix chain ending at concrete next hop", func(t *testing.T) {
		sections := buildStaticVerifySections(t, `
network {
	instance red {
		table 1001;
		static {
			route 10.9.0.0/24 {
				next-table blue;
			}
		}
	}
	instance blue {
		table 1002;
		static {
			route 10.9.0.0/24 {
				next-table default;
			}
		}
	}
}
static {
	table default {
		route 10.9.0.0/24 {
			next hop 192.0.2.1;
		}
	}
}
`)
		require.NoError(t, verifyStaticConfig(sections))
	})

	t.Run("target instance table ID change triggers routesEqual false", func(t *testing.T) {
		a := staticRoute{Prefix: netip.MustParsePrefix("10.1.0.0/24"), Action: actionNextTable, NextTable: "red", NextTableID: 1001}
		b := staticRoute{Prefix: netip.MustParsePrefix("10.1.0.0/24"), Action: actionNextTable, NextTable: "red", NextTableID: 1002}
		assert.False(t, routesEqual(a, b))
	})
}
