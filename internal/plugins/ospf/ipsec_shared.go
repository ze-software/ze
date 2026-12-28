// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- OSPFv3 instances on one interface share its IPsec
// Related: ipsec_install.go -- ipsecDataplane, and the installer each instance has
// Related: config_ipsec.go -- shareInterfaceIPsec, which gives the instances one ipsec block
// RFC: standards/rfc/short/rfc5838.md -- Section 4, one Security Association for every instance

package ospf

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"sync"
	"syscall"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

// ipsecSAIdentity is what every SA of one ipsec block has. Interfaces with the same one
// share their SAs.
type ipsecSAIdentity struct {
	spi   uint32
	proto uint8
}

type sharedReqID struct {
	id    uint32
	users int
}

// sharedIPsecDataplane is the ipsecDataplane every OSPFv3 instance of this router installs
// through. It counts the users of an entry, which are the instances on one interface and
// the interfaces that share an SPI, so the first one adds it to the kernel and the last one
// deletes it.
//
// RFC 5838 Section 4: "When multiple OSPFv3 instances use the same interface, they all MUST use the same Security Association (SA), since the SA selectors do not provide selection based on data in OSPFv3 Header fields (e.g., the Instance ID)."
//
// Safe for concurrent use.
type sharedIPsecDataplane struct {
	source func() (ipsecDataplane, error)

	mu       sync.Mutex
	states   map[sharedStateKey]*sharedState
	policies map[sharedPolicyKey]*sharedPolicy
	reqIDs   map[ipsecSAIdentity]*sharedReqID
	swept    bool // removeLeftovers is done
}

// sharedStateKey is what makes a kernel SA distinct: a second one with it is refused.
type sharedStateKey struct {
	dst   netip.Addr
	spi   uint32
	proto uint8
}

type sharedState struct {
	params dataplane.SAParams
	users  int
}

// sharedPolicyKey is the part of an OSPF policy's identity that differs across
// directions, interfaces, and policy roles (PolicyRoleOSPF PROTECT vs
// PolicyRoleOSPFCatchAll DISCARD). Including role keeps PROTECT and DISCARD refcounted
// independently even though they share the same kernel (dir, ifindex, proto 89) selector.
type sharedPolicyKey struct {
	dir     dataplane.SADir
	ifindex int
	role    dataplane.PolicyRole
}

type sharedPolicy struct {
	params dataplane.SPParams
	users  int
}

func newSharedIPsecDataplane(source func() (ipsecDataplane, error)) *sharedIPsecDataplane {
	return &sharedIPsecDataplane{
		source:   source,
		states:   make(map[sharedStateKey]*sharedState),
		policies: make(map[sharedPolicyKey]*sharedPolicy),
		reqIDs:   make(map[ipsecSAIdentity]*sharedReqID),
	}
}

// claimReqID answers the one reqid of an SPI and protocol: that of ifindex when no other
// SPI and protocol has it, and the next free one when one has. The reqid is what the
// kernel compares to decide whether a packet's SA meets a requirement, so no two of them
// share one while either is in use. releaseReqID MUST follow once per claim.
//
// RFC 4552 Section 8: "The user SHOULD be given the choice of sharing the same SA among
// multiple interfaces or using a unique SA per interface."
func (s *sharedIPsecDataplane) claimReqID(spi uint32, proto uint8, ifindex int) uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	identity := ipsecSAIdentity{spi: spi, proto: proto}
	if held, ok := s.reqIDs[identity]; ok {
		held.users++
		return held.id
	}
	taken := make(map[uint32]bool, len(s.reqIDs))
	for _, held := range s.reqIDs {
		taken[held.id] = true
	}
	slot := uint32(ifindex)
	id := ipsecReqIDBase | slot&0xFFFF // In the range that isOSPFIPsecSA knows, for any index.
	for taken[id] {                    // Ends: taken holds one entry for each SPI in use, far below 65536.
		slot++
		id = ipsecReqIDBase | slot&0xFFFF
	}
	s.reqIDs[identity] = &sharedReqID{id: id, users: 1}
	return id
}

func (s *sharedIPsecDataplane) releaseReqID(spi uint32, proto uint8) {
	s.mu.Lock()
	defer s.mu.Unlock()
	identity := ipsecSAIdentity{spi: spi, proto: proto}
	held, ok := s.reqIDs[identity]
	if !ok {
		panic("BUG: release of an OSPF IPsec reqid that nothing claimed")
	}
	held.users--
	if held.users == 0 {
		delete(s.reqIDs, identity)
	}
}

