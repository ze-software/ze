// Design: docs/architecture/address-group-owner.md -- startup handling of country address groups without RIR files and refused values
// Related: no_builtin_servers_schema_test.go -- schema-wide guard against built-in servers

package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
)

// VALIDATES: spec-no-built-in-servers AC-14 and AC-34 -- at ze start:
//   - a valid country group with no RIR files produces zero start exclusions
//     and stays defined in the loaded tree (country is NOT a closed leaf);
//   - a post-parse refused value (wrong country code XX) removes the group at
//     start even when no registry is written;
//   - a country value over 16 characters is refused at parse time by YANG.
//
// PREVENTS: missing RIR files dropping a country group at start, or making
// country a closed leaf that keeps an invalid group empty.
func TestStartKeepsCountryGroupWithoutFiles(t *testing.T) {
	useLinuxSchema(t)

	t.Run("valid country group without RIR files stays defined with no start finding", func(t *testing.T) {
		const conf = `
policy {
	address-group blocked {
		country [ NL ];
	}
}
`
		res, err := config.LoadConfigForStart(conf, "country-start.conf", nil)
		require.NoError(t, err)
		require.NotNil(t, res.Tree)
		assert.Empty(t, res.ExcludedBlocks, "missing RIR files must produce no start-walk finding")

		pol := res.Tree.GetContainer("policy")
		require.NotNil(t, pol)
		groups := pol.GetList("address-group")
		_, kept := groups["blocked"]
		assert.True(t, kept, "country group blocked must stay defined at start")
	})

	t.Run("post-parse wrong country code removes group even without RIR files", func(t *testing.T) {
		const conf = `
policy {
	address-group bad {
		country [ XX ];
	}
}
`
		res, err := config.LoadConfigForStart(conf, "country-bad-cc.conf", nil)
		require.NoError(t, err)
		require.NotNil(t, res.Tree)
		require.NotEmpty(t, res.ExcludedBlocks, "wrong country code must exclude the group at start")
		for _, eb := range res.ExcludedBlocks {
			assert.Empty(t, eb.KeptEffect, "country must NOT be a closed leaf; bad group must be removed")
		}
		if pol := res.Tree.GetContainer("policy"); pol != nil {
			_, stillPresent := pol.GetList("address-group")["bad"]
			assert.False(t, stillPresent, "invalid country group must be removed from the tree at start")
		}
	})

	t.Run("country value over 16 characters is refused at parse time", func(t *testing.T) {
		const conf = `
policy {
	address-group too-long {
		country [ AAAAAAAAAAAAAAAAA ];
	}
}
`
		_, err := config.LoadConfigForStart(conf, "country-too-long.conf", nil)
		require.Error(t, err, "country value over 16 characters must be refused at parse time")
		assert.Contains(t, err.Error(), "too-long")
	})
}

// VALIDATES: spec-no-built-in-servers AC-34 -- when a country group has a
// post-parse refused value (wrong country code) and a rule names it beside a
// filled cidr group:
//   - a firewall rule naming the removed group refuses start (never runs with
//     the cidr group alone);
//   - an optional service block naming the removed group is left out whole
//     with the group as its cause (never runs with the cidr group alone).
//
// PREVENTS: a drop or allow rule silently narrowing to other members when a
// country group is invalid.
func TestRefusedCountryGroupIsNeverEmpty(t *testing.T) {
	useLinuxSchema(t)

	t.Run("firewall drop rule naming removed country group beside filled cidr group refuses start", func(t *testing.T) {
		const conf = `
policy {
	address-group bad-geo {
		country [ XX ];
	}
	address-group known-bad {
		cidr [ 198.51.100.0/24 ];
	}
}
firewall {
	backend kernel;
	table wan {
		family inet;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term drop-both {
				when {
					source-address [ @bad-geo @known-bad ];
				}
				then {
					drop;
				}
			}
		}
	}
}
`
		_, err := config.LoadConfigForStart(conf, "fw-bad-country.conf", nil)
		require.Error(t, err, "firewall rule naming removed country group must refuse start")
		assert.Contains(t, err.Error(), "bad-geo")
	})

	t.Run("service block naming removed country group beside filled cidr group is left out with group as cause", func(t *testing.T) {
		const conf = `
policy {
	address-group bad-geo {
		country [ XX ];
	}
	address-group allowed-net {
		cidr [ 192.0.2.0/24 ];
	}
}
environment {
	web {
		enabled true;
		server main { ip 127.0.0.1; port 8443; }
		allow-from [ @bad-geo @allowed-net ];
	}
}
`
		res, err := config.LoadConfigForStart(conf, "svc-bad-country.conf", nil)
		require.NoError(t, err)
		require.NotNil(t, res.Tree)

		// The web service block must be excluded (never left running with @allowed-net alone).
		env := res.Tree.GetContainer("environment")
		if env != nil {
			assert.Nil(t, env.GetContainer("web"), "web block naming removed bad-geo must be excluded, never kept with allowed-net alone")
		}
		foundWebExclusion := false
		for _, eb := range res.ExcludedBlocks {
			if eb.Path == "environment/web" {
				foundWebExclusion = true
				assert.Contains(t, eb.Cause.Error(), "bad-geo")
			}
		}
		assert.True(t, foundWebExclusion, "expected ExcludedBlock for environment/web naming bad-geo; got %+v", res.ExcludedBlocks)
	})
}
