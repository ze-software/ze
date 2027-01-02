// Design: docs/labs/pppoe-interop.md -- packets at the MRU a subscriber negotiated.
// Related: product_check.go -- checkProduct, which ends each one-subscriber topology with this dial.
// Related: mtu.go -- the same boundary with the MTU written by vppctl instead of Ze.
package testvpppppoe

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	productMRU        = 1400
	productMRUDial    = 3
	productMRUCapture = "product-mru"
	productIPv4Header = 20
	// productEchoHeaders are the IPv4 and ICMP headers around a ping payload.
	productEchoHeaders = productIPv4Header + 8
)

// checkProductMRU dials with an MRU of 1400 and sends datagrams from the
// traffic host, through VPP, to the subscriber. Ze alone sets the MTU of the
// session: no vppctl command writes it here. The subscriber's own capture is
// the judge. VPP answers for each datagram, so nothing here waits for silence:
// the last ping comes back after every packet sent before it.
func checkProductMRU(ctx context.Context, check *interoplab.CheckContext, device, access, namespace string) error {
	lab := check.Lab
	if err := dialProductMRU(ctx, lab, device, "s3cr3t", productMRUDial, strconv.Itoa(productMRU)); err != nil {
		return err
	}
	if _, err := waitProductSessions(ctx, lab, access, 1); err != nil {
		return err
	}
	links, err := waitProductLinks(ctx, lab, 1)
	if err != nil {
		return err
	}
	if links[0].Address != peerAddress {
		return fmt.Errorf("the 1400-octet MRU dial holds %s, want the first pool address %s", links[0].Address, peerAddress)
	}
	if err := routeProductMRU(ctx, check, links[0].Name); err != nil {
		return err
	}
	if err := startProductMRUCapture(ctx, lab, links[0].Name); err != nil {
		return err
	}
	if err := sendProductMRU(ctx, lab); err != nil {
		return err
	}
	log, err := joinProductCapture(ctx, lab, clientPeer, "/tmp", productMRUCapture)
	if err != nil {
		return err
	}
	if err := productCaptureNoDrops(log); err != nil {
		return err
	}
	if err := productMRUPackets(log); err != nil {
		return err
	}
	if _, err := query(ctx, lab, clientPeer, "pkill", "-TERM", "-x", pppdCommand); err != nil {
		return err
	}
	if err := waitProductEmpty(ctx, lab, access, namespace); err != nil {
		return err
	}
	return productRoutesGone(ctx, lab, links)
}

// routeProductMRU opens both directions and proves that the traffic host has no
// path MTU for the subscriber. The earlier probes left it one of 1400, and with
// it Linux on that host would fragment or refuse the datagrams itself. The
// exception lives in the route, so the route is removed and added again.
func routeProductMRU(ctx context.Context, check *interoplab.CheckContext, device string) error {
	lab := check.Lab
	via, err := networkHost(check.Network.IPv4, 2)
	if err != nil {
		return err
	}
	traffic, err := networkHost(check.Network.IPv4, 4)
	if err != nil {
		return err
	}
	if _, err := query(ctx, lab, clientPeer, "ip", "route", "replace", traffic+"/32", "dev", device); err != nil {
		return err
	}
	if _, err := query(ctx, lab, trafficPeer, "ip", "route", "del", "10.20.0.0/24", "via", via); err != nil {
		return err
	}
	if _, err := query(ctx, lab, trafficPeer, "ip", "route", "add", "10.20.0.0/24", "via", via); err != nil {
		return err
	}
	// Ze sets the MTU before it opens the session to IPv4, so one small reply
	// also proves that the MTU is in place.
	if _, _, err := interoplab.Wait(ctx, productWait("traffic on the 1400-octet MRU session"), func(ctx context.Context) (string, error) {
		return query(ctx, lab, trafficPeer, pingCommand, "-n", "-c", "1", "-W", "3", peerAddress)
	}, func(string) bool { return true }); err != nil {
		return err
	}
	route, err := query(ctx, lab, trafficPeer, "ip", "-j", "route", "get", peerAddress)
	if err != nil {
		return err
	}
	return productNoPathMTU(route, via)
}

