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
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// endpointTexts is the operator text of each listener, nil for none. The text of a
// listener in the default network instance is its address alone.
func endpointTexts(listeners []vrfnet.Endpoint) []string {
	var texts []string
	for _, listener := range listeners {
		texts = append(texts, listener.String())
	}
	return texts
}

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
// refusal of the web entry is the one of the service.
func TestMissingInstanceNamedNotConflict(t *testing.T) {
	const network = "network { instance mgmt { table 1000; } }\n"
	// SSH can listen in an instance, and the web server cannot.
	for _, service := range []string{"ssh", "web"} {
		block := "environment { " + service + ` { enabled true;
    server main { ip 0.0.0.0; port 3443; }
    server oob { ip 0.0.0.0; port 3443; network-instance mgnt; }
} }`
		for _, tc := range []struct {
			name, text, held string
		}{
			{"another instance", network + block, "default, mgmt"},
			{"no network block", block, "default"},
		} {
			for door, load := range listenerInstanceDoors {
				t.Run(service+"/"+tc.name+"/"+door, func(t *testing.T) {
					acceptInstances(t)
					_, err := load(tc.text, "test.conf", nil)
					require.ErrorIs(t, err, config.ErrCustomValidation)
					coded, ok := errors.AsType[*config.CodedError](err)
					require.True(t, ok, "want a refusal with a code, got %v", err)
					assert.Equal(t, config.CodeConfigNetworkInstance, coded.Code)
					refusal, ok := errors.AsType[*opererr.Error](err)
					require.True(t, ok, "want an operator refusal, got %v", err)
					assert.Equal(t, "environment "+service+` server oob: no network instance is named "mgnt"`, refusal.Problem())
					assert.Equal(t, "the network instances of this config are "+tc.held, refusal.Why())
				})
			}
		}
	}
}

// VALIDATES: AC-1 for SSH: every load accepts an SSH entry in a declared instance,
// and what the server gets names the instance of each entry, in the order written.
// An entry that names no instance is in the default one.
// PREVENTS: an SSH listener of the management instance that opens in the main
// router, and a refusal of the one service that can listen there.
//
// MUTATION: take the call of RegisterListenerInstances out of
// internal/component/ssh/register.go, and no load gives the entry to the server.
// Drop the assignment of ep.Instance in completeServerEntry, and both listeners are
// in the default instance.
func TestSSHListensInItsInstance(t *testing.T) {
	const text = `network { instance mgmt { table 1000; } }
environment { ssh { enabled true;
    server main { ip 0.0.0.0; port 22; }
    server oob { ip 0.0.0.0; port 22; network-instance mgmt; }
} }`
	for door, load := range listenerInstanceDoors {
		t.Run(door, func(t *testing.T) {
			acceptInstances(t)
			result, err := load(text, "test.conf", nil)
			require.NoError(t, err)
			assert.Empty(t, result.ExcludedBlocks)

			ssh := infra.ExtractSSHConfig(result.Tree)
			assert.True(t, ssh.HasConfig)
			assert.Equal(t, "0.0.0.0:22", ssh.Listen)
			assert.Equal(t, []string{"0.0.0.0:22", "0.0.0.0:22 in network instance mgmt"}, endpointTexts(ssh.Listeners))
		})
	}
}

// VALIDATES: AC-11 at a start: an entry in an instance its service cannot listen
// in stays down, and its good neighbor serves. The only entry takes the service
// with it, so the web server does not open the address of an empty list. The
// strict loads refuse both texts.
// PREVENTS: a listener for the management VRF opened in the main router, and a web
// server on a default address that nobody wrote.
//
// MUTATION: remove register_listener_instance.go, and nothing is left out: the
// entry would open in the main router. Remove the block
// environment/web/server[*], and "beside a good entry" loses the whole server.
// Remove settleListenerEntries, and "only entry" keeps environment/web with an
// empty list.
func TestStartKeepsRefusedListenerDown(t *testing.T) {
	const (
		network = "network { instance mgmt { table 1000; } }\n"
		block   = "environment/web"
	)
	for _, tc := range []struct {
		name, servers string
		path, service string
		listens       []string
	}{
		{
			name:    "beside a good entry",
			servers: "server main { ip 127.0.0.1; port 3443; } server oob { ip 0.0.0.0; port 443; network-instance mgmt; }",
			path:    block + "/server[oob]", service: "web server listener oob",
			listens: []string{"127.0.0.1:3443"},
		},
		{
			name:    "only entry",
			servers: "server oob { ip 0.0.0.0; port 443; network-instance mgmt; }",
			path:    block, service: "web server",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acceptInstances(t)
			text := network + "environment { web { enabled true; " + tc.servers + " } }"

			result, err := config.LoadConfigForStart(text, "test.conf", nil)
			require.NoError(t, err)
			require.Len(t, result.ExcludedBlocks, 1)
			assert.Equal(t, tc.path, result.ExcludedBlocks[0].Path)
			assert.Equal(t, tc.service, result.ExcludedBlocks[0].Service)
			refusal, ok := errors.AsType[*opererr.Error](result.ExcludedBlocks[0].Cause)
			require.True(t, ok, "want an operator refusal, got %v", result.ExcludedBlocks[0].Cause)
			assert.Equal(t, "environment web server oob: this service cannot listen in network instance mgmt", refusal.Problem())
			assert.Equal(t, "delete environment web server oob network-instance", refusal.Fix())

			web, serves := config.ExtractWebConfig(result.Tree)
			assert.Equal(t, len(tc.listens) > 0, serves)
			var listens []string
			for _, server := range web.Servers {
				listens = append(listens, server.Listen())
			}
			assert.Equal(t, tc.listens, listens)

			for _, door := range []string{"LoadConfig", "ReadConfig"} {
				_, err = listenerInstanceDoors[door](text, "test.conf", nil)
				require.ErrorIs(t, err, config.ErrCustomValidation, door)
				require.ErrorContains(t, err, "cannot listen in network instance mgmt", door)
			}
		})
	}
}
