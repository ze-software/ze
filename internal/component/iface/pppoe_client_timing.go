// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- LCP, IPv6CP, keepalive and reconnect timing
// Related: pppoe_client.go -- run applies the reconnect bounds
// Related: config.go -- parsePPPoEClientEntry reads the timing leaves

package iface

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The bounds of the pppoe-client LCP, IPv6CP, keepalive and reconnect leaves. They repeat
// the YANG ranges on purpose: Validate is the second check of the pair, so a
// caller that builds a PPPoEClientTiming without the config still cannot pass
// a zero interval to a ticker or a zero delay to the redial loop.
const (
	pppoeTimingSecondsMax     = 3600
	pppoeKeepaliveFailuresMax = 255
	pppoeLCPRestartTimerMin   = 100 * time.Millisecond
	pppoeLCPRestartTimerMax   = 60 * time.Second
	pppoeLCPMaxConfigureMax   = 255
)

// PPPoEClientTiming holds the timers of one PPPoE client that a reload
// changes without restarting the session: LCP and IPv6CP negotiation, dead-peer detection
// by LCP Echo-Request and the redial hold-off. Its zero value is invalid;
// Validate refuses it.
type PPPoEClientTiming struct {
	// LCPRestartTimer is the wait after each LCP Configure-Request.
	LCPRestartTimer time.Duration
	// LCPMaxConfigure counts requests sent without a valid negotiation reply.
	LCPMaxConfigure int
	// LCPMaxFailure counts consecutive Naks sent without a Configure-Ack.
	LCPMaxFailure int
	// IPv6CPRestartTimer is the wait after each IPv6CP Configure-Request.
	IPv6CPRestartTimer time.Duration
	// KeepaliveInterval is the time between two LCP Echo-Requests.
	KeepaliveInterval time.Duration
	// KeepaliveFailures is the count of unanswered Echo-Requests in a row
	// that ends the session: the session ends one interval after the Nth one.
	KeepaliveFailures int
	// ReconnectDelayMin is the wait before the first redial after a failure.
	ReconnectDelayMin time.Duration
	// ReconnectDelayMax caps the doubling wait. It is never below ReconnectDelayMin.
	ReconnectDelayMax time.Duration
}

