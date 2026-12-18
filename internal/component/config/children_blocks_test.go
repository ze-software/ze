// Design: docs/architecture/core-design.md -- Service block exclusion
// Design: docs/architecture/config/yang-config-design.md -- Service blocks in shared containers
// Related: service_blocks.go -- RegisterServiceChildren and ServiceBlockRemoves

package config_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const (
	childrenTestHubPath          = "hub-fixture/hub"
	childrenTestHubServerWild    = "hub-fixture/hub/server[*]"
	childrenTestHubClientWild    = "hub-fixture/hub/client[*]"
	childrenTestHubService       = "plugin hub"
	childrenTestRadiusParent     = "radius-fixture"
	childrenTestRadiusPath       = "radius-fixture/auth/radius"
	childrenTestRadiusService    = "RADIUS dynamic authorization"
	childrenTestAllowFrom        = "allow-from"
	childrenTestDenyFrom         = "deny-from"
	childrenTestServer           = "server"
	childrenTestClient           = "client"
	childrenTestCoAPort          = "coa-port"
	childrenTestCoAMsgAuth       = "coa-require-message-authenticator"
	childrenTestFixtureService   = "fixture/svc"
	childrenTestFixtureSibling   = "fixture/other"
	childrenTestMissingGroupFix  = "set policy address-group missing cidr <prefix>"
	childrenTestHostBitsExpected = "127.0.0.0/8"
)

func childrenFixtureSchema(t *testing.T) string {
	t.Helper()
	t.Cleanup(yangtest.UseModule(t, "ze-children-fixture-conf.yang", `module ze-children-fixture-conf {
		namespace "urn:ze:children-fixture";
		prefix cf;
		import ze-policy-conf { prefix policy; }
		container hub-fixture {
			container hub {
				leaf-list allow-from { type policy:address-member; }
				leaf-list deny-from { type policy:address-member; }
				list server {
					key "name";
					leaf name { type string; }
					leaf-list allow-from { type policy:address-member; }
				}
				list client {
					key "name";
					leaf name { type string; }
					leaf host { type string; }
				}
			}
		}
		container radius-fixture {
			container auth {
				container radius {
					leaf coa-port { type uint16; }
					leaf coa-require-message-authenticator { type boolean; }
					leaf-list allow-from { type policy:address-member; }
					leaf-list deny-from { type policy:address-member; }
					list server {
						key "name";
						leaf name { type string; }
						leaf host { type string; }
					}
				}
			}
		}
	}`))
	return filepath.Join(t.TempDir(), "children-fixture.conf")
}

