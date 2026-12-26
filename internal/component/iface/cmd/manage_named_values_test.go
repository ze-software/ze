// Design: docs/features/interfaces.md -- Interface management RPC handlers
// Related: manage_test.go -- the same commands, judged for the bound of a VLAN id

package cmd

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	// The iface command tree places the interface name and declares the values.
	_ "github.com/ze-software/ze/internal/component/iface/yang"
)

// recordingBackend records what each command asks the kernel for, as one line for
// each call. Every other method of the interface is nil, and none of the commands
// under test calls one.
type recordingBackend struct {
	iface.Backend
	calls []string
}

// recordedDevices are the devices that exist on recordingBackend. veth0 is not one of
// them, because `create interface veth` creates a pair only where the name is free.
var recordedDevices = []string{"eth0", "eth1", "eth0.100"}

// GetLink answers the device, or ErrInterfaceNotFound for one that does not exist, as
// iface.Backend requires of every backend. The resolver reads the answer for each
// command that acts on an existing device.
func (b *recordingBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	if !slices.Contains(recordedDevices, name) {
		return nil, fmt.Errorf("test backend: %q: %w", name, iface.ErrInterfaceNotFound)
	}
	return &iface.InterfaceInfo{Name: name, OsName: name}, nil
}

func (b *recordingBackend) Close() error { return nil }

func (b *recordingBackend) CreateVeth(name, peerName string) error {
	b.calls = append(b.calls, "veth "+name+" "+peerName)
	return nil
}

func (b *recordingBackend) AddAddress(name, cidr string) error {
	b.calls = append(b.calls, "address "+name+" "+cidr)
	return nil
}

func (b *recordingBackend) RemoveAddress(name, cidr string) error {
	b.calls = append(b.calls, "remove "+name+" "+cidr)
	return nil
}

func (b *recordingBackend) DeleteInterface(name string) error {
	b.calls = append(b.calls, "delete "+name)
	return nil
}

func (b *recordingBackend) CreateVLAN(spec iface.VLANSpec) error { //nolint:gocritic // hugeParam: the signature is the interface's.
	b.calls = append(b.calls, "vlan "+spec.Parent+" "+strconv.Itoa(spec.VLANID))
	return nil
}

// commandDispatcher loads backend as the active one and answers a dispatcher that
// holds the create and delete commands under the leaves the model declares. A
// non-empty deny is the one entry of the profile the user "scoped" holds.
func commandDispatcher(t *testing.T, backend iface.Backend, deny string) *plugindispatch.Dispatcher {
	t.Helper()
	name := "test-" + t.Name()
	require.NoError(t, iface.RegisterBackend(name, func() (iface.Backend, error) { return backend, nil }))
	require.NoError(t, iface.LoadBackend(name))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })

	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	argDefs := yang.PathToArgDefs(loader)
	d := plugindispatch.NewDispatcher()
	for path, handler := range map[string]plugindispatch.Handler{
		"create interface name address": handleAddrAdd,
		"create interface name unit":    handleUnitAdd,
		"create interface veth name":    handleCreateVeth,
		"delete interface name address": handleAddrDel,
		"delete interface name unit":    handleUnitDel,
	} {
		require.NotEmpty(t, argDefs[path], "the model declares no argument for %q", path)
		require.NoError(t, d.RegisterWithOptions(path, handler, "under test", plugindispatch.RegisterOptions{ArgDefs: argDefs[path]}))
	}
	if deny != "" {
		edit := authz.Section{Default: authz.Allow, Entries: []authz.Entry{{Number: 10, Action: authz.Deny, Match: deny}}}
		store := authz.NewStore()
		store.AddProfile(authz.Profile{Name: "scoped", Run: edit, Edit: edit})
		store.AssignProfiles("scoped", []string{"scoped"})
		d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
	}
	return d
}