// Validate refuses a timing outside the ranges the YANG leaves declare, and a
// delay-max below delay-min.
func (t PPPoEClientTiming) Validate() error {
	if err := timingSeconds("keepalive interval", t.KeepaliveInterval); err != nil {
		return err
	}
	if t.KeepaliveFailures < 1 {
		return fmt.Errorf("keepalive failures %d is outside 1..%d\n  set keepalive failures to a value in that range",
			t.KeepaliveFailures, pppoeKeepaliveFailuresMax)
	}
	if t.KeepaliveFailures > pppoeKeepaliveFailuresMax {
		return fmt.Errorf("keepalive failures %d is outside 1..%d\n  set keepalive failures to a value in that range",
			t.KeepaliveFailures, pppoeKeepaliveFailuresMax)
	}
	if err := timingSeconds("reconnect delay-min", t.ReconnectDelayMin); err != nil {
		return err
	}
	if err := timingSeconds("reconnect delay-max", t.ReconnectDelayMax); err != nil {
		return err
	}
	if t.ReconnectDelayMax < t.ReconnectDelayMin {
		minSeconds := int(t.ReconnectDelayMin / time.Second)
		return fmt.Errorf("reconnect delay-max %d is below reconnect delay-min %d: "+
			"the redial wait starts at delay-min and can never be capped below it\n"+
			"  set reconnect delay-max to %d or more, or lower reconnect delay-min",
			int(t.ReconnectDelayMax/time.Second), minSeconds, minSeconds)
	}
	if t.LCPRestartTimer < pppoeLCPRestartTimerMin {
		return fmt.Errorf("lcp restart-timer %s is outside 100..60000 milliseconds\n  set lcp restart-timer to a value in that range", t.LCPRestartTimer)
	}
	if t.LCPRestartTimer > pppoeLCPRestartTimerMax {
		return fmt.Errorf("lcp restart-timer %s is outside 100..60000 milliseconds\n  set lcp restart-timer to a value in that range", t.LCPRestartTimer)
	}
	if t.LCPRestartTimer%time.Millisecond != 0 {
		return fmt.Errorf("lcp restart-timer %s is not a whole number of milliseconds\n  set lcp restart-timer to a whole number in 100..60000", t.LCPRestartTimer)
	}
	if t.LCPMaxConfigure < 1 {
		return fmt.Errorf("lcp max-configure %d is outside 1..255\n  set lcp max-configure to a value in that range", t.LCPMaxConfigure)
	}
	if t.LCPMaxConfigure > pppoeLCPMaxConfigureMax {
		return fmt.Errorf("lcp max-configure %d is outside 1..255\n  set lcp max-configure to a value in that range", t.LCPMaxConfigure)
	}
	if t.LCPMaxFailure < 1 {
		return invalidLCPMaxFailure(t.LCPMaxFailure, "lcp { max-failure 5; }")
	}
	if t.LCPMaxFailure > 255 {
		return invalidLCPMaxFailure(t.LCPMaxFailure, "lcp { max-failure 5; }")
	}
	if t.IPv6CPRestartTimer < 100*time.Millisecond {
		return invalidIPv6CPRestartTimer(t.IPv6CPRestartTimer)
	}
	if t.IPv6CPRestartTimer > 60*time.Second {
		return invalidIPv6CPRestartTimer(t.IPv6CPRestartTimer)
	}
	if t.IPv6CPRestartTimer%time.Millisecond != 0 {
		return invalidIPv6CPRestartTimer(t.IPv6CPRestartTimer)
	}
	return nil
}

// invalidLCPMaxFailure names the bound and a valid replacement statement.
func invalidLCPMaxFailure(maximum int, fix string) error {
	return opererr.New(fmt.Sprintf("lcp max-failure %d is outside 1..255", maximum),
		"LCP needs a positive limit on consecutive Configure-Naks",
		fix)
}

// parseLCPMaxFailure reads the string-valued leaf the schema populated. Its
// refusal is an operator error before the numeric value enters a snapshot.
// RFC 1661 Section 4.6: "Max-Failure MUST be configurable, but SHOULD default
// to five (5) transmissions."
func parseLCPMaxFailure(value any, name string) (int, error) {
	fix := fmt.Sprintf("set interface pppoe-client %s lcp max-failure 5", name)
	text, ok := value.(string)
	if !ok {
		return 0, opererr.New("lcp max-failure has no integer value",
			"LCP cannot bound consecutive Configure-Naks without a limit in 1..255",
			fix)
	}
	maximum, err := strconv.Atoi(text)
	if err != nil {
		return 0, opererr.Wrap(err, fmt.Sprintf("lcp max-failure %q is not an integer", text),
			"LCP requires a limit in 1..255",
			fix)
	}
	if maximum < 1 {
		return 0, invalidLCPMaxFailure(maximum, fix)
	}
	if maximum > 255 {
		return 0, invalidLCPMaxFailure(maximum, fix)
	}
	return maximum, nil
}

// invalidIPv6CPRestartTimer names the refused timer and its schema range.
func invalidIPv6CPRestartTimer(interval time.Duration) error {
	return opererr.New(fmt.Sprintf("ipv6cp restart-timer %s is outside whole milliseconds in 100..60000", interval),
		"IPv6CP cannot use this retransmission interval",
		"set interface pppoe-client <name> ipv6cp restart-timer <100..60000>")
}

// timingSeconds refuses a duration outside 1..3600 seconds for the named leaf.
func timingSeconds(leaf string, d time.Duration) error {
	if d < time.Second {
		return fmt.Errorf("%s %s is outside 1..%d seconds\n  set %s to a value in that range",
			leaf, d, pppoeTimingSecondsMax, leaf)
	}
	if d > pppoeTimingSecondsMax*time.Second {
		return fmt.Errorf("%s %s is outside 1..%d seconds\n  set %s to a value in that range",
			leaf, d, pppoeTimingSecondsMax, leaf)
	}
	return nil
}

