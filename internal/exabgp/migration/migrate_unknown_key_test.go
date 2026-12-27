// Design: docs/exabgp/exabgp-migration.md -- unknown-field refusals on ExaBGP migration parsing
// Related: schema.go -- ParseExaBGPConfig, ParseExaBGPConfigWithWarnings

package migration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock proves AC-1 through the
// ExaBGP migration schema: a misspelled field inside a named flex block
// (`vpls site5 { endpint 5; base 10732; }`) is refused at parse with the line,
// block name, field name, and closest valid key (`endpoint`), and adds no
// parser warning.
//
// VALIDATES: AC-1 through ParseExaBGPConfigWithWarnings.
// PREVENTS: named flex blocks silently warning and dropping unknown fields
// before the migration ledger ever sees them.
func TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock(t *testing.T) {
	const badInput = `neighbor 127.0.0.1 {
	router-id 127.0.0.1;
	local-address 127.0.0.1;
	local-as 65001;
	peer-as 65002;
	l2vpn {
		vpls site5 {
			endpint 5;
			base 10732;
		}
	}
}
`
	_, warnings, err := ParseExaBGPConfigWithWarnings(badInput)
	require.Error(t, err)
	assert.True(t, config.RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
	assert.Contains(t, err.Error(), "line 8:")
	assert.Contains(t, err.Error(), "vpls/site5")
	assert.Contains(t, err.Error(), "endpint")
	assert.Contains(t, err.Error(), "did you mean endpoint?")
	assert.Empty(t, warnings)

	const goodInput = `neighbor 127.0.0.1 {
	router-id 127.0.0.1;
	local-address 127.0.0.1;
	local-as 65001;
	peer-as 65002;
	l2vpn {
		vpls site5 {
			endpoint 5;
			base 10732;
		}
	}
}
`
	tree, warnings, err := ParseExaBGPConfigWithWarnings(goodInput)
	require.NoError(t, err)
	require.NotNil(t, tree)
	assert.Empty(t, warnings)
}

// TestParseExaBGPConfigRefusesUndeclaredRouteAttribute proves AC-2 through the
// ExaBGP migration schema: an undeclared attribute on a one-line `route` entry
// is refused at parse with the line, list name, attribute name, and closest
// valid key (or valid keys list), while declared attributes including bare
// flags still parse.
//
// VALIDATES: AC-2 through ParseExaBGPConfig.
// PREVENTS: one-line inline-list entries accepting arbitrary undeclared
// attributes without checking the schema.
func TestParseExaBGPConfigRefusesUndeclaredRouteAttribute(t *testing.T) {
	t.Run("bogus-attribute", func(t *testing.T) {
		const input = `neighbor 10.0.0.1 {
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	static {
		route 10.0.0.0/24 next-hop 192.0.2.1 bogus 5;
	}
}
`
		_, err := ParseExaBGPConfig(input)
		require.Error(t, err)
		assert.True(t, config.RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		assert.Contains(t, err.Error(), "line 6:")
		assert.Contains(t, err.Error(), "route")
		assert.Contains(t, err.Error(), "bogus")
		assert.Contains(t, err.Error(), "next-hop")
	})

	t.Run("typo-names-closest-key", func(t *testing.T) {
		const input = `neighbor 10.0.0.1 {
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	static {
		route 10.0.0.0/24 next-hp 192.0.2.1;
	}
}
`
		_, err := ParseExaBGPConfig(input)
		require.Error(t, err)
		assert.True(t, config.RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		assert.Contains(t, err.Error(), "line 6:")
		assert.Contains(t, err.Error(), "next-hp")
		assert.Contains(t, err.Error(), "did you mean next-hop?")
	})

	t.Run("declared-attributes-and-flag-survive", func(t *testing.T) {
		const input = `neighbor 10.0.0.1 {
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	static {
		route 10.0.0.0/24 next-hop 192.0.2.1 atomic-aggregate watchdog wd1 withdraw;
	}
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		require.NotNil(t, tree)
	})
}

// TestMigrateNamedVPLSBlockKeepsEveryField proves the AC-1 survivor on the
// real `test/exabgp-compat/etc/conf-l2vpn.conf` fixture: every field declared
// in the named `vpls site5 { ... }` block parses without warnings and appears
// in the migrated Ze configuration.
//
// VALIDATES: AC-1 survivor using test/exabgp-compat/etc/conf-l2vpn.conf.
// PREVENTS: strict named flex parsing dropping or refusing valid VPLS fields.
func TestMigrateNamedVPLSBlockKeepsEveryField(t *testing.T) {
	tree, warnings, err := ParseExaBGPConfigWithWarnings(compatFixture(t, "conf-l2vpn"))
	require.NoError(t, err)
	assert.Empty(t, warnings)

	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output, err := Render(result.Tree)
	require.NoError(t, err)

	// Every field from `vpls site5 { ... }` in conf-l2vpn.conf must survive
	// (ExaBGP endpoint/base/offset/size map to Ze ve-id/label-base/ve-block-offset/ve-block-size).
	for _, want := range []string{
		"l2vpn/vpls rd 192.168.201.1:124 add ve-id 5",
		"ve-id 5",
		"label-base 10732",
		"ve-block-offset 1",
		"ve-block-size 8",
		"rd 192.168.201.1:124",
		"next-hop 192.168.201.1",
		"origin igp",
		"local-preference 1",
		"med 2000",
		"54591:123",
		"target:54591:6",
		"l2info:19:0:1500:111",
		"originator-id 192.168.22.1",
		"3.3.3.3",
	} {
		assert.Contains(t, output, want, "migrated conf-l2vpn output missing %q:\n%s", want, output)
	}
}
