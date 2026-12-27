// Design: docs/architecture/testing/ci-format.md -- compiled fixtures a .ci drives through `le test fixture`.
// Related: register_ipsec_ike_esn_offer.go -- the registration
// Related: tunnel_fixture_ipsec_corrupt_response.go -- sibling relay sharing listen and target helpers
// Related: test/ipsec/ike-proposal-esn-refused.ci -- the run that starts this relay
//
// The relay of test/ipsec/ike-proposal-esn-refused.ci. Two Ze daemons each name the
// relay's address (127.0.0.3) as their remote-address, so every IKE datagram between
// them crosses it. In inject mode, before forwarding an initiator IKE_SA_INIT request
// whose PayloadSA omits Transform Type 5 (ESN), the relay appends Transform Type 5
// (ESN ID 1) to Proposal 1 and re-encodes with CheckedWriteTo. In passthrough mode,
// every datagram is forwarded unchanged as the positive control.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/ike/wire"
)

const esnInjectID uint16 = 1

type esnRelay struct {
	passthrough bool

	mu        sync.Mutex
	saInits   int
	injected  int
	refused   int
	forwarded int
	stray     int
	failure   error
}

// tunnelIPsecIKEESNOffer runs the IKE_SA_INIT ESN-injection relay until ctx cancels or
// corruptLifetimeMax elapses. Arguments: $PORT2 [passthrough].
func tunnelIPsecIKEESNOffer(ctx context.Context, args []string) error {
	ikePort, passthrough, err := esnRelayArgs(args)
	if err != nil {
		return err
	}
	relay := &esnRelay{passthrough: passthrough}

	ikeConn, err := corruptRelayListen(ctx, ikePort)
	if err != nil {
		return err
	}
	defer ikeConn.Close() //nolint:errcheck // closing test relay socket at teardown
	nattConn, err := corruptRelayListen(ctx, ikePort+1)
	if err != nil {
		return err
	}
	defer nattConn.Close() //nolint:errcheck // closing test relay socket at teardown

	fmt.Println("RELAY: listening on", ikeConn.LocalAddr(), "and", nattConn.LocalAddr(), "passthrough", passthrough)

	deadline := time.Now().Add(corruptLifetimeMax)
	var workers sync.WaitGroup
	workers.Go(func() { relay.serve(ctx, deadline, ikeConn, ikePort, false) })
	workers.Go(func() { relay.serve(ctx, deadline, nattConn, ikePort+1, true) })
	workers.Wait()

	return relay.verdict()
}

func esnRelayArgs(args []string) (uint16, bool, error) {
	if len(args) == 0 {
		return 0, false, fmt.Errorf("ipsec/ike-esn-offer needs $PORT2 and optional %q", corruptPassthrough)
	}
	if len(args) > 2 {
		return 0, false, fmt.Errorf("ipsec/ike-esn-offer takes $PORT2 and optional %q, got %q", corruptPassthrough, args)
	}
	port, err := strconv.ParseUint(args[0], 10, 16)
	if err != nil {
		return 0, false, fmt.Errorf("ipsec/ike-esn-offer: IKE port %q: %w", args[0], err)
	}
	if port == 0 {
		return 0, false, fmt.Errorf("ipsec/ike-esn-offer: IKE port %q must be positive", args[0])
	}
	if port >= 65535 {
		return 0, false, fmt.Errorf("ipsec/ike-esn-offer: IKE port %q must be below 65535", args[0])
	}
	if len(args) == 1 {
		return uint16(port), false, nil
	}
	if args[1] != corruptPassthrough {
		return 0, false, fmt.Errorf("ipsec/ike-esn-offer: unknown mode %q, only %q is allowed", args[1], corruptPassthrough)
	}
	return uint16(port), true, nil
}

func (r *esnRelay) serve(ctx context.Context, deadline time.Time, conn *net.UDPConn, port uint16, natt bool) {
	datagram := make([]byte, corruptDatagramMax)
	encoded := make([]byte, corruptDatagramMax)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		if err := conn.SetReadDeadline(time.Now().Add(corruptReadSlice)); err != nil {
			r.fail(fmt.Errorf("relay port %d: set read deadline: %w", port, err))
			return
		}
		octets, source, err := conn.ReadFromUDPAddrPort(datagram)
		if err != nil {
			var timeout net.Error
			if errors.As(err, &timeout) && timeout.Timeout() {
				continue
			}
			r.fail(fmt.Errorf("relay port %d: read: %w", port, err))
			return
		}
		target, toInitiator, known := corruptRelayTarget(source.Addr())
		if !known {
			r.recordStray()
			continue
		}
		dest := netip.AddrPortFrom(target, port)
		out, err := r.processDatagram(datagram[:octets], encoded, toInitiator, natt)
		if err != nil {
			r.fail(err)
			return
		}
		if _, err := conn.WriteToUDPAddrPort(out, dest); err != nil {
			r.fail(fmt.Errorf("relay port %d: forward to %s: %w", port, dest, err))
			return
		}
		r.recordForwarded()
	}
}

