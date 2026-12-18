// Design: docs/architecture/firewall/README.md -- nftables read-back of ze_* tables
// Related: backend_linux.go -- ListTables entry point that drives this file
// Related: lower_linux.go -- forward path; raise* helpers are the inverses here

//go:build linux

package firewallnft

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// readTables walks every ze_* table in the kernel and reconstructs the
// firewall.Table tree (chains + terms + sets + flowtables) so CLI
// `show` commands see more than table headers. Term matches and
// actions are NOT reverse-lowered: the kernel-side expressions don't
// carry enough metadata to unambiguously name the original ze Match /
// Action, so we preserve the term name (read from Rule.UserData) and
// leave the body empty. Operators who need the body consult config.
func (b *backend) readTables() ([]firewall.Table, error) {
	kernelTables, err := b.conn.ListTables()
	if err != nil {
		return nil, fmt.Errorf("firewallnft: list tables: %w", err)
	}

	var result []firewall.Table
	for _, kt := range kernelTables {
		if !strings.HasPrefix(kt.Name, zeTablePrefix) {
			continue
		}
		family, err := raiseFamily(kt.Family)
		if err != nil {
			return nil, fmt.Errorf("firewallnft: table %q: %w", kt.Name, err)
		}
		t := firewall.Table{
			Name:   kt.Name,
			Family: family,
		}
		if err := b.fillChains(kt, &t); err != nil {
			return nil, err
		}
		if err := b.fillSets(kt, &t); err != nil {
			return nil, err
		}
		if err := b.fillFlowtables(kt, &t); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, nil
}

func (b *backend) fillChains(kt *nftables.Table, t *firewall.Table) error {
	chains, err := b.conn.ListChainsOfTableFamily(kt.Family)
	if err != nil {
		return fmt.Errorf("firewallnft: list chains: %w", err)
	}
	tableChains := make([]*nftables.Chain, 0, len(chains))
	helperChains := make([]*nftables.Chain, 0)
	for _, kc := range chains {
		if kc.Table == nil {
			continue
		}
		if kc.Table.Name != kt.Name {
			continue
		}
		if firewall.IsDynamicHelperChain(kc.Name) {
			helperChains = append(helperChains, kc)
			continue
		}
		tableChains = append(tableChains, kc)
	}

	rulesByChain := make(map[string][]*nftables.Rule, len(tableChains)+len(helperChains))
	needsHelpers := false
	for _, kc := range tableChains {
		rules, err := b.conn.GetRules(kt, kc)
		if err != nil {
			return fmt.Errorf("firewallnft: get rules for chain %q: %w", kc.Name, err)
		}
		rulesByChain[kc.Name] = rules
		if !needsHelpers {
			for _, r := range rules {
				if len(r.UserData) == 0 && firewall.IsDynamicHelperChain(ruleJumpTarget(r)) {
					needsHelpers = true
					break
				}
			}
		}
	}
	if needsHelpers {
		for _, hc := range helperChains {
			rules, err := b.conn.GetRules(kt, hc)
			if err != nil {
				return fmt.Errorf("firewallnft: get rules for chain %q: %w", hc.Name, err)
			}
			rulesByChain[hc.Name] = rules
		}
	}

	t.Chains = append(t.Chains, raiseTableChains(kt.Family, tableChains, rulesByChain)...)
	return nil
}

// raiseTableChains converts kernel chains and their rules into operator
// firewall.Chain entries, skipping synthetic _ze_dyn_ helper chains so
// ListTables stays aligned 1:1 with LastApplied for AuditTables and drift
// checks (AC-15). When an operator jump rule omits UserData because its term
// lowered through _ze_dyn_ helper chains, the operator term name is recovered
// from the target action helper rule. Consecutive rules sharing the same
// non-empty UserData term name (such as IPv4/IPv6 rules split from a single
// family inet TProxy or SetDSCP term) collapse back into one raised Term while
// unnamed foreign rules ("") and non-consecutive names stay separate.
func raiseTableChains(family nftables.TableFamily, chains []*nftables.Chain, rulesByChain map[string][]*nftables.Rule) []firewall.Chain {
	out := make([]firewall.Chain, 0, len(chains))
	for _, kc := range chains {
		if firewall.IsDynamicHelperChain(kc.Name) {
			continue
		}
		c := firewall.Chain{Name: kc.Name}
		if kc.Hooknum != nil && kc.Priority != nil {
			c.IsBase = true
			if hook, ok := raiseHook(kc.Hooknum, family); ok {
				c.Hook = hook
			}
			if pol, ok := raisePolicy(kc.Policy); ok {
				c.Policy = pol
			}
			if ct, ok := raiseChainType(kc.Type); ok {
				c.Type = ct
			}
			c.Priority = int32(*kc.Priority)
		}
		for _, r := range rulesByChain[kc.Name] {
			name := string(r.UserData)
			if name == "" {
				target := ruleJumpTarget(r)
				if firewall.IsDynamicHelperChain(target) {
					if helperRules := collectDynamicHelperRules(target, rulesByChain); len(helperRules) > 0 {
						name = string(helperRules[0].UserData)
					}
				}
			}
			if isConsecutiveSplitTerm(c.Terms, name) {
				if pairMatches := raisePairLookupMatches(r.Exprs); len(pairMatches) > 0 {
					c.Terms[len(c.Terms)-1].Matches = append(c.Terms[len(c.Terms)-1].Matches, pairMatches...)
				}
				continue
			}
			c.Terms = append(c.Terms, raiseRule(r, name))
		}
		out = append(out, c)
	}
	return out
}

// raiseRule converts a single kernel nftables.Rule and its resolved term name
// into a firewall.Term, decoding concatenated (source, destination) pair lookup
// sequences back into MatchInSet{MatchField: SetFieldSrcDstAddr} predicates.
func raiseRule(r *nftables.Rule, name string) firewall.Term {
	if r == nil {
		return firewall.Term{Name: name}
	}
	return firewall.Term{
		Name:    name,
		Matches: raisePairLookupMatches(r.Exprs),
	}
}

// raisePairLookupMatches decodes IPv4 (NFT_REG32_00 + NFT_REG32_01 + Lookup)
// and IPv6 (NFT_REG_1 + NFT_REG_2 + Lookup) concatenated pair lookup sequences
// back into firewall.MatchInSet predicates.
func raisePairLookupMatches(exprs []expr.Any) []firewall.Match {
	var matches []firewall.Match
	for i := 0; i+2 < len(exprs); i++ {
		p1, ok := exprs[i].(*expr.Payload)
		if !ok {
			continue
		}
		p2, ok := exprs[i+1].(*expr.Payload)
		if !ok {
			continue
		}
		lk, ok := exprs[i+2].(*expr.Lookup)
		if !ok {
			continue
		}
		if lk.SetName == "" {
			continue
		}
		if isIPv4PairLookupExprs(p1, p2, lk) || isIPv6PairLookupExprs(p1, p2, lk) {
			matches = append(matches, firewall.MatchInSet{
				SetName:    lk.SetName,
				MatchField: firewall.SetFieldSrcDstAddr,
				Invert:     lk.Invert,
			})
			i += 2
		}
	}
	return matches
}

func isIPv4PairLookupExprs(p1, p2 *expr.Payload, lk *expr.Lookup) bool {
	if p1.Base != expr.PayloadBaseNetworkHeader {
		return false
	}
	if p2.Base != expr.PayloadBaseNetworkHeader {
		return false
	}
	// Linux nft_dump_register canonicalizes NFT_REG32_00 (8) to NFT_REG_1 (1)
	// on netlink dump while keeping NFT_REG32_01 (9) unchanged.
	if p1.DestRegister != unix.NFT_REG32_00 && p1.DestRegister != unix.NFT_REG_1 {
		return false
	}
	if p1.Offset != 12 {
		return false
	}
	if p1.Len != 4 {
		return false
	}
	if p2.DestRegister != unix.NFT_REG32_01 {
		return false
	}
	if p2.Offset != 16 {
		return false
	}
	if p2.Len != 4 {
		return false
	}
	if lk.SourceRegister == unix.NFT_REG32_00 {
		return true
	}
	return lk.SourceRegister == unix.NFT_REG_1
}

func isIPv6PairLookupExprs(p1, p2 *expr.Payload, lk *expr.Lookup) bool {
	if p1.Base != expr.PayloadBaseNetworkHeader {
		return false
	}
	if p2.Base != expr.PayloadBaseNetworkHeader {
		return false
	}
	if p1.DestRegister != unix.NFT_REG_1 {
		return false
	}
	if p1.Offset != 8 {
		return false
	}
	if p1.Len != 16 {
		return false
	}
	if p2.DestRegister != unix.NFT_REG_2 {
		return false
	}
	if p2.Offset != 24 {
		return false
	}
	if p2.Len != 16 {
		return false
	}
	return lk.SourceRegister == unix.NFT_REG_1
}

func isConsecutiveSplitTerm(terms []firewall.Term, name string) bool {
	if name == "" {
		return false
	}
	if len(terms) == 0 {
		return false
	}
	return terms[len(terms)-1].Name == name
}

func (b *backend) fillSets(kt *nftables.Table, t *firewall.Table) error {
	sets, err := b.conn.GetSets(kt)
	if err != nil {
		return fmt.Errorf("firewallnft: get sets: %w", err)
	}
	for _, ks := range sets {
		if ks.Anonymous {
			continue
		}
		elems, err := b.conn.GetSetElements(ks)
		if err != nil {
			return fmt.Errorf("firewallnft: get elements for set %q: %w", ks.Name, err)
		}
		t.Sets = append(t.Sets, raiseKernelSet(ks, elems))
	}
	return nil
}

// ReadDynamicSetElements reads the live kernel elements (with remaining
// Expires durations) of one named dynamic set in tableName. Used by
// `show firewall group` and `show firewall ruleset` because packet-learned
// entries live only in the kernel and never in LastApplied (AC-15).
func (b *backend) ReadDynamicSetElements(tableName string, family firewall.TableFamily, setName string) ([]firewall.SetElement, error) {
	nftFam, err := lowerFamily(family)
	if err != nil {
		return nil, err
	}
	kt := &nftables.Table{Name: tableName, Family: nftFam}
	ks, err := b.conn.GetSetByName(kt, setName)
	if err != nil {
		return nil, fmt.Errorf("firewallnft: get set %q in table %q: %w", setName, tableName, asKernelTimeout(err))
	}
	elems, err := b.conn.GetSetElements(ks)
	if err != nil {
		return nil, fmt.Errorf("firewallnft: get elements for set %q in table %q: %w", setName, tableName, asKernelTimeout(err))
	}
	raised := raiseKernelSetWithExpires(ks, elems, true).Elements
	slices.SortFunc(raised, func(a, b firewall.SetElement) int {
		return strings.Compare(a.Value, b.Value)
	})
	return raised, nil
}

// readLiveSetFromKernel reads one named kernel set (with decoded unary or concatenated
// pair elements and remaining Expires durations) for live `show firewall group`
// and `show firewall ruleset` inspection of SetFlagExternal and SetFlagDynamic
// sets. Unary interval address sets are decoded from raw half-open kernel
// bounds into clean CIDR/host elements.
func (b *backend) readLiveSetFromKernel(tableName string, family firewall.TableFamily, setName string) (firewall.Set, error) {
	nftFam, err := lowerFamily(family)
	if err != nil {
		return firewall.Set{}, err
	}
	kt := &nftables.Table{Name: tableName, Family: nftFam}
	ks, err := b.conn.GetSetByName(kt, setName)
	if err != nil {
		return firewall.Set{}, fmt.Errorf("firewallnft: get set %q in table %q: %w", setName, tableName, asKernelTimeout(err))
	}
	elems, err := b.conn.GetSetElements(ks)
	if err != nil {
		return firewall.Set{}, fmt.Errorf("firewallnft: get elements for set %q in table %q: %w", setName, tableName, asKernelTimeout(err))
	}
	raised := raiseKernelSetWithExpires(ks, elems, true)
	if ks.Interval {
		if raised.Type == firewall.SetTypeIPv4 {
			raised.Elements = raiseAddressIntervalElements(raised.Type, elems)
			return raised, nil
		}
		if raised.Type == firewall.SetTypeIPv6 {
			raised.Elements = raiseAddressIntervalElements(raised.Type, elems)
			return raised, nil
		}
	}
	if len(raised.Elements) > 1 {
		slices.SortFunc(raised.Elements, func(a, b firewall.SetElement) int {
			return strings.Compare(a.Value, b.Value)
		})
	}
	return raised, nil
}

// raiseKernelSet converts a kernel *nftables.Set and its raw elements into a
// firewall.Set, preserving flags, Size, set-level Timeout, and per-element
// Timeout (plus remaining Expires durations for dynamic sets). Concatenated
// pair sets decode their inclusive PIPAPO [Key, KeyEnd] elements into
// PairElements.
func raiseKernelSet(ks *nftables.Set, elems []nftables.SetElement) firewall.Set {
	return raiseKernelSetWithExpires(ks, elems, false)
}

func raiseKernelSetWithExpires(ks *nftables.Set, elems []nftables.SetElement, includeTimeoutExpires bool) firewall.Set {
	s := firewall.Set{
		Name:    ks.Name,
		Size:    ks.Size,
		Timeout: clampDurationSeconds(ks.Timeout),
	}
	if typ, ok := raiseSetType(ks.KeyType); ok {
		s.Type = typ
	}
	if ks.Interval {
		s.Flags |= firewall.SetFlagInterval
	}
	if ks.HasTimeout {
		s.Flags |= firewall.SetFlagTimeout
	}
	if ks.Constant {
		s.Flags |= firewall.SetFlagConstant
	}
	if ks.Dynamic {
		s.Flags |= firewall.SetFlagDynamic
	}
	if isPairSetType(s.Type) {
		s.PairElements = raisePairIntervalElements(s.Type, elems)
		return s
	}
	if s.Type == firewall.SetTypeInetService && ks.Interval {
		s.Elements = raisePortIntervalElements(elems)
		return s
	}
	for i := range elems {
		el := &elems[i]
		var expires time.Duration
		if ks.Dynamic {
			expires = el.Expires
		} else if includeTimeoutExpires && ks.HasTimeout {
			expires = el.Expires
		}
		s.Elements = append(s.Elements, firewall.SetElement{
			Value:       decodeSetElementKey(s.Type, el.Key),
			Timeout:     clampDurationSeconds(el.Timeout),
			Expires:     expires,
			IntervalEnd: el.IntervalEnd,
		})
	}
	return s
}

// raisePairIntervalElements decodes PIPAPO inclusive [Key, KeyEnd] elements
// (and single-host elements omitting KeyEnd) into canonically sorted
// firewall.SetElementPair CIDR tuples.
func raisePairIntervalElements(st firewall.SetType, elems []nftables.SetElement) []firewall.SetElementPair {
	half := 4
	if st == firewall.SetTypeIPv6Pair {
		half = 16
	}
	full := half * 2
	var out []firewall.SetElementPair
	for i := range elems {
		el := &elems[i]
		if el.IntervalEnd {
			continue
		}
		if len(el.Key) != full {
			continue
		}
		endKey := el.KeyEnd
		if len(endKey) == 0 {
			endKey = el.Key
		}
		if len(endKey) != full {
			continue
		}
		srcFirst, ok := netip.AddrFromSlice(el.Key[:half])
		if !ok {
			continue
		}
		dstFirst, ok := netip.AddrFromSlice(el.Key[half:])
		if !ok {
			continue
		}
		srcLast, ok := netip.AddrFromSlice(endKey[:half])
		if !ok {
			continue
		}
		dstLast, ok := netip.AddrFromSlice(endKey[half:])
		if !ok {
			continue
		}
		srcPrefixes := firewall.DecomposeRangeToCIDRs(srcFirst, srcLast)
		dstPrefixes := firewall.DecomposeRangeToCIDRs(dstFirst, dstLast)
		for _, sp := range srcPrefixes {
			for _, dp := range dstPrefixes {
				out = append(out, firewall.SetElementPair{Src: sp, Dst: dp})
			}
		}
	}
	slices.SortFunc(out, compareRaisedPairElement)
	return slices.Compact(out)
}

func compareRaisedPairElement(a, b firewall.SetElementPair) int {
	if c := a.Src.Addr().Compare(b.Src.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Src.Bits(), b.Src.Bits()); c != 0 {
		return c
	}
	if c := a.Dst.Addr().Compare(b.Dst.Addr()); c != 0 {
		return c
	}
	return cmp.Compare(a.Dst.Bits(), b.Dst.Bits())
}

// raiseAddressIntervalElements reconstructs inclusive CIDR prefix / host
// strings from raw half-open [start, exclusiveEnd) kernel interval elements of
// an IPv4 or IPv6 set, skipping leading zero IntervalEnd sentinels emitted by
// nft_rbtree and closing unclosed trailing starts at the top of the address
// space.
func raiseAddressIntervalElements(st firewall.SetType, elems []nftables.SetElement) []firewall.SetElement {
	wantLen := 4
	maxAddr := netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xff})
	if st == firewall.SetTypeIPv6 {
		wantLen = 16
		maxAddr = netip.AddrFrom16([16]byte{
			0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
			0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		})
	}
	type addrBound struct {
		addr    netip.Addr
		end     bool
		timeout uint32
		expires time.Duration
	}
	bounds := make([]addrBound, 0, len(elems))
	for i := range elems {
		el := &elems[i]
		if len(el.Key) != wantLen {
			continue
		}
		addr, ok := netip.AddrFromSlice(el.Key)
		if !ok {
			continue
		}
		bounds = append(bounds, addrBound{
			addr:    addr,
			end:     el.IntervalEnd,
			timeout: clampDurationSeconds(el.Timeout),
			expires: el.Expires,
		})
	}
	if len(bounds) == 0 {
		return nil
	}
	slices.SortFunc(bounds, func(a, b addrBound) int {
		if c := a.addr.Compare(b.addr); c != 0 {
			return c
		}
		if a.end == b.end {
			return 0
		}
		if a.end {
			return -1
		}
		return 1
	})
	var out []firewall.SetElement
	inRange := false
	var start netip.Addr
	var startTimeout uint32
	var startExpires time.Duration
	appendRange := func(lo, hi netip.Addr, timeout uint32, expires time.Duration) {
		for _, p := range firewall.DecomposeRangeToCIDRs(lo, hi) {
			val := p.String()
			if p.IsSingleIP() {
				val = p.Addr().String()
			}
			out = append(out, firewall.SetElement{
				Value:   val,
				Timeout: timeout,
				Expires: expires,
			})
		}
	}
	for _, b := range bounds {
		if b.end {
			if inRange && b.addr.Compare(start) > 0 {
				appendRange(start, b.addr.Prev(), startTimeout, startExpires)
			}
			inRange = false
			continue
		}
		start = b.addr
		startTimeout = b.timeout
		startExpires = b.expires
		inRange = true
	}
	if inRange {
		appendRange(start, maxAddr, startTimeout, startExpires)
	}
	return out
}

