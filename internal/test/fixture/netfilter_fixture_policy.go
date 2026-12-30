// Design: docs/architecture/policyroute/policy-routing.md -- policy routing netfilter functional fixture helpers

package fixture

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// policyMarkRule reports whether an `ip rule show` line selects on a mark of policy
// routing. fib-kernel keeps a rule of its own on the marks of the MPLS bypass, which
// start with the same digit: `fwmark 0x5a000000/0xffff0000 unreachable`.
func policyMarkRule(line string) bool {
	mark, err := strconv.ParseUint(fwmarkOf(line), 0, 32)
	return err == nil && iprule.PolicyRouteMarks.Matches(uint32(mark), ^uint32(0))
}

func policyRuleLines(dump string) []string {
	var rules []string
	for line := range strings.SplitSeq(dump, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || s == "{" || s == "}" || strings.HasPrefix(s, "table ") || strings.HasPrefix(s, "chain ") || strings.HasPrefix(s, "type ") {
			continue
		}
		rules = append(rules, s)
	}
	return rules
}

func policyTableOutput(ctx context.Context, predicate func([]string) bool, attempts int) (string, error) {
	var out string
	var err error
	ok := Poll(ctx, attempts, 50*time.Millisecond, func() bool {
		out, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
		return err == nil && predicate(policyRuleLines(out))
	})
	if !ok {
		return out, fmt.Errorf("policy rules were not programmed")
	}
	return out, nil
}

// policyRuleDump prints the ze_pr table and one RULE line per programmed rule,
// once the table carries at least two rules. The per-rule lines are what lets a
// test assert which matches share a rule, which a whole-table dump cannot show:
// two matches in one rule and the same two matches in two rules produce the
// same set of substrings.
func policyRuleDump(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	out, err := policyTableOutput(ctx, func(rules []string) bool { return len(rules) >= 2 }, 100)
	if err != nil {
		return err
	}
	fmt.Print(out)
	for _, rule := range policyRuleLines(out) {
		fmt.Printf("RULE %s\n", rule)
	}
	return signalProcess(pid, syscall.SIGTERM)
}

func policySingleTable(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	out, err := policyTableOutput(ctx, func(rules []string) bool { return len(rules) >= 1 }, 100)
	if err != nil {
		return err
	}
	fmt.Print(out)
	return signalProcess(pid, syscall.SIGTERM)
}

func policySetTable(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var rules string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		rules, _ = netfilterCommandOutput(ctx, "ip", "rule", "show")
		for line := range strings.SplitSeq(rules, "\n") {
			if strings.Contains(line, "lookup 100") && strings.Contains(line, "fwmark") {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("policy ip rule was not programmed")
	}
	nftOut, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
	if err != nil {
		return err
	}
	fmt.Print(nftOut)
	var mark string
	for line := range strings.SplitSeq(rules, "\n") {
		if strings.Contains(line, "lookup 100") && strings.Contains(line, "fwmark") {
			fmt.Printf("IP_RULE: %s\n", line)
			mark = fwmarkOf(line)
		}
	}
	if err := probeMarkedLookup(ctx, mark, "198.51.100.7", "table 100", func() error {
		// The operator owns the contents of a table their `table N` action
		// names, so the probe route is the test standing in for them. It goes
		// in table 100 and nowhere else, which is what makes the rule the only
		// way a lookup can reach it.
		_, addErr := netfilterCommandOutput(ctx, "ip", "route", "add", "198.51.100.0/24", "dev", "lo", "table", "100")
		return addErr
	}); err != nil {
		return err
	}
	return signalProcess(pid, syscall.SIGTERM)
}

// fwmarkOf answers with the fwmark an `ip rule show` line selects on, in the
// hexadecimal form `ip route get` takes back. The mark is allocated at run time
// from 0x50000 upward, so a test cannot name it and has to read it.
func fwmarkOf(line string) string {
	fields := strings.Fields(line)
	for i, field := range fields {
		if field != "fwmark" || i+1 >= len(fields) {
			continue
		}
		// A rule carrying a mask prints `fwmark 0x50000/0xfffff`.
		return strings.SplitN(fields[i+1], "/", 2)[0]
	}
	return ""
}

// probeMarkedLookup asks the KERNEL where a packet carrying the policy's fwmark
// would go, which is the only question that separates a rule the kernel obeys
// from a rule that merely exists. Reading `ip rule show` back proves the second
// and says nothing about the first.
//
// The control is the same lookup without the mark. The probe destination is
// reachable only through the table the rule selects, so an unmarked lookup that
// resolves means something other than the rule answered, and the marked result
// would then prove nothing.
func probeMarkedLookup(ctx context.Context, mark, destination, want string, prepare func() error) error {
	if mark == "" {
		return fmt.Errorf("no fwmark on the installed ip rule, so the kernel lookup cannot be driven")
	}
	if prepare != nil {
		if err := prepare(); err != nil {
			return fmt.Errorf("staging the probe route: %w", err)
		}
	}

	marked, err := netfilterCommandOutput(ctx, "ip", "route", "get", destination, "mark", mark)
	if err != nil {
		return fmt.Errorf("the marked lookup for %s found no route at all: %w", destination, err)
	}
	fmt.Printf("ROUTE_GET_MARKED: %s\n", strings.TrimSpace(strings.SplitN(marked, "\n", 2)[0]))
	if !strings.Contains(marked, want) {
		return fmt.Errorf("the marked lookup for %s answered %q, want %q: the ip rule did not steer it", destination, strings.TrimSpace(marked), want)
	}

	control, err := netfilterCommandOutput(ctx, "ip", "route", "get", destination)
	if err == nil {
		return fmt.Errorf("the unmarked lookup for %s resolved to %q; only the marked lookup reaches %q", destination, strings.TrimSpace(control), want)
	}
	fmt.Printf("ROUTE_GET_CONTROL: unmarked lookup for %s found no route\n", destination)
	return nil
}

func autoTableRule(line string) bool {
	if !strings.Contains(line, "fwmark") || !strings.Contains(line, "lookup") {
		return false
	}
	parts := strings.Split(line, "lookup")
	table, err := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1]))
	return err == nil && table >= 2000 && table <= 2999
}

