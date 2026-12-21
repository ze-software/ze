// Design: docs/architecture/testing/ci-format.md -- the option= directive family
// Overview: record_parse.go -- the line parser that dispatches option= here
// Related: record_parse_vocabulary.go -- recordOptionArms, the keys each arm reads

package runner

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// parseOption handles option=type:key=value lines. The type's arm in
// recordOptionArms (record_parse_vocabulary.go) names the keys it reads, so an
// unknown type and an unknown key are both refused before any arm runs.
func (et *EncodingTests) parseOption(r *Record, ciFile, optType string, kv map[string]string) error {
	if err := checkDirectiveType(directiveOption, optType); err != nil {
		return err
	}
	arm := recordOptionArms[optType]
	if err := checkKeys("option="+optType, kv, arm.keys...); err != nil {
		return err
	}
	return arm.parse(r, ciFile, kv)
}

// ParseResourceOption applies a shared resource declaration to its scheduling
// record. False means the option belongs to the suite, not resource admission.
// Callers MUST retain parse errors even when an earlier option set SkipReason.
func ParseResourceOption(r *Record, declaration string) (bool, error) {
	parts := strings.Split(declaration, ":")
	arm, found := recordOptionArms[parts[0]]
	if !found {
		return false, nil
	}
	if arm.selectedDUT {
		return true, fmt.Errorf("option=%s requires a selected DUT; resource-only admission does not supply one", parts[0])
	}
	if !arm.resource {
		return false, nil
	}
	name := "option=" + parts[0]
	kv, err := parseDirectiveKV(name, parts[1:], arm.keys)
	if err != nil {
		return true, err
	}
	if err := checkKeys(name, kv, arm.keys...); err != nil {
		return true, err
	}
	return true, arm.parse(r, "", kv)
}

// ParseDUTOption applies a declaration of a suite that admits its cases
// against its own selected DUT through DUTAdmission: the resource options,
// and the selected-DUT conditions, whose tag vocabulary is read from the
// checkout above the working directory. False means the option belongs to the
// suite. Callers MUST admit every case through DUTAdmission.Admit before it
// runs, or a condition parsed here is never checked.
func ParseDUTOption(r *Record, declaration string) (bool, error) {
	parts := strings.Split(declaration, ":")
	arm, found := recordOptionArms[parts[0]]
	if !found || !arm.selectedDUT {
		return ParseResourceOption(r, declaration)
	}
	name := "option=" + parts[0]
	kv, err := parseDirectiveKV(name, parts[1:], arm.keys)
	if err != nil {
		return true, err
	}
	if err := checkKeys(name, kv, arm.keys...); err != nil {
		return true, err
	}
	return true, arm.parse(r, "", kv)
}

// parseOptionFile reads option=file.
func parseOptionFile(r *Record, ciFile string, kv map[string]string) error {
	configName := kv["path"]
	if configName == "" {
		return errOptionFileMissingPath
	}
	configPath := filepath.Join(filepath.Dir(ciFile), configName)
	absConfig, err := filepath.Abs(configPath)
	if err != nil {
		return fmt.Errorf("invalid config path: %w", err)
	}
	absTestDir, err := filepath.Abs(filepath.Dir(ciFile))
	if err != nil {
		return fmt.Errorf("invalid test dir: %w", err)
	}
	if !strings.HasPrefix(absConfig, absTestDir+string(filepath.Separator)) && absConfig != absTestDir {
		return fmt.Errorf("config file outside test directory: %s", configName)
	}
	r.Conf["config"] = configPath
	r.ConfigFile = configPath
	r.Files = append(r.Files, configPath)
	return nil
}

// parseOptionAsn reads option=asn.
func parseOptionAsn(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionAsnMissingValue
	}
	r.Extra["asn"] = value
	r.Options = append(r.Options, "option=asn:value="+value)
	return nil
}

// parseOptionBind reads option=bind.
func parseOptionBind(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionBindMissingValue
	}
	r.Extra["bind"] = value
	r.Options = append(r.Options, "option=bind:value="+value)
	return nil
}

// parseOptionTimeout reads option=timeout.
func parseOptionTimeout(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionTimeoutMissingValue
	}
	// resolveOrchestratedTimeout parses this and keeps the suggested budget
	// when it fails, so a typo here buys a test a different timeout with no
	// line said about it. Judged where the author can be told.
	if _, err := time.ParseDuration(value); err != nil {
		return fmt.Errorf("option=timeout:value=%q is not a duration: %w", value, err)
	}
	r.Extra["timeout"] = value
	return nil
}

