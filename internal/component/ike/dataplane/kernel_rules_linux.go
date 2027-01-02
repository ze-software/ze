// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "Rules that no IPsec of this ze uses"
// Related: policy_index_linux.go -- the mark that says whose a policy is
// Related: takeover_linux.go -- the next engine, which takes the same rules over
// Related: rules_sign_linux.go -- the sign that says whether an engine uses them
// Related: forward_template_linux.go -- asksForSA, which tells what passes from what protects
// Related: register_kernel_rules_linux.go -- the registration of the doctor check
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the order of the SPD entries

//go:build linux

package dataplane

import (
	"errors"
	"fmt"
	"strconv"
	"syscall"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// kernelRules are the policies of Ze's IPsec that the kernel holds, by what each does with a
// packet. The fields are in the order in which they go: what lets packets pass first, so that
// no packet meets it after the entry that stood before it left.
type kernelRules struct {
	passes, tunnels, drops []netlink.XfrmPolicy
}

func (r *kernelRules) count() int { return len(r.passes) + len(r.tunnels) + len(r.drops) }

// findKernelRules lists the policies with an index of Ze's range. The forward entry of a tunnel
// is one that lets packets pass: its template is optional, so it asks for no SA.
func findKernelRules() (kernelRules, error) {
	policies, err := listKernelPolicies()
	if err != nil {
		return kernelRules{}, fmt.Errorf("list the kernel's IPsec policies: %w", err)
	}
	var found kernelRules
	for i := range policies {
		p := &policies[i]
		if !PolicyIndexIsZes(uint32(p.Index)) {
			continue
		}
		switch {
		case p.Action == netlink.XFRM_POLICY_BLOCK:
			found.drops = append(found.drops, *p)
		case !asksForSA(p):
			found.passes = append(found.passes, *p)
		default:
			found.tunnels = append(found.tunnels, *p)
		}
	}
	return found, nil
}

// tunnelEntryNames reports whether the tunnel entry p sends its packets into the SA s. An SA
// has no mark of Ze, so this is all that says whose it is.
func tunnelEntryNames(p *netlink.XfrmPolicy, s *netlink.XfrmState) bool {
	if p.Ifid != s.Ifid {
		return false
	}
	for i := range p.Tmpls {
		t := &p.Tmpls[i]
		if t.Proto != s.Proto {
			continue
		}
		if t.Reqid != s.Reqid {
			continue
		}
		if t.Mode != s.Mode {
			continue
		}
		if t.Mode == netlink.XFRM_MODE_TRANSPORT {
			// The template has no endpoints then. They are the addresses of the packet.
			if p.Src != nil && p.Dst != nil && p.Src.Contains(s.Src) && p.Dst.Contains(s.Dst) {
				return true
			}
			continue
		}
		if t.Src.Equal(s.Src) && t.Dst.Equal(s.Dst) {
			return true
		}
	}
	return false
}

// rulesWatch is RulesWatch. A test that is about something else makes it short.
var rulesWatch = RulesWatch

// rulesWorkMax is how long a removal works with the sign. It MUST stay below RulesSignWait: an
// engine that starts meanwhile waits that long for the sign, so it always gets it, and writes
// its first rule after the last delete.
const rulesWorkMax = RulesSignWait * 4 / 5

// rulesNow is the clock of that limit. A test replaces it.
var rulesNow = time.Now

// errRulesWorkOver says that a removal stopped at rulesWorkMax.
var errRulesWorkOver = errors.New("the removal gives way after " + rulesWorkMax.String() + ", so that an IPsec engine that starts now can use the rules")

// workTime is the limit of one removal. Each change of the kernel MUST ask left first.
type workTime struct{ end time.Time }

func (w workTime) left() error {
	if rulesNow().Before(w.end) {
		return nil
	}
	return errRulesWorkOver
}

// RemoveKernelRules takes every policy of Ze's IPsec out of the kernel, and the SAs that they
// name, and sets the forwarding default to accept when it found any. It answers a
// RulesInUseError, and changes nothing, while another process holds the sign.
//
// With rules and no holder it first watches the sign for RulesWatch, because an engine can run
// without it: a process that had the sign when the engine started may have ended just now. The
// engine takes it within a second, and the removal is then refused. waits is called once before
// that, so that the caller can say why nothing happens. Without rules it answers at once.
//
// It works with the sign for rulesWorkMax at most, and then stops as after a refusal half way.
//
// An SA goes before the tunnel entry that names it: without the SA that entry drops, and
// without the entry nothing says any more that the SA is Ze's. What drops goes last, after the
// forwarding default. So a removal that fails half way leaves a rule that the next one finds,
// and the answer has what went until then.
func RemoveKernelRules(waits func()) (RemovedRules, error) {
	var removed RemovedRules
	if holder, held := findRulesHolder(); held {
		return removed, &RulesInUseError{Holder: holder}
	}
	found, err := findKernelRules()
	if errors.Is(err, unix.EPROTONOSUPPORT) {
		// A kernel without XFRM holds no policy.
		return removed, nil
	}
	if err != nil {
		return removed, err
	}
	if found.count() == 0 {
		return removed, nil
	}
	waits()
	if holder, held := watchRulesSign(rulesWatch); held {
		return removed, &RulesInUseError{Holder: holder}
	}
	sign, err := takeRulesSign(0)
	if err != nil {
		return removed, err
	}
	defer sign.Close()
	limit := workTime{end: rulesNow().Add(rulesWorkMax)}
	// Again, because an engine can have come and gone during the watch.
	if found, err = findKernelRules(); err != nil {
		return removed, err
	}
	if found.count() == 0 {
		return removed, nil
	}
	if err := removed.takePolicies(limit, found.passes); err != nil {
		return removed, err
	}
	if err := removed.takeSAsOf(limit, found.tunnels); err != nil {
		return removed, err
	}
	if err := removed.takePolicies(limit, found.tunnels); err != nil {
		return removed, err
	}
	if err := removed.acceptForwarding(limit); err != nil {
		return removed, err
	}
	if err := removed.takePolicies(limit, found.drops); err != nil {
		return removed, err
	}
	return removed, nil
}

func (r *RemovedRules) takePolicies(limit workTime, policies []netlink.XfrmPolicy) error {
	// No ledger of this process has a record of them.
	var reader xfrmBackend
	for i := range policies {
		p := &policies[i]
		if err := limit.left(); err != nil {
			return err
		}
		if err := xfrmPolicyDel(p); err != nil && !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("delete the policy %s -> %s, index %d: %w", p.Src, p.Dst, p.Index, err)
		}
		r.Policies = append(r.Policies, reader.policyInfoFromKernel(p))
	}
	return nil
}