func (r *esnRelay) processDatagram(datagram, scratch []byte, toInitiator, natt bool) ([]byte, error) {
	prefix := 0
	if natt {
		if len(datagram) < nonESPMarkerOctets {
			return datagram, nil
		}
		for _, b := range datagram[:nonESPMarkerOctets] {
			if b != 0 {
				return datagram, nil
			}
		}
		prefix = nonESPMarkerOctets
	}
	payload := datagram[prefix:]
	if len(payload) < ikeHeaderOctets {
		return datagram, nil
	}
	if payload[ikeExchangeOffset] != wire.ExchangeIKESAInit {
		return datagram, nil
	}
	var msg wire.Message
	if err := msg.ReadFrom(payload); err != nil {
		return nil, fmt.Errorf("decode IKE_SA_INIT: %w", err)
	}
	if toInitiator {
		if msg.Header.Flags&wire.FlagResponse != 0 && hasNotify(msg.Payloads, wire.NotifyNoProposalChosen) {
			if r.recordRefused() == 1 {
				fmt.Println("RELAY-REFUSED: forwarded NO_PROPOSAL_CHOSEN")
			}
		}
		return datagram, nil
	}
	if msg.Header.Flags&wire.FlagResponse != 0 {
		return datagram, nil
	}
	saInits := r.recordSAInit()
	if r.passthrough {
		if saInits == 1 {
			fmt.Println("RELAY-PASSTHROUGH: forwarded IKE_SA_INIT unchanged")
		}
		return datagram, nil
	}
	if !injectESNIntoFirstProposal(msg.Payloads) {
		return datagram, nil
	}
	n, err := msg.CheckedWriteTo(scratch[prefix:], 0)
	if err != nil {
		return nil, fmt.Errorf("encode IKE_SA_INIT with ESN: %w", err)
	}
	copy(scratch[:prefix], datagram[:prefix])
	if r.recordInjected() == 1 {
		fmt.Println("RELAY-INJECTED: added Transform Type 5 (ESN) to IKE_SA_INIT proposal 1")
	}
	return scratch[:prefix+n], nil
}

func injectESNIntoFirstProposal(payloads []wire.PayloadEntry) bool {
	for _, pe := range payloads {
		sa, ok := pe.Payload.(*wire.PayloadSA)
		if !ok {
			continue
		}
		if len(sa.Proposals) == 0 {
			continue
		}
		p := &sa.Proposals[0]
		for _, tr := range p.Transforms {
			if tr.Type == wire.TransformTypeESN {
				return true
			}
		}
		p.Transforms = append(p.Transforms, wire.Transform{Type: wire.TransformTypeESN, ID: esnInjectID})
		return true
	}
	return false
}

func hasNotify(payloads []wire.PayloadEntry, notifyType uint16) bool {
	for _, pe := range payloads {
		if n, ok := pe.Payload.(*wire.PayloadNotify); ok && n.NotifyMsgType == notifyType {
			return true
		}
	}
	return false
}

func (r *esnRelay) recordSAInit() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saInits++
	return r.saInits
}

func (r *esnRelay) recordInjected() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.injected++
	return r.injected
}

func (r *esnRelay) recordRefused() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refused++
	return r.refused
}

func (r *esnRelay) recordForwarded() {
	r.mu.Lock()
	r.forwarded++
	r.mu.Unlock()
}

func (r *esnRelay) recordStray() {
	r.mu.Lock()
	r.stray++
	r.mu.Unlock()
}

func (r *esnRelay) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure == nil {
		r.failure = err
	}
}

func (r *esnRelay) verdict() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Println("RELAY-SUMMARY: forwarded", r.forwarded, "datagrams, saw", r.saInits, "IKE_SA_INIT, injected", r.injected, "refused", r.refused, "stray", r.stray)
	if r.failure != nil {
		return r.failure
	}
	if r.saInits == 0 {
		return fmt.Errorf("relay forwarded %d datagrams and saw no IKE_SA_INIT request through %s", r.forwarded, corruptRelayAddr)
	}
	if !r.passthrough && r.refused == 0 {
		return fmt.Errorf("relay injected ESN in %d IKE_SA_INIT requests and never saw NO_PROPOSAL_CHOSEN back", r.injected)
	}
	return nil
}
