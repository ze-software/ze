// Design: docs/research/vpp-deployment-reference.md -- Linux Control Plane pair readback
// Related: lcp_query.go -- the targeted read of one pair, and the stream both reads open
// Related: mplsinput.go -- ReplaceMPLSInput, which leaves these interfaces to VPP

package ifacevpp

import (
	"context"
	"errors"
	"fmt"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"
)

// lcpHostTAPs reads the host TAP of every LCP pair VPP holds. It answers none
// for a VPP without the linux-cp plugin, which holds no pair. It asks VPP and
// not Ze's `vpp { lcp }`, because the two can differ on a VPP Ze did not start:
// the leaf defaults to on where the plugin is not loaded, and pairs an operator
// or an earlier Ze made stay when it is off.
func (b *vppBackendImpl) lcpHostTAPs() ([]interface_types.InterfaceIndex, error) {
	if err := b.ch.CheckCompatiblity(&lcp.LcpItfPairGetV2{}, &lcp.LcpItfPairDetails{}); err != nil {
		if _, unknown := errors.AsType[*api.CompatibilityError](err); unknown {
			return nil, nil
		}
		return nil, fmt.Errorf("ifacevpp: check VPP for LCP pairs: %w", err)
	}
	var taps []interface_types.InterfaceIndex
	err := b.readLCP(context.Background(), func(ctx context.Context, open lcpStreamOpener) (err error) {
		taps, err = readLCPHostTAPs(ctx, open)
		return err
	})
	return taps, err
}

func readLCPHostTAPs(ctx context.Context, open lcpStreamOpener) (
	taps []interface_types.InterfaceIndex, err error) {
	stream, err := open(ctx)
	if err != nil {
		return nil, err
	}
	if stream == nil {
		return nil, errors.New("ifacevpp: LCP pair dump returned no stream")
	}
	defer func() {
		if err = errors.Join(err, stream.Close()); err != nil {
			taps = nil
		}
	}()
	request := &lcp.LcpItfPairGetV2{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	if err := stream.SendMsg(request); err != nil {
		return nil, fmt.Errorf("ifacevpp: send LCP pair dump: %w", err)
	}
	for {
		message, err := stream.RecvMsg()
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: receive LCP pair dump: %w", err)
		}
		var retval int32
		var cursor uint32
		switch reply := message.(type) {
		case *lcp.LcpItfPairDetails:
			taps = append(taps, reply.HostSwIfIndex)
			continue
		case *lcp.LcpItfPairGetReply:
			// VPP v26.06 ends a version 2 dump of every pair with the version 1
			// reply (vl_api_lcp_itf_pair_get_v2_t_handler).
			retval, cursor = reply.Retval, reply.Cursor
		case *lcp.LcpItfPairGetV2Reply:
			retval, cursor = reply.Retval, reply.Cursor
		default: // The VPP message set is open; an unexpected reply cannot end the dump.
			return nil, fmt.Errorf("ifacevpp: unexpected LCP pair dump reply %T", message)
		}
		err = api.RetvalToVPPApiError(retval)
		if err == nil {
			return taps, nil
		}
		// VPP pauses a long dump and says where to resume it.
		if !errors.Is(err, api.EAGAIN) {
			return nil, fmt.Errorf("ifacevpp: LCP pair dump: %w", err)
		}
		request = &lcp.LcpItfPairGetV2{Cursor: cursor, SwIfIndex: ^interface_types.InterfaceIndex(0)}
		if err := stream.SendMsg(request); err != nil {
			return nil, fmt.Errorf("ifacevpp: resume LCP pair dump: %w", err)
		}
	}
}
