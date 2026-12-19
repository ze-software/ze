// Design: docs/architecture/wire/nlri-flowspec.md — FlowSpec NLRI plugin
// RFC: standards/rfc/short/rfc5575.md
// Detail: plugin_decode.go — wire-to-JSON decoding and formatting
// Detail: plugin_encode_text.go — text-to-wire encoding
// Detail: plugin_protocol.go — stdin/stdout protocol dispatch
//
// Package flowspec implements a FlowSpec family plugin for ze.
// It handles decoding of FlowSpec NLRI (RFC 8955, 8956) for the decode mode protocol.
//
// RFC 8955: Dissemination of Flow Specification Rules (IPv4 FlowSpec)
// RFC 8956: Dissemination of Flow Specification Rules for IPv6
package flowspec

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"

	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errNoValidFlowspecDecoded = errors.New("no valid FlowSpec decoded")

// flowLogger is the package-level logger, disabled by default.
var flowLogger = slogutil.DiscardLogger()

// setFlowSpecLogger sets the package-level logger.
// Called by cmd/ze/bgp/plugin_flowspec.go with slogutil.PluginLogger().
func setFlowSpecLogger(l *slog.Logger) {
	if l != nil {
		flowLogger = l
	}
}

// runFlowSpecPlugin runs the FlowSpec plugin using the SDK RPC protocol.
// This is the in-process entry point called via InternalPluginRunner.
func runFlowSpecPlugin(conn net.Conn) int {
	flowLogger.Debug("flowspec plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-nlri-flowspec", conn)
	defer func() { _ = p.Close() }()

	p.OnEncodeNLRI(EncodeNLRIHex)
	p.OnDecodeNLRI(DecodeNLRIHex)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Families: familyDecls(),
	})
	if err != nil {
		flowLogger.Error("flowspec plugin failed", "error", err)
		return 1
	}

	return 0
}

// DecodeNLRIHex decodes a FlowSpec NLRI section from hex bytes, returning a
// data structure. This is the in-process fast path registered in the plugin
// registry. Same logic as the OnDecodeNLRI SDK callback but callable without
// RPC.
//
// The hex is a whole MP_REACH_NLRI or MP_UNREACH_NLRI section, which packs as
// many NLRIs as fit, so every one of them is decoded. One NLRI answers as an
// object and several answer as an array, matching decode_mp.go's nlriRoutes.
//
// addPath states whether each NLRI carries a 4-octet Path Identifier ahead of it
// (RFC 7911 Section 3). The hex alone cannot say, so the flag travels with it.
func DecodeNLRIHex(family, hexStr string, addPath, _ bool) (any, error) {
	if !isValidFlowSpecFamily(family) {
		return nil, fmt.Errorf("unsupported family: %s", family)
	}

	data, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex: %w", err)
	}

	results, err := decodeFlowSpecSection(family, data, addPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNoValidFlowspecDecoded, err)
	}

	return flowSpecSectionJSON(results), nil
}

// EncodeNLRIHex encodes FlowSpec NLRI from text args, returning hex bytes.
// This is the in-process fast path registered in the plugin registry.
// Same logic as the OnEncodeNLRI SDK callback but callable without RPC.
func EncodeNLRIHex(famName string, args []string) (string, error) {
	if !isValidFlowSpecFamily(famName) {
		return "", fmt.Errorf("invalid family: %s", famName)
	}

	fam, ok := family.LookupFamily(famName)
	if !ok {
		return "", fmt.Errorf("unknown family: %s", famName)
	}

	wireBytes, err := EncodeFlowSpecComponents(fam, args)
	if err != nil {
		return "", err
	}

	return textbuf.StringHexUpper(wireBytes), nil
}

// getFlowSpecYANG returns empty because the compiled ze-flowspec-conf YANG
// module registers directly via internal/component/plugin/all/all_ze_bgp.go
// rather than through the legacy CLI YANG text hook.
func getFlowSpecYANG() string {
	return ""
}

// RunCLIDecode decodes FlowSpec NLRI from hex string for CLI mode.
// This is for direct CLI invocation: ze plugin flowspec --nlri <hex>
// Output is plain JSON or text (no "decoded json" prefix).
// Errors go to errOut (typically stderr), results go to output (typically stdout).
func RunCLIDecode(hexData, family string, textOutput bool, output, errOut io.Writer) int {
	data, err := hex.DecodeString(hexData)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "error: invalid hex: %v\n", err) //nolint:errcheck // output
		return 1
	}

	if !isValidFlowSpecFamily(family) {
		_, _ = fmt.Fprintf(errOut, "error: invalid family: %s\n", family) //nolint:errcheck // output
		return 1
	}

	results, err := decodeFlowSpecSection(family, data, false)
	if err != nil {
		var eb textbuf.Buffer
		_, _ = io.WriteString(errOut, eb.Str("error: ").Err(errNoValidFlowspecDecoded).Str(": ").Err(err).Byte('\n').String())
		return 1
	}

	if textOutput {
		for _, r := range results {
			_, _ = fmt.Fprintln(output, formatFlowSpecText(r)) //nolint:errcheck // output
		}
		return 0
	}

	// JSON output (default)
	jsonBytes, err := json.MarshalIndent(flowSpecSectionJSON(results), "", "  ")
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "error: JSON encoding failed: %v\n", err) //nolint:errcheck // output
		return 1
	}
	_, _ = fmt.Fprintln(output, string(jsonBytes)) //nolint:errcheck // output
	return 0
}

// flowSpecFamilySet is every family this plugin encodes and decodes, as the
// values family.MustRegister returned in register.go. The registry joins each name
// from its AFI and SAFI parts, so this package never spells one itself: a
// renamed SAFI reaches every reader below through the registry.
var flowSpecFamilySet = []flowspec.Family{IPv4FlowSpec, IPv6FlowSpec, IPv4FlowSpecVPN, IPv6FlowSpecVPN}

// familyDecls declares this plugin's families to the plugin server, taking each
// name and each AFI and SAFI number from the registration in register.go.
func familyDecls() []sdk.FamilyDecl {
	decls := make([]sdk.FamilyDecl, len(flowSpecFamilySet))
	for i, fam := range flowSpecFamilySet {
		decls[i] = sdk.FamilyDecl{
			Name: fam.String(),
			Mode: familyModeBoth,
			AFI:  uint16(fam.AFI),
			SAFI: uint8(fam.SAFI),
		}
	}
	return decls
}

// flowSpecFamilies returns the registry's own name for each family this plugin
// can decode. The plugin registration and the CLI help both read it.
func flowSpecFamilies() []string {
	names := make([]string, len(flowSpecFamilySet))
	for i, fam := range flowSpecFamilySet {
		names[i] = fam.String()
	}
	return names
}
