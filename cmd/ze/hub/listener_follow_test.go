//go:build ze_ssh

// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Related: listener_follow.go -- listenContext, nameRefusedEntry and reportUnreadLinks
// Related: listener_endpoints_test.go -- endpointList, defaultEndpoints and namedEndpoint

package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/vrffollow"
)

// absentDeviceServer opens each listener of a named instance with vrffollow.Listen, as the SSH
// server does, on a host that has no VRF device.
type absentDeviceServer struct {
	follower  *vrffollow.Follower
	endpoints endpointList
}

func newAbsentDeviceServer(endpoints endpointList) *absentDeviceServer {
	return &absentDeviceServer{
		endpoints: endpoints,
		follower: vrffollow.NewFollower(vrffollow.FollowerInputs{
			Clock:  clock.RealClock{},
			Links:  func() (map[string]int, error) { return map[string]int{}, nil },
			Looked: func(error) {},
			Unread: func(error) {},
		}),
	}
}

func (s *absentDeviceServer) Addresses() endpointList { return s.endpoints }

func (s *absentDeviceServer) Reconfigure(ctx context.Context, endpoints endpointList) error {
	for _, endpoint := range endpoints {
		if endpoint.Scope().IsDefault() {
			continue
		}
		listener, err := vrffollow.Listen(ctx, vrffollow.ListenerInputs{
			Follower: s.follower, Endpoint: endpoint, Network: "tcp",
			Open: func(context.Context, string, string, string) (net.Listener, error) {
				return nil, errors.New("a socket was opened with no VRF device")
			},
			Waiting: func(error) {},
		})
		if err != nil {
			return opererr.Wrap(err, "SSH cannot listen on "+endpoint.String(), "the device is lost", "ze request restart")
		}
		if err := listener.Close(); err != nil {
			return err
		}
	}
	s.endpoints = endpoints
	return nil
}

// sshInMgmtTree is a config with one enabled SSH entry, called key, on 192.0.2.10 port 22 in
// the network instance mgmt, after an entry on the same address in the default one.
func sshInMgmtTree(key string) *zeconfig.Tree {
	tree := sshReloadTree(map[string][2]string{"main": {"192.0.2.10", "22"}})
	entry := zeconfig.NewTree()
	entry.Set("ip", "192.0.2.10")
	entry.Set("port", "22")
	entry.Set("network-instance", "mgmt")
	tree.GetContainer("environment").GetContainer("ssh").AddListEntry("server", key, entry)
	return tree
}

// VALIDATES: AC-5b: a commit that opens an SSH listener in an instance whose VRF device does
// not exist is refused, on both ways that move SSH. The refusal names the entry of the config,
// the address, the instance and the device, and has a fix. SSH keeps its listeners.
// PREVENTS: a refusal that leaves the operator to look for the entry by its address, and one
// that names the entry with the same address in another instance.
//
// MUTATION: make nameRefusedEntry answer err always, or drop sc.tree = tree in buildSSHChange
// ("management") or in buildChanges ("listeners"): no entry is named. Compare the addresses
// alone in zeconfig.ListenerEntryPath, and the entry main is named.
func TestRefusalNamesTheListenerEntry(t *testing.T) {
	for name, move := range map[string]func(*listenerMigrator, *zeconfig.Tree) error{
		"management": func(m *listenerMigrator, tree *zeconfig.Tree) error {
			_, err := m.reloadSSHListener(t.Context(), tree)
			return err
		},
		"listeners": func(m *listenerMigrator, tree *zeconfig.Tree) error {
			_, err := m.reloadListeners(t.Context(), tree)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := defaultEndpoints([]string{"127.0.0.1:2222"})
			server := newAbsentDeviceServer(before)
			migrator := newListenerMigrator()
			migrator.setSSH(server)

			err := move(migrator, sshInMgmtTree("oob"))
			require.ErrorIs(t, err, vrffollow.ErrNoDevice)
			require.ErrorContains(t, err, "reconfigure ssh: ")
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, "environment ssh server oob: SSH cannot listen on 192.0.2.10:22 in network instance mgmt",
				refusal.Problem())
			assert.Equal(t, "ze request restart", refusal.Fix())
			assert.Contains(t, err.Error(), "VRF device mgmt does not exist")
			assert.Equal(t, before, server.endpoints)
		})
	}
}

