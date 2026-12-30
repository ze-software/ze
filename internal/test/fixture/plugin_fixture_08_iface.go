// Design: docs/architecture/iface/management.md -- interface tunnel restart and Linux ip helpers

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	registerPlugin08("plugin/iface-bridge-mac-match-apply", "iface-bridge-mac-match-apply", ifaceBridgeMACMatch08)
	registerPlugin08("plugin/iface-bridge-member-selector-apply", "iface-bridge-member-selector-apply", ifaceBridgeMember08)
	registerPlugin08("plugin/iface-ensure-rollback", "iface-ensure-rollback", ifaceEnsureRollback08)
	registerPlugin08("plugin/iface-learned-route-metric", "iface-learned-route-metric", ifaceLearnedRouteMetric08)
	registerPlugin08("plugin/iface-mac-match-address-apply", "iface-mac-match-address-apply", ifaceMACMatch08)
	registerPlugin08("plugin/iface-osname-alias-apply", "iface-osname-alias-apply", ifaceOSName08)
	registerPlugin08("plugin/iface-route-protocol-name", "iface-route-protocol-name", ifaceRouteProtocol08)
	registerPlugin08("plugin/iface-tunnel-kinds", "iface-tunnel-kinds-test", ifaceTunnelKinds08)
	Register("plugin/iface-tunnel-restart-boot", ifaceTunnelRestartBoot08)
	Register("plugin/iface-tunnel-restart-wait", ifaceTunnelRestartWait08)
	registerPlugin08("plugin/iface-tunnel-restart-check", "iface-tunnel-restart-check", ifaceTunnelRestartCheck08)
	registerPlugin08("plugin/iface-verbs", "iface-verbs", ifaceVerbs08)
	registerPlugin08("plugin/interface-errors-show", "interface-errors-show-test", interfaceErrors08)
}