func clampDurationSeconds(d time.Duration) uint32 {
	if d <= 0 {
		return 0
	}
	secs := d / time.Second
	if secs > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(secs)
}

// raisePortIntervalElements reconstructs inclusive port and lo-hi range strings
// ("80", "8080-8090", "60000-65535") from the half-open [Lo, Hi+1) elements
// returned by the kernel for an inet-service interval set. Leading 0x0000
// IntervalEnd sentinels emitted by nft_rbtree are skipped, and an unclosed
// trailing start element represents a range reaching port 65535.
func raisePortIntervalElements(elems []nftables.SetElement) []firewall.SetElement {
	type portBound struct {
		port    uint16
		end     bool
		timeout uint32
	}
	bounds := make([]portBound, 0, len(elems))
	for i := range elems {
		el := &elems[i]
		if len(el.Key) != 2 {
			continue
		}
		var timeout uint32
		if el.Timeout > 0 {
			timeout = uint32(el.Timeout / time.Second)
		}
		bounds = append(bounds, portBound{
			port:    binary.BigEndian.Uint16(el.Key),
			end:     el.IntervalEnd,
			timeout: timeout,
		})
	}
	if len(bounds) == 0 {
		return nil
	}
	slices.SortFunc(bounds, func(a, b portBound) int {
		if a.port != b.port {
			if a.port < b.port {
				return -1
			}
			return 1
		}
		if a.end == b.end {
			return 0
		}
		if a.end {
			return -1
		}
		return 1
	})
	var out []firewall.SetElement
	var tb textbuf.Buffer
	inRange := false
	var start uint16
	var startTimeout uint32
	for _, b := range bounds {
		if b.end {
			if inRange {
				if b.port > start {
					out = append(out, formatInclusivePortElement(&tb, start, b.port-1, startTimeout))
				}
				inRange = false
			}
			continue
		}
		start = b.port
		startTimeout = b.timeout
		inRange = true
	}
	if inRange {
		out = append(out, formatInclusivePortElement(&tb, start, math.MaxUint16, startTimeout))
	}
	return out
}