func policyNextHop(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var rules string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		rules, _ = netfilterCommandOutput(ctx, "ip", "rule", "show")
		return slices.ContainsFunc(strings.Split(rules, "\n"), autoTableRule)
	}) {
		return fmt.Errorf("auto table ip rule was not programmed")
	}
	nftOut, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
	if err != nil {
		return err
	}
	fmt.Print(nftOut)
	for line := range strings.SplitSeq(rules, "\n") {
		if autoTableRule(line) {
			fmt.Printf("IP_RULE_AUTO: %s\n", line)
		}
	}
	routes, err := netfilterCommandOutput(ctx, "ip", "route", "show", "table", "all")
	if err != nil {
		return err
	}
	var mark string
	for line := range strings.SplitSeq(routes, "\n") {
		if strings.Contains(line, "10.0.0.1") && strings.Contains(line, "proto") {
			fmt.Printf("AUTO_ROUTE: %s\n", line)
		}
	}
	for line := range strings.SplitSeq(rules, "\n") {
		if autoTableRule(line) {
			mark = fwmarkOf(line)
		}
	}
	// Both producers are on this one answer: the rule has to select the auto
	// table, and the route applyAutoRoutes put in it has to resolve. No probe
	// route is staged, because the auto route IS the route under test.
	if err := probeMarkedLookup(ctx, mark, "203.0.113.9", "via 10.0.0.1", nil); err != nil {
		return err
	}
	return signalProcess(pid, syscall.SIGTERM)
}

// policyKernelState waits until the kernel holds the policy routing state its
// arguments name, then prints it: a label for the report, the next hop a marked
// packet MUST take, and the number of ip rules carrying a policy mark.
//
// It reads the kernel and nothing of the daemon, so the same question can be
// asked while ze runs, after it stopped, and after it started again. The count
// is exact, so a rule an earlier run left beside the new ones fails it.
func policyKernelState(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("policyKernelState takes a label, a next hop and a rule count, got %q", args)
	}
	label, nextHop := args[0], args[1]
	wantRules, err := strconv.Atoi(args[2])
	if err != nil {
		return fmt.Errorf("rule count %q: %w", args[2], err)
	}

	var state string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		state, err = readPolicyKernelState(ctx, nextHop, wantRules)
		// refuse-by-default: guards Poll -- the last error is kept and returned when the attempts end
		return err == nil
	}) {
		return fmt.Errorf("%s: %w; last read: %s", label, err, state)
	}
	fmt.Println(label + ": " + state)
	return nil
}