// VALIDATES: ServiceBlockRemoves reports whether excluding the block matched by
// errPath also removes targetPath, across fixed, wildcard, and children blocks.
// PREVENTS: a service access list sitting under a block that leaves its listener
// running when the list is excluded at startup.
func TestServiceBlockRemoves(t *testing.T) {
	config.EmptyServiceBlocksForTest(t)
	config.RegisterFixtureBlocks(t)

	const (
		sshPath     = "environment/ssh"
		badPath     = "environment/bad"
		hubPath     = "bus/hub"
		hubServer   = "bus/hub/server"
		hubAllow    = "bus/hub/allow-from"
		hubDeny     = "bus/hub/deny-from"
		hubClient   = "bus/hub/client"
		l2tpPath    = "l2tp"
		radiusPath  = "l2tp/auth/radius"
		radiusAllow = "l2tp/auth/radius/allow-from"
	)

	require.NoError(t, config.RegisterServiceBlock(sshPath, "SSH server"))
	require.NoError(t, config.RegisterServiceBlock(badPath+"/"+childrenTestAllowFrom, "bad list only"))
	require.NoError(t, config.RegisterServiceBlock(badPath+"/server[*]", "bad server"))
	require.NoError(t, config.RegisterServiceChildren(hubPath, childrenTestHubService,
		childrenTestServer, childrenTestAllowFrom, childrenTestDenyFrom))
	require.NoError(t, config.RegisterServiceBlock(hubServer+"[*]", "managed fleet server"))
	require.NoError(t, config.RegisterServiceBlock(hubClient+"[*]", "managed fleet client"))
	require.NoError(t, config.RegisterServiceBlock(l2tpPath, "L2TP subsystem"))
	require.NoError(t, config.RegisterServiceChildren(radiusPath, childrenTestRadiusService,
		childrenTestCoAPort, childrenTestCoAMsgAuth, childrenTestAllowFrom, childrenTestDenyFrom))

	// Fixed block covers its lists and listener, not sibling containers.
	require.True(t, config.ServiceBlockRemoves(sshPath+"/"+childrenTestAllowFrom, sshPath+"/"+childrenTestAllowFrom))
	require.True(t, config.ServiceBlockRemoves(sshPath+"/"+childrenTestAllowFrom, sshPath+"/"+childrenTestServer))
	require.True(t, config.ServiceBlockRemoves(sshPath+"/"+childrenTestAllowFrom, sshPath+"/server[main]"))
	require.True(t, config.ServiceBlockRemoves(sshPath+"/"+childrenTestAllowFrom, sshPath))
	require.False(t, config.ServiceBlockRemoves(sshPath+"/"+childrenTestAllowFrom, sshPath+"-other/server"))
	require.False(t, config.ServiceBlockRemoves(sshPath+"/"+childrenTestAllowFrom, "environment/web"))

	// A block scoped only to allow-from does NOT cover its listener.
	require.True(t, config.ServiceBlockRemoves(badPath+"/"+childrenTestAllowFrom, badPath+"/"+childrenTestAllowFrom))
	require.False(t, config.ServiceBlockRemoves(badPath+"/"+childrenTestAllowFrom, badPath+"/"+childrenTestServer))

	// Children block covers every declared child even when a narrower wildcard
	// block is registered on one of those children, and never covers siblings.
	require.True(t, config.ServiceBlockRemoves(hubAllow, hubAllow))
	require.True(t, config.ServiceBlockRemoves(hubAllow, hubDeny))
	require.True(t, config.ServiceBlockRemoves(hubAllow, hubServer))
	require.True(t, config.ServiceBlockRemoves(hubAllow, hubServer+"[main]"))
	require.True(t, config.ServiceBlockRemoves(hubAllow, hubServer+"[main]/certificate"))
	require.True(t, config.ServiceBlockRemoves("/"+hubAllow, "/"+hubServer))
	require.False(t, config.ServiceBlockRemoves(hubAllow, hubPath))
	require.False(t, config.ServiceBlockRemoves(hubAllow, hubClient))
	require.False(t, config.ServiceBlockRemoves(hubAllow, hubClient+"[c1]"))
	require.False(t, config.ServiceBlockRemoves(hubAllow, hubPath+"/server-extra"))

	// Narrower wildcard block removes only that single entry.
	require.True(t, config.ServiceBlockRemoves(hubServer+"[main]/certificate", hubServer+"[main]"))
	require.True(t, config.ServiceBlockRemoves(hubServer+"[main]/certificate", hubServer+"[main]/certificate"))
	require.False(t, config.ServiceBlockRemoves(hubServer+"[main]/certificate", hubServer+"[other]"))
	require.False(t, config.ServiceBlockRemoves(hubServer+"[main]/certificate", hubAllow))
	require.False(t, config.ServiceBlockRemoves(hubServer+"[main]/certificate", hubServer))

	// Nested children block inside a parent fixed block covers only CoA children,
	// leaving RADIUS authentication servers outside its removal scope.
	require.True(t, config.ServiceBlockRemoves(radiusAllow, radiusPath+"/"+childrenTestCoAPort))
	require.True(t, config.ServiceBlockRemoves(radiusAllow, radiusPath+"/"+childrenTestCoAMsgAuth))
	require.True(t, config.ServiceBlockRemoves(radiusAllow, radiusPath+"/"+childrenTestDenyFrom))
	require.False(t, config.ServiceBlockRemoves(radiusAllow, radiusPath))
	require.False(t, config.ServiceBlockRemoves(radiusAllow, radiusPath+"/"+childrenTestServer))
	require.False(t, config.ServiceBlockRemoves(radiusAllow, radiusPath+"/server[r1]"))
	require.True(t, config.ServiceBlockRemoves(radiusPath+"/server[r1]/secret", radiusPath+"/"+childrenTestServer))

	// Empty and unmatched paths answer false.
	require.False(t, config.ServiceBlockRemoves("", hubServer))
	require.False(t, config.ServiceBlockRemoves(hubAllow, ""))
	require.False(t, config.ServiceBlockRemoves(hubAllow, "/"))
	require.False(t, config.ServiceBlockRemoves("unregistered/allow-from", "unregistered/server"))
}