func formatInclusivePortElement(tb *textbuf.Buffer, lo, hi uint16, timeout uint32) firewall.SetElement {
	tb.Reset().Uint16(lo)
	if lo != hi {
		tb.Byte('-').Uint16(hi)
	}
	return firewall.SetElement{
		Value:   tb.String(),
		Timeout: timeout,
	}
}

func (b *backend) fillFlowtables(kt *nftables.Table, t *firewall.Table) error {
	fts, err := b.conn.ListFlowtables(kt)
	if err != nil {
		return fmt.Errorf("firewallnft: list flowtables: %w", err)
	}
	for _, kft := range fts {
		ft := firewall.Flowtable{
			Name:    kft.Name,
			Devices: append([]string(nil), kft.Devices...),
		}
		if kft.Hooknum != nil {
			if hook, ok := raiseFlowtableHook(kft.Hooknum); ok {
				ft.Hook = hook
			}
		}
		if kft.Priority != nil {
			ft.Priority = int32(*kft.Priority)
		}
		t.Flowtables = append(t.Flowtables, ft)
	}
	return nil
}

// raiseHook maps the kernel hook number back to the ze ChainHook enum.
// The hook number space overlaps between the INET and NETDEV families
// (e.g. NF_INET_LOCAL_IN and NF_NETDEV_INGRESS are both 0), so the
// family is needed to disambiguate. An unknown combination surfaces as
// HookUnspecified + false.
func raiseHook(h *nftables.ChainHook, family nftables.TableFamily) (firewall.ChainHook, bool) {
	if h == nil {
		return 0, false
	}
	num := uint32(*h)
	if family == nftables.TableFamilyARP {
		switch *h {
		case nfARPIn:
			return firewall.HookInput, true
		case nfARPOut:
			return firewall.HookOutput, true
		}
		return 0, false
	}
	if family == nftables.TableFamilyNetdev {
		switch num {
		case unix.NF_NETDEV_INGRESS:
			return firewall.HookIngress, true
		case unix.NF_NETDEV_EGRESS:
			return firewall.HookEgress, true
		}
		return 0, false
	}
	switch num {
	case unix.NF_INET_LOCAL_IN:
		return firewall.HookInput, true
	case unix.NF_INET_LOCAL_OUT:
		return firewall.HookOutput, true
	case unix.NF_INET_FORWARD:
		return firewall.HookForward, true
	case unix.NF_INET_PRE_ROUTING:
		return firewall.HookPrerouting, true
	case unix.NF_INET_POST_ROUTING:
		return firewall.HookPostrouting, true
	}
	return 0, false
}

