// Design: docs/architecture/testing/interop.md -- ExaBGP wire compatibility
// Related: exabgp_allowance.go -- the release occurrences a Ze case discharges

//go:build ze_bgp

package bgp

import (
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"time"
)

var (
	errExaBGPPartialFrame     = errors.New("incomplete BGP frame")
	errExaBGPOmissionObserved = errors.New("omission observation deadline reached")
)

// staleWireAllowance is reached only after all outstanding positive expectations
// have had their chance: two identical original occurrences can have different fates.
func staleWireAllowance(group []exabgpStep, actual exabgpStep) error {
	for _, step := range group {
		if step.matchesRelease(actual) {
			return fmt.Errorf("sequence %d: received the original release value; remove stale %s%s", step.sequence, ExaBGPAllowedWireOption, step.allowance.text)
		}
	}
	return nil
}

func (s exabgpStep) omitted() bool {
	return s.allowance != nil && s.allowance.alternate.kind == exabgpStepUnspecified
}

func (s exabgpStep) matchesRelease(actual exabgpStep) bool {
	return s.allowance != nil && overlapsWireAllowance(s.allowance.original, actual)
}

// observeWireOmissions reads until one fixed silence deadline after the last
// positive observation. KEEPALIVEs cannot renew it. Only a clean close after
// a matched NOTIFICATION is evidence that the peer intentionally ended the exchange.
func observeWireOmissions(wire *exabgpWire, group []exabgpStep, recorder *frameRecorder, closing bool) error {
	if !slices.ContainsFunc(group, exabgpStep.omitted) {
		return nil
	}
	start := time.Now()
	if !start.Before(wire.sessionEnd) {
		return fmt.Errorf("sequence %d: the session expired before omission observation could start", group[0].sequence)
	}
	// Proving silence takes a whole message interval. Charge that explicit wait
	// separately from time spent walking the ordinary script. The parent still
	// owns and enforces its deadline for the entire case.
	deadline := start.Add(wire.messageTimeout)
	observer := omissionReader{conn: wire.connection, until: deadline}
	if !closing && wire.holdTime > 0 {
		if err := wire.connection.SetWriteDeadline(deadline); err != nil {
			return err
		}
		observer.keepaliveInterval = wire.holdTime / 3
		observer.nextKeepalive = time.Now()
		observer.peerDeadline = time.Now().Add(wire.holdTime)
	}
	for {
		kind, body, err := readBGPWireMessage(&observer)
		if err != nil {
			if !errors.Is(err, errExaBGPPartialFrame) {
				if errors.Is(err, errExaBGPOmissionObserved) {
					wire.sessionEnd = wire.sessionEnd.Add(time.Since(start))
					return wire.connection.SetWriteDeadline(wire.sessionEnd)
				}
				if closing && errors.Is(err, io.EOF) {
					return nil
				}
			}
			return fmt.Errorf("sequence %d: cannot establish the declared omission: %w", group[0].sequence, err)
		}
		if !observer.peerDeadline.IsZero() {
			observer.peerDeadline = time.Now().Add(wire.holdTime)
		}
		if kind == bgpKeepalive {
			continue
		}
		actual := speakerMessage(kind, body)
		recorder.record(actual)
		if group[0].kind == exabgpStepRoute && kind == bgpUpdate {
			routes, err := exabgpLegacyRoutes(body)
			if err != nil {
				return err
			}
			if len(routes) == 0 {
				continue
			}
			for _, route := range routes {
				if err := recorder.rejectOrCapture(unexpectedOmissionRoute(group, route)); err != nil {
					return err
				}
			}
			continue
		}
		reason := staleWireAllowance(group, exabgpStep{kind: exabgpStepFrame, frame: actual})
		if reason == nil {
			if wire.unknownMessageSent && kind == bgpUpdate && exabgpEndOfRIB(body) {
				continue
			}
			reason = fmt.Errorf("sequence %d: unexpected message = %X while checking omissions", group[0].sequence, actual)
		}
		if err := recorder.rejectOrCapture(reason); err != nil {
			return err
		}
	}
}

func unexpectedOmissionRoute(group []exabgpStep, route string) error {
	if err := staleWireAllowance(group, exabgpStep{kind: exabgpStepRoute, route: route}); err != nil {
		return err
	}
	return fmt.Errorf("sequence %d: unexpected route %s while checking omissions", group[0].sequence, route)
}

// omissionReader services the negotiated keepalive and hold timers while io.ReadFull
// retains partial header/body bytes. Neither timer extends the observation window.
// Only the one session goroutine reads and writes this connection.
type omissionReader struct {
	conn              net.Conn
	until             time.Time
	keepaliveInterval time.Duration
	nextKeepalive     time.Time
	peerDeadline      time.Time
}

func (r *omissionReader) Read(dst []byte) (int, error) {
	for {
		now := time.Now()
		if !r.peerDeadline.IsZero() && !now.Before(r.peerDeadline) && !r.until.Before(r.peerDeadline) {
			return 0, errors.New("peer hold timer expired during omission observation")
		}
		if !now.Before(r.until) {
			return 0, errExaBGPOmissionObserved
		}
		if !r.nextKeepalive.IsZero() && !now.Before(r.nextKeepalive) {
			if _, err := r.conn.Write(speakerKeepalive()); err != nil {
				return 0, fmt.Errorf("keepalive during omission observation failed: %w", err)
			}
			r.nextKeepalive = now.Add(r.keepaliveInterval)
		}
		deadline := r.until
		if !r.nextKeepalive.IsZero() && r.nextKeepalive.Before(deadline) {
			deadline = r.nextKeepalive
		}
		if !r.peerDeadline.IsZero() && r.peerDeadline.Before(deadline) {
			deadline = r.peerDeadline
		}
		if err := r.conn.SetReadDeadline(deadline); err != nil {
			if errors.Is(err, io.ErrClosedPipe) {
				// A closed pipe rejects deadline changes for either end. Its
				// read distinguishes a clean peer EOF from a local shutdown.
				return r.conn.Read(dst)
			}
			return 0, err
		}
		n, err := r.conn.Read(dst)
		if n == 0 {
			if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
				continue
			}
		}
		return n, err
	}
}