// VALIDATES: A reference failure under a children block removes only its named
// children in start mode while preserving sibling settings and narrower entry
// wildcard precedence, and refuses in strict LoadConfig.
// PREVENTS: a bad hub or CoA access list dropping hub clients or RADIUS auth
// servers, or leaving a listener running without its source lists.
func TestStartDropsChildrenBlockOnUnresolvableList(t *testing.T) {
	config.RegisterFixtureBlocks(t)
	file := childrenFixtureSchema(t)

	require.NoError(t, config.RegisterServiceChildren(childrenTestHubPath, childrenTestHubService,
		childrenTestServer, childrenTestAllowFrom, childrenTestDenyFrom))
	require.NoError(t, config.RegisterServiceBlock(childrenTestHubServerWild, "plugin hub server"))
	require.NoError(t, config.RegisterServiceBlock(childrenTestHubClientWild, "plugin hub client"))
	require.NoError(t, config.RegisterServiceBlock(childrenTestRadiusParent, "L2TP subsystem"))
	require.NoError(t, config.RegisterServiceChildren(childrenTestRadiusPath, childrenTestRadiusService,
		childrenTestCoAPort, childrenTestCoAMsgAuth, childrenTestAllowFrom, childrenTestDenyFrom))

	t.Run("hub-children-block", func(t *testing.T) {
		for _, tc := range []struct {
			member string
			want   string
		}{
			{member: "@missing", want: childrenTestMissingGroupFix},
			{member: "127.0.0.5/8", want: childrenTestHostBitsExpected},
		} {
			input := `hub-fixture {
				hub {
					allow-from [ ` + tc.member + ` ];
					deny-from [ 127.0.0.2 ];
					server s1 { allow-from [ 127.0.0.1 ]; }
					server s2 { allow-from [ 127.0.0.1 ]; }
					client c1 { host 192.0.2.10; }
				}
			}`
			_, err := config.LoadConfig(input, file, nil)
			require.ErrorIs(t, err, config.ErrCustomValidation, tc.member)
			require.ErrorContains(t, err, tc.want, tc.member)

			res, err := config.LoadConfigForStart(input, file, nil)
			require.NoError(t, err, tc.member)
			require.Len(t, res.ExcludedBlocks, 1, tc.member)
			require.Equal(t, childrenTestHubPath, res.ExcludedBlocks[0].Path, tc.member)
			require.Equal(t, childrenTestHubService, res.ExcludedBlocks[0].Service, tc.member)
			require.ErrorContains(t, res.ExcludedBlocks[0].Cause, tc.want, tc.member)

			hub := res.Tree.GetContainerPath(childrenTestHubPath)
			require.NotNil(t, hub)
			require.Empty(t, hub.GetList(childrenTestServer))
			require.Empty(t, hub.GetSlice(childrenTestAllowFrom))
			require.Empty(t, hub.GetSlice(childrenTestDenyFrom))
			require.Contains(t, hub.GetList(childrenTestClient), "c1")
		}
	})

	t.Run("hub-server-entry-precedence", func(t *testing.T) {
		const input = `hub-fixture {
			hub {
				allow-from [ 127.0.0.1 ];
				server s1 { allow-from [ @missing ]; }
				server s2 { allow-from [ 127.0.0.1 ]; }
				client c1 { host 192.0.2.10; }
			}
		}`
		_, err := config.LoadConfig(input, file, nil)
		require.ErrorIs(t, err, config.ErrCustomValidation)

		res, err := config.LoadConfigForStart(input, file, nil)
		require.NoError(t, err)
		require.Len(t, res.ExcludedBlocks, 1)
		require.Equal(t, childrenTestHubPath+"/server[s1]", res.ExcludedBlocks[0].Path)
		require.ErrorContains(t, res.ExcludedBlocks[0].Cause, childrenTestMissingGroupFix)

		hub := res.Tree.GetContainerPath(childrenTestHubPath)
		require.NotNil(t, hub)
		require.Equal(t, []string{"s2"}, hub.ListKeys(childrenTestServer))
		require.Equal(t, []string{"127.0.0.1/32"}, hub.GetSlice(childrenTestAllowFrom))
		require.Contains(t, hub.GetList(childrenTestClient), "c1")
	})

	t.Run("radius-coa-children-block", func(t *testing.T) {
		for _, tc := range []struct {
			member string
			want   string
		}{
			{member: "@missing", want: childrenTestMissingGroupFix},
			{member: "127.0.0.5/8", want: childrenTestHostBitsExpected},
		} {
			input := `radius-fixture {
				auth {
					radius {
						coa-port 3799;
						coa-require-message-authenticator true;
						allow-from [ ` + tc.member + ` ];
						deny-from [ 127.0.0.2 ];
						server r1 { host 192.0.2.20; }
					}
				}
			}`
			_, err := config.LoadConfig(input, file, nil)
			require.ErrorIs(t, err, config.ErrCustomValidation, tc.member)
			require.ErrorContains(t, err, tc.want, tc.member)

			res, err := config.LoadConfigForStart(input, file, nil)
			require.NoError(t, err, tc.member)
			require.Len(t, res.ExcludedBlocks, 1, tc.member)
			require.Equal(t, childrenTestRadiusPath, res.ExcludedBlocks[0].Path, tc.member)
			require.Equal(t, childrenTestRadiusService, res.ExcludedBlocks[0].Service, tc.member)
			require.ErrorContains(t, res.ExcludedBlocks[0].Cause, tc.want, tc.member)

			radius := res.Tree.GetContainerPath(childrenTestRadiusPath)
			require.NotNil(t, radius)
			_, hasPort := radius.Get(childrenTestCoAPort)
			require.False(t, hasPort)
			_, hasAuth := radius.Get(childrenTestCoAMsgAuth)
			require.False(t, hasAuth)
			require.Empty(t, radius.GetSlice(childrenTestAllowFrom))
			require.Empty(t, radius.GetSlice(childrenTestDenyFrom))
			require.Contains(t, radius.GetList(childrenTestServer), "r1")
		}
	})
}