// open is an installer's dpSource: it answers the shared dataplane once the kernel's is
// there and holds no OSPF SA or policy of an earlier Ze.
func (s *sharedIPsecDataplane) open() (ipsecDataplane, error) {
	dp, err := s.source()
	if err != nil {
		return nil, err
	}
	if err := s.removeLeftovers(dp); err != nil {
		return nil, err
	}
	return s, nil
}

// removeLeftovers deletes the OSPF SAs and policies that nothing uses: those of an earlier
// Ze that was killed, and those that RemoveSA and RemovePolicyParams could not delete. It
// looks once for each reason. The kernel accepts a packet for a socket when the reqid of
// its SA is the one the socket requires, and the SPI plays no part. The earlier Ze and this
// one take their reqids from the same interface indexes, so a packet under a key the
// operator replaced would pass. An SA that cannot be deleted is therefore an error.
//
// RFC 4552 Section 3: "OSPFv3 packets that are not protected with AH or ESP MUST be
// silently discarded."
func (s *sharedIPsecDataplane) removeLeftovers(dp ipsecDataplane) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.swept {
		return nil
	}
	installed, err := dp.ListSAs(0)
	if errors.Is(err, dataplane.ErrNotSupported) {
		// Only the kernel's backend keeps the SAs of a Ze that was killed and lists them.
		s.swept = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("look for security associations of OSPF that nothing uses: %w", err)
	}
	for i := range installed {
		sa := &installed[i]
		if !isOSPFIPsecSA(sa) {
			continue
		}
		if _, held := s.states[newSharedStateKey(sa.SPI, sa.Dst, sa.Proto)]; held {
			continue
		}
		if err := dp.RemoveSA(sa.SPI, sa.Dst, sa.Proto); err != nil && !ipsecEntryAbsent(err) {
			return fmt.Errorf("delete the security association to %s with spi %d, which nothing uses: %w", sa.Dst, sa.SPI, err)
		}
	}
	if err := s.removeLeftoverPoliciesLocked(dp); err != nil {
		return err
	}
	s.swept = true
	return nil
}

// removeLeftoverPoliciesLocked deletes the OSPF policies that nothing uses. One that stays
// drops every OSPF packet of an interface that has no ipsec block any more. No clear packet
// gets in through the delete: the policies of an interface that is secured are in
// s.policies, and any other interface with an ipsec block has no socket that OSPF reads.
// It gets one only with the requirement on it (installLocked). The caller holds s.mu.
func (s *sharedIPsecDataplane) removeLeftoverPoliciesLocked(dp ipsecDataplane) error {
	installed, err := dp.ListPolicies()
	if err != nil {
		return fmt.Errorf("look for security policies of OSPF that nothing uses: %w", err)
	}
	for i := range installed {
		policy, ours := ospfIPsecPolicy(&installed[i])
		if !ours {
			continue
		}
		if _, held := s.policies[sharedPolicyKey{dir: policy.Dir, ifindex: policy.IfIndex, role: policy.Role}]; held {
			continue
		}
		if err := dp.RemovePolicyParams(policy); err != nil && !ipsecEntryAbsent(err) {
			return fmt.Errorf("delete the %s security policy of interface index %d, which nothing uses: %w", xfrmDirName(policy.Dir), policy.IfIndex, err)
		}
		// If removing a leftover PROTECT policy in-process reinstated its displaced
		// OSPF catch-all DISCARD, remove that catch-all too unless held by an instance.
		if installed[i].Displaced.Role == dataplane.PolicyRoleOSPFCatchAll {
			catchAllKey := sharedPolicyKey{dir: policy.Dir, ifindex: policy.IfIndex, role: dataplane.PolicyRoleOSPFCatchAll}
			if _, catchAllHeld := s.policies[catchAllKey]; !catchAllHeld {
				catchAll := buildIPsecCatchAll(policy.IfIndex)
				for j := range catchAll {
					if catchAll[j].Dir != policy.Dir {
						continue
					}
					if err := dp.RemovePolicyParams(catchAll[j]); err != nil && !ipsecEntryAbsent(err) {
						return fmt.Errorf("delete the %s catch-all security policy of interface index %d, which nothing uses: %w", xfrmDirName(catchAll[j].Dir), catchAll[j].IfIndex, err)
					}
				}
			}
		}
	}
	return nil
}