// raiseFlowtableHook is a separate function because flowtables only
// use the ingress hook value; any other number implies a future kernel
// extension we don't model yet.
func raiseFlowtableHook(h *nftables.FlowtableHook) (firewall.ChainHook, bool) {
	if h == nil {
		return 0, false
	}
	if *h == unix.NF_NETDEV_INGRESS {
		return firewall.HookIngress, true
	}
	return 0, false
}

func raisePolicy(p *nftables.ChainPolicy) (firewall.Policy, bool) {
	if p == nil {
		return 0, false
	}
	switch *p {
	case nftables.ChainPolicyAccept:
		return firewall.PolicyAccept, true
	case nftables.ChainPolicyDrop:
		return firewall.PolicyDrop, true
	default:
		// Kernel policies are open; leave unrecognized values unrepresented.
		return 0, false
	}
}

func raiseChainType(ct nftables.ChainType) (firewall.ChainType, bool) {
	switch ct {
	case nftables.ChainTypeFilter:
		return firewall.ChainFilter, true
	case nftables.ChainTypeNAT:
		return firewall.ChainNAT, true
	case nftables.ChainTypeRoute:
		return firewall.ChainRoute, true
	default:
		// Kernel chain types are open; leave unrecognized values unrepresented.
		return 0, false
	}
}

// raiseSetType compares the kernel-reported SetDatatype name to the
// names baked into google/nftables' type table. A mismatch (e.g. a
// concatenated type we didn't emit) surfaces as false.
func raiseSetType(sd nftables.SetDatatype) (firewall.SetType, bool) {
	switch sd.Name {
	case nftables.TypeIPAddr.Name:
		return firewall.SetTypeIPv4, true
	case nftables.TypeIP6Addr.Name:
		return firewall.SetTypeIPv6, true
	case nftables.TypeEtherAddr.Name:
		return firewall.SetTypeEther, true
	case nftables.TypeInetService.Name:
		return firewall.SetTypeInetService, true
	case nftables.TypeMark.Name:
		return firewall.SetTypeMark, true
	case nftables.TypeIFName.Name:
		return firewall.SetTypeIfname, true
	case concatTypeNameIPv4Pair:
		return firewall.SetTypeIPv4Pair, true
	case concatTypeNameIPv6Pair:
		return firewall.SetTypeIPv6Pair, true
	}
	return 0, false
}
