// Design: docs/architecture/testing/interop.md -- the second source of a prefix that a restarting neighbor also offers.
// Related: speaker_gr_marker.go -- the session and the frames that this source shares.
// Related: check_gr_helper_timers.go -- the checker that orders this source.
// Related: register_gr_helper_timers.go -- registers the personality.
package bgp

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
)

const grHelperSourceOracle = "gr-helper-source"

// The prefixes of both scenario directories. The restarting neighbor announces the
// first three, and leaves grHelperDropped out after its restart. The second source
// announces grHelperShared too, and grHelperFence alone.
var (
	grHelperKept    = netip.MustParsePrefix("10.88.1.0/24")
	grHelperDropped = netip.MustParsePrefix("10.88.2.0/24")
	grHelperShared  = netip.MustParsePrefix("10.88.3.0/24")
	grHelperFence   = netip.MustParsePrefix("10.88.9.0/24")
)

// grHelperSource has one session with Ze, and announces nothing until the checker asks.
// SIGUSR1 announces grHelperShared, and the next SIGUSR1 withdraws it. SIGUSR2 announces
// grHelperFence. It offers no graceful restart. NOT safe for concurrent use.
type grHelperSource struct {
	options   speakerOptions
	orders    <-chan os.Signal
	announced bool
}

// runGRHelperSource runs until its session or its lifetime ends, and both are errors. It
// alone registers the two signals.
func runGRHelperSource(options speakerOptions, _ io.Writer) error {
	orders := make(chan os.Signal, 4)
	signal.Notify(orders, syscall.SIGUSR1, syscall.SIGUSR2)
	defer signal.Stop(orders)
	source := &grHelperSource{options: options, orders: orders}
	return grMarkerOneSession(options, grHelperSourceOracle, source.session)
}

// session owns connection, and always answers why the session ended.
func (s *grHelperSource) session(ctx context.Context, connection net.Conn) (established bool, ended error) {
	local, err := netip.ParseAddrPort(connection.LocalAddr().String())
	if err != nil {
		return false, errors.Join(err, connection.Close())
	}
	speaker := grMarkerSpeaker{
		open: grMarkerPlainOpen,
		up: func() error {
			established = true
			_, err := connection.Write(speakerEOR())
			return err
		},
		turn: func() error {
			frame := s.nextOrder(local.Addr())
			if frame == nil {
				return nil
			}
			_, err := connection.Write(frame)
			return err
		},
		update: func([]byte) error { return nil },
	}
	ended = speaker.run(ctx, connection, s.options)
	return established, ended
}

// nextOrder answers the UPDATE that the next signal asks for, or nil when none arrived.
func (s *grHelperSource) nextOrder(nextHop netip.Addr) []byte {
	select {
	case order := <-s.orders:
		if order == syscall.SIGUSR2 {
			return grMarkerUpdate(nextHop, s.options.asn, grHelperFence)
		}
		s.announced = !s.announced
		if s.announced {
			return grMarkerUpdate(nextHop, s.options.asn, grHelperShared)
		}
		return grHelperWithdrawal(grHelperShared)
	default:
		return nil
	}
}

// grHelperWithdrawal withdraws one IPv4 prefix (RFC 4271 Section 4.3).
func grHelperWithdrawal(prefix netip.Prefix) []byte {
	address := prefix.Addr().AsSlice()[:(prefix.Bits()+7)/8]
	body := []byte{0, byte(1 + len(address)), byte(prefix.Bits())}
	body = append(body, address...)
	return speakerMessage(bgpUpdate, append(body, 0, 0))
}