// productNoPathMTU refuses a route that is not the one through VPP, or that
// carries a learned path MTU.
func productNoPathMTU(route, via string) error {
	if !strings.Contains(route, `"`+via+`"`) {
		return fmt.Errorf("the traffic host does not reach the subscriber through VPP at %s: %s", via, route)
	}
	if strings.Contains(route, mtuToken) {
		return fmt.Errorf("the traffic host still holds a path MTU, so it would fragment in the place of VPP: %s", route)
	}
	return nil
}

// startProductMRUCapture captures the ICMP packets for the subscriber where
// they leave its PPP interface. A fragment has no ICMP header of its own unless
// it is the first, so the filter reads the protocol of the IPv4 header.
func startProductMRUCapture(ctx context.Context, lab interoplab.CheckerLab, device string) error {
	command := `cd /tmp; rm -f product-mru.done product-mru.log product-mru.pid; timeout -s INT 120 tcpdump --immediate-mode -l -t -n -v -c 64 -i "$1" "ip proto 1 and dst host $2" > product-mru.log 2>&1 & child=$!; echo "$child" > product-mru.pid; wait "$child"; status=$?; echo "$status" > product-mru.done`
	if err := lab.ExecDetached(ctx, clientPeer, []string{"sh", "-c", command, productMRUCapture, device, peerAddress}, nil); err != nil {
		return err
	}
	_, err := waitTextOn(ctx, lab, clientPeer, []string{readFileCommand, "/tmp/product-mru.log"}, "listening on "+device)
	return err
}

// sendProductMRU sends one datagram that fits and one that is an octet longer,
// both without Don't Fragment, then the same two sizes with it, the longer one
// first. That order matters: the refusal teaches the traffic host the path MTU,
// after which it would fragment by itself.
func sendProductMRU(ctx context.Context, lab interoplab.CheckerLab) error {
	fits := strconv.Itoa(productMRU - productEchoHeaders)
	over := strconv.Itoa(productMRU + 1 - productEchoHeaders)
	if _, err := query(ctx, lab, trafficPeer, pingCommand, "-n", "-c", "1", "-W", "3", "-M", "dont", "-s", fits, peerAddress); err != nil {
		return fmt.Errorf("a datagram of %d octets got no reply: %w", productMRU, err)
	}
	if _, err := query(ctx, lab, trafficPeer, pingCommand, "-n", "-c", "1", "-W", "3", "-M", "dont", "-s", over, peerAddress); err != nil {
		return fmt.Errorf("a datagram of %d octets without Don't Fragment got no reply, so VPP did not deliver it in fragments: %w", productMRU+1, err)
	}
	refused, err := lab.Exec(ctx, trafficPeer, []string{pingCommand, "-n", "-c", "1", "-W", "3", "-M", "do", "-s", over, peerAddress}, nil)
	if err == nil {
		return fmt.Errorf("VPP sent a packet of %d octets with Don't Fragment to a subscriber with an MRU of %d", productMRU+1, productMRU)
	}
	code, exited := interoplab.ExecExitCode(err)
	if !exited {
		return fmt.Errorf("the ping of %d octets with Don't Fragment did not run: %w", productMRU+1, err)
	}
	if code != 1 {
		return fmt.Errorf("the ping of %d octets with Don't Fragment ended with %d, want 1: %w", productMRU+1, code, err)
	}
	if !regexp.MustCompile(`\bmtu\s*=\s*1400\b`).MatchString(refused.Stdout + refused.Stderr) {
		return fmt.Errorf("VPP refused %d octets and named no MTU of %d: %s%s", productMRU+1, productMRU, refused.Stdout, refused.Stderr)
	}
	if _, err := query(ctx, lab, trafficPeer, pingCommand, "-n", "-c", "1", "-W", "3", "-M", "do", "-s", fits, peerAddress); err != nil {
		return fmt.Errorf("a packet of %d octets with Don't Fragment got no reply: %w", productMRU, err)
	}
	return nil
}

