// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- show vpn ipsec handler tests

package cmd

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func TestShowIPsecSA_RegisteredWireMethods(t *testing.T) {
	byMethod := make(map[string]pluginserver.RPCRegistration)
	for _, r := range pluginserver.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	r, seen := byMethod[wireShowVPNIPsec]
	require.True(t, seen, "%s not registered via pluginserver.RegisterRPCs", wireShowVPNIPsec)
	require.NotNil(t, r.Handler, "%s handler must not be nil", wireShowVPNIPsec)
	for _, retired := range []string{
		"ze-ike:show-vpn-ipsec-sa",
		"ze-ike:show-vpn-ipsec-status",
		"ze-ike:show-vpn-ipsec-peer",
	} {
		_, exists := byMethod[retired]
		require.False(t, exists, "retired %s must not be registered", retired)
	}
}

func TestShowIPsecSA_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, _ := m[jsonKeySAs].([]map[string]any)
	assert.Empty(t, rows)
}

func TestShowIPsecSA_WithSAs(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{
		PeerName:      "test-peer",
		State:         engine.StateEstablished,
		IsInitiator:   true,
		CreatedAt:     time.Now().Add(-10 * time.Minute),
		EstablishedAt: time.Now().Add(-5 * time.Minute),
		Proposal: crypto.IKEProposal{
			Encryption: crypto.EncryptionTransform{ID: crypto.ENCR_AES_CBC},
			Integrity:  crypto.IntegrityTransform{ID: crypto.AUTH_HMAC_SHA2_256_128},
			DHGroup:    crypto.DHGroupTransform{ID: crypto.DH_ECP_256},
		},
	}
	sa.InitiatorSPI = [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
	sa.ResponderSPI = [8]byte{8, 7, 6, 5, 4, 3, 2, 1}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, _ := m[jsonKeySAs].([]map[string]any)
	require.Len(t, rows, 1)

	row := rows[0]
	assert.Equal(t, "test-peer", row["peer-name"])
	assert.Equal(t, "established", row["state"])
	assert.Equal(t, "0102030405060708", row["initiator-spi"])
	assert.Equal(t, "0807060504030201", row["responder-spi"])
	assert.Equal(t, true, row["is-initiator"])
	assert.Equal(t, "aes-cbc", row["encryption"])
	assert.Equal(t, "sha256", row["integrity"])
	assert.Equal(t, "ecp256", row["dh-group"])
	assert.Equal(t, false, row["nat-detected"])

	// No transport-mode selector set was read on this SA, so the two stored
	// pre-substitution addresses are absent. They answer null rather than "", because an
	// empty string reads as an address nobody holds.
	assert.Nil(t, row["original-tsi"])
	assert.Nil(t, row["original-tsr"])

	uptime, ok := row["uptime-seconds"].(float64)
	require.True(t, ok)
	assert.Greater(t, uptime, float64(0))
}

// TestShowIPsecSAReportsThePreSubstitutionSelectorAddresses drives the stored originals
// of RFC 7296 Section 2.23.1 through the show handler, which is the only entry point an
// operator has to them.
//
// VALIDATES: an SA carrying OriginalTSiAddr and OriginalTSrAddr reports both in the
// payload of `show vpn ipsec`, as text, beside the NAT verdict fields.
// PREVENTS: the two fields being written by the substitution and read by nothing, which
// leaves the operator with the programmed pair alone and no way to see what the peer put
// on the wire. Behind a NAT those are different addresses, which is the whole point of
// the section.
func TestShowIPsecSAReportsThePreSubstitutionSelectorAddresses(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{
		PeerName:      "nat-peer",
		State:         engine.StateEstablished,
		IsInitiator:   true,
		CreatedAt:     time.Now().Add(-time.Minute),
		EstablishedAt: time.Now().Add(-time.Minute),
		NATDetected:   true,
		BehindNAT:     true,
		PeerBehindNAT: true,
		// The pair the peer answered with, in ITS address space. Neither address exists
		// on this node, which is why the substitution replaced them.
		OriginalTSiAddr: net.ParseIP("172.28.0.6"),
		OriginalTSrAddr: net.ParseIP("172.28.0.3"),
	}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, _ := m[jsonKeySAs].([]map[string]any)
	require.Len(t, rows, 1)

	row := rows[0]
	assert.Equal(t, true, row["behind-nat"])
	assert.Equal(t, true, row["peer-behind-nat"])
	assert.Equal(t, "172.28.0.6", row["original-tsi"])
	assert.Equal(t, "172.28.0.3", row["original-tsr"])
}

func TestShowIPsecStatus_WithSAs(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{PeerName: "peer-a", State: engine.StateEstablished}
	sa.InitiatorSPI = [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	statusArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}})
	resp, err := handleShowVPNIPsec(nil, statusArgs)
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, true, data["engine-running"])
	assert.Equal(t, 1, data["active-ike-sas"])
	assert.Equal(t, 1, data["established-sas"])
}

