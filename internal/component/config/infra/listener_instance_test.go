// Design: docs/architecture/config/syntax.md -- the network instance a listener entry names

package infra_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/iface"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	"github.com/ze-software/ze/internal/core/opererr"
)

// listenerInstanceDoors are the loads that judge a whole config.
var listenerInstanceDoors = map[string]func(string, string, []string) (*config.LoadConfigResult, error){
	"LoadConfig":         config.LoadConfig,
	"LoadConfigForStart": config.LoadConfigForStart,
	"ReadConfig":         config.ReadConfig,
}

// acceptInstances makes this host one that takes a named network instance: the
// Linux schema, and an interface backend of the kernel data plane.
func acceptInstances(t *testing.T) {
	t.Helper()
	useLinuxSchema(t)
	const name = "kernel"
	if slices.Contains(iface.RegisteredBackends(), name) {
		return
	}
	require.NoError(t, iface.RegisterBackend(name, func() (iface.Backend, error) {
		return nil, errors.New("this test binary has no interface backend")
	}))
}

// VALIDATES: every ze:listener server list takes the leaf network-instance, with
// the default `default`, and a start can leave out one entry of the list alone.
// PREVENTS: a listener service that cannot name an instance, and one whose bad
// entry takes its good entries down.
//
// MUTATION: take the leaf out of `grouping listener` in ze-types.yang and
// regenerate the YANG glue, and every service fails. Remove the registration of
// one `server[*]` block, and that service fails.
func TestListenerLeafInEveryService(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	checked := 0
	for _, svc := range config.DiscoverListenerServices(schema) {
		if !svc.ServerList {
			continue
		}
		checked++
		list := config.AppendPath(config.JoinPath(svc.Containers...), svc.ListName)
		node, err := schema.Lookup(config.AppendPath(list, "network-instance"))
		if assert.NoError(t, err, svc.Name) {
			leaf, ok := node.(*config.LeafNode)
			if assert.True(t, ok, "%s: network-instance is %T", svc.Name, node) {
				assert.Equal(t, "default", leaf.Default, svc.Name)
			}
		}
		entry := list + "[main]"
		block, _, matched := config.MatchServiceBlock(entry)
		assert.True(t, matched, "%s: no block holds %s", svc.Name, entry)
		assert.Equal(t, entry, block, "%s: a bad entry must not take more than itself down", svc.Name)
	}
	require.Positive(t, checked)
}

// VALIDATES: every service name given to RegisterListenerDefaultInstanceOnly, and
// every listener list registered as a block of one entry, is a ze:listener
// service of the schema.
// PREVENTS: a mistyped name, which prints the general reason in place of the
// service's own, and a mistyped block, which leaves the whole service out for one
// bad entry. Neither shows anywhere else.
//
// MUTATION: change one letter of the name in one call of
// RegisterListenerDefaultInstanceOnly, or of one `server[*]` path, and the test
// names it.
func TestListenerRegistrationsNameAService(t *testing.T) {
	useLinuxSchema(t)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	var names, lists []string
	for _, svc := range config.DiscoverListenerServices(schema) {
		names = append(names, svc.Name)
		if svc.ServerList {
			lists = append(lists, config.AppendPath(config.JoinPath(svc.Containers...), svc.ListName))
		}
	}

	reasons := config.ListenerReasonServices()
	require.NotEmpty(t, reasons)
	for _, name := range reasons {
		assert.Contains(t, names, name, "RegisterListenerDefaultInstanceOnly(%q)", name)
	}
	blocks := config.ListenerEntryLists()
	require.NotEmpty(t, blocks)
	for _, list := range blocks {
		assert.Contains(t, lists, list, "RegisterServiceBlock(%q)", list+"[*]")
	}
}