// VALIDATES: AC-5b, the other half: a return to an earlier config is not stopped by a lost VRF
// device: neither a reload that reverts, nor the undo of a refused commit, on both ways that
// move SSH.
// PREVENTS: a router that stays on a config nobody accepted because the device of a listener
// it had before is gone.
//
// MUTATION: make listenContext answer ctx always ("reverts"), or give the plain context to
// Reconfigure in the undo of reloadSSHListener ("undo, management") or in
// rollbackAppliedListeners ("undo, listeners").
func TestRevertWaitsForDevice(t *testing.T) {
	inMgmt := endpointList{namedEndpoint(t, "mgmt", "192.0.2.10:22")}
	reverts := transaction.WithReloadOrigin(t.Context(), transaction.ReloadOrigin{Cause: transaction.ReloadReverts})

	t.Run("reverts", func(t *testing.T) {
		for name, move := range map[string]func(*listenerMigrator, *zeconfig.Tree) error{
			"management": func(m *listenerMigrator, tree *zeconfig.Tree) error {
				_, err := m.reloadSSHListener(reverts, tree)
				return err
			},
			"listeners": func(m *listenerMigrator, tree *zeconfig.Tree) error {
				_, err := m.reloadListeners(reverts, tree)
				return err
			},
		} {
			server := newAbsentDeviceServer(defaultEndpoints([]string{"127.0.0.1:2222"}))
			migrator := newListenerMigrator()
			migrator.setSSH(server)
			require.NoError(t, move(migrator, sshInMgmtTree("oob")), name)
			assert.Contains(t, server.endpoints, inMgmt[0], name)
		}
	})

	// The commit moves SSH out of mgmt, and is then undone.
	toDefault := sshReloadTree(map[string][2]string{"main": {"127.0.0.1", "2222"}})
	t.Run("undo, management", func(t *testing.T) {
		server := newAbsentDeviceServer(inMgmt)
		migrator := newListenerMigrator()
		migrator.setSSH(server)
		undo, err := migrator.reloadSSHListener(t.Context(), toDefault)
		require.NoError(t, err)
		require.Equal(t, []string{"127.0.0.1:2222"}, boundAddresses(server))
		require.NoError(t, undo(t.Context()))
		assert.Equal(t, inMgmt, server.endpoints)
	})
	t.Run("undo, listeners", func(t *testing.T) {
		server := newAbsentDeviceServer(inMgmt)
		migrator := newListenerMigrator()
		migrator.setSSH(server)
		undo, err := migrator.reloadListeners(t.Context(), toDefault)
		require.NoError(t, err)
		require.Equal(t, []string{"127.0.0.1:2222"}, boundAddresses(server))
		require.NoError(t, undo())
		assert.Equal(t, inMgmt, server.endpoints)
	})
}

// VALIDATES: interfaces that cannot be read are logged once, with a doctor code and a fix, and
// again after a look that read them. The error of a listener that cannot open is not logged
// here, because the server of that listener logs it.
// PREVENTS: a log line every 30 seconds for one fault, a second fault that nobody reads about,
// and one listener reported twice.
//
// MUTATION: drop the test of reported ("once"), the assignment of reported ("again"), or make
// unread true for each error ("listener").
func TestUnreadLinksLoggedOnce(t *testing.T) {
	var log strings.Builder
	looked := reportUnreadLinks(slog.New(slog.NewTextHandler(&log, nil)))
	lines := func() int { return strings.Count(log.String(), "\n") }
	unread := fmt.Errorf("%w: %w", errLinksUnread, errors.New("too many open files"))

	looked(nil)
	looked(errors.New("open 192.0.2.10:22 in network instance mgmt: address already in use"))
	assert.Zero(t, lines(), "listener: %s", log.String())

	looked(unread)
	looked(unread)
	assert.Equal(t, 1, lines(), "once: %s", log.String())
	assert.Contains(t, log.String(), "code="+codeListenUnavailable)
	assert.Contains(t, log.String(), "too many open files")
	assert.Contains(t, log.String(), `fix="ze show doctor"`)

	looked(nil)
	looked(unread)
	assert.Equal(t, 2, lines(), "again: %s", log.String())
}