// readPolicyKernelState answers the state it found, and an error naming the
// first part that is not what policyKernelState waits for.
func readPolicyKernelState(ctx context.Context, nextHop string, wantRules int) (string, error) {
	if _, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr"); err != nil {
		return "", fmt.Errorf("the ze_pr table is not in the kernel: %w", err)
	}
	listing, err := netfilterCommandOutput(ctx, "ip", "rule", "show")
	if err != nil {
		return "", err
	}
	var marked int
	var autoMark string
	for line := range strings.SplitSeq(listing, "\n") {
		if !policyMarkRule(line) {
			continue
		}
		marked++
		if autoTableRule(line) {
			autoMark = fwmarkOf(line)
		}
	}
	if marked != wantRules {
		return listing, fmt.Errorf("the kernel holds %d policy ip rules, want %d", marked, wantRules)
	}
	if autoMark == "" {
		return listing, fmt.Errorf("no ip rule leads to an auto table")
	}
	route, err := netfilterCommandOutput(ctx, "ip", "route", "get", "203.0.113.9", "mark", autoMark)
	if err != nil {
		return listing, fmt.Errorf("the marked lookup found no route: %w", err)
	}
	route = strings.TrimSpace(strings.SplitN(route, "\n", 2)[0])
	if !strings.Contains(route, "via "+nextHop+" ") {
		return route, fmt.Errorf("the marked lookup does not take next hop %s", nextHop)
	}
	var state textbuf.Buffer
	state.Str("ze_pr present, policy ip rules ").Int(int64(marked)).Str(", marked packet goes ").Str(route)
	return state.String(), nil
}

func policyReload(ctx context.Context, _ []string) error {
	deadline := time.Now().Add(12 * time.Second)
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	waitRules := func(predicate func([]string) bool) {
		remaining := time.Until(deadline)
		attempts := max(1, int(remaining/(50*time.Millisecond)))
		_, _ = policyTableOutput(ctx, predicate, attempts)
	}
	waitRules(func(rules []string) bool {
		for _, rule := range rules {
			if strings.Contains(rule, "accept") {
				return true
			}
		}
		return false
	})
	before, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
	if err != nil {
		return fmt.Errorf("phase 1 FAIL: ze_pr table missing after boot")
	}
	beforeRules := policyRuleLines(before)
	if len(beforeRules) == 0 {
		return fmt.Errorf("phase 1 FAIL: ze_pr has no rules at all; got:\n%s", before)
	}
	if !containsRule(beforeRules, "accept") {
		return fmt.Errorf("phase 1 FAIL: accept rule missing; got:\n%s", before)
	}
	fmt.Println("PHASE1_OK")
	if err := stageReloadConfig(); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	waitRules(func(rules []string) bool { return containsRule(rules, "drop") && !containsRule(rules, "accept") })
	after, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
	if err != nil {
		return fmt.Errorf("phase 2 FAIL: ze_pr table missing after reload")
	}
	afterRules := policyRuleLines(after)
	if len(afterRules) == 0 {
		return fmt.Errorf("phase 2 FAIL: ze_pr has no rules after reload; got:\n%s", after)
	}
	if containsRule(afterRules, "accept") {
		return fmt.Errorf("phase 2 FAIL: old accept rule still present after reload; got:\n%s", after)
	}
	if !containsRule(afterRules, "drop") {
		return fmt.Errorf("phase 2 FAIL: new drop rule missing after reload; got:\n%s", after)
	}
	fmt.Println("PHASE2_OK")
	return signalProcess(pid, syscall.SIGTERM)
}

// policyPortOrder answers the destination port each rule of a ze_pr listing matches, in the
// order the kernel runs the rules. A rule with no port, such as a jump, is left out.
func policyPortOrder(listing string) []string {
	var ports []string
	for _, rule := range policyRuleLines(listing) {
		fields := strings.Fields(rule)
		at := slices.Index(fields, "dport")
		if at < 0 {
			continue
		}
		if at+1 < len(fields) {
			ports = append(ports, fields[at+1])
		}
	}
	return ports
}

