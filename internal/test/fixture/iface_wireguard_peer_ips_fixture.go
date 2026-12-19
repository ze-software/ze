// Design: docs/features/interfaces.md -- reads back the allowed-ips a WireGuard peer holds in the kernel
// Related: register_iface_wireguard_peer_ips.go -- the registration of this fixture

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	wireguardPeerIPsUsage = "iface/wireguard-peer-ips takes a device, a peer public key, then exact or has with prefixes, or empty"
	wireguardIPsExact     = "exact"
	wireguardIPsHas       = "has"
	wireguardIPsEmpty     = "empty"
)

// wireguardIPsWant is what one call asks of a peer's allowed-ips.
type wireguardIPsWant struct {
	mode     string
	prefixes []netip.Prefix
}

// wireguardPeerIPs runs `ze interface scan --managed --config` once, which
// reads each device back from the kernel, and judges the allowed-ips of the one
// peer with this public key on this device. A device or a peer the scan does not
// show fails every mode: absent is not empty.
func wireguardPeerIPs(ctx context.Context, args []string) error {
	if len(args) < 3 {
		return errors.New(wireguardPeerIPsUsage)
	}
	device, key := args[0], args[1]
	want, err := parseWireguardIPsWant(args[2], args[3:])
	if err != nil {
		return err
	}
	ze, err := uiZEBinary()
	if err != nil {
		return err
	}
	scan, err := exec.CommandContext(ctx, ze, "interface", "scan", "--managed", "--config").Output() //nolint:gosec // the ze this run built
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return fmt.Errorf("ze interface scan: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("ze interface scan: %w", err)
	}
	held, err := wireguardScanPeerIPs(string(scan), device, key)
	if err != nil {
		return fmt.Errorf("%w in the scan:\n%s", err, scan)
	}
	if err := want.judge(held); err != nil {
		return fmt.Errorf("peer %s on %s: %w", key, device, err)
	}
	var out textbuf.Buffer
	out.Str("OK: ").Str(device).Str(" peer ").Str(key).Str(" holds [")
	for _, prefix := range held {
		out.Byte(' ').Prefix(prefix)
	}
	return out.Str(" ]\n").StdOut()
}

func parseWireguardIPsWant(mode string, words []string) (wireguardIPsWant, error) {
	switch mode {
	case wireguardIPsExact, wireguardIPsHas:
		if len(words) == 0 {
			return wireguardIPsWant{}, fmt.Errorf("%s needs at least one prefix", mode)
		}
	case wireguardIPsEmpty:
		if len(words) != 0 {
			return wireguardIPsWant{}, fmt.Errorf("empty takes no prefix, got %q", words)
		}
	default:
		return wireguardIPsWant{}, fmt.Errorf("mode %q: %s", mode, wireguardPeerIPsUsage)
	}
	prefixes, err := parseWireguardPrefixes(words)
	if err != nil {
		return wireguardIPsWant{}, err
	}
	return wireguardIPsWant{mode: mode, prefixes: prefixes}, nil
}

// judge compares without regard to order: the kernel answers a peer's
// allowed-ips in its own.
func (w wireguardIPsWant) judge(held []netip.Prefix) error {
	for _, prefix := range w.prefixes {
		if !slices.Contains(held, prefix) {
			return fmt.Errorf("the kernel lacks %s, it holds %s", prefix, held)
		}
	}
	if w.mode == wireguardIPsHas {
		return nil
	}
	for _, prefix := range held {
		if !slices.Contains(w.prefixes, prefix) {
			return fmt.Errorf("the kernel holds %s beyond the wanted %s", prefix, w.prefixes)
		}
	}
	return nil
}

// wireguardScanPeerIPs answers the allowed-ips of one peer in the config text
// the scan prints. emitWireguardBlock writes a peer's key before its allowed-ips,
// and that leaf only when the peer holds one, so a peer without it holds none.
func wireguardScanPeerIPs(scan, device, key string) ([]netip.Prefix, error) {
	deviceBlock := "wireguard " + device
	keyLeaf := `public-key "` + key + `";`
	var (
		blocks []string
		held   []netip.Prefix
		isPeer bool
		found  bool
	)
	for line := range strings.Lines(scan) {
		line = strings.TrimSpace(line)
		if header, opens := strings.CutSuffix(line, " {"); opens {
			blocks = append(blocks, header)
			continue
		}
		if line == "}" {
			if len(blocks) == 0 {
				return nil, errors.New("a brace closes no block")
			}
			if wireguardInPeer(blocks, deviceBlock) {
				isPeer = false
			}
			blocks = blocks[:len(blocks)-1]
			continue
		}
		if !wireguardInPeer(blocks, deviceBlock) {
			continue
		}
		if line == keyLeaf {
			if found {
				return nil, fmt.Errorf("two peers of %s hold key %s", device, key)
			}
			found, isPeer = true, true
			continue
		}
		if !isPeer {
			continue
		}
		list, isList := strings.CutPrefix(line, "allowed-ips [")
		if !isList {
			continue
		}
		list, closed := strings.CutSuffix(list, "];")
		if !closed {
			return nil, fmt.Errorf("the allowed-ips list %q is not closed", line)
		}
		prefixes, err := parseWireguardPrefixes(strings.Fields(list))
		if err != nil {
			return nil, err
		}
		held = prefixes
	}
	if len(blocks) != 0 {
		return nil, fmt.Errorf("block %q is not closed", blocks[len(blocks)-1])
	}
	if !found {
		return nil, fmt.Errorf("no peer with key %s on %s", key, device)
	}
	return held, nil
}

// wireguardInPeer reports whether the innermost block is a peer of the device.
func wireguardInPeer(blocks []string, deviceBlock string) bool {
	if len(blocks) < 2 {
		return false
	}
	return strings.HasPrefix(blocks[len(blocks)-1], "peer ") && blocks[len(blocks)-2] == deviceBlock
}

func parseWireguardPrefixes(words []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(words))
	for _, word := range words {
		prefix, err := netip.ParsePrefix(word)
		if err != nil {
			return nil, fmt.Errorf("allowed-ips: %w", err)
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}