// parseOptionTcpConnections reads option=tcp_connections.
func parseOptionTcpConnections(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionTcpConnectionsMissingValue
	}
	r.Options = append(r.Options, "option=tcp_connections:value="+value)
	return nil
}

// parseOptionOpen reads option=open.
func parseOptionOpen(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionOpenMissingValue
	}
	r.Options = append(r.Options, "option=open:value="+value)
	return nil
}

// parseOptionUpdate reads option=update.
func parseOptionUpdate(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionUpdateMissingValue
	}
	r.Options = append(r.Options, "option=update:value="+value)
	return nil
}

// parseOptionEnv reads option=env.
func parseOptionEnv(r *Record, _ string, kv map[string]string) error {
	varName := kv["var"]
	value := kv["value"]
	if varName == "" {
		return errOptionEnvMissingVar
	}
	// Store as KEY=VALUE for environment setting
	r.EnvVars = append(r.EnvVars, varName+"="+value)
	return nil
}

// parseOptionSkipOs reads option=skip-os.
func parseOptionSkipOs(r *Record, _ string, kv map[string]string) error {
	value := kv["value"]
	if value == "" {
		return errOptionSkipOsMissingValue
	}
	// Record a skip reason when the current GOOS is in the skip list.
	// OS-specific features (e.g.
	// Linux-only IP_RECVTTL for BFD echo) gate at parse time. The runner
	// honors SkipReason regardless of whether the user selected the test
	// by name -- asking for an unsupported test on the wrong OS reports
	// SKIP (with reason), never FAIL. Multiple skip-os options
	// accumulate; any match skips.
	for skipOS := range strings.SplitSeq(value, ",") {
		if strings.TrimSpace(skipOS) == runtime.GOOS {
			var tb textbuf.Buffer
			r.SkipReason = tb.Str("skip-os=").Str(value).Str(" (current GOOS=").Str(runtime.GOOS).Byte(')').String()
			return nil
		}
	}
	return nil
}

// parseOptionNeedsLinux reads option=needs-linux.
func parseOptionNeedsLinux(r *Record, ciFile string, kv map[string]string) error {
	// Marks a .ci test that requires a real Linux kernel (netlink socket interface
	// management, nftables, kernel sockets, ...) and therefore cannot pass
	// natively on a non-Linux host. On such a host the test is SKIPPED with
	// a reason naming the host command that runs it in Ze's QEMU guest
	// (guestRouteAdvice); inside that guest (GOOS=linux, as root, via
	// `test qemu all`) the directive is inert and the test runs normally. This is how Linux-only functional
	// tests are validated automatically via QEMU instead of failing
	// natively. See ai/rules/platform-linux.md "Linux-only functional tests".
	//
	// An optional `caps=net-admin` declares that the test also needs
	// privileged network configuration. Without it, a test that applies
	// interface config on an unprivileged Linux host does not fail cleanly:
	// the interface plugin dies with "operation not permitted" during its
	// stage-3 handshake, the daemon never reaches the asserted state, and
	// the test HANGS until the suite timeout. Declaring the capability turns
	// that hang into an honest skip that names the QEMU runner, where the
	// test does have the capability and therefore really runs.
	//
	// An optional `lacks-caps=net-bind` declares the opposite: the test
	// asserts what a daemon WITHOUT the capability meets (a privileged port
	// refused), so it skips where ze would hold it (applyLacksCapsGate).
	r.NeedsLinux = true

	// Validate the declared capabilities BEFORE the GOOS early-return. A typo
	// is a property of the .ci file, not of the host, so it must be rejected
	// everywhere: validating after the return would silently accept
	// `caps=net-admn` on macOS, leaving the author who wrote it with no
	// feedback and the gate quietly disabled until someone ran on Linux.
	// caps is a comma-separated LIST: a test that both programs netlink sockets and
	// loads eBPF declares `caps=net-admin,bpf` and is gated on BOTH.
	// Declaring only one of a pair a test really needs makes the gate fail
	// OPEN -- a host holding just that one passes a check it cannot satisfy,
	// and the test then fails or hangs exactly as it did before the marker
	// existed (ai/rules/evidence.md). lacks-caps takes the same tokens and the
	// same validation, for the opposite question (applyLacksCapsGate).
	caps, err := parseCapsTokens(kv, keyCaps, "the test needs")
	if err != nil {
		return err
	}
	lacks, err := parseCapsTokens(kv, keyLacksCaps, "the daemon must not hold")
	if err != nil {
		return err
	}
	for _, token := range lacks {
		if slices.Contains(caps, token) {
			return fmt.Errorf("option=needs-linux: %q is in both caps= and lacks-caps=; a test cannot need "+
				"a capability and its absence, so drop it from the list it does not belong to", token)
		}
	}
	r.LacksCaps = lacks
	// daemon=root is read before the GOOS early-return for the same reason as
	// the tokens: a typo or a contradiction is a property of the file.
	rootDaemon, err := parseDaemonKey(kv, lacks)
	if err != nil {
		return err
	}
	r.NetnsRootDaemon = rootDaemon
	lacksTool, err := parseLacksTool(kv)
	if err != nil {
		return err
	}
	if runtime.GOOS != goosLinux {
		var tb textbuf.Buffer
		r.SkipReason = tb.Str("needs-linux: this host is GOOS=").Str(runtime.GOOS).
			Str(", which has no Linux kernel to run the test on; ").Str(needsLinuxRunAdvice(ciFile, caps, lacks)).String()
		return nil
	}
	if len(caps) > 0 {
		present, probeErr := hasCaps(caps)
		if probeErr != nil {
			return fmt.Errorf("option=needs-linux caps=%s: admission failed: %w", strings.Join(caps, ","), probeErr)
		}
		if !present {
			var tb textbuf.Buffer
			r.SkipReason = tb.Str("needs-linux caps=").Str(strings.Join(caps, ",")).
				Str(": this process does not hold the capability, so the test cannot run here; ").
				Str(needsLinuxRunAdvice(ciFile, caps, lacks)).String()
			return nil
		}
		if gateErr := applyNetnsDaemonCapsGate(r, caps); gateErr != nil {
			return gateErr
		}
		if r.SkipReason != "" {
			return nil
		}
	}
	if err := applyLacksCapsGate(r, caps, lacks); err != nil {
		return err
	}
	if r.SkipReason != "" {
		return nil
	}
	return applyLacksToolGate(r, ciFile, lacksTool, systemToolDirs)
}