// hasOSPFMarks reports whether an SA or a policy has the mode and a reqid of the range that
// OSPF gives all of its own. IKE's reqid is 1, outside the range.
func hasOSPFMarks(reqid uint32, mode uint8) bool {
	inRange := reqid >= ipsecReqIDBase && reqid <= ipsecReqIDMax
	return inRange && mode == dataplane.ModeTransport
}

// isOSPFIPsecSA reports whether an SA has the marks that buildIPsecSA gives every SA of
// OSPF and no other part of Ze gives any: a reqid in the OSPF range, transport mode, and no
// source address.
func isOSPFIPsecSA(sa *dataplane.SAInfo) bool {
	return hasOSPFMarks(sa.ReqID, sa.Mode) && sa.Src.IsUnspecified()
}

// ospfIPsecPolicy reports whether a listed policy is one that buildIPsecPolicies or
// buildIPsecCatchAll makes, and answers what deletes it.
//
// PROTECT policies carry OSPF marks (reqid in 0x054F0000..0x054FFFFF, transport mode),
// interface scope, proto 89, and ::/0 -> ::/0. Template-free PolicyRoleOSPFCatchAll
// DISCARD policies carry ReqID == 0, Mode == 0, and Role == PolicyRoleUnspecified across
// restarts, so they are matched directly by selector (Action == SPActionDiscard,
// Priority == PriorityUnmatched, UpperProto == 89, IfIndex > 0, IfID == 0, ::/0 -> ::/0).
func ospfIPsecPolicy(p *dataplane.PolicyInfo) (dataplane.SPParams, bool) {
	if p.PerSocket {
		return dataplane.SPParams{}, false // The requirement on a socket, which goes with it.
	}
	if p.IfIndex <= 0 {
		return dataplane.SPParams{}, false // For every interface, as those of IKE.
	}
	if p.IfID != 0 {
		return dataplane.SPParams{}, false // XFRM interface policies carry a non-zero if_id.
	}
	listed := dataplane.SPParams{
		Src: p.Src, Dst: p.Dst, SrcPort: p.SrcPort, DstPort: p.DstPort, Dir: p.Dir,
		UpperProto: p.UpperProto, IfIndex: p.IfIndex, IfID: p.IfID,
	}
	if p.Action == dataplane.SPActionDiscard &&
		p.Priority == dataplane.PriorityUnmatched &&
		p.UpperProto == ospfv3transport.Protocol {
		catchAll := buildIPsecCatchAll(p.IfIndex)
		for i := range catchAll {
			if dataplane.PolicySelectorsEqual(catchAll[i], listed) {
				return catchAll[i], true
			}
		}
		return dataplane.SPParams{}, false
	}
	if p.Action != dataplane.SPActionProtect {
		return dataplane.SPParams{}, false
	}
	if !hasOSPFMarks(p.ReqID, p.Mode) {
		return dataplane.SPParams{}, false
	}
	policies := buildIPsecPolicies(p.IfIndex, ipsecInterfaceConfig{})
	for i := range policies {
		if dataplane.PolicySelectorsEqual(policies[i], listed) {
			return policies[i], true
		}
	}
	return dataplane.SPParams{}, false
}

func newSharedStateKey(spi uint32, dst net.IP, proto uint8) sharedStateKey {
	addr, ok := netip.AddrFromSlice(dst)
	if !ok {
		panic("BUG: an OSPF IPsec SA has a destination that is not an address")
	}
	return sharedStateKey{dst: addr.Unmap(), spi: spi, proto: proto}
}