// VALIDATES: Start mode drops only the service block whose access list fails
// the address-member reference check while keeping sibling services running,
// and strict LoadConfig returns the refusal error.
// PREVENTS: an unresolvable service source list halting daemon startup or
// silently serving without its configured restrictions.
func TestStartDropsBlockOfUnresolvableList(t *testing.T) {
	file := fixtureStartPath(t)
	const base = `fixture {
		svc { allow [ MEMBER ]; }
		other { allow [ 127.0.0.1 ]; }
	}`

	cases := []struct {
		name   string
		member string
		want   string
	}{
		{name: "unknown-group", member: "@missing", want: childrenTestMissingGroupFix},
		{name: "host-bits", member: "127.0.0.5/8", want: childrenTestHostBitsExpected},
		{name: "malformed-word", member: "banana", want: "banana"},
		{name: "quoted-spaces", member: `"bad address"`, want: "bad address"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Replace(base, "MEMBER", tc.member, 1)

			_, err := config.LoadConfig(input, file, nil)
			require.ErrorIs(t, err, config.ErrCustomValidation)
			require.ErrorContains(t, err, tc.want)

			res, err := config.LoadConfigForStart(input, file, nil)
			require.NoError(t, err)
			require.Len(t, res.ExcludedBlocks, 1)
			require.Equal(t, childrenTestFixtureService, res.ExcludedBlocks[0].Path)
			require.Equal(t, "fixture service", res.ExcludedBlocks[0].Service)
			require.ErrorContains(t, res.ExcludedBlocks[0].Cause, tc.want)
			require.Nil(t, res.Tree.GetContainerPath(childrenTestFixtureService))
			require.NotNil(t, res.Tree.GetContainerPath(childrenTestFixtureSibling))
		})
	}
}