func TestShowIPsecStatus_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	engine.SetActivePeersForTest(nil)
	statusArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}})
	resp, err := handleShowVPNIPsec(nil, statusArgs)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, false, data["engine-running"])
}

func TestShowIPsecPeer_Found(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{PeerName: "mgmt-peer", State: engine.StateEstablished}
	sa.InitiatorSPI = [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0, 0, 0, 1}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "mgmt-peer"}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, "mgmt-peer", data["peer-name"])
	sas, ok := data["ike-sas"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sas, 1)
}

func TestShowIPsecPeer_MissingArg(t *testing.T) {
	line, err := command.ReadDispatchLine("show vpn ipsec | limit peer")
	require.NoError(t, err)
	require.Error(t, line.ResidualRefusal())
	assert.Contains(t, line.ResidualRefusal().Error(), "limit")

	resp, err := handleShowVPNIPsec(nil, commandtest.Args("peer", "mgmt-peer"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "| limit peer")
}

func TestShowIPsecPeer_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "test-peer"}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "ipsec engine not running")
}

func TestShowIPsecPeer_InvalidName(t *testing.T) {
	table := engine.NewSATable()
	engine.SetActiveTableForTest(table)
	defer engine.SetActiveTableForTest(nil)

	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, ""}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
}

func TestShowIPsecPeer_NotFound(t *testing.T) {
	table := engine.NewSATable()
	engine.SetActiveTableForTest(table)
	defer engine.SetActiveTableForTest(nil)

	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "nonexistent"}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	msg := resp.Error
	assert.Contains(t, msg, "peer not found")
}

// VALIDATES: `show vpn ipsec` registers `| limit peer <name>`, `| status`, and
// `| summary`, lists all active SAs bare, narrows server-side to one peer on
// `| limit peer`, and refuses unknown keys and retired positional forms.
// PREVENTS: Class K display-selector regressions on IPsec display.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowVPNIPsec)
	require.Len(t, filters, 3)
	var limitFilter *command.PipeFilter
	for i := range filters {
		if filters[i].Name == pipeOpLimit {
			limitFilter = &filters[i]
			break
		}
	}
	require.NotNil(t, limitFilter)
	assert.Equal(t, pipeOpLimit, limitFilter.Name)
	assert.Equal(t, command.ArgText, limitFilter.Argument)
	assert.Equal(t, []string{limitKeyPeer}, limitFilter.Keys)

	line, err := command.ReadDispatchLine("show vpn ipsec | limit peer east")
	require.NoError(t, err)
	require.Len(t, line.DeclaredOperations(), 1)
	assert.True(t, slices.Equal(line.DeclaredOperations()[0].Args, []string{limitKeyPeer, "east"}))

	badLine, err := command.ReadDispatchLine("show vpn ipsec | limit bogus east")
	require.NoError(t, err)
	require.Error(t, badLine.ResidualRefusal())

	table := engine.NewSATable()
	for i, name := range []string{"west", "east"} {
		sa := &engine.SA{PeerName: name, State: engine.StateEstablished}
		sa.InitiatorSPI[0] = byte(i + 1)
		require.True(t, table.Insert(sa))
	}
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	bareResp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	bareMap, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	sas, ok := bareMap[jsonKeySAs].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sas, 2)
	assert.Equal(t, "east", sas[0]["peer-name"])
	assert.Equal(t, "west", sas[1]["peer-name"])
}
