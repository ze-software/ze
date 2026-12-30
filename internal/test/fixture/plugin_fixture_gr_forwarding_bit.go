// Design: docs/guide/graceful-restart.md -- the Forwarding State bit of a Ze that restarted
// Related: register_gr_forwarding_bit.go -- the registration of plugin/gr-forwarding-bit
// Related: plugin_fixture_gr_restart_state_bit.go -- grBitRequestRestart, which ends the first run
// Related: storage_consumer_restart.go -- storageConsumerDaemonEnv, one daemon over a kept database
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Forwarding State bit
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the F bit
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The address families as "<AFI> <SAFI>", the way grForwardingFlags names them.
const (
	grFamilyIPv4 = "1 1"
	grFamilyIPv6 = "2 1"
)

// grNoWriterKeeps is what the log says of a family when no writer of the start keeps
// its routes in the kernel.
const grNoWriterKeeps = "no FIB writer that runs says that it keeps its routes over a restart"

// grForwardingCase is one router over one planned restart.
type grForwardingCase struct {
	name     string
	blocks   string   // the configuration beside bgp
	families []string // the families of the session, all under long-lived
	set      []string // the families whose bit is set after the restart
	why      string   // what the log of the second run says about a clear bit
}

var (
	grUnicast     = []string{"ipv4/unicast", "ipv6/unicast"}
	grUnicastKept = []string{grFamilyIPv4, grFamilyIPv6}
)

var grForwardingScenarios = map[string][]grForwardingCase{
	"writer": {
		{name: "fib kernel", blocks: "fib { kernel { } }", families: grUnicast, set: grUnicastKept},
		{name: "flush-on-stop", blocks: "fib { kernel { flush-on-stop true; } }", families: grUnicast, why: grNoWriterKeeps},
		{name: "a static route and no fib block", blocks: "static { table default { route 192.0.2.0/24 { blackhole { } } } }", families: grUnicast, set: grUnicastKept},
		{name: "BGP alone", families: grUnicast, why: grNoWriterKeeps},
	},
	"family": {
		{
			name: "FlowSpec and EVPN beside unicast", blocks: "fib { kernel { } }",
			families: []string{"ipv4/unicast", "ipv4/flow", "l2vpn/evpn"}, set: []string{grFamilyIPv4},
			why: "no FIB writer that runs says that it keeps routes of this address family",
		},
	},
}

// grForwardingBit runs the shipped daemon twice over one database for each case of
// the scenario its first argument names, with `request restart` in between. The
// first OPEN ever claims nothing. The second one has the Restart State bit, and the
// Forwarding State bit of the families the case says, the same in code 64 and in
// code 71.
func grForwardingBit(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gr-forwarding-bit <writer|family> <port>")
	}
	if _, err := strconv.ParseUint(args[1], 10, 16); err != nil {
		return fmt.Errorf("invalid port %q: %w", args[1], err)
	}
	cases, known := grForwardingScenarios[args[0]]
	if !known {
		return fmt.Errorf("unknown scenario %q: want writer or family", args[0])
	}
	for i := range cases {
		if err := cases[i].run(ctx, args[1]); err != nil {
			return fmt.Errorf("%s: %w", cases[i].name, err)
		}
		var verdict textbuf.Buffer
		verdict.Str("OK: ").Str(cases[i].name).Str(": the OPEN after request restart claims what the kernel kept\n")
		if _, err := os.Stderr.WriteString(verdict.String()); err != nil {
			return err
		}
	}
	return nil
}

func (c *grForwardingCase) run(ctx context.Context, port string) error {
	dir, err := os.MkdirTemp(".", "gr-forwarding-bit-")
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree
	if err := c.runOnce(ctx, dir, port, false); err != nil {
		return fmt.Errorf("the first start: %w", err)
	}
	if err := c.runOnce(ctx, dir, port, true); err != nil {
		return fmt.Errorf("the start after request restart: %w", err)
	}
	return nil
}