// VALIDATES: nameRefusedEntry maps every management service migrator name
// (web, api-server-grpc, mcp, looking-glass) to its ze:listener schema name so
// absent-device commit refusals name the exact server entry written in config.
// PREVENTS: gRPC or looking-glass refusals omitting the config entry path
// because the migrator calls them "grpc" and "lg" while YANG names them
// "api-server-grpc" and "looking-glass".
// MUTATION: remove listenerServiceName mapping in listener_follow.go; gRPC and
// looking-glass assertions fail because ListenerEntryPath finds no match.
func TestNameRefusedEntryMapsAllPhase4Services(t *testing.T) {
	cases := []struct {
		name      string
		migrator  string
		buildTree func() *zeconfig.Tree
		address   string
		wantPath  string
	}{
		{
			name:     "web",
			migrator: svcWeb,
			buildTree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				entry := zeconfig.NewTree()
				entry.Set("ip", "192.0.2.10")
				entry.Set("port", "3443")
				entry.Set("network-instance", "mgmt")
				tree.GetOrCreateContainer("environment").GetOrCreateContainer("web").AddListEntry("server", "oob", entry)
				return tree
			},
			address:  "192.0.2.10:3443",
			wantPath: "environment web server oob",
		},
		{
			name:     "grpc",
			migrator: svcGRPC,
			buildTree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				entry := zeconfig.NewTree()
				entry.Set("ip", "192.0.2.10")
				entry.Set("port", "50051")
				entry.Set("network-instance", "mgmt")
				tree.GetOrCreateContainer("environment").GetOrCreateContainer("api-server").GetOrCreateContainer("grpc").AddListEntry("server", "oob", entry)
				return tree
			},
			address:  "192.0.2.10:50051",
			wantPath: "environment api-server grpc server oob",
		},
		{
			name:     "mcp",
			migrator: svcMCP,
			buildTree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				entry := zeconfig.NewTree()
				entry.Set("ip", "192.0.2.10")
				entry.Set("port", "8080")
				entry.Set("network-instance", "mgmt")
				tree.GetOrCreateContainer("environment").GetOrCreateContainer("mcp").AddListEntry("server", "oob", entry)
				return tree
			},
			address:  "192.0.2.10:8080",
			wantPath: "environment mcp server oob",
		},
		{
			name:     "looking-glass",
			migrator: svcLG,
			buildTree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				entry := zeconfig.NewTree()
				entry.Set("ip", "192.0.2.10")
				entry.Set("port", "8443")
				entry.Set("network-instance", "mgmt")
				tree.GetOrCreateContainer("environment").GetOrCreateContainer("looking-glass").AddListEntry("server", "oob", entry)
				return tree
			},
			address:  "192.0.2.10:8443",
			wantPath: "environment looking-glass server oob",
		},
		{
			name:     "gnmi",
			migrator: svcGNMI,
			buildTree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				entry := zeconfig.NewTree()
				entry.Set("ip", "192.0.2.10")
				entry.Set("port", "9339")
				entry.Set("network-instance", "mgmt")
				tree.GetOrCreateContainer("environment").GetOrCreateContainer("gnmi").AddListEntry("server", "oob", entry)
				return tree
			},
			address:  "192.0.2.10:9339",
			wantPath: "environment gnmi server oob",
		},
		{
			name:     "prometheus",
			migrator: svcPrometheus,
			buildTree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				entry := zeconfig.NewTree()
				entry.Set("ip", "192.0.2.10")
				entry.Set("port", "9090")
				entry.Set("network-instance", "mgmt")
				tree.GetOrCreateContainer("telemetry").GetOrCreateContainer("prometheus").AddListEntry("server", "oob", entry)
				return tree
			},
			address:  "192.0.2.10:9090",
			wantPath: "telemetry prometheus server oob",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ep := namedEndpoint(t, "mgmt", tc.address)
			cause := &vrffollow.NoDeviceError{Endpoint: ep}
			raw := opererr.Wrap(cause, tc.name+" cannot listen on "+ep.String(), "device missing", "ze request restart")
			got := nameRefusedEntry(&serviceChange{name: tc.migrator, tree: tc.buildTree()}, raw)
			refusal, ok := errors.AsType[*opererr.Error](got)
			require.True(t, ok, "want *opererr.Error, got %T: %v", got, got)
			assert.True(t, strings.HasPrefix(refusal.Problem(), tc.wantPath+": "),
				"want problem prefixed with %q, got %q", tc.wantPath+": ", refusal.Problem())
		})
	}
}