// VALIDATES: AC-4: a listener entry that names an instance the config does not
// declare is refused on every door, with the entry, the name and the instances
// there are. A start refuses the whole text, also with no `network` block, and
// the refusal comes before the one of a service that cannot listen in an
// instance. Two entries on one address and port are no conflict here.
// PREVENTS: a start that drops the SSH server for a mistyped name and runs, and a
// message about a port that is free.
//
// MUTATION: remove the call of refuseUnknownListenerInstance from
// validateNetworkInstanceTree, and the start accepts the text. Call it after the
// return for an absent `network` block, and "no network block" is accepted at a
// start. Drop the test of declaresInstance in refuseListenerInstances, and the
// refusal is the one of the service.
func TestMissingInstanceNamedNotConflict(t *testing.T) {
	const ssh = `environment { ssh { enabled true;
    server main { ip 0.0.0.0; port 22; }
    server oob { ip 0.0.0.0; port 22; network-instance mgnt; }
} }`
	for _, tc := range []struct {
		name, text, held string
	}{
		{"another instance", "network { instance mgmt { table 1000; } }\n" + ssh, "default, mgmt"},
		{"no network block", ssh, "default"},
	} {
		for door, load := range listenerInstanceDoors {
			t.Run(tc.name+"/"+door, func(t *testing.T) {
				acceptInstances(t)
				_, err := load(tc.text, "test.conf", nil)
				require.ErrorIs(t, err, config.ErrCustomValidation)
				coded, ok := errors.AsType[*config.CodedError](err)
				require.True(t, ok, "want a refusal with a code, got %v", err)
				assert.Equal(t, config.CodeConfigNetworkInstance, coded.Code)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "want an operator refusal, got %v", err)
				assert.Equal(t, `environment ssh server oob: no network instance is named "mgnt"`, refusal.Problem())
				assert.Equal(t, "the network instances of this config are "+tc.held, refusal.Why())
			})
		}
	}
}

// VALIDATES: AC-11 at a start: an entry in an instance its service cannot listen
// in stays down, and its good neighbor serves. The only entry takes the service
// with it, so SSH does not open the address of an empty list. The strict loads
// refuse both texts.
// PREVENTS: a listener for the management VRF opened in the main router, and SSH
// on 127.0.0.1:2222 that nobody wrote.
//
// MUTATION: remove register_listener_instance.go, and nothing is left out: the
// entry would open in the main router. Remove the block
// environment/ssh/server[*], and "beside a good entry" loses the whole server.
// Remove settleListenerEntries, and "only entry" keeps environment/ssh with an
// empty list.
func TestStartKeepsRefusedListenerDown(t *testing.T) {
	const (
		network = "network { instance mgmt { table 1000; } }\n"
		block   = "environment/ssh"
	)
	for _, tc := range []struct {
		name, servers string
		path, service string
		listens       []string
	}{
		{
			name:    "beside a good entry",
			servers: "server main { ip 127.0.0.1; port 2222; } server oob { ip 0.0.0.0; port 22; network-instance mgmt; }",
			path:    block + "/server[oob]", service: "SSH server listener oob",
			listens: []string{"127.0.0.1:2222"},
		},
		{
			name:    "only entry",
			servers: "server oob { ip 0.0.0.0; port 22; network-instance mgmt; }",
			path:    block, service: "SSH server",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acceptInstances(t)
			text := network + "environment { ssh { enabled true; " + tc.servers + " } }"

			result, err := config.LoadConfigForStart(text, "test.conf", nil)
			require.NoError(t, err)
			require.Len(t, result.ExcludedBlocks, 1)
			assert.Equal(t, tc.path, result.ExcludedBlocks[0].Path)
			assert.Equal(t, tc.service, result.ExcludedBlocks[0].Service)
			refusal, ok := errors.AsType[*opererr.Error](result.ExcludedBlocks[0].Cause)
			require.True(t, ok, "want an operator refusal, got %v", result.ExcludedBlocks[0].Cause)
			assert.Equal(t, "environment ssh server oob: this service cannot listen in network instance mgmt", refusal.Problem())
			assert.Equal(t, "delete environment ssh server oob network-instance", refusal.Fix())

			ssh := infra.ExtractSSHConfig(result.Tree)
			assert.Equal(t, len(tc.listens) > 0, ssh.HasConfig)
			assert.Equal(t, tc.listens, ssh.ListenAddrs)

			for _, door := range []string{"LoadConfig", "ReadConfig"} {
				_, err = listenerInstanceDoors[door](text, "test.conf", nil)
				require.ErrorIs(t, err, config.ErrCustomValidation, door)
				require.ErrorContains(t, err, "cannot listen in network instance mgmt", door)
			}
		})
	}
}