// policyReorder proves that the kernel runs the rules of a policy as they are written, also
// after a reload that moves one rule and changes nothing else. Both configurations hold the
// same three rules, which differ in the port they match. Neither order is the alphabetical
// one of the rule names.
func policyReorder(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if err := awaitPolicyPorts(ctx, "BOOT: ", "80", "53", "443"); err != nil {
		return err
	}
	if err := stageReloadConfig(); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	if err := awaitPolicyPorts(ctx, "RELOAD: ", "443", "80", "53"); err != nil {
		return err
	}
	return signalProcess(pid, syscall.SIGTERM)
}

// awaitPolicyPorts waits until the kernel runs the rules of ze_pr for the ports want, in that
// order, and prints what it found behind phase.
func awaitPolicyPorts(ctx context.Context, phase string, want ...string) error {
	const delay = 50 * time.Millisecond
	var listing string
	var err error
	ordered := Poll(ctx, WaitAttempts(40, delay, 120), delay, func() bool {
		listing, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
		return err == nil && slices.Equal(policyPortOrder(listing), want)
	})
	if err != nil {
		return fmt.Errorf("%sze_pr cannot be listed: %w", phase, err)
	}
	found := policyPortOrder(listing)
	if !ordered {
		return fmt.Errorf("%sthe kernel runs the rules for ports %v, want %v; got:\n%s", phase, found, want, listing)
	}
	fmt.Println(phase + "the kernel runs the rules for ports " + strings.Join(found, " "))
	return nil
}

func containsRule(rules []string, fragment string) bool {
	for _, rule := range rules {
		if strings.Contains(rule, fragment) {
			return true
		}
	}
	return false
}

// policySetReference proves a policy route's @group reference reaches the
// kernel as a generated set the ze_pr table itself carries, and that a commit
// changing only the policy address-group updates it.
//
// Phase 1 waits for ze_pr to hold set pg4_bypass with the boot element and a
// rule naming it. Phase 2 stages config2.conf, whose policy address-group holds
// a different element and whose policy route is unchanged, reloads, and waits
// for ze_pr to hold the new element and not the old one.
func policySetReference(ctx context.Context, _ []string) error {
	const (
		setName       = "pg4_bypass"
		bootElement   = "192.0.2.10"
		reloadElement = "198.51.100.30"
	)
	deadline := time.Now().Add(12 * time.Second)
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	// waitTable polls ze_pr until predicate holds or the deadline passes, and
	// answers the last listing either way: the caller's checks below say which.
	waitTable := func(predicate func(string) bool) string {
		attempts := max(1, int(time.Until(deadline)/(50*time.Millisecond)))
		var out string
		_ = Poll(ctx, attempts, 50*time.Millisecond, func() bool {
			var listErr error
			out, listErr = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
			return listErr == nil && predicate(out)
		})
		return out
	}
	holdsSetAndRule := func(dump string) bool {
		return strings.Contains(dump, "set "+setName) && strings.Contains(dump, "ip daddr @"+setName)
	}

	before := waitTable(func(dump string) bool { return holdsSetAndRule(dump) && strings.Contains(dump, bootElement) })
	if !holdsSetAndRule(before) {
		return fmt.Errorf("phase 1 FAIL: ze_pr does not carry set %s and a rule naming it; got:\n%s", setName, before)
	}
	if !strings.Contains(before, bootElement) {
		return fmt.Errorf("phase 1 FAIL: ze_pr set %s lacks the policy address-group element %s; got:\n%s", setName, bootElement, before)
	}
	fmt.Print(before)
	fmt.Println("PHASE1_OK")

	if err := stageReloadConfig(); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	after := waitTable(func(dump string) bool {
		return holdsSetAndRule(dump) && strings.Contains(dump, reloadElement) && !strings.Contains(dump, bootElement)
	})
	if !holdsSetAndRule(after) {
		return fmt.Errorf("phase 2 FAIL: ze_pr lost set %s or its rule after the reload; got:\n%s", setName, after)
	}
	if !strings.Contains(after, reloadElement) {
		return fmt.Errorf("phase 2 FAIL: ze_pr set %s did not take the policy address-group new element %s; got:\n%s", setName, reloadElement, after)
	}
	if strings.Contains(after, bootElement) {
		return fmt.Errorf("phase 2 FAIL: ze_pr set %s still holds the removed element %s; got:\n%s", setName, bootElement, after)
	}
	fmt.Println("PHASE2_OK")
	return signalProcess(pid, syscall.SIGTERM)
}
