// Design: docs/architecture/config/yang-config-design.md -- external reference startup scoping
// Related: service_blocks.go -- startup exclusion and external refusal attribution

package config_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/service/yang"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// VALIDATES: an external plugin augmenting a registered compiled-in service
// block with an unknown address group does not exclude that service block and
// refuses startup naming the external endpoint, leaf path, group, cause, and
// fix.
// PREVENTS: pruning another owner's registered service block when an external
// plugin's augmented leaf fails reference validation at startup.
func TestExternalPluginUnknownGroupUnderRegisteredServiceBlock(t *testing.T) {
	const dnsBlock = "service/dns-resolver"
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	config.RegisterServiceBlockForTest(t, dnsBlock, "DNS resolver")
	t.Cleanup(yangtest.UseModule(t, "ze-test-dns-resolver-conf.yang", `module ze-test-dns-resolver-conf {
		namespace "urn:ze:test:dns-resolver";
		prefix dns;
		import ze-service-conf { prefix svc; }
		augment "/svc:service" {
			container dns-resolver {
				leaf enabled { type boolean; }
			}
		}
	}`))
	modules := []yang.ExternalModule{{
		Plugin:    "acme-guard",
		Module:    "acme-guard-dns-conf",
		Namespace: "urn:acme:guard:dns",
		Text: `module acme-guard-dns-conf {
			namespace "urn:acme:guard:dns";
			prefix acme;
			import ze-service-conf { prefix svc; }
			import ze-test-dns-resolver-conf { prefix dns; }
			import ze-policy-conf { prefix policy; }
			augment "/svc:service/dns:dns-resolver" {
				leaf-list acme-allow { type policy:address-member; }
			}
		}`,
	}}
	wants := map[string][]string{"acme-guard": {dnsBlock}}
	require.NoError(t, config.PublishExternalDeclarations(modules, wants))

	cfgPath := filepath.Join(t.TempDir(), "external-unknown.conf")
	const badInput = `policy {
		address-group good { cidr [ 192.0.2.1 ]; }
	}
	service {
		dns-resolver {
			enabled true;
			acme-allow [ @nco ];
		}
	}`
	result, err := config.LoadConfigForStart(badInput, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	require.Nil(t, result)
	require.ErrorContains(t, err, `external plugin "acme-guard"`)
	require.ErrorContains(t, err, "service/dns-resolver/acme-allow")
	require.ErrorContains(t, err, "@nco")
	require.ErrorContains(t, err, "no address group nco is defined")
	require.ErrorContains(t, err, "set policy address-group nco cidr")

	const goodInput = `policy {
		address-group good { cidr [ 192.0.2.1 ]; }
	}
	service {
		dns-resolver {
			enabled true;
			acme-allow [ @good ];
		}
	}`
	okResult, err := config.LoadConfigForStart(goodInput, cfgPath, nil)
	require.NoError(t, err)
	require.Empty(t, okResult.ExcludedBlocks)
	require.NotNil(t, okResult.Tree.GetContainerPath(dnsBlock))
}

// VALIDATES: an external plugin augmenting a shared root that references an
// address group left out in pass 1 refuses startup while naming the declaring
// external endpoint, leaf path, offending @group, cause, and the bad group's
// fix.
// PREVENTS: returning pass 1's definition error alone and erasing the external
// endpoint, leaf path, and @group that triggered startup refusal.
const (
	testExternalMonitorPlugin = "acme-monitor"
	testExternalMonitorModule = "acme-monitor-conf"
	testExternalMonitorRoot   = "service/acme-monitor"
	testExternalMonitorAllow  = "service/acme-monitor/allow"
	testExternalMonitorYANG   = `module acme-monitor-conf {
		namespace "urn:acme:monitor";
		prefix mon;
		import ze-service-conf { prefix svc; }
		import ze-policy-conf { prefix policy; }
		augment "/svc:service" {
			container acme-monitor {
				leaf-list allow { type policy:address-member; }
			}
		}
	}`
)

func TestExternalPluginLeftOutGroupUnderSharedRoot(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	modules := []yang.ExternalModule{{
		Plugin:    testExternalMonitorPlugin,
		Module:    testExternalMonitorModule,
		Namespace: "urn:acme:monitor",
		Text:      testExternalMonitorYANG,
	}}
	wants := map[string][]string{testExternalMonitorPlugin: {testExternalMonitorRoot}}
	require.NoError(t, config.PublishExternalDeclarations(modules, wants))

	cfgPath := filepath.Join(t.TempDir(), "external-left-out.conf")
	const input = `policy {
		address-group bad { cidr [ 10.0.0.1/24 ]; }
		address-group good { cidr [ 192.0.2.1 ]; }
	}
	service {
		acme-monitor {
			allow [ @bad ];
		}
	}`
	result, err := config.LoadConfigForStart(input, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	require.Nil(t, result)
	require.ErrorContains(t, err, `external plugin "acme-monitor"`)
	require.ErrorContains(t, err, testExternalMonitorAllow)
	require.ErrorContains(t, err, "@bad")
	require.ErrorContains(t, err, "has host bits set")
	require.ErrorContains(t, err, "delete policy address-group bad cidr 10.0.0.1/24, then set policy address-group bad cidr 10.0.0.0/24")

	const fixedInput = `policy {
		address-group bad { cidr [ 10.0.0.1/24 ]; }
		address-group good { cidr [ 192.0.2.1 ]; }
	}
	service {
		acme-monitor {
			allow [ @good ];
		}
	}`
	okResult, err := config.LoadConfigForStart(fixedInput, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, okResult.ExcludedBlocks, 1)
	require.True(t, okResult.ExcludedBlocks[0].Definition)
	require.Equal(t, "bad", okResult.ExcludedBlocks[0].Key)
	require.NotNil(t, okResult.Tree.GetContainerPath(testExternalMonitorRoot))
}

// VALIDATES: a service block naming two distinct left-out definitions keeps
// both causes in ExcludedBlock.Cause and leaves LeftOut nil so the startup
// report surfaces both repairs instead of hiding the second definition.
// PREVENTS: setting LeftOut to only the first joined definition refusal.
func TestExcludedBlockMultipleLeftOutDefinitionsClearsLeftOut(t *testing.T) {
	path := fixtureStartPath(t)
	const input = `policy {
		address-group bad1 { cidr [ 10.0.0.1/24 ]; }
		address-group bad2 { cidr [ 10.0.1.1/24 ]; }
	}
	fixture {
		svc { allow [ @bad1 @bad2 ]; }
	}`
	result, err := config.ReadConfigForStart(input, path, nil)
	require.NoError(t, err)
	require.Len(t, result.ExcludedBlocks, 3)

	var svcBlock *config.ExcludedBlock
	for i := range result.ExcludedBlocks {
		if result.ExcludedBlocks[i].Path == "fixture/svc" {
			svcBlock = &result.ExcludedBlocks[i]
			break
		}
	}
	require.NotNil(t, svcBlock)
	require.Nil(t, svcBlock.LeftOut)
	require.ErrorContains(t, svcBlock.Cause, "@bad1")
	require.ErrorContains(t, svcBlock.Cause, "10.0.0.0/24")
	require.ErrorContains(t, svcBlock.Cause, "@bad2")
	require.ErrorContains(t, svcBlock.Cause, "10.0.1.0/24")
}

// VALIDATES: when a startup pass fails with an external plugin failure
// alongside an unscoped compiled-in section failure and an unscoped tree
// validator failure, LoadConfigForStart returns an error naming all three
// blocking failures.
// PREVENTS: dropping simultaneous unscoped compiled-in or tree failures when
// reporting an external plugin startup refusal.
func TestExternalPluginFailurePreservesSimultaneousBlockingFailures(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	t.Cleanup(yangtest.UseModule(t, "ze-test-unscoped-sibling-conf.yang", `module ze-test-unscoped-sibling-conf {
		namespace "urn:ze:test:unscoped:sibling";
		prefix uns;
		import ze-policy-conf { prefix policy; }
		container unscoped-sibling {
			leaf-list allow { type policy:address-member; }
		}
	}`))
	modules := []yang.ExternalModule{{
		Plugin:    testExternalMonitorPlugin,
		Module:    testExternalMonitorModule,
		Namespace: "urn:acme:monitor",
		Text:      testExternalMonitorYANG,
	}}
	wants := map[string][]string{testExternalMonitorPlugin: {testExternalMonitorRoot}}
	require.NoError(t, config.PublishExternalDeclarations(modules, wants))

	treeErr := errors.New("global invariant broken")
	config.RegisterTreeValidatorForTest(t, "test-external-simultaneous-tree", func(*config.Tree) error {
		return treeErr
	})

	cfgPath := filepath.Join(t.TempDir(), "external-simultaneous.conf")
	const input = `service {
		acme-monitor {
			allow [ @extmissing ];
		}
	}
	unscoped-sibling {
		allow [ @builtinmissing ];
	}`
	result, err := config.LoadConfigForStart(input, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	require.ErrorIs(t, err, treeErr)
	require.Nil(t, result)
	require.ErrorContains(t, err, "global invariant broken")
	require.ErrorContains(t, err, `external plugin "acme-monitor"`)
	require.ErrorContains(t, err, testExternalMonitorAllow)
	require.ErrorContains(t, err, "@extmissing")
	require.ErrorContains(t, err, "unscoped-sibling/allow")
	require.ErrorContains(t, err, "@builtinmissing")
}