func ipJSON08(ctx context.Context, args ...string) ([]map[string]any, error) {
	stdout, stderr, err := runCommand08(ctx, false, "ip", append([]string{"-j"}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("ip -j %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr))
	}
	var out []map[string]any
	if strings.TrimSpace(stdout) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func ipJSONOptional08(ctx context.Context, args ...string) []map[string]any {
	out, _ := ipJSON08(ctx, args...)
	return out
}

func addresses08(ctx context.Context, device string) []string {
	rows := ipJSONOptional08(ctx, "addr", "show", device)
	var found []string
	for _, row := range rows {
		infos, _ := row["addr_info"].([]any)
		for _, value := range infos {
			info, _ := value.(map[string]any)
			local, _ := info["local"].(string)
			if local != "" {
				found = append(found, fmt.Sprintf("%s/%.0f", local, number08(info["prefixlen"])))
			}
		}
	}
	return found
}

func containsString08(values []string, wanted string) bool {
	return slices.Contains(values, wanted)
}

func ifaceBridgeMACMatch08(ctx context.Context, p *sdk.Plugin) error {
	device, bridge, logical := "zebasel0", "zebabr0", "zebawan"
	mac, cidr := "02:00:00:00:be:33", "198.51.100.177/28"
	links := ipJSONOptional08(ctx, "link", "show", device)
	if len(links) == 0 {
		return fmt.Errorf("%s was not created: the apply never reached the selected device", device)
	}
	if links[0]["address"] != mac || links[0]["master"] != bridge {
		return fmt.Errorf("%s address/master=%v/%v, want %s/%s", device, links[0]["address"], links[0]["master"], mac, bridge)
	}
	bridges := ipJSONOptional08(ctx, "link", "show", bridge)
	if len(bridges) == 0 || bridges[0]["address"] != mac {
		return fmt.Errorf("%s was not created with MAC %s: %v", bridge, mac, bridges)
	}
	if found := addresses08(ctx, device); !containsString08(found, cidr) {
		return fmt.Errorf("%s carries %v, not %s", device, found, cidr)
	}
	if len(ipJSONOptional08(ctx, "link", "show", logical)) != 0 {
		return fmt.Errorf("a device named %s exists: the apply worked on the logical name", logical)
	}
	fmt.Fprintf(os.Stderr, "OK: mac/match selector applied %s to %s past the bridge wearing %s\n", cidr, device, mac)
	return nil
}

func ifaceBridgeMember08(ctx context.Context, p *sdk.Plugin) error {
	device, logical, bridge, cidr := "zebmsel0", "zebmwan", "zebmbr0", "198.51.100.145/28"
	if len(ipJSONOptional08(ctx, "link", "show", bridge)) == 0 {
		return fmt.Errorf("%s was not created", bridge)
	}
	links := ipJSONOptional08(ctx, "link", "show", device)
	if len(links) == 0 || links[0]["master"] != bridge {
		return fmt.Errorf("%s master=%v, want %s", device, func() any {
			if len(links) == 0 {
				return nil
			}
			return links[0]["master"]
		}(), bridge)
	}
	if len(ipJSONOptional08(ctx, "link", "show", logical)) != 0 {
		return fmt.Errorf("a device named %s exists", logical)
	}
	if found := addresses08(ctx, device); !containsString08(found, cidr) {
		return fmt.Errorf("%s carries %v, not %s", device, found, cidr)
	}
	fmt.Fprintf(os.Stderr, "OK: bridge %s holds %s, the device %s resolves to\n", bridge, device, logical)
	return nil
}

func status08(ctx context.Context, p *sdk.Plugin, command string) (string, string) {
	status, raw, err := command08(ctx, p, command)
	return status, string(raw) + fmt.Sprint(err)
}

// statusPollAttempts bounds every wait in this file at ten seconds, which is
// the netlink round trip an interface verb completes asynchronously plus a wide
// margin for a loaded VM. Every caller wants that same bound, so it is stated
// once here rather than repeated at each call.
const statusPollAttempts = 40

func pollStatus08(ctx context.Context, p *sdk.Plugin, command, wanted string) (string, string) {
	var status, message string
	Poll(ctx, statusPollAttempts, 250*time.Millisecond, func() bool {
		status, message = status08(ctx, p, command)
		return status == wanted
	})
	return status, message
}

// The two parents whose compound create must fail at the LEAF. Both are exactly
// maxIfaceNameLen (15) characters, so each is a legal interface name while
// "<name>.100" is not, which is what defers the failure until after the ensure
// chain has created the parent.
const (
	ensureParentKept   = "zeensrollback01"
	ensureParentRolled = "zeensrollback02"
)

// handleUnitAdd reaches nativeVLANResources.createDirect after the ensure
// chain. It validates the legal parent first, then the composed name, before
// looking up the link. A refusal of an argument alone cannot prove rollback.
func checkVLANRefusal08(parent, status, message string) error {
	if status != statusError {
		return fmt.Errorf("create unit 100 on %s: expected error from CreateVLAN, got %s %s", parent, status, message)
	}
	want := "iface: name " + strconv.Quote(parent+".100") + " length 19 not in [1, 15]"
	if message != want {
		return fmt.Errorf("create unit 100 on %s: expected the leaf refusal %q, got %q", parent, want, message)
	}
	return nil
}

func ifaceEnsureRollback08(ctx context.Context, p *sdk.Plugin) error {
	present := func(name, why string) error {
		status, message := pollStatus08(ctx, p, "show interface | limit name "+name+" | extensive", "done")
		if status != statusDone {
			return fmt.Errorf("%s: expected %s to exist: status=%s %s", why, name, status, message)
		}
		return nil
	}
	absent := func(name, why string) error {
		status, message := pollStatus08(ctx, p, "show interface | limit name "+name+" | extensive", statusError)
		if status != statusError {
			return fmt.Errorf("%s: expected %s absent: status=%s %s", why, name, status, message)
		}
		return nil
	}
	done := func(command string) error { _, err := requireDone08(ctx, p, command); return err }
	failsLate := func(parent string) error {
		status, message := status08(ctx, p, "create interface dummy name "+parent+" unit 100")
		return checkVLANRefusal08(parent, status, message)
	}
	defer func() {
		for _, name := range []string{"zeens0.100", "zeens0", ensureParentKept, ensureParentRolled} {
			_, _, _ = command08(context.Background(), p, "delete interface name "+name)
		}
	}()
	if err := absent("zeens0", "precondition"); err != nil {
		return err
	}
	if err := done("create interface dummy name zeens0 unit 100"); err != nil {
		return err
	}
	if err := present("zeens0", "A: ensure-exists must auto-create the parent"); err != nil {
		return err
	}
	if err := present("zeens0.100", "A: the leaf unit must be created too"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK A: zeens0 auto-created by the ensure chain and zeens0.100 created by the leaf")
	if err := absent(ensureParentKept, "precondition"); err != nil {
		return err
	}
	if err := done("create interface dummy name " + ensureParentKept); err != nil {
		return err
	}
	if err := present(ensureParentKept, "B: operator-created parent must exist first"); err != nil {
		return err
	}
	if err := failsLate(ensureParentKept); err != nil {
		return err
	}
	if err := present(ensureParentKept, "B: rollback deleted a pre-existing parent"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK B: the pre-existing parent survived a failed compound create")
	if err := absent(ensureParentRolled, "precondition"); err != nil {
		return err
	}
	if err := failsLate(ensureParentRolled); err != nil {
		return err
	}
	if err := absent(ensureParentRolled, "C: rollback did not delete the auto-created parent"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK C: the auto-created parent rolled back after the leaf failed")
	return nil
}

func interfacesEnvelope08(raw json.RawMessage) ([]map[string]any, error) {
	var env struct {
		Interfaces []map[string]any `json:"interfaces"`
	}
	if err := decode08(raw, &env); err != nil {
		return nil, err
	}
	if env.Interfaces == nil {
		return nil, fmt.Errorf("missing interfaces envelope in %.200s", raw)
	}
	return env.Interfaces, nil
}

func showRoutes08(ctx context.Context, p *sdk.Plugin, dest string) ([]map[string]any, error) {
	raw, err := requireDone08(ctx, p, "show route | limit prefix "+dest)
	if err != nil {
		return nil, err
	}
	obj, err := object08(raw)
	if err != nil {
		return nil, err
	}
	values, _ := obj["routes"].([]any)
	var rows []map[string]any
	for _, value := range values {
		row, _ := value.(map[string]any)
		if row["prefix"] == dest {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func ifaceLearnedRouteMetric08(ctx context.Context, p *sdk.Plugin) error {
	stdout, _, err := runCommand08(ctx, true, "ze", "schema", "show", "ze-iface-conf")
	if err != nil {
		return err
	}
	leaf := regexp.MustCompile(`(?s)leaf route-priority \{(?:[^{}]|\{[^{}]*\})*\}`).FindString(stdout)
	match := regexp.MustCompile(`default (\d+);`).FindStringSubmatch(leaf)
	if len(match) != 2 {
		return fmt.Errorf("route-priority declares no default: %s", leaf)
	}
	metric, _ := strconv.Atoi(match[1])
	if metric == 0 {
		return fmt.Errorf("ze installs learned routes at metric 0, the static metric")
	}
	dev := "zermetric0"
	defer runCommand08(context.Background(), false, "ip", "link", "del", dev) //nolint:errcheck // best-effort cleanup
	commands := [][]string{{ipObjectLink, argAdd, dev, argType, ipTypeDummy}, {ipObjectAddress, argAdd, "198.51.100.193/28", ipWordDev, dev}, {ipObjectLink, ipWordSet, dev, "up"}, {ipObjectRoute, "replace", "203.0.113.192/28", ipWordVia, "198.51.100.194", ipWordDev, dev, ipWordProto, busTagSourceStatic, ipWordMetric, "0"}, {ipObjectRoute, "replace", "203.0.113.192/28", ipWordVia, "198.51.100.195", ipWordDev, dev, ipWordProto, "253", ipWordMetric, strconv.Itoa(metric)}}
	for _, args := range commands {
		if _, _, err := runCommand08(ctx, true, "ip", args...); err != nil {
			return err
		}
	}
	rows, err := showRoutes08(ctx, p, "203.0.113.192/28")
	if err != nil {
		return err
	}
	var static, learned map[string]any
	for _, row := range rows {
		if number08(row["metric"]) == 0 {
			static = row
		}
		if number08(row["metric"]) == float64(metric) {
			learned = row
		}
	}
	if len(rows) != 2 {
		return fmt.Errorf("expected intact static route and two routes, got %v", rows)
	}
	if static == nil {
		return fmt.Errorf("no static route with metric 0: %v", rows)
	}
	if static["next-hop"] != "198.51.100.194" {
		return fmt.Errorf("wrong static route next-hop: %v", static)
	}
	if static["protocol"] != protocolStatic {
		return fmt.Errorf("wrong static route protocol: %v", static)
	}
	if learned == nil {
		return fmt.Errorf("no learned route with metric %d: %v", metric, rows)
	}
	if learned["next-hop"] != "198.51.100.195" {
		return fmt.Errorf("wrong learned route next-hop: %v", learned)
	}
	if learned["protocol"] != "ze-iface" {
		return fmt.Errorf("wrong learned route protocol: %v", learned)
	}
	chosen, _, err := runCommand08(ctx, true, "ip", "route", "get", "203.0.113.197")
	if err != nil || !strings.Contains(chosen, "via 198.51.100.194") {
		return fmt.Errorf("probe is not forwarded through static gateway: %s: %w", chosen, err)
	}
	fmt.Fprintf(os.Stderr, "OK: static route (metric 0) and learned route (metric %d) coexist, static forwards\n", metric)
	return nil
}

func ifaceMACMatch08(ctx context.Context, p *sdk.Plugin) error {
	device, logical, mac, cidr := "zemacsel0", "zemacwan", "02:00:00:00:be:11", "198.51.100.129/28"
	links := ipJSONOptional08(ctx, "link", "show", device)
	if len(links) == 0 || links[0]["address"] != mac {
		return fmt.Errorf("%s missing or carries wrong MAC: %v", device, links)
	}
	if found := addresses08(ctx, device); !containsString08(found, cidr) {
		return fmt.Errorf("%s carries %v, not %s", device, found, cidr)
	}
	if len(ipJSONOptional08(ctx, "link", "show", logical)) != 0 {
		return fmt.Errorf("logical device %s exists", logical)
	}
	fmt.Fprintf(os.Stderr, "OK: mac/match selector applied %s to %s (%s)\n", cidr, device, mac)
	return nil
}

func ifaceOSName08(ctx context.Context, p *sdk.Plugin) error {
	device, logical, cidr := "zeosnsel0", "zeosnwan", "198.51.100.113/28"
	links := ipJSONOptional08(ctx, "link", "show", device)
	if len(links) == 0 || number08(links[0]["mtu"]) != 1400 {
		return fmt.Errorf("%s absent or wrong MTU: %v", device, links)
	}
	flags, _ := links[0]["flags"].([]any)
	up := false
	for _, flag := range flags {
		if flag == "UP" {
			up = true
		}
	}
	if !up {
		return fmt.Errorf("%s is not admin-up: %v", device, flags)
	}
	if found := addresses08(ctx, device); !containsString08(found, cidr) {
		return fmt.Errorf("%s carries %v, not %s", device, found, cidr)
	}
	if len(ipJSONOptional08(ctx, "link", "show", logical)) != 0 {
		return fmt.Errorf("logical device %s exists", logical)
	}
	fmt.Fprintf(os.Stderr, "OK: os-name alias applied %s, mtu 1400 and admin-up to %s\n", cidr, device)
	return nil
}

func ifaceRouteProtocol08(ctx context.Context, p *sdk.Plugin) error {
	dev := "zertproto0"
	defer runCommand08(context.Background(), false, "ip", "link", "del", dev) //nolint:errcheck // best-effort cleanup
	commands := [][]string{{ipObjectLink, argAdd, dev, argType, ipTypeDummy}, {ipObjectAddress, argAdd, "198.51.100.161/28", ipWordDev, dev}, {ipObjectLink, ipWordSet, dev, "up"}, {ipObjectRoute, argAdd, "203.0.113.160/28", ipWordVia, addrTestNet2Nexthop, ipWordDev, dev, ipWordProto, "253", ipWordMetric, "7"}, {ipObjectRoute, argAdd, "203.0.113.176/28", ipWordVia, addrTestNet2Nexthop, ipWordDev, dev, ipWordProto, "boot", ipWordMetric, "7"}}
	for _, args := range commands {
		if _, _, err := runCommand08(ctx, true, "ip", args...); err != nil {
			return err
		}
	}
	rows, err := showRoutes08(ctx, p, "203.0.113.160/28")
	if err != nil || len(rows) == 0 {
		return fmt.Errorf("iface route missing: %v: %w", rows, err)
	}
	if rows[0]["protocol"] != "ze-iface" {
		return fmt.Errorf("wrong iface route protocol: %v", rows[0])
	}
	if rows[0]["interface"] != dev {
		return fmt.Errorf("wrong iface route interface: %v", rows[0])
	}
	if rows[0]["next-hop"] != addrTestNet2Nexthop {
		return fmt.Errorf("wrong iface route next-hop: %v", rows[0])
	}
	rows, err = showRoutes08(ctx, p, "203.0.113.176/28")
	if err != nil || len(rows) == 0 || rows[0]["protocol"] != "boot" {
		return fmt.Errorf("boot control route wrong: %v: %w", rows, err)
	}
	fmt.Fprintln(os.Stderr, "OK: show route names proto 253 ze-iface and proto 3 boot")
	return nil
}

func ifaceTunnelKinds08(ctx context.Context, p *sdk.Plugin) error {
	// The .ci peer expects its End-of-RIB, and this scenario reads only kernel
	// links: ended without the wait, Observe quiesces and stops ze while the
	// session is still opening (TestPluginObservers08WaitForTheScriptedPeer).
	if err := waitPeerEOR08(ctx, p); err != nil {
		return err
	}
	raw, err := requireDone08(ctx, p, "show interface")
	if err != nil {
		return err
	}
	rows, err := interfacesEnvelope08(raw)
	if err != nil || len(rows) == 0 {
		return fmt.Errorf("interface-all: expected non-empty list: %w", err)
	}
	present := make(map[string]bool)
	for _, row := range rows {
		if name, ok := row[fieldName].(string); ok {
			present[name] = true
		}
	}
	wanted := map[string]string{"tkgre": "gre", "tkgretap": "gretap", "tkip6gre": "ip6gre", "tkip6gretap": "ip6gretap", "tkipip": "ipip", "tksit": "sit", "tkip6tnl": "ip6tnl", "tkipip6": "ipip6", "tkvxlan": "vxlan"}
	var missing []string
	for name, kind := range wanted {
		if !present[name] {
			missing = append(missing, name+" ("+kind+")")
		}
	}
	slices.Sort(missing)
	if len(missing) != 0 {
		return fmt.Errorf("kernel built no link for %s", strings.Join(missing, ", "))
	}
	fmt.Fprintf(os.Stderr, "OK: all %d tunnel kinds created\n", len(wanted))
	return nil
}

const restartIndexFile08 = "restart-ifindex"

// Look up the kernel index in the observer's network namespace. The inherited
// /sys/class/net mount can show the guest's original namespace instead.
func tunnelIndex08() (string, error) {
	link, err := net.InterfaceByName("trs0")
	if err != nil {
		return "", fmt.Errorf("look up trs0 ifindex: %w", err)
	}
	return strconv.Itoa(link.Index), nil
}

func ifaceTunnelRestartWait08(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	var index string
	if Poll(ctx, 121, 100*time.Millisecond, func() bool {
		value, ok := readTrimmed08(restartIndexFile08)
		if ok && value != "" {
			index = value
			return true
		}
		return false
	}) {
		fmt.Printf("OK: tunnel restart pass 1 recorded ifindex %s\n", index)
		return nil
	}
	const message = "pass 1 recorded no ifindex in " + restartIndexFile08 + ", so pass 2 has nothing to compare against"
	fmt.Fprintln(os.Stderr, message)
	entries, _ := os.ReadDir(".")
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil {
			fmt.Fprintf(os.Stderr, "%s\t%d\n", entry.Name(), info.Size())
		}
	}
	return fmt.Errorf("%s", message)
}

func ifaceTunnelRestartBoot08(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	declaration := &sdk.Registration{}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	p, err := newObserver("iface-tunnel-restart-boot")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown
	result := make(chan error, 1)
	p.OnAllPluginsReady(func() error {
		index, err := tunnelIndex08()
		if err == nil {
			err = os.WriteFile(restartIndexFile08, []byte(index), 0o600)
		}
		if err == nil {
			fmt.Fprintf(os.Stderr, "OK: tunnel restart pass 1 created trs0 ifindex %s\n", index)
		}
		result <- err
		return nil
	})
	runErr := p.Run(ctx, declaration)
	select {
	case scenarioErr := <-result:
		if scenarioErr != nil {
			return scenarioErr
		}
		return runErr
	default:
		if ctx.Err() != nil {
			return nil
		}
		return runErr
	}
}

// zeConfigFileName puts the boot block in the case directory and the
// distinct restart block in daemon-2. Each plugin runs beside its config.
func firstTunnelIndex08() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if filepath.Base(dir) != "daemon-2" {
		return "", fmt.Errorf("expected restart observer in daemon-2, got %q", dir)
	}
	work, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return "", err
	}
	defer work.Close() //nolint:errcheck // read-only directory handle
	data, err := work.ReadFile(restartIndexFile08)
	if err != nil {
		return "", err
	}
	index, err := strconv.ParseUint(string(data), 10, 31)
	if err != nil {
		return "", fmt.Errorf("invalid first ifindex: %w", err)
	}
	if index == 0 {
		return "", fmt.Errorf("invalid first ifindex 0")
	}
	return string(data), nil
}

func ifaceTunnelRestartCheck08(ctx context.Context, p *sdk.Plugin) error {
	before, err := firstTunnelIndex08()
	if err != nil {
		return fmt.Errorf("first run ifindex unavailable: %w", err)
	}
	after, err := tunnelIndex08()
	if err != nil {
		return fmt.Errorf("second run: trs0 did not survive restart: %w", err)
	}
	if after != before {
		return fmt.Errorf("trs0 ifindex %s -> %s: apply replaced netdev", before, after)
	}
	raw, err := requireDone08(ctx, p, "show interface")
	if err != nil {
		return err
	}
	rows, err := interfacesEnvelope08(raw)
	if err != nil {
		return err
	}
	found := false
	for _, row := range rows {
		if row[fieldName] == "trs0" {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("trs0 is in kernel and absent from show interface")
	}
	fmt.Fprintf(os.Stderr, "OK: tunnel restart pass 2 kept trs0 same ifindex %s\n", after)
	return nil
}

func ifaceVerbs08(ctx context.Context, p *sdk.Plugin) error {
	name := "zetest0"
	defer command08(context.Background(), p, "delete interface name "+name) //nolint:errcheck // best-effort cleanup
	for _, command := range []string{"create interface dummy name zetest0", "create interface name zetest0 address 10.99.0.1/24"} {
		if _, err := requireDone08(ctx, p, command); err != nil {
			return err
		}
	}
	var info map[string]any
	if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
		raw, err := requireDone08(ctx, p, "show interface | limit name zetest0 | extensive")
		if err != nil {
			return false
		}
		rows, err := interfacesEnvelope08(raw)
		if err != nil {
			return false
		}
		if len(rows) != 1 {
			return false
		}
		info = rows[0]
		addresses, _ := info["addresses"].([]any)
		return len(addresses) != 0
	}) {
		return fmt.Errorf("show interface detail has no addresses: %v", info)
	}
	if info["type"] != ipTypeDummy {
		return fmt.Errorf("wrong interface detail: %v", info)
	}
	addresses, _ := info["addresses"].([]any)
	found := false
	for _, value := range addresses {
		row, _ := value.(map[string]any)
		if row["address"] == "10.99.0.1" && number08(row["prefix-length"]) == 24 {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("addresses missing 10.99.0.1/24: %v", addresses)
	}
	fmt.Fprintln(os.Stderr, "OK: zetest0 dummy addr=10.99.0.1/24 confirmed via show interface detail")
	for _, command := range []string{"delete interface name zetest0 address 10.99.0.1/24", "delete interface name zetest0"} {
		if _, err := requireDone08(ctx, p, command); err != nil {
			return err
		}
	}
	status, _ := pollStatus08(ctx, p, "show interface | limit name zetest0 | extensive", statusError)
	if status != statusError {
		return fmt.Errorf("delete: zetest0 still present")
	}
	fmt.Fprintln(os.Stderr, "OK: zetest0 removed; show interface detail reports error")
	return nil
}

func interfaceErrors08(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR08(ctx, p); err != nil {
		return err
	}
	raw, err := requireDone08(ctx, p, "show interface | extensive")
	if err != nil {
		return err
	}
	all, err := interfacesEnvelope08(raw)
	if err != nil || len(all) == 0 {
		return fmt.Errorf("interface-all empty: %w", err)
	}
	counters := []string{"rx-errors", "rx-dropped", "tx-errors", "tx-dropped"}
	expected := make(map[string][4]int)
	var clean []string
	withStats := 0
	for _, row := range all {
		stats, ok := row["stats"].(map[string]any)
		if !ok {
			continue
		}
		withStats++
		values := [4]int{}
		nonzero := false
		for i, key := range counters {
			values[i] = int(number08(stats[key]))
			nonzero = nonzero || values[i] != 0
		}
		name, _ := row[fieldName].(string)
		if nonzero {
			expected[name] = values
		} else {
			clean = append(clean, name)
		}
	}
	if withStats == 0 || len(clean) == 0 {
		return fmt.Errorf("interface-all cannot discriminate filter: withStats=%d clean=%v", withStats, clean)
	}
	raw, err = requireDone08(ctx, p, "show interface | errors")
	if err != nil {
		return err
	}
	obj, err := object08(raw)
	if err != nil {
		return err
	}
	values, ok := obj["interfaces"].([]any)
	if !ok {
		return fmt.Errorf("interface-errors missing interfaces list: %v", obj)
	}
	got := make(map[string][4]int)
	for _, value := range values {
		row, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("malformed row %v", value)
		}
		name, ok := row[fieldName].(string)
		if !ok {
			return fmt.Errorf("row missing name: %v", row)
		}
		nums := [4]int{}
		for i, key := range counters {
			if _, ok := row[key]; !ok {
				return fmt.Errorf("row %s missing %s", name, key)
			}
			nums[i] = int(number08(row[key]))
		}
		got[name] = nums
	}
	if !maps.Equal(got, expected) {
		return fmt.Errorf("interface-errors reported %v, expected %v; clean=%v", got, expected, clean)
	}
	var out textbuf.Buffer
	out.Str("OK: show interface | errors matches ").Int(int64(len(expected))).
		Str(" error link(s); ").Int(int64(len(clean))).Str(" clean link(s) excluded\n").StdErr() //nolint:errcheck // fixture diagnostics
	return nil
}