// reconnectDelay answers the wait before redial number attempt: delay-min for
// the first, doubled for each further attempt, capped at delay-max. A timing
// that Validate refuses gets no delay, because a zero delay would redial in a
// tight loop.
func (t PPPoEClientTiming) reconnectDelay(attempt int) (time.Duration, error) {
	if err := t.Validate(); err != nil {
		return 0, err
	}
	delay := t.ReconnectDelayMin
	// Bound: delay starts at one second or more and doubles toward a cap of
	// at most 3600 seconds, so the loop ends within twelve doublings whatever
	// attempt holds.
	for step := 1; step < attempt; step++ {
		if delay >= t.ReconnectDelayMax {
			break
		}
		delay *= 2
	}
	return min(delay, t.ReconnectDelayMax), nil
}

// pppoeClientSchemaPath names the pppoe-client list whose LCP, IPv6CP, keepalive and
// reconnect containers declare the timing defaults.
const pppoeClientSchemaPath = "interface/pppoe-client"

// pppoeClientSchema holds the LCP, IPv6CP, keepalive and reconnect containers of the YANG
// schema, so the parse applies their defaults before it reads the leaves.
// The defaults live in the schema and nowhere else: an entry that names no
// keepalive interval runs at 10 seconds because ze-iface-conf.yang says
// `default 10`, not because a Go constant repeats it.
type pppoeClientSchema struct {
	lcp       *config.ContainerNode
	ipv6cp    *config.ContainerNode
	keepalive *config.ContainerNode
	reconnect *config.ContainerNode
}

// loadPPPoEClientSchema resolves the four containers once for one parse. A parse
// that cannot read the schema cannot know the defaults it owes, so every
// failure is reported.
func loadPPPoEClientSchema() (pppoeClientSchema, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return pppoeClientSchema{}, fmt.Errorf("pppoe-client: load schema: %w", err)
	}
	keepalive, err := pppoeClientContainer(schema, "keepalive")
	if err != nil {
		return pppoeClientSchema{}, err
	}
	reconnect, err := pppoeClientContainer(schema, "reconnect")
	if err != nil {
		return pppoeClientSchema{}, err
	}
	lcp, err := pppoeClientContainer(schema, "lcp")
	if err != nil {
		return pppoeClientSchema{}, err
	}
	ipv6cp, err := pppoeClientContainer(schema, "ipv6cp")
	if err != nil {
		return pppoeClientSchema{}, err
	}
	return pppoeClientSchema{lcp: lcp, ipv6cp: ipv6cp, keepalive: keepalive, reconnect: reconnect}, nil
}

// pppoeClientContainer resolves one container under the pppoe-client list.
// The list carries ze:os "linux", so a schema built for another OS prunes it
// and Lookup cannot reach it. The defaults are the module's, not the host's,
// so it reads them through LookupDeclared, which also reaches a pruned node:
// the parse answers the same defaults on every host. The config parser still
// refuses a pppoe-client block on a host other than Linux.
func pppoeClientContainer(schema *config.Schema, name string) (*config.ContainerNode, error) {
	path := pppoeClientSchemaPath + "/" + name
	node, err := schema.LookupDeclared(path)
	if err != nil {
		return nil, fmt.Errorf("pppoe-client: resolve %s: %w", path, err)
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, fmt.Errorf("pppoe-client: %s is %T, want a container", path, node)
	}
	return container, nil
}

var errPPPoEClientSchemaUnresolved = errors.New("pppoe-client: the LCP, IPv6CP, keepalive and reconnect schema was never resolved")