// systemToolDirs are the directories a Ze command searches for a system tool
// before PATH (appliance.ResolveE2FSTool): a test cannot hide a tool installed
// there by the PATH it gives ze.
var systemToolDirs = []string{"/usr/sbin", "/sbin", "/usr/local/sbin"}

// toolName is what lacks-tool= accepts: a program's bare name.
var toolName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// parseLacksTool reads lacks-tool=, one bare program name, or "" when the key
// is absent. A path is refused: the runner owns the directories it looks in.
func parseLacksTool(kv map[string]string) (string, error) {
	name, given := kv[keyLacksTool]
	// refuse-by-default: guards applyLacksToolGate -- "" is the absent key, and the gate skips nothing for it
	if !given {
		return "", nil
	}
	if !toolName.MatchString(name) {
		return "", fmt.Errorf("option=needs-linux: lacks-tool=%q is not a program name; "+
			"write the bare name of the tool the host must not have, such as lacks-tool=e2fsck", name)
	}
	return name, nil
}

// applyLacksToolGate skips a record whose lacks-tool= names a program the host
// has in one of dirs. Such a test asserts what ze answers when the tool is not
// installed, so a host that has it gives ze the other answer and the test goes
// red for the host, not for ze. Ze's QEMU guest carries only what the image
// installs, so the test's home is there. A directory that cannot be read is an
// error, never permission to run.
func applyLacksToolGate(r *Record, ciFile, tool string, dirs []string) error {
	if tool == "" {
		return nil
	}
	for _, dir := range dirs {
		installed := filepath.Join(dir, tool)
		_, err := os.Stat(installed)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("option=needs-linux lacks-tool=%s: admission failed: %w", tool, err)
		}
		var tb textbuf.Buffer
		r.SkipReason = tb.Str("needs-linux lacks-tool=").Str(tool).Str(": this host has ").Str(installed).
			Str(", which ze finds whatever PATH the test sets; ").Str(guestRouteAdvice(ciFile)).String()
		return nil
	}
	return nil
}