// InstallSA adds the SA, or counts one more instance on the SA it already added.
func (s *sharedIPsecDataplane) InstallSA(p dataplane.SAParams) error {
	dp, err := s.source()
	if err != nil {
		return err
	}
	key := newSharedStateKey(p.SPI, p.Dst, p.Proto)
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.states[key]
	if !ok {
		err := dp.InstallSA(p)
		if errors.Is(err, syscall.EEXIST) {
			// No instance of this process holds the SA, so an earlier Ze that did not stop
			// cleanly left it. Its key can be an old one.
			err = replaceSA(dp, p)
		}
		if err != nil {
			return err
		}
		s.states[key] = &sharedState{params: p, users: 1}
		return nil
	}
	if held.params.ReqID != p.ReqID {
		panic("BUG: two reqids for one OSPF IPsec SPI and protocol (claimReqID)")
	}
	if held.params.Dir != p.Dir {
		// Two links share the SA, and one address is this router's own on the first and a
		// neighbor's on the second. The kernel refuses a state with a direction for the
		// other one, so the state has none, as the two multicast ones. It verifies what
		// arrives, so it has the replay window of the inbound one.
		if p.Dir == dataplane.SADirOut {
			p.ReplayWin = held.params.ReplayWin
		}
		p.Dir = ipsecSharedDir
	}
	if !reflect.DeepEqual(held.params, p) {
		// A reload changed the key, and the instances reopen the interface one after the
		// other. The new key takes effect with the first of them.
		if err := replaceSA(dp, p); err != nil {
			// The kernel can hold neither SA now, so no later install may count on this one.
			held.params.AuthKey = nil
			return err
		}
		held.params = p
	}
	held.users++
	return nil
}

// replaceSA puts p in the place of the kernel's SA with the same identity. In between,
// packets of that SA are dropped: each OSPF socket on the interface still requires IPsec.
func replaceSA(dp ipsecDataplane, p dataplane.SAParams) error {
	if err := dp.RemoveSA(p.SPI, p.Dst, p.Proto); err != nil && !ipsecEntryAbsent(err) {
		return fmt.Errorf("replace the SA that is already installed: %w", err)
	}
	return dp.InstallSA(p)
}

// RemoveSA deletes the SA when no other instance needs it. It counts the instance out also
// when the kernel cannot be reached. An SA that stays in the kernel is then a leftover, and
// removeLeftovers looks for it again before the next interface opens.
func (s *sharedIPsecDataplane) RemoveSA(spi uint32, dst net.IP, proto uint8) error {
	key := newSharedStateKey(spi, dst, proto)
	s.mu.Lock()
	defer s.mu.Unlock()
	if held, ok := s.states[key]; ok {
		held.users--
		if held.users > 0 {
			return nil
		}
		delete(s.states, key)
	}
	dp, err := s.source()
	if err == nil {
		err = dp.RemoveSA(spi, dst, proto)
	}
	if err != nil && !ipsecEntryAbsent(err) {
		s.swept = false
	}
	return err
}

// ListSAs answers every SA the kernel holds.
func (s *sharedIPsecDataplane) ListSAs(ifID uint32) ([]dataplane.SAInfo, error) {
	dp, err := s.source()
	if err != nil {
		return nil, err
	}
	return dp.ListSAs(ifID)
}

// ListPolicies answers every policy the kernel holds.
func (s *sharedIPsecDataplane) ListPolicies() ([]dataplane.PolicyInfo, error) {
	dp, err := s.source()
	if err != nil {
		return nil, err
	}
	return dp.ListPolicies()
}

// InstallPolicy adds the policy, or counts one more instance on the one it already added.
// The kernel replaces a policy with the same selector in one step.
func (s *sharedIPsecDataplane) InstallPolicy(p dataplane.SPParams) error {
	dp, err := s.source()
	if err != nil {
		return err
	}
	key := sharedPolicyKey{dir: p.Dir, ifindex: p.IfIndex, role: p.Role}
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.policies[key]
	if !ok {
		held = &sharedPolicy{}
	}
	if !reflect.DeepEqual(held.params, p) {
		if err := dp.InstallPolicy(p); err != nil {
			return err
		}
		held.params = p
	}
	held.users++
	s.policies[key] = held
	return nil
}

// RemovePolicyParams deletes the policy when no other instance needs it. As RemoveSA does,
// it counts the instance out also when the kernel cannot be reached, and removeLeftovers
// looks again for a policy that stays.
func (s *sharedIPsecDataplane) RemovePolicyParams(p dataplane.SPParams) error {
	key := sharedPolicyKey{dir: p.Dir, ifindex: p.IfIndex, role: p.Role}
	s.mu.Lock()
	defer s.mu.Unlock()
	if held, ok := s.policies[key]; ok {
		held.users--
		if held.users > 0 {
			return nil
		}
		delete(s.policies, key)
		p = held.params
	}
	dp, err := s.source()
	if err == nil {
		err = dp.RemovePolicyParams(p)
	}
	if err != nil && !ipsecEntryAbsent(err) {
		s.swept = false
	}
	return err
}