// TestInterfaceCommandsReadANamedValue asks whether the create and delete commands act
// on the same value whether the line gives it alone or behind its leaf's name.
//
// VALIDATES: the backend is asked for the interface and the value typed.
// PREVENTS: a client that names its parameters, such as MCP, REST or the web form,
// adding the address "prefix", being told "prefix" is no VLAN id, or creating a
// veth pair whose second end is named "peer".
// MUTATION: read validated.Tokens() alone in one of the handlers; its named row
// asks the backend for the leaf's name, or for nothing.
func TestInterfaceCommandsReadANamedValue(t *testing.T) {
	for _, test := range []struct{ line, want string }{
		{"create interface name eth0 address 10.0.0.1/24", "address eth0 10.0.0.1/24"},
		{"create interface name eth0 address prefix 10.0.0.1/24", "address eth0 10.0.0.1/24"},
		{"create interface name eth0 unit 100", "vlan eth0 100"},
		{"create interface name eth0 unit vid 100", "vlan eth0 100"},
		{"create interface veth name veth0 veth1", "veth veth0 veth1"},
		{"create interface veth name veth0 peer veth1", "veth veth0 veth1"},
		{"delete interface name eth0 address 10.0.0.1/24", "remove eth0 10.0.0.1/24"},
		{"delete interface name eth0 address prefix 10.0.0.1/24", "remove eth0 10.0.0.1/24"},
		{"delete interface name eth0 unit 100", "delete eth0.100"},
		{"delete interface name eth0 unit vid 100", "delete eth0.100"},
	} {
		t.Run(test.line, func(t *testing.T) {
			backend := &recordingBackend{}
			resp, err := commandDispatcher(t, backend, "").Dispatch(&plugindispatch.CommandContext{}, test.line)
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			assert.Equal(t, []string{test.want}, backend.calls)
		})
	}
}

// TestInterfaceAddressNeedsItsPrefixLength types an address with no prefix length.
//
// VALIDATES: the model refuses a bare IPv4 or IPv6 address and quotes it, and accepts
// the same address with its length, host bits included.
// PREVENTS: a bare address reaching the handler, whose CIDR parse error names neither
// the argument nor the form that works.
func TestInterfaceAddressNeedsItsPrefixLength(t *testing.T) {
	backend := &recordingBackend{}
	d := commandDispatcher(t, backend, "")
	for _, address := range []string{"10.0.0.1", "2001:db8::1"} {
		for _, line := range []string{
			"create interface name eth0 address " + address,
			"delete interface name eth0 address " + address,
		} {
			_, err := d.Dispatch(&plugindispatch.CommandContext{}, line)
			require.Error(t, err, line)
			assert.Contains(t, err.Error(), `"`+address+`"`, line)
			assert.Empty(t, backend.calls, line)
		}
	}

	_, err := d.Dispatch(&plugindispatch.CommandContext{}, "create interface name eth0 address 2001:db8::1/64")
	require.NoError(t, err)
	assert.Equal(t, []string{"address eth0 2001:db8::1/64"}, backend.calls)
}

// TestCreateInterfaceNameIsReadInItsPlace asks whether an entry that denies the
// commands on one interface covers every line that could act on it.
//
// VALIDATES: a line that gives eth0 in its place, or behind the leaf's name after the
// command, is refused as unauthorized; one that gives the name and the prefix as two
// bare words is refused by the handler, which names the form that works.
// PREVENTS: `create interface name address eth0 10.0.0.1/24` adding an address to eth0
// under a text that `deny create interface name eth0` does not match.
// MUTATION: read the name from the arguments in handleAddrAdd, and the bare line adds
// the address; return nil at the top of placePathValues (plugin/server), and the
// named line reaches the handler.
func TestCreateInterfaceNameIsReadInItsPlace(t *testing.T) {
	const deny = "create interface name eth0"
	backend := &recordingBackend{}
	d := commandDispatcher(t, backend, deny)
	ctx := func() *plugindispatch.CommandContext { return &plugindispatch.CommandContext{Username: "scoped"} }

	for _, line := range []string{
		"create interface name eth0 address 10.0.0.1/24",
		"create interface name address name eth0 prefix 10.0.0.1/24",
	} {
		_, err := d.Dispatch(ctx(), line)
		require.ErrorIs(t, err, plugindispatch.ErrUnauthorized, line)
	}

	resp, err := d.Dispatch(ctx(), "create interface name address eth0 10.0.0.1/24")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "\nfix: create interface name <name> address <prefix>")
	assert.Empty(t, backend.calls)

	for _, line := range []string{
		"create interface name eth1 address 10.0.0.1/24",
		"create interface name address name eth1 prefix 10.0.0.1/24",
	} {
		backend.calls = nil
		_, err = d.Dispatch(ctx(), line)
		require.NoError(t, err, line)
		assert.Equal(t, []string{"address eth1 10.0.0.1/24"}, backend.calls, "the entry names eth0 alone: %s", line)
	}
}
