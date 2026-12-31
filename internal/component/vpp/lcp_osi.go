// Design: docs/research/vpp-deployment-reference.md -- enable VPP linux-cp OSI passthrough for IS-IS/ES-IS
// Related: startupconf.go -- loads osi_plugin.so when vpp.lcp.enabled is true
// Related: third_party/vpp-linux-cp/src/lcp.c -- lcp_osi_proto_enable registers osi_register_input_protocol

package vpp

import (
	"context"
	"errors"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	osiProtoESIS uint8 = 0x82
	osiProtoISIS uint8 = 0x83
)

var lcpOSIProtocols = [2]uint8{osiProtoISIS, osiProtoESIS}

// EnableLCPOSIProtocols registers ISO/IS-IS (0x83) and ES-IS (0x82) input
// passthrough with VPP linux-cp so IEEE 802.3 OSI PDUs are punted to LCP TAP
// interfaces. When the connected VPP does not advertise LcpOsiProtoEnable (such
// as a minimal test stub without linux_cp_plugin.so), CompatibilityError is
// treated as unsupported and skipped cleanly.
func EnableLCPOSIProtocols(ctx context.Context, connector *Connector, generation uint64) (failure error) {
	if ctx == nil {
		return errors.New("a VPP OSI registration requires a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if connector == nil {
		return errors.New("a VPP OSI registration requires the original VPP connector")
	}
	if generation == 0 {
		return errors.New("a VPP OSI registration requires a connected generation")
	}
	current, err := connector.ConnectionGeneration()
	if err != nil {
		return err
	}
	if current != generation {
		return errVppGenerationChanged
	}

	ch, err := connector.NewChannel()
	if err != nil {
		return err
	}
	defer func() {
		ch.Close()
		failure = errors.Join(failure, ctx.Err())
		gen, gerr := connector.ConnectionGeneration()
		if gerr != nil {
			failure = errors.Join(failure, gerr)
			return
		}
		if gen != generation {
			failure = errors.Join(failure, errVppGenerationChanged)
		}
	}()

	compatErr := ch.CheckCompatiblity(&lcp.LcpOsiProtoEnable{}, &lcp.LcpOsiProtoEnableReply{})
	if _, incompatible := errors.AsType[*api.CompatibilityError](compatErr); incompatible {
		return nil
	}
	if compatErr != nil {
		return compatErr
	}

	for _, proto := range lcpOSIProtocols {
		if err := enableSingleOSIProto(ch, proto); err != nil {
			return err
		}
	}
	return nil
}

func enableSingleOSIProto(ch api.Channel, proto uint8) error {
	req := &lcp.LcpOsiProtoEnable{OsiProto: proto}
	reply := &lcp.LcpOsiProtoEnableReply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		var problem textbuf.Buffer
		problem.Str("VPP lcp_osi_proto_enable failed for OSI protocol 0x").Str(textbuf.StringHex([]byte{proto}))
		return opererr.Wrap(err,
			problem.String(),
			"Check that osi_plugin.so and linux_cp_plugin.so loaded in VPP.",
			"ze doctor")
	}
	if reply.Retval != 0 {
		var problem textbuf.Buffer
		problem.Str("VPP refused lcp_osi_proto_enable for OSI protocol 0x").Str(textbuf.StringHex([]byte{proto})).
			Str(" (retval ").Int(int64(reply.Retval)).Byte(')')
		return opererr.New(
			problem.String(),
			"VPP's linux-cp OSI passthrough requires osi_plugin.so to be loaded and enabled.",
			"ze doctor")
	}
	return nil
}