func (r *RemovedRules) takeSAsOf(limit workTime, tunnels []netlink.XfrmPolicy) error {
	states, err := sasOfTunnels(tunnels)
	if err != nil {
		return err
	}
	for i := range states {
		s := &states[i]
		if err := limit.left(); err != nil {
			return err
		}
		if err := deleteKernelSA(s); err != nil {
			return err
		}
		r.SAs = append(r.SAs, saInfoFromState(s))
	}
	return nil
}

// sasOfTunnels lists the SAs that one of the tunnel entries names.
func sasOfTunnels(tunnels []netlink.XfrmPolicy) ([]netlink.XfrmState, error) {
	if len(tunnels) == 0 {
		return nil, nil
	}
	states, err := xfrmStateList(netlink.FAMILY_ALL)
	if err != nil {
		return nil, fmt.Errorf("list the kernel's SAs: %w", err)
	}
	var named []netlink.XfrmState
	for i := range states {
		for j := range tunnels {
			if tunnelEntryNames(&tunnels[j], &states[i]) {
				named = append(named, states[i])
				break
			}
		}
	}
	return named, nil
}

func deleteKernelSA(s *netlink.XfrmState) error {
	err := xfrmStateDel(&netlink.XfrmState{Dst: s.Dst, Proto: s.Proto, Spi: s.Spi, Mark: s.Mark})
	if errors.Is(err, unix.ESRCH) {
		// It ran out of its lifetime meanwhile.
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete the SA to %s with SPI %#x: %w", s.Dst, uint32(s.Spi), err)
	}
	return nil
}