// parseDaemonKey reads option=needs-linux's daemon= key. An absent key answers
// false, the dropped netns-mode daemon; daemon=root answers true. Any other
// value is refused, and so is daemon=root beside lacks-caps=: that test proves
// what an unprivileged daemon meets, and a root daemon holds every capability.
func parseDaemonKey(kv map[string]string, lacks []string) (bool, error) {
	value, present := kv[keyDaemon]
	if !present {
		return false, nil
	}
	if value != daemonRoot {
		return false, fmt.Errorf("option=needs-linux: daemon=%q is not a daemon credential the runner knows; "+
			"write daemon=%s for a test whose ze must start as root in per-test netns mode, or drop the key", value, daemonRoot)
	}
	if len(lacks) > 0 {
		return false, fmt.Errorf("option=needs-linux: daemon=%s contradicts lacks-caps=%s; a root daemon holds every "+
			"capability, so drop daemon=%s or the lacks-caps= list", daemonRoot, strings.Join(lacks, ","), daemonRoot)
	}
	return true, nil
}

// parseCapsTokens reads the comma-separated capability tokens of one
// option=needs-linux key. An absent key answers nil; a present but empty key,
// or a token capsRequired does not hold, is refused on every host. need says
// what the list names, for the empty-key refusal.
func parseCapsTokens(kv map[string]string, key, need string) ([]string, error) {
	raw, present := kv[key]
	// refuse-by-default: guards parseOptionNeedsLinux -- an absent key declares no capability, so nil is that answer
	if !present {
		return nil, nil
	}
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("option=needs-linux: %s= is empty; name each capability %s "+
			"(supported: %s), e.g. option=needs-linux:%s=net-admin, or drop %s=", key, need, capsAccepted(), key, key)
	}
	var tokens []string
	for token := range strings.SplitSeq(raw, ",") {
		token = strings.TrimSpace(token)
		if _, ok := capsRequired[token]; !ok {
			return nil, fmt.Errorf("option=needs-linux: unknown %s %q (supported: %s)", key, token, capsAccepted())
		}
		tokens = append(tokens, token)
	}
	return tokens, nil
}

// needsLinuxRunAdvice answers the tail of a needs-linux skip reason: where the
// test does run. A test with lacks-caps= runs only on a Linux host whose ze
// lacks those capabilities, which the QEMU guest never is (its runner is root,
// and its netns-mode daemon is granted the systemd unit's set), so it is told
// that instead of the guest route.
func needsLinuxRunAdvice(ciFile string, caps, lacks []string) string {
	if len(lacks) == 0 {
		return guestRouteAdvice(ciFile)
	}
	return lacksCapsAdvice(caps, lacks)
}

// lacksCapsAdvice names where a lacks-caps= test runs: a Linux host, outside
// the guest, whose ze holds every caps= token and none of the lacks-caps= ones.
func lacksCapsAdvice(caps, lacks []string) string {
	var tb textbuf.Buffer
	tb.Str("run its suite on a Linux host, outside ./le test qemu, as a user that is not root, so the ze it starts holds ")
	if len(caps) > 0 {
		tb.Str("caps=").Str(strings.Join(caps, ",")).Str(" alone, by file capability, and ")
	}
	return tb.Str("none of lacks-caps=").Str(strings.Join(lacks, ",")).String()
}

// applyLacksCapsGate skips a record whose lacks-caps= names a capability the
// process that will run ze holds. Such a test asserts what an unprivileged
// daemon meets (a privileged port refused for CAP_NET_BIND_SERVICE), so a ze
// holding the capability does the privileged thing and the test goes red for
// the host, not for ze. The judge is the daemon's credential, the same one
// the caps= gate reads (daemonHeldCaps). Applied after the caps= gate, so a
// test already skipped for a missing capability keeps that reason.
func applyLacksCapsGate(r *Record, caps, lacks []string) error {
	if len(lacks) == 0 {
		return nil
	}
	held, err := daemonHeldCaps(lacks)
	if err != nil {
		return fmt.Errorf("option=needs-linux lacks-caps=%s: admission failed: %w", strings.Join(lacks, ","), err)
	}
	if len(held) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("needs-linux lacks-caps=").Str(strings.Join(lacks, ",")).Str(": ")
	if netnsActive() {
		tb.Str("the netns-mode ze daemon is granted ").Str(strings.Join(held, ",")).
			Str(" (netnsDaemonCapBits in internal/test/runner/caps.go)")
	} else {
		tb.Str("this process holds ").Str(strings.Join(held, ",")).Str(", and the ze it starts inherits it")
	}
	r.SkipReason = tb.Str(", so ze would do what the test proves an unprivileged daemon cannot; ").
		Str(lacksCapsAdvice(caps, lacks)).String()
	return nil
}

