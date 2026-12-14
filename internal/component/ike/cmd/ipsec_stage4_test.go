// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 structured envelopes, metadata, and pipes for show vpn ipsec*
// Related: show_ipsec.go -- bare show vpn ipsec with | status, | summary, | limit peer
// Related: show_dataplane.go -- dataplane sa/policy/drift metadata and | limit spi

package cmd

import (
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestIPsecStage4GatesAndChildBoundary proves Gate 1/3 compliance across all
// surviving IPsec display commands and verifies ChildBoundary isolates
// `show vpn ipsec` from `show vpn ipsec dataplane *`.
//
// VALIDATES: spec-cli-command-rationalization-families AC-4 and AC-6 for IKE/IPsec.
// PREVENTS: missing display metadata, Gate 3 pipe naming violations, or parent
// `show vpn ipsec` pipes leaking to `dataplane` subcommands.
func TestIPsecStage4GatesAndChildBoundary(t *testing.T) {
	cmds := []string{
		cmdShowVPNIPsec,
		cmdShowVPNIPsecDataplaneSA,
		cmdShowVPNIPsecDataplanePolicy,
		cmdShowVPNIPsecDataplaneDrift,
		cmdMonitorVPNIPsec,
	}
	for _, cmdPath := range cmds {
		decl := command.DeclaredForCommand(cmdPath)
		require.True(t, decl.ShapeDeclared, "%s must declare Shape", cmdPath)
		require.Equal(t, command.ShapeTab, decl.Shape, "%s must declare ShapeTab", cmdPath)
		require.NotEmpty(t, decl.Columns, "%s must declare human-first Columns", cmdPath)

		metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
			Command:          cmdPath,
			PipeLayerReached: true,
			ShapeDeclared:    decl.ShapeDeclared,
			Shape:            decl.Shape,
			ColumnOrders:     len(decl.Columns),
		}})
		require.Empty(t, metaFindings, "%s Gate 1 findings", cmdPath)

		pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{{
			Command:    cmdPath,
			Operations: decl.Operations,
		}})
		require.Empty(t, pipeFindings, "%s Gate 3 findings", cmdPath)
	}

	// ChildBoundary isolates `show vpn ipsec` from unknown children and dataplane subcommands.
	unknown := command.DeclaredForCommand("show vpn ipsec nonexistent")
	require.False(t, unknown.ShapeDeclared)
	require.Empty(t, unknown.Operations)

	policyDecl := command.DeclaredForCommand(cmdShowVPNIPsecDataplanePolicy)
	require.Empty(t, policyDecl.Operations, "dataplane policy must not inherit show vpn ipsec pipes")

	saDecl := command.DeclaredForCommand(cmdShowVPNIPsecDataplaneSA)
	require.Len(t, saDecl.Operations, 1)
	require.Equal(t, pipeOpLimit, saDecl.Operations[0].Name)
	require.Equal(t, []string{limitKeySPI}, saDecl.Operations[0].Keys)
}

// TestIPsecStage4PayloadContractsAndRefusals proves bare `show vpn ipsec`,
// `show vpn ipsec dataplane sa/policy/drift` pass CheckCommandPayloadContract,
// `show vpn ipsec | json` unwraps to a JSON array for existing consumers, the
// one word after the command, `sa` and `peer` included, is the default
// `| limit peer` value, two words are refused, and the view word `status`
// runs as `| status`.
//
// VALIDATES: spec-cli-command-rationalization-families AC-4 and AC-6 for IKE/IPsec.
// PREVENTS: payload contract drift or silent acceptance of two words.
func TestIPsecStage4PayloadContractsAndRefusals(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{
		PeerName:      "peer-alpha",
		State:         engine.StateEstablished,
		IsInitiator:   true,
		CreatedAt:     time.Now().Add(-2 * time.Minute),
		EstablishedAt: time.Now().Add(-time.Minute),
	}
	sa.InitiatorSPI = [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
	require.True(t, table.Insert(sa))
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{"peer-alpha": new(engine.PeerSession)})
	t.Cleanup(func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	})

	useDataplane(t, &fakeDataplane{
		sas: []dataplane.SAInfo{{
			SPI:        100,
			Src:        net.ParseIP("10.0.0.1"),
			Dst:        net.ParseIP("10.0.0.2"),
			Proto:      dataplane.ProtoESP,
			Mode:       dataplane.ModeTunnel,
			Encryption: "cbc(aes)",
			Integrity:  "hmac(sha256)",
		}},
		policies: []dataplane.PolicyInfo{{
			Dir:        dataplane.SADirOut,
			Action:     dataplane.SPActionProtect,
			Mode:       dataplane.ModeTunnel,
			TunnelSrc:  net.ParseIP("10.0.0.1"),
			TunnelDst:  net.ParseIP("10.0.0.2"),
			Owner:      "peer-alpha",
			OwnerKnown: true,
		}},
	})
	usePeerInfo(t, map[string]engine.PeerInfo{})

	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	raw, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVPNIPsec, raw)

	// Verify `show vpn ipsec | json` unwraps single-key {"sas": [...]} to [...].
	_, renderJSON, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec | json", "")
	require.Empty(t, errMsg)
	var unwrapped []map[string]any
	require.NoError(t, json.Unmarshal([]byte(renderJSON(string(raw))), &unwrapped))
	require.Len(t, unwrapped, 1)
	require.Equal(t, "peer-alpha", unwrapped[0]["peer-name"])

	// Verify `| summary`.
	sumResp, err := handleShowVPNIPsec(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpSummary}}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, sumResp.Status)
	sumMap, ok := sumResp.Data.(plugin.Map)
	require.True(t, ok)
	require.Equal(t, true, sumMap["engine-running"])
	require.Equal(t, 1, sumMap["active-ike-sas"])

	// Dataplane SA, policy, drift payload contracts.
	dpSAResp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	dpSARaw, err := json.Marshal(dpSAResp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVPNIPsecDataplaneSA, dpSARaw)

	dpPolResp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	dpPolRaw, err := json.Marshal(dpPolResp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVPNIPsecDataplanePolicy, dpPolRaw)

	dpDriftResp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	dpDriftRaw, err := json.Marshal(dpDriftResp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVPNIPsecDataplaneDrift, dpDriftRaw)

	// The dispatcher judges every word after the command before the handler
	// runs (AC-9, AC-10): one word that names no child or view, the former
	// subcommands `sa` and `peer` included, is the default `| limit peer`
	// value (no former spelling keeps a meaning of its own, the 2026-12-13
	// row of docs/architecture/api/commands.md); two words are refused with
	// the `| limit peer` form; and `status`, a view of the command, runs as
	// `| status` rather than being refused.
	for _, word := range []string{"sa", limitKeyPeer} {
		line := cmdShowVPNIPsec + " " + word
		got, err := command.CanonicalLine(line)
		require.NoError(t, err, "%q", line)
		require.Equal(t, cmdShowVPNIPsec+" | limit "+limitKeyPeer+" "+word, got, line)
	}
	_, err = command.CanonicalLine(cmdShowVPNIPsec + " sa east")
	twoWords, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "refusal of two words is not an operator error: %v", err)
	require.Contains(t, twoWords.Why(), cmdShowVPNIPsec+" declares no argument or view that takes them")
	statusLine, err := command.CanonicalLine(cmdShowVPNIPsec + " " + pipeOpStatus)
	require.NoError(t, err)
	require.Equal(t, fixShowVPNIPsecStatus, statusLine)
}