// acceptForwarding sets the forwarding default to accept when it blocks. A kernel that does not
// know the request forwards by default, so nothing is to be set there.
func (r *RemovedRules) acceptForwarding(limit workTime) error {
	defaults, err := xfrmDefaultsRead()
	if forwardDefaultUnsupported(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if defaults.fwd == xfrmDefaultAccept {
		return nil
	}
	if err := limit.left(); err != nil {
		return err
	}
	if err := xfrmDefaultWrite(xfrmDefaultAccept); err != nil {
		return err
	}
	r.ForwardingAccepted = true
	return nil
}

// forwardDefaultUnsupported reports the answers of a kernel without the request for the default
// policy, the ones that xfrmForwardDefaultRefusal names.
func forwardDefaultUnsupported(err error) bool {
	for _, errno := range []syscall.Errno{unix.EINVAL, unix.EPROTONOSUPPORT, unix.ENOPROTOOPT, unix.EOPNOTSUPP} {
		if errors.Is(err, errno) {
			return true
		}
	}
	return false
}

// The doctor asks the host through these, so that a test can answer for it.
var (
	doctorRulesHolder = findRulesHolder
	doctorKernelRules = findKernelRules
)

const startZeFix = "sudo systemctl start ze"

// holderFix is the command that shows more of a process with the sign.
func holderFix(h RulesHolder) string {
	if h.PID == 0 {
		return "sudo ss -xlp"
	}
	return "ps -fp " + strconv.Itoa(h.PID)
}

// checkOldKernelRules reports that the kernel holds rules of Ze's IPsec while no engine uses
// them. Ze does not remove them: it cannot be certain that the operator wants no tunnel any
// more, and without the rules the traffic of a wanted tunnel leaves in the clear.
func checkOldKernelRules(inDaemon bool) []diagnostic.Diagnostic {
	holder, held := doctorRulesHolder()
	if held && holder.Trusted {
		return nil
	}
	rules, err := doctorKernelRules()
	if errors.Is(err, unix.EPERM) && !inDaemon {
		return []diagnostic.Diagnostic{{
			Code: codeDoctorIPsecOldRulesKept, Severity: diagnostic.SeverityInfo,
			Message: "Ze cannot read the IPsec rules of the kernel without the right to do so (CAP_NET_ADMIN). " +
				"So it cannot tell whether an earlier Ze left rules there that drop traffic.",
			Fix: "sudo ze doctor",
		}}
	}
	// refuse-by-default: guards init -- a kernel without XFRM holds no rules, and a daemon without the right to read them cannot be given it by the person who asks: `sudo ze doctor` is where the question has an answer
	if err != nil {
		return nil
	}
	if rules.count() == 0 {
		return nil
	}
	if held {
		return []diagnostic.Diagnostic{{
			Code: codeDoctorIPsecOldRulesKept, Severity: diagnostic.SeverityWarning,
			Message: "the kernel holds IPsec rules of Ze, and Ze cannot tell whether an IPsec engine uses them: " + holder.String() +
				" has the name by which an engine says so, and it runs neither as root nor as the user of Ze. " +
				"If no engine uses the rules, they drop the traffic of the tunnels that they were made for. Find out what that process is, and stop it if it is no Ze.",
			Fix: holderFix(holder),
		}}
	}
	// An engine that started meanwhile can have made these rules.
	if _, started := doctorRulesHolder(); started {
		return nil
	}
	start := startZeFix
	if inDaemon {
		start = "correct `vpn ipsec` and commit"
	}
	return []diagnostic.Diagnostic{{
		Code: codeDoctorIPsecOldRulesKept, Severity: diagnostic.SeverityWarning,
		Message: "the kernel still holds the IPsec rules of an earlier Ze, and no IPsec engine uses them. " +
			"They drop the traffic of its tunnels, and with `unmatched discard` all other traffic that no entry lets pass. " +
			"Ze does not remove them by itself, because it cannot be certain that you want no tunnel any more. " +
			"If you want the tunnels, start Ze, or correct `vpn ipsec` when Ze runs without it. " +
			"If you want to send this traffic without protection, remove the rules.",
		Fix: start + "\nor, to send this traffic without protection:\n" + RemoveKernelRulesCommand,
	}}
}