// applyNetnsDaemonCapsGate skips a record whose declared caps= the netns-mode
// ze daemon will not hold. hasCaps probes the runner's own CapEff, and in that
// mode the runner is root while ze is dropped to ZE_TEST_UID with only the
// file capabilities in netnsDaemonCapBits, so the runner probe alone passes
// every token and the test then fails inside ze (BPF_MAP_CREATE answering
// EPERM for an IPsec guard). The reason names each missing capability and the
// declaration that grants it: netnsDaemonCapBits is derived from
// privilege.DaemonCapabilities, the set the systemd unit grants. Off netns mode
// the runner and ze share one credential, and hasCaps is the whole answer; a
// record that declared daemon=root keeps that shared credential in netns mode
// too (NetnsRootDaemon), so hasCaps is its whole answer there as well.
func applyNetnsDaemonCapsGate(r *Record, caps []string) error {
	if !netnsActive() {
		return nil
	}
	if r.NetnsRootDaemon {
		return nil
	}
	missing, err := netnsDaemonMissing(caps)
	if err != nil {
		return fmt.Errorf("option=needs-linux caps=%s: admission failed: %w", strings.Join(caps, ","), err)
	}
	if len(missing) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	r.SkipReason = tb.Str("needs-linux caps=").Str(strings.Join(caps, ",")).
		Str(" (the netns-mode ze daemon runs as ZE_TEST_UID and is not granted ").
		Str(strings.Join(missing, ",")).
		Str("; netnsDaemonCapBits in internal/test/runner/caps.go grants the systemd unit's set, privilege.DaemonCapabilities in internal/core/privilege/capabilities.go: add the capability there when the daemon needs it, or move the test to a guest-root suite of ./le test qemu all)").
		String()
	return nil
}

// parseOptionNeedsArch reads option=needs-arch.
//
// It declares the host CPU arches the test may run on (needs_arch.go). On any
// other host it SKIPS with a reason naming both arches. Like skip-os it never
// clears a SkipReason an earlier option set.
func parseOptionNeedsArch(r *Record, _ string, kv map[string]string) error {
	reason, err := needsArchSkipReason(kv["value"], runtime.GOARCH)
	if err != nil {
		return err
	}
	if reason != "" {
		r.SkipReason = reason
	}
	return nil
}

// parseOptionNeedsPath reads option=needs-path.
func parseOptionNeedsPath(r *Record, ciFile string, kv map[string]string) error {
	// Declares a repo-relative path the test cannot run without, where the
	// path is an OPTIONAL heavyweight artifact rather than something a
	// checkout carries. The only such artifact today is the appliance module
	// cache: third_party/gokrazy/modcache/.gitignore ignores everything except the
	// vendored gokrazy init source, so a downloaded module exists only
	// after `./le setup install`.
	//
	// Absent the path the test SKIPS with a reason naming the path and the
	// command that materializes it. That is deliberately not a silent pass:
	// test/install/ze-kernel-overlay.ci read the pinned vmlinuz with no guard
	// and failed `shasum: ... No such file or directory` on every CI run,
	// and hiding that behind an `exit 0` would have swapped a red for a
	// green bar over a test that ran nothing.
	//
	// The path is resolved against the repo root, not the working directory:
	// each test runs in its own temp dir.
	value := kv["value"]
	if value == "" {
		return errOptionNeedsPathMissingValue
	}
	if strings.HasPrefix(value, "/") || strings.Contains(value, "..") {
		return fmt.Errorf("option=needs-path: value %q must be repo-relative and contain no %q", value, "..")
	}
	root, rootErr := repoRootFrom(ciFile)
	if rootErr != nil {
		return fmt.Errorf("option=needs-path: locate repo root from %s: %w", ciFile, rootErr)
	}
	if !needsPathSatisfied(root, value) {
		var tb textbuf.Buffer
		reason := tb.Str("needs-path=").Str(value).Str(" (absent")
		if hint := kv["hint"]; hint != "" {
			reason = reason.Str("; run: ").Str(hint)
		}
		r.SkipReason = reason.Byte(')').String()
		return nil
	}
	return nil
}