func (c *grForwardingCase) runOnce(ctx context.Context, dir, port string, restarted bool) error {
	name := "first.log"
	var set []string
	if restarted {
		name, set = "second.log", c.set
	}
	daemon, sshPort, err := storageConsumerDaemonEnv(ctx, dir, c.config(port), name, map[string]string{"ze.log.bgp.gr": "info"})
	if err != nil {
		return err
	}
	defer daemon.stop()
	neighbor := grBitNeighbor{address: roleIncomingSource, asn: 65001, families: len(c.families)}
	if err := grCheckForwardingOpen(ctx, neighbor, port, restarted, set); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	if !restarted {
		if err := grBitRequestRestart(ctx, daemon, sshPort); err != nil {
			return fmt.Errorf("%w\n%s", err, daemon.contents())
		}
		return nil
	}
	if !strings.Contains(daemon.contents(), c.why) {
		return fmt.Errorf("the log does not say why a bit is clear, want %q\n%s", c.why, daemon.contents())
	}
	return nil
}

func (c *grForwardingCase) config(port string) string {
	var config textbuf.Buffer
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	config.Str(c.blocks).Str("\nbgp { peer neighbor {\n")
	config.Str("connection { local { ip 127.0.0.1; port ").Str(port).Str("; } remote { ip ").Str(roleIncomingSource).Str("; connect false; } }\n")
	config.Str("session { asn { local 65000; remote 65001; } router-id 1.2.3.4;\nfamily {")
	for _, family := range c.families {
		config.Str(" ").Str(family).Str(" { prefix { maximum 10000; } }")
	}
	config.Str(" }\ncapability { graceful-restart { short-lived { restart-time 120; } long-lived { family {")
	for _, family := range c.families {
		config.Str(" ").Str(family).Str(" 3600;")
	}
	// It closes family, long-lived, graceful-restart, capability, session, peer
	// and bgp.
	return config.Str(" } } } } } } }\n").String()
}

// grCheckForwardingOpen connects as neighbor and judges the bits of the OPEN Ze
// answers with: code 64 and code 71 each name neighbor.families address families,
// and have the Forwarding State bit for those in set alone. It then drops the
// connection.
func grCheckForwardingOpen(ctx context.Context, neighbor grBitNeighbor, port string, restarted bool, set []string) error {
	conn, err := dialRoleOpenProbe(ctx, "127.0.0.1:"+port, neighbor.address)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // owned probe socket
	if err := roleIncomingOpen(conn, neighbor.asn, nil); err != nil {
		return fmt.Errorf("send the neighbor's OPEN: %w", err)
	}
	open, err := readBGPMessageOpen(conn)
	if err != nil {
		return err
	}
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		return fmt.Errorf("parse the capabilities of ze's OPEN: %w", err)
	}
	found := 0
	for _, offered := range caps {
		code := uint8(offered.Code())
		if code != 64 && code != 71 {
			continue
		}
		found++
		wire := make([]byte, offered.Len())
		offered.WriteTo(wire, 0)
		value, tuple := wire[2:], 7
		if code == 64 {
			if got := value[0]&0x80 != 0; got != restarted {
				return fmt.Errorf("the Restart State bit is %t, want %t", got, restarted)
			}
			value, tuple = value[2:], 4
		}
		listed, flagged := grForwardingFlags(value, tuple)
		if listed != neighbor.families {
			return fmt.Errorf("code %d names %d address families, want %d", code, listed, neighbor.families)
		}
		if !slices.Equal(flagged, set) {
			return fmt.Errorf("code %d has the Forwarding State bit for %q, want %q", code, flagged, set)
		}
	}
	if found != 2 {
		return fmt.Errorf("ze's OPEN carries %d of the capabilities 64 and 71, want both", found)
	}
	return nil
}

// grForwardingFlags counts the address-family tuples of value, and answers the
// families whose Forwarding State bit is set, in order.
func grForwardingFlags(value []byte, length int) (listed int, flagged []string) {
	for ; len(value) >= length; value = value[length:] {
		listed++
		if value[3]&0x80 != 0 {
			flagged = append(flagged, strconv.Itoa(int(value[0])<<8|int(value[1]))+" "+strconv.Itoa(int(value[2])))
		}
	}
	slices.Sort(flagged)
	return listed, flagged
}