// productMRUPacket is one IPv4 packet in the text of tcpdump -v.
type productMRUPacket struct {
	identification, offset, length int
	flags                          string
}

var productMRUPacketRE = regexp.MustCompile(`\bid (\d+), offset (\d+), flags \[([^\]]*)\], proto ICMP \(1\), length (\d+)\)`)

func parseProductMRUPackets(log string) ([]productMRUPacket, error) {
	var packets []productMRUPacket
	for _, match := range productMRUPacketRE.FindAllStringSubmatch(log, -1) {
		var numbers [3]int
		for index, text := range []string{match[1], match[2], match[4]} {
			number, err := strconv.Atoi(text)
			if err != nil {
				return nil, fmt.Errorf("the capture has a malformed IPv4 header %q: %w", match[0], err)
			}
			numbers[index] = number
		}
		packets = append(packets, productMRUPacket{identification: numbers[0], offset: numbers[1], length: numbers[2], flags: match[3]})
	}
	return packets, nil
}

// productMRUPackets requires what the four pings of sendProductMRU owe the
// subscriber: 1400 octets whole, 1401 octets in fragments, no packet for the
// 1401 octets with Don't Fragment, and 1400 octets whole. It states no size for
// a fragment: VPP chooses where to cut, and the MRU is the limit.
func productMRUPackets(log string) error {
	packets, err := parseProductMRUPackets(log)
	if err != nil {
		return err
	}
	for _, packet := range packets {
		if packet.length > productMRU {
			return fmt.Errorf("an IP packet of %d octets reached a subscriber with an MRU of %d: %s", packet.length, productMRU, log)
		}
	}
	if len(packets) < 4 {
		return fmt.Errorf("the subscriber received %d packets, want one whole, two or more fragments and one whole: %s", len(packets), log)
	}
	last := len(packets) - 1
	if err := productMRUWhole(packets[0], "none"); err != nil {
		return fmt.Errorf("the datagram that fits: %w: %s", err, log)
	}
	if err := productMRUWhole(packets[last], "DF"); err != nil {
		return fmt.Errorf("the packet after the refused one: %w: %s", err, log)
	}
	if err := productMRUFragments(packets[1:last]); err != nil {
		return fmt.Errorf("the datagram of %d octets: %w: %s", productMRU+1, err, log)
	}
	return nil
}

func productMRUWhole(packet productMRUPacket, flags string) error {
	if packet.length != productMRU {
		return fmt.Errorf("arrived as %d octets, want %d", packet.length, productMRU)
	}
	if packet.offset != 0 {
		return fmt.Errorf("starts at octet %d, want 0", packet.offset)
	}
	if packet.flags != flags {
		return fmt.Errorf("has the flags %q, want %q", packet.flags, flags)
	}
	return nil
}

func productMRUFragments(fragments []productMRUPacket) error {
	if len(fragments) < 2 {
		return errors.New("arrived as one packet, want fragments")
	}
	next := 0
	for index, fragment := range fragments {
		if fragment.identification != fragments[0].identification {
			return fmt.Errorf("fragment %d has the Identification %d, want %d", index, fragment.identification, fragments[0].identification)
		}
		if fragment.offset != next {
			return fmt.Errorf("fragment %d starts at octet %d, want %d", index, fragment.offset, next)
		}
		flags := "+"
		if index == len(fragments)-1 {
			flags = "none"
		}
		if fragment.flags != flags {
			return fmt.Errorf("fragment %d has the flags %q, want %q", index, fragment.flags, flags)
		}
		next += fragment.length - productIPv4Header
	}
	if want := productMRU + 1 - productIPv4Header; next != want {
		return fmt.Errorf("its fragments hold %d octets, want %d", next, want)
	}
	return nil
}