// parseOptionNetnsLink reads option=netns-link.
func parseOptionNetnsLink(r *Record, _ string, kv map[string]string) error {
	// Provision an interface inside the per-test network namespace before ze
	// launches. name= is the link; address= is an optional CIDR assigned to it.
	// Without peer= the link is a dummy, which has no far end: it drops what is
	// written to it, so it gives a netns connectivity (a connected route for a
	// next-hop) but can never carry a conversation. peer= makes it a veth PAIR
	// instead, both ends in this same namespace, which is what a test needs when
	// a daemon must exchange real frames with a client (PPPoE discovery, RFC
	// 2516). vlan= additionally creates an 802.1Q sub-interface on each end,
	// named <link>.<tag>.
	//
	// Consumed only under netns mode (ZE_TEST_NETNS); on the default host path
	// the option is inert and never touches the host. Every field is validated
	// here so a typo fails at parse time on every platform, not silently at run
	// time on Linux only.
	name := kv["name"]
	if name == "" {
		return errOptionNetnsLinkMissingName
	}
	spec := NetnsLinkSpec{Name: name, Peer: kv["peer"]}
	if spec.Peer == name {
		return fmt.Errorf("option=netns-link: peer %q must differ from name (a veth pair has two ends)", spec.Peer)
	}
	if addr := kv["address"]; addr != "" {
		p, err := netip.ParsePrefix(addr)
		if err != nil {
			return fmt.Errorf("option=netns-link: invalid address %q: %w", addr, err)
		}
		spec.Address = p
	}
	if raw := kv["vlan"]; raw != "" {
		// 1..4094: 0 means "no tag" and would be indistinguishable from an absent
		// vlan=, and 4095 is reserved by 802.1Q. Rejecting both ends here keeps an
		// unusable tag from reaching the netlink socket as a run-time error on Linux only.
		tag, tagErr := strconv.ParseUint(raw, 10, 16)
		if tagErr != nil || tag < 1 || tag > 4094 {
			return fmt.Errorf("option=netns-link: invalid vlan %q (want 1..4094)", raw)
		}
		spec.VLAN = uint16(tag)
	}
	r.NetnsLinks = append(r.NetnsLinks, spec)
	// The skip gate for this option is applied once, after every option is
	// parsed (see parseAndAdd), so it does not depend on the order the .ci
	// file lists its options in.
	return nil
}

// parseOptionNetnsConntrack reads option=netns-conntrack.
func parseOptionNetnsConntrack(r *Record, _ string, _ map[string]string) error {
	// Make the per-test network namespace track connections before ze
	// launches. A fresh namespace starts with nf_conntrack_acct at the module
	// default (off) and with no conntrack hook registered, because the kernel
	// registers those hooks per namespace only once a ruleset references ct, so
	// a ctnetlink dump there reads an empty table. A test that reads flows from
	// conntrack (flow-export's recent-flow ring) declares this; the runner then
	// sets both inside the namespace (provisionNetnsConntrack).
	//
	// Consumed only under netns mode (ZE_TEST_NETNS); on the default host path
	// the option is inert and never touches the host, and `./le test qemu all`
	// prepares the guest root namespace itself (prepareConntrack).
	r.NetnsConntrack = true
	return nil
}

// parseOptionExclusive reads option=exclusive.
func parseOptionExclusive(r *Record, _ string, kv map[string]string) error {
	// Serialize this test against every other test carrying the SAME group
	// name. Unrelated tests keep running concurrently, so this is much cheaper
	// than -p 1 for the whole suite. Applies on every platform and in every
	// runner mode -- the contention it guards is a property of the tests, not
	// of the host.
	group := kv["group"]
	if group == "" {
		return errOptionExclusiveMissingGroup
	}
	r.ExclusiveGroup = group
	return nil
}

// parseOptionSkipEnv reads option=skip-env.
func parseOptionSkipEnv(r *Record, _ string, kv map[string]string) error {
	varName := kv["var"]
	if varName == "" {
		return errOptionSkipEnvMissingVar
	}
	expected := kv["value"]
	actual := os.Getenv(varName)
	var tb textbuf.Buffer
	if expected == "" {
		if actual != "" {
			r.SkipReason = tb.Str("skip-env=").Str(varName).Str(" (set to ").Str(actual).Byte(')').String()
			return nil
		}
	} else if actual == expected {
		r.SkipReason = tb.Reset().Str("skip-env=").Str(varName).Byte('=').Str(expected).String()
		return nil
	}
	return nil
}