// containerWithDefaults answers the named container of entry with its YANG
// defaults applied. An absent container is created, because the defaults are
// owed whether or not the operator wrote the block.
func containerWithDefaults(entry map[string]any, name string, node *config.ContainerNode) (map[string]any, error) {
	if node == nil {
		return nil, errPPPoEClientSchemaUnresolved
	}
	raw, present := entry[name]
	container, ok := raw.(map[string]any)
	if present && !ok && raw != nil {
		return nil, fmt.Errorf("%s must be a block, got %T\n  write %s { ... }", name, raw, name)
	}
	if container == nil {
		container = map[string]any{}
		entry[name] = container
	}
	config.ApplyDefaults(container, node)
	return container, nil
}

// timingLeaf reads one numeric timing leaf that the schema defaults filled.
// An absent value means the schema declares no default, which is a Ze defect
// rather than an operator choice, so it is refused rather than read as zero.
func timingLeaf(container map[string]any, block, leaf string, minimum, limit int) (int, error) {
	raw, ok := container[leaf].(string)
	if !ok {
		return 0, fmt.Errorf("%s %s has no value and its YANG default is missing", block, leaf)
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s %s %q is not a number\n  set %s %s to a value in %d..%d", block, leaf, raw, block, leaf, minimum, limit)
	}
	if value < minimum {
		return 0, fmt.Errorf("%s %s %d is outside %d..%d\n  set %s %s to a value in that range", block, leaf, value, minimum, limit, block, leaf)
	}
	if value > limit {
		return 0, fmt.Errorf("%s %s %d is outside %d..%d\n  set %s %s to a value in that range", block, leaf, value, minimum, limit, block, leaf)
	}
	return value, nil
}

// parsePPPoEClientTiming reads the LCP, IPv6CP, keepalive and reconnect blocks of one
// pppoe-client entry, YANG defaults applied, and validates the result.
func parsePPPoEClientTiming(entry map[string]any, pppoeSchema pppoeClientSchema, name string) (PPPoEClientTiming, error) {
	keepalive, err := containerWithDefaults(entry, "keepalive", pppoeSchema.keepalive)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	reconnect, err := containerWithDefaults(entry, "reconnect", pppoeSchema.reconnect)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	lcp, err := containerWithDefaults(entry, "lcp", pppoeSchema.lcp)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	ipv6cp, err := containerWithDefaults(entry, "ipv6cp", pppoeSchema.ipv6cp)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	ipv6cpRestart, err := timingLeaf(ipv6cp, "ipv6cp", "restart-timer", 100, 60000)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	restartTimer, err := timingLeaf(lcp, "lcp", "restart-timer", 100, 60000)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	maxConfigure, err := timingLeaf(lcp, "lcp", "max-configure", 1, pppoeLCPMaxConfigureMax)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	maxFailure, err := parseLCPMaxFailure(lcp["max-failure"], name)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	interval, err := timingLeaf(keepalive, "keepalive", "interval", 1, pppoeTimingSecondsMax)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	failures, err := timingLeaf(keepalive, "keepalive", "failures", 1, pppoeKeepaliveFailuresMax)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	delayMin, err := timingLeaf(reconnect, "reconnect", "delay-min", 1, pppoeTimingSecondsMax)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	delayMax, err := timingLeaf(reconnect, "reconnect", "delay-max", 1, pppoeTimingSecondsMax)
	if err != nil {
		return PPPoEClientTiming{}, err
	}
	timing := PPPoEClientTiming{
		LCPRestartTimer:    time.Duration(restartTimer) * time.Millisecond,
		LCPMaxConfigure:    maxConfigure,
		LCPMaxFailure:      maxFailure,
		IPv6CPRestartTimer: time.Duration(ipv6cpRestart) * time.Millisecond,
		KeepaliveInterval:  time.Duration(interval) * time.Second,
		KeepaliveFailures:  failures,
		ReconnectDelayMin:  time.Duration(delayMin) * time.Second,
		ReconnectDelayMax:  time.Duration(delayMax) * time.Second,
	}
	if err := timing.Validate(); err != nil {
		return PPPoEClientTiming{}, err
	}
	return timing, nil
}
