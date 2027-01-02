// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Child SA creation and teardown
// Detail: ts_narrow.go -- traffic-selector narrowing, policy, and port encoding
// Related: takeover.go -- tunnelInForce, which ends the holds of the peer
// Related: redistribute.go -- independent source instance retained across rekey
// RFC: standards/rfc/short/rfc7296.md -- Child SA keying material (Section 2.17), Traffic Selectors (Section 2.9)

package engine

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// isXFRMUnsupported reports whether an install failure names a platform that offers
// no XFRM at all.
//
// The errno is ambiguous and stays ambiguous. A kernel without the esp4 module
// answers EPROTONOSUPPORT, and so does a kernel that refuses the key the state
// carries. Nothing in the errno separates the two, so this predicate does not try.
//
// The ambiguity is a reason to report the outcome honestly, not a reason to stay
// silent. Either way the Child SA carries no ESP. createFirstChildSA therefore
// records ESPInstalled false and the peer reports degraded rather than up
// (ai/rules/evidence.md). The tolerance survives, because a platform with
// no XFRM must still run the control plane. The false "everything is fine" does not.
func isXFRMUnsupported(err error) bool {
	if errors.Is(err, errChildPolicyRollback) {
		return false
	}
	// A working backend refusing an option the peer configured (df-bit, dscp-map,
	// icmp-error-check) or refusing an unbound/conflicting WAN policy interface is
	// not a platform without XFRM: keeping that Child SA degraded would report the
	// tunnel up while its ESP goes nowhere, so it is refused. These answers come
	// before the ErrNotSupported one, so a chain that joins them still refuses.
	if errors.Is(err, dataplane.ErrSAOptionRefused) {
		return false
	}
	if errors.Is(err, dataplane.ErrPolicyInterfaceUnresolvable) {
		return false
	}
	if errors.Is(err, dataplane.ErrPolicyInterfaceSPDConflict) {
		return false
	}
	if errors.Is(err, dataplane.ErrNotSupported) {
		return true
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno == syscall.ENOPROTOOPT ||
			errno == syscall.EPROTONOSUPPORT ||
			errno == syscall.EAFNOSUPPORT ||
			errno == syscall.ENOSYS
	}
	s := err.Error()
	return strings.Contains(s, "protocol not supported") ||
		strings.Contains(s, "function not implemented")
}

const (
	protoESP = 50
	// modeTunnel and modeTransport alias the dataplane vocabulary rather than repeating
	// its numbers. Two enumerations for one concept is the hazard kernelXFRMMode's own
	// comment records (dataplane.go): a mode that reached the kernel one number off was
	// accepted silently and protected the traffic in the wrong mode.
	modeTunnel    = dataplane.ModeTunnel
	modeTransport = dataplane.ModeTransport
	defaultReqID  = 1
	// RFC 4303 Section 3.4.3 prefers a 64-packet anti-replay window and says
	// it SHOULD be the default.
	replayWindow = 64
)

var errChildPolicyRollback = errors.New("child-sa policy rollback failed")

// ChildSA holds the state for one ESP Child SA pair (inbound + outbound).
type ChildSA struct {
	InboundSPI  uint32
	OutboundSPI uint32
	LocalAddr   net.IP
	RemoteAddr  net.IP
	IfID        uint32
	// redistributeInstance is the original logical route source, independent
	// of SPI and interface reuse. childRouteSources.mu guards assignment and
	// rekey inheritance; only the scalar value crosses the route-change bus.
	redistributeInstance uint32
	TSLocal              *net.IPNet
	TSRemote             *net.IPNet
	Keys                 *crypto.ChildSAKeys
	ESPGroup             ipsec.ESPGroup
	ReqID                uint32
	NATDetected          bool

	// PolicyPriority is where this Child SA's SPD entries sit in the operator's ordering
	// of the Security Policy Database (ipsec.SiteToSitePeer.PolicyPriority). LOWER VALUE
	// MEANS HIGHER PRECEDENCE. A rekey inherits it, because a rekey replaces states and
	// keeps the entry, so the entry's rank must not move under the operator.
	//
	// The zero value is not a rank: a rank runs from 1 to 2147483647 (spdRankMin and
	// spdRankMax, ipsec/validate.go). childPairPolicy resolves it to
	// dataplane.PriorityChildSA, exactly as it resolves an unset Mode, so a Child SA
	// built by a test that fills the struct literally installs at the documented default
	// instead of at rank 0, which would outrank every operator entry and tie with every
	// policy another tool installs without a priority. No rank is held for IKE: Ze's IKE
	// exchange is exempt on its own sockets (dataplane.BypassIKESocket).
	PolicyPriority uint32

	// SkipICMPErrorCheck is the peer's `icmp-error-check false`
	// (ipsec.SiteToSitePeer.SkipICMPErrorCheck). Its zero value installs the RFC 4301
	// Section 6.2 processing, so a Child SA a test builds literally gets it too.
	SkipICMPErrorCheck bool

	// DFBit is the DF treatment of this Child SA's outbound state
	// (ipsec.SiteToSitePeer.DFBit, RFC 4301 Section 8.1). A rekey inherits it with the
	// rest of the peer's per-SA settings. The zero value is dataplane.DFCopy.
	DFBit dataplane.DFTreatment

	// OuterDSCP is the outer DSCP treatment of this Child SA's outbound state
	// (ipsec.SiteToSitePeer.OuterDSCP, RFC 4301 Section 5.1.2.1 note 5). A rekey
	// inherits it. The zero value is dataplane.OuterDSCPCopy.
	OuterDSCP dataplane.OuterDSCP

	// Owner is the configured peer this Child SA belongs to. It is the identity the
	// dataplane uses to tell this peer's re-install of a selector from a DIFFERENT
	// peer's takeover of it, which the kernel cannot tell apart on its own
	// (dataplane.SPParams.Owner). A rekey inherits it, so the replacement upserts the
	// retired pair's policies instead of being refused.
	Owner string

	// innerGuard is the cross-peer inner-selector registry this Child SA is recorded in
	// while the dataplane holds it, with the remote selectors its peer's operator
	// configured (RFC 3948 Section 5.1, inner_selectors.go). installChildSA claims it
	// and removeChildSAExcept releases it. A rekey inherits it.
	innerGuard innerSelectorGuard

	// Selectors is the negotiated selector set in TSi/TSr orientation, carrying the
	// port and protocol of each entry as well as its prefix.
	//
	// It is the SCOPE CURRENTLY IN USE that RFC 7296 Section 2.9.2 forbids a rekey from
	// narrowing below, so respondChildRekey passes it as the narrowing floor. TSLocal
	// and TSRemote above hold only the first pair's prefixes, which cannot express the
	// scope of a multi-selector or port-restricted SA.
	//
	// SelectorsLocalIsTSi below says which half of each pair is THIS node's side. The
	// two are read together and MUST travel together: a set of selectors whose
	// orientation is unknown cannot be turned into a policy.
	Selectors []tsPair

	// SelectorsLocalIsTSi is true when the I half of Selectors is this node's side.
	//
	// RFC 7296 Section 2.9 makes TSi the selector of the exchange INITIATOR, so the
	// orientation of Selectors is fixed by whoever started the exchange that negotiated
	// it. That exchange is over. A later rekey does not move the stored selectors, so it
	// MUST NOT move this flag either: newRekeyedChild inherits both unchanged.
	//
	// It is NOT LocalIsInitiator. That field is the KEYMAT role of the exchange that
	// keyed THIS pair (Section 2.17) and it flips every time the other end starts the
	// rekey. Reading it to orient a selector set that did not move is how a role-flipping
	// rekey installed a PORT-SWAPPED policy: the kernel then protects the peer's port as
	// if it were ours, and samePolicySelector stops recognizing the pair the replacement
	// shares its policy with.
	SelectorsLocalIsTSi bool

	// Mode is the encapsulation mode this Child SA was installed with:
	// dataplane.ModeTunnel or dataplane.ModeTransport.
	//
	// RFC 7296 Section 1.3.1 makes tunnel the default and transport the negotiated
	// exception, so a Child SA built without a decision carries tunnel. It is read at
	// every SA and policy install, and a transport-mode install carries NO tunnel
	// endpoints (dataplane.tunnelEndpoints refuses them).
	Mode uint8

	// UDPEncap records that this Child SA RECEIVES UDP-encapsulated ESP, on the local
	// port childEncapPorts (create_child.go) answers: the MOBIKE local path's port when
	// one is recorded, else the port the bound NAT-T socket holds, which is never
	// assumed to be 4500. It is the form the inbound XFRM template selects, and nothing else: the form ze
	// SENDS follows the NAT verdict alone, and installChildSA states why.
	//
	// Two independent RFC conditions set it, and either alone is enough.
	//
	// RFC 7296 Section 2.23 MUST: "if a NAT is detected, both devices MUST use UDP
	// encapsulation for ESP." That is NATDetected.
	//
	// The same section also lets either side encapsulate
	// "irrespective of the choice made by the other side",
	// so a peer can encapsulate with no NAT present. A peer that does runs its IKE on
	// port 4500 too, so the IKE SA's own port is the signal. That is localPort. It is
	// also how ze meets RFC7296-2.23-11 MUST (rfc/full/rfc7296.txt:3624):
	// "Implementations MUST process received UDP-encapsulated ESP packets even when
	// no NAT was detected" -- the floated port is what puts the ESP-in-UDP template on
	// the INBOUND state.
	//
	// In production the FIRST implies the second: every site that sets NATDetected
	// also floats the SA. They are kept separate because they answer different
	// questions, and merging them is a defect recorded by
	// spec-fixit-ike-responder-natt-port-float.
	//
	// The implication does NOT run the other way, and that is why the disjunct below
	// is not redundant. A peer that moved to 4500 with no NAT present floats
	// localPort through adoptAuthenticatedEndpoint (sa.go) and sets NATDetected
	// nowhere. That case is the one this leaf exists to catch.
	//
	// The port term decided the SEND form too until 2026-08-02, and that broke interop.
	// strongSwan 5.9.14 moves IKE to 4500 after IKE_SA_INIT with no NAT present, which
	// RFC 7296 Section 2.23 permits (rfc/full/rfc7296.txt:3538), and then sends BARE
	// ESP. Ze read the float as an encapsulation signal and encapsulated toward it, so
	// the peer's kernel dropped every packet. MEASURED: ze's outbound state carried
	// "encap type espinudp" with oseq 0x4 while strongSwan's carried no encap line and
	// counted XfrmInStateMismatch 4, and scenarios responder-psk and cookie-challenge
	// failed on exactly that. The send form now reads NATDetected alone, so this leaf
	// governs reception only and the conflict is gone.
	//
	// The disjunct MUST NOT be deleted to chase that interop either. Dropping it trades
	// away RFC7296-2.23-11, which asks that the encapsulated form be RECEIVED with no
	// NAT detected. One Linux XFRM inbound state still binds exactly ONE ESP form (Linux
	// limitation LL-XFRM-STATE-ONE-ESP-FORM), so the bare form strongSwan sends is served beside the kernel instead
	// (SAParams.AcceptBothESPForms, dataplane/espform.go).
	UDPEncap bool
	// udpLocalPort and udpRemotePort are the UDP encapsulation ports, taken from the IKE
	// SA by childEncapPorts whenever UDPEncap is set (RFC 3948 Section 2.1): this node's
	// NAT-T socket port and the peer's authenticated IKE port. Zero when UDPEncap is
	// false, where no state reads them. A MOBIKE move or a rebind migrates them.
	udpLocalPort, udpRemotePort uint16

	// LocalIsInitiator is true when this side sent Ni for this Child SA's KEYMAT
	// (i.e. we are the CREATE_CHILD_SA / IKE_AUTH exchange initiator). RFC 7296
	// Section 2.17: traffic from the initiator to the responder is keyed with the
	// EncryptKeyI/IntegKeyI half of KEYMAT and the reverse with the R half, so our
	// send (outbound) SA uses the I half when true and the R half when false. For
	// the first Child SA this equals the IKE SA role (sa.IsInitiator).
	LocalIsInitiator bool

	// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
	// ESN records whether 64-bit Extended Sequence Numbers were negotiated for this
	// Child SA (RFC 7296 Transform Type 5, value 1). Both inbound and outbound
	// dataplane SAs receive this value so both peers' ICV computations agree.
	ESN bool

	// ESPInstalled records whether the initial install placed both states and every
	// policy in the dataplane. It is immutable after publication: an installed Child
	// still owns those resources even if a later replacement cannot restore a policy.
	// No dataplane and an unsupported platform both leave it false.
	ESPInstalled bool

	// policyRestoreFailed is a sticky health failure, accessed only atomically.
	// It does not erase initial-install ownership. The independent metrics reader
	// combines it with ESPInstalled; a successful replacement publishes a new Child.
	// A published Child must not be copied while this field can be updated.
	policyRestoreFailed uint32 //nolint:modernize // Tests build ChildSA variants by value copy; atomic.Uint32 would make each copy a go vet copylocks finding.

	// forwardPolicy records the installed backend's separate transit-policy requirement.
	// It is set before the selector claim and install, and remains fixed until teardown.
	// False means inbound policies alone cover reception, or this is transport mode.
	forwardPolicy bool

	// installPrevious is the live predecessor while a rekey is being installed.
	// The installer consumes it on entry, so a completed attempt keeps no rekey chain.
	// A Child SA that replaces none carries nil, and the installer asks the registry for
	// one its peer has installed (innerSelectorGuard.installedOf).
	installPrevious *ChildSA

	// dataplaneRemoving is protected by dataplaneObservation. A published child
	// remains inconclusive between removal and its replacement/clear publication.
	dataplaneRemoving bool
}

// Clear zeroes key material.
func (c *ChildSA) Clear() {
	if c.Keys != nil {
		c.Keys.Clear()
	}
}

// generateESPSPI generates a random 32-bit SPI for ESP.
// RFC 4303: SPI value 0 is reserved.
func generateESPSPI() (uint32, error) {
	var buf [4]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			return 0, err
		}
		spi := binary.BigEndian.Uint32(buf[:])
		if spi != 0 {
			return spi, nil
		}
	}
}

// initiatorFirstChildSA creates the first Child SA of an IKE SA this node initiated.
//
// It reads the SA's OWN ESP group, and no other. handleAuthResponse (fsm.go) narrows that
// group to the proposal the responder accepted. selectResponderESP (responder.go) narrows
// the same field on the responder side. RFC 7296 Section 3.3.6 makes the accepted offer
// the set that keys the Child SA. A caller that passed the session's unnarrowed
// configuration would key from the first CONFIGURED proposal, while the peer keyed from
// the accepted one.
//
// runEstablished (established.go) is its only production caller. The group lives here
// rather than in that caller's argument list so no site can supply a different one.
//
// The endpoints are the pair the connect cycle measured (cycleLocalAddress,
// cycleRemoteAddress), so a remote-address written as a DNS name, and a route-chosen
// local address, reach the Child SA as addresses.
func initiatorFirstChildSA(
	sa *SA,
	ifID uint32,
	dp dataplane.Dataplane,
	log *slog.Logger,
) (*ChildSA, error) {
	return createFirstChildSA(sa, sa.ESPGroup, ipText(cycleLocalAddress(sa)), ipText(cycleRemoteAddress(sa)), ifID, dp, log)
}

// createFirstChildSA creates the initial Child SA after IKE_AUTH completes.
// RFC 7296 Section 2.17: KEYMAT = prf+(SK_d, Ni | Nr).
func createFirstChildSA(
	sa *SA,
	espGroup ipsec.ESPGroup,
	localAddr, remoteAddr string,
	ifID uint32,
	dp dataplane.Dataplane,
	log *slog.Logger,
) (*ChildSA, error) {
	if sa.SKKeys == nil {
		return nil, errChildNoIKEKeys
	}
	if len(espGroup.Proposals) == 0 {
		return nil, fmt.Errorf("%w: no ESP proposals configured", errChildProposal)
	}

	prop := espGroup.Proposals[0]
	enc, integ, err := resolveESPTransforms(prop)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errChildProposal, err)
	}

	// RFC 7296 Section 2.17: KEYMAT = prf+(SK_d, Ni | Nr) in absolute initiator/
	// responder order, not this side's Local/Remote order (identical for an
	// initiator SA; swapped for a responder SA).
	keys, err := crypto.DeriveChildSAKeys(
		sa.Proposal.PRF.ID, sa.SKKeys.SK_d,
		sa.initiatorNonce(), sa.responderNonce(),
		enc, integ,
	)
	if err != nil {
		return nil, fmt.Errorf("%w: key derivation: %w", errChildKeying, err)
	}

	var inSPI uint32
	if sa.ChildInboundSPI == 0 {
		inSPI, err = generateESPSPI()
		if err != nil {
			keys.Clear()
			return nil, fmt.Errorf("%w: generate inbound SPI: %w", errChildKeying, err)
		}
	} else {
		inSPI = sa.ChildInboundSPI
	}
	// The outbound SPI is the PEER's number, from SAr2 or SAi2, and never ze's. RFC 4303
	// Section 2.1 reserves 0, so no peer SPI reaches this field as 0: handleAuthResponse
	// (fsm.go) and buildAuthResponse (responder.go) refuse it. A 0 here therefore means
	// no peer SPI was recorded, and the Child SA is refused rather than keyed on a
	// number the peer never allocated.
	if sa.ChildOutboundSPI == 0 {
		keys.Clear()
		return nil, errors.New("child-sa: no peer ESP SPI recorded")
	}
	outSPI := sa.ChildOutboundSPI

	// RFC 7296 Section 2.9: TSi is the initiator's selector, TSr the responder's.
	// Our local selector is therefore TSi when we are the initiator and TSr when we
	// are the responder (initiator path unchanged: local=TSi, remote=TSr).
	negLocal, negRemote := sa.NegotiatedTSi, sa.NegotiatedTSr
	if !sa.IsInitiator {
		negLocal, negRemote = sa.NegotiatedTSr, sa.NegotiatedTSi
	}

	// RFC 7296 Section 1.3.1: "Except when using this option to negotiate transport
	// mode, all Child SAs will use tunnel mode." The mode is therefore tunnel unless
	// USE_TRANSPORT_MODE was both requested and echoed (sa.UseTransportMode).
	mode := modeTunnel
	if sa.UseTransportMode {
		mode = modeTransport
	}

	child, err := newChildSA(sa, localAddr, remoteAddr, &childSpec{
		inSPI:    inSPI,
		outSPI:   outSPI,
		keys:     keys,
		espGroup: espGroup,
		ifID:     ifID,
		tsLocal:  negLocal,
		tsRemote: negRemote,
		// sa.NegotiatedPairs is in the TSi/TSr orientation of the exchange that produced
		// it, and the first Child SA's selectors come from IKE_AUTH. This node's IKE_AUTH
		// role IS sa.IsInitiator, so that is the orientation, exactly as it is for the
		// TSLocal/TSRemote swap above.
		selectors:           sa.NegotiatedPairs,
		selectorsLocalIsTSi: sa.IsInitiator,
		mode:                mode,
		localIsInitiator:    sa.IsInitiator,
		esn:                 sa.ChildESN,
	})
	if err != nil {
		keys.Clear()
		// The responder's IKE_AUTH refusal names the address fix from this sentinel
		// (childRefusedResponderFix, buildChildlessAuthResponse).
		return nil, fmt.Errorf("%w: %w", errChildAddress, err)
	}

	// RFC 7296 Section 2.9: retain no Child or selector claim for a pair that
	// cannot be represented exactly, including the no-dataplane path.
	if err := checkChildPolicyPairs(child); err != nil {
		keys.Clear()
		return nil, fmt.Errorf("%w: %w", errChildInstall, err)
	}
	if dp == nil {
		// RFC 3948 Section 5.1: with nothing to install, the record is still taken, so
		// the control plane never holds two peers' Child SAs for one inner address.
		if err := child.innerGuard.claim(child); err != nil {
			keys.Clear()
			return nil, fmt.Errorf("%w: %w", errChildInstall, err)
		}
		log.Debug("child-sa: no dataplane, skipping SA install")
		return child, nil
	}

	if err := installChildSA(child, prop, dp, log); err != nil {
		log.Debug("child-sa: install error", "error", err, "xfrm_unsupported", isXFRMUnsupported(err))
		if !isXFRMUnsupported(err) {
			keys.Clear()
			// The responder's IKE_AUTH refusal names the install fix from this sentinel
			// (childRefusedResponderFix, buildChildlessAuthResponse).
			return nil, fmt.Errorf("%w: %w", errChildInstall, err)
		}

		warnDegraded(child, log, err)
	} else {
		child.ESPInstalled = true
	}

	return child, nil
}

// warnDegraded reports a Child SA whose dataplane install was refused as unsupported.
// The control plane continues, and the tunnel forwards no encrypted traffic.
//
// The message names the consequence rather than the platform. The errno cannot tell
// a kernel with no XFRM from a kernel that refused this state. An operator acts on
// the same fact in both cases (ai/rules/cli.md).
func warnDegraded(child *ChildSA, log *slog.Logger, err error) {
	child.ESPInstalled = false
	log.Warn("child-sa: dataplane refused the ESP state, tunnel is degraded and carries no encrypted traffic",
		"in-spi", child.InboundSPI, "out-spi", child.OutboundSPI, "ifid", child.IfID, "error", err)
}

// installChildSA installs a Child SA into the dataplane, after recording its selectors,
// tunnel or transport mode, in the cross-peer registry.
//
// RFC 3948 Section 5.1: "Implementors MUST devise ways of preventing this from
// occurring." The narrowing filter (dropForeignInnerOverlaps) already dropped every pair
// another peer held, but two peer sessions run concurrently, so both can pass it before
// either installs. The record is therefore taken here, atomically with its check and
// before any dataplane call, and a Child SA that lost the race is refused with an error
// wrapping errTSUnacceptable. Every responder installs before it answers, so that error
// still reaches the peer as TS_UNACCEPTABLE. A failed install releases the record, so
// a Child SA the dataplane never held never locks another peer out. An install the
// dataplane refuses as unsupported keeps it: the caller keeps that Child SA as a
// degraded one (warnDegraded), and it still owns its selectors in the control plane.
func installChildSA(child *ChildSA, prop ipsec.ESPProposal, dp dataplane.Dataplane, log *slog.Logger) error {
	// RFC 7296 Section 2.9: a direct constructor or rekey must not turn a
	// refused pair into installed states with an empty or partial policy set.
	if err := checkChildPolicyPairs(child); err != nil {
		return err
	}
	previous := child.installPrevious
	child.installPrevious = nil
	if previous == nil {
		// The first Child SA of a parallel handshake replaces none, and its policies go
		// over those of the live tunnel of the same peer all the same.
		if installed := child.innerGuard.installedOf(child.Owner); len(installed) != 0 {
			previous = installed[0]
		}
	}
	child.forwardPolicy = child.Mode != modeTransport && dp.RequiresForwardPolicy()
	// RFC 3948 Section 5.1: a record a failed removal stranded is retried before it can
	// refuse this Child SA, and before this install can upsert a selector it names
	// (innerSelectorRegistry.retryStranded).
	child.innerGuard.retryStranded()
	if err := child.innerGuard.beginInstall(child); err != nil {
		return err
	}
	installed := false
	defer func() {
		// RFC 3948 Section 5.1: only completed installation adopts stranded policies.
		child.innerGuard.finishInstall(child, installed)
	}()
	left, err := installChildDataplane(child, previous, prop, dp, log)
	if err == nil {
		installed = true
		tunnelInForce(child, dp, log)
		return nil
	}
	if !isXFRMUnsupported(err) {
		releaseInnerRecord(child, dp, left, log)
	}
	return err
}

// checkChildPolicyPairs refuses a pair the policy producer would omit before
// any selector claim, retry or dataplane mutation. The engine's exact-or-refuse
// contract applies even when a direct constructor bypassed negotiation.
// RFC 7296 Section 2.9: "If the responder's policy does not allow it to accept
// any part of the proposed Traffic Selectors, it responds with a TS_UNACCEPTABLE
// Notify message."
func checkChildPolicyPairs(child *ChildSA) error {
	for index, pair := range child.Selectors {
		if _, ok := childPolicyPair(child, pair); !ok {
			return opererr.Wrap(errTSUnacceptable,
				fmt.Sprintf("child-sa: peer %q selector pair %d cannot be programmed exactly", child.Owner, index+1),
				"Installing states without this negotiated pair would publish an unusable or differently scoped Child SA",
				fmt.Sprintf("protocol %d; local { port any; } remote { port any; }", pair.I.Proto))
		}
	}
	return nil
}

// installChildDataplane writes the Child SA's states and policies into the dataplane.
func installChildDataplane(child, previous *ChildSA, prop ipsec.ESPProposal, dp dataplane.Dataplane, log *slog.Logger) ([]dataplane.SPParams, error) {
	beginDataplaneWrite()
	defer endDataplaneWrite()

	isAEAD := prop.Encryption.IsAEAD()
	encAlgo := prop.Encryption.String()
	authAlgo := prop.Hash.String()

	// A Child SA built before the mode field existed, or by a test that fills the struct
	// literally, carries the zero value. Zero is not a mode in the dataplane vocabulary
	// (its constants are 1-based so an unset field is invalid), so it resolves to tunnel
	// here rather than reaching kernelXFRMMode and failing the install.
	mode := child.Mode
	if mode == 0 {
		mode = modeTunnel
	}

	// RFC 7296 Section 2.17: the SA carrying data the exchange initiator sends is
	// keyed with the EncryptKeyI/IntegKeyI half; the responder's send SA uses the R
	// half. When we are the exchange initiator our SEND (outbound) SA uses the I
	// half and our RECEIVE (inbound) SA uses the R half; otherwise the two swap.
	// For an initiator-role Child SA (LocalIsInitiator=true) this yields inbound=R /
	// outbound=I, identical to the former hardcoded assignment.
	inEnc, inInteg := child.Keys.EncryptKeyI, child.Keys.IntegKeyI
	outEnc, outInteg := child.Keys.EncryptKeyR, child.Keys.IntegKeyR
	if child.LocalIsInitiator {
		inEnc, inInteg = child.Keys.EncryptKeyR, child.Keys.IntegKeyR
		outEnc, outInteg = child.Keys.EncryptKeyI, child.Keys.IntegKeyI
	}

	// Inbound SA: remote sends to us, keyed with the peer's send-direction keys.
	inbound := dataplane.SAParams{
		SPI:   child.InboundSPI,
		Src:   child.RemoteAddr,
		Dst:   child.LocalAddr,
		Dir:   dataplane.SADirIn,
		IfID:  child.IfID,
		Proto: protoESP,
		Mode:  mode,
		ReqID: child.ReqID,
		// RFC 4301 Section 4.4.2.1: "Anti-Replay Window: a 64-bit counter and a bit-map
		// (or equivalent) used to determine whether an inbound AH or ESP packet is a
		// replay." The window rides on the state that receives, and the outbound state
		// below carries none.
		ReplayWin: replayWindow,
		EncAlgo:   encAlgo,
		EncKey:    inEnc,
		AuthAlgo:  authAlgo,
		AuthKey:   inInteg,
		IsAEAD:    isAEAD,
		// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
		ESN: child.ESN,
	}

	// RFC 4301 Sections 4.4.2 and 5.2: each state owns its complete directional
	// negotiated set. Validate BOTH directions before publishing either state.
	// The declaration describes the backend's representation, not the live kernel:
	// XFRM still requires a fresh full capability receipt on every scoped install.
	inboundPolicies := childPolicies(child, dataplane.SADirIn)
	var outboundScope *dataplane.SAStateScope
	var outboundSelector *dataplane.SASelector
	scopeInstaller, scoped := dp.(dataplane.SAStateScopeInstaller)
	if scoped {
		scoped = scopeInstaller.SAStateScopeSupported()
	}
	if scoped {
		// RFC 4301 Section 4.4.2.
		scope, err := childStateScope(inboundPolicies, mode)
		if err != nil {
			return nil, fmt.Errorf("child-sa: inbound state scope: %w", err)
		}
		inbound.Scope = scope
		// RFC 4301 Section 4.4.2.
		outboundScope, err = childStateScope(childPolicies(child, dataplane.SADirOut), mode)
		if err != nil {
			return nil, fmt.Errorf("child-sa: outbound state scope: %w", err)
		}
		if mode == modeTransport {
			// The kernel requires canonical legacy selectors identical to the scope
			// singleton, independently owned in each transport direction.
			inbound.Sel = &inbound.Scope.Selectors()[0]
			outboundSelector = &outboundScope.Selectors()[0]
		}
	}
	if !scoped {
		// Keep the distinct optional legacy inbound-selector contract for backends
		// that have not declared complete directional scope support.
		bindState := mode == modeTransport
		if mode == modeTunnel {
			bindState = tunnelStateSelectorSupported(dp, inboundPolicies)
		}
		if bindState {
			// RFC 4301 Section 4.4.2.
			sel, err := inboundStateSelector(inboundPolicies)
			if err != nil {
				return nil, fmt.Errorf("child-sa: inbound state selector: %w", err)
			}
			inbound.Sel = sel
		}
	}
	// RFC 4301 Section 6.2: "If an IPsec implementation receives an inbound ICMP error
	// message on an SA, and the IP and ICMP headers of the message do not match the
	// traffic selectors for the SA, the receiver MUST process the received message in a
	// special fashion." The peer's icmp-error-check decides it (Section 6.2: "an IPsec
	// implementation MUST be configurable to check").
	inbound.ICMPErrorCheck = !child.SkipICMPErrorCheck
	// The ports are the IKE SA's, as childEncapPorts answered them when the Child SA
	// was built. They are set whenever UDPEncap is, and NATDetected implies UDPEncap, so
	// every branch below that reads them finds them set.
	localPort, remotePort := child.udpLocalPort, child.udpRemotePort
	// The second half of that check. takeEncapPorts is a step each builder must
	// remember, so a child that skipped it would install an ESP-in-UDP template on port
	// 0 here, and the XFRM backend passes the ports through without a check. It is
	// refused before anything is installed.
	if child.UDPEncap {
		if localPort == 0 {
			return nil, fmt.Errorf("%w: peer %s: Child SA reached install with no local port (ze defect)",
				errChildEncapPort, child.Owner)
		}
		if remotePort == 0 {
			return nil, fmt.Errorf("%w: peer %s: Child SA reached install with no peer port (ze defect)",
				errChildEncapPort, child.Owner)
		}
	}

	// RFC 3948: UDP encapsulation follows EITHER the NAT verdict OR the port this SA
	// runs on. createFirstChildSA sets UDPEncap from a disjunction, so either condition
	// alone is enough. RFC 7296 Section 2.23 lets either side encapsulate
	// "irrespective of the choice made by the other side",
	// and a peer that encapsulates ESP runs its IKE on port 4500 too. The float is
	// therefore a second signal beside the NAT verdict, and it is set when an
	// AUTHENTICATED message arrives on port 4500 (sa.adoptAuthenticatedEndpoint).
	//
	// RFC 7296 Section 2.23 MUST NOT (rfc/full/rfc7296.txt:3544): "UDP encapsulation
	// MUST NOT be done on port 500." This node's port below is the NAT-T socket's, and
	// childEncapPorts refuses a Child SA whose own port would be 500. The PEER's port is
	// whatever its authenticated IKE endpoint is, 500 included when a NAT mapped it
	// there, because RFC 3948 Section 2.1 makes it the port IKE uses.
	//
	// KERNEL CONSTRAINT, and the receive path now works around it rather than accepting
	// it. On Linux XFRM one inbound state accepts exactly ONE of the two ESP forms.
	//
	// MEASURED: a state carrying an ESP-in-UDP template rejects bare ESP with
	// XfrmInStateMismatch, and a state without one rejects encapsulated ESP the same
	// way. TestEncapKernelBindsOneESPFormPerState records that truth table. It installs
	// its two states on two DISTINCT SPIs.
	//
	// MEASURED, and it was previously only REASONED: two states on one SPI do not help,
	// and the mechanism is not the one the old comment gave. The second state cannot be
	// INSTALLED at all. TestEncapTwoStatesOneSPI records "file exists" both with
	// identical addresses and with a differing source, because the uniqueness key and
	// the lookup key are the same tuple.
	//
	// The template below therefore states which form the KERNEL serves directly. The
	// other form is served beside it, through AcceptBothESPForms, so this SA meets
	// RFC 7296 Section 2.23 "at any time" WITHIN one Child SA and not only across SAs.
	if child.UDPEncap {
		inbound.UDPEncap = true
		inbound.UDPEncapSPort = remotePort
		inbound.UDPEncapDPort = localPort
	}

	// RFC 7296 Section 2.23 MUST (rfc/full/rfc7296.txt:3544-3548): "all devices MUST be
	// able to receive and process both UDP-encapsulated ESP and non-UDP-encapsulated ESP
	// packets at any time". The obligation binds because Ze exchanges NAT_DETECTION_*_IP
	// payloads in IKE_SA_INIT, so NAT-T is supported and the antecedent is true.
	//
	// It is set on the INBOUND state only. Reception is what the MUST governs; the form
	// Ze SENDS is a separate decision taken below.
	inbound.AcceptBothESPForms = true

	if err := dp.InstallSA(inbound); err != nil {
		return nil, fmt.Errorf("child-sa: install inbound: %w", err)
	}
	log.Debug("child-sa: installed inbound SA", "spi", child.InboundSPI, "ifid", child.IfID)

	// Outbound SA: we send to remote, keyed with our send-direction keys.
	outbound := dataplane.SAParams{
		SPI:      child.OutboundSPI,
		Src:      child.LocalAddr,
		Dst:      child.RemoteAddr,
		Dir:      dataplane.SADirOut,
		IfID:     child.IfID,
		Proto:    protoESP,
		Mode:     mode,
		ReqID:    child.ReqID,
		EncAlgo:  encAlgo,
		EncKey:   outEnc,
		AuthAlgo: authAlgo,
		AuthKey:  outInteg,
		IsAEAD:   isAEAD,
		// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
		ESN:   child.ESN,
		Scope: outboundScope,
		Sel:   outboundSelector,
	}
	// RFC 4301 Section 8.1: the encapsulator applies the configured DF treatment to the
	// tunnel header it emits. A transport-mode SA emits none, so it keeps the default.
	if mode == modeTunnel {
		outbound.DF = child.DFBit
		// RFC 4301 Section 5.1.2.1 note 5: the outer DSCP, mapped for the domain.
		outbound.OuterDSCP = child.OuterDSCP
	}

	// The SEND form follows the NAT VERDICT, and nothing else.
	//
	// RFC 7296 Section 2.23 (rfc/full/rfc7296.txt:3550-3551): "if a NAT is detected, both
	// devices MUST use UDP encapsulation for ESP". With no NAT the same paragraph leaves
	// the choice open: "Either side can decide whether or not to use UDP encapsulation
	// for ESP irrespective of the choice made by the other side" (:3548-3550), and
	// "sending ESP with UDP encapsulation is not required" on port 4500 (:3542-3543).
	//
	// The PORT is deliberately not a term here, and that is the fix for a measured
	// interop failure. strongSwan floats to port 4500 whenever the peer supports NAT-T,
	// even with no NAT present, because MOBIKE asks it to (ike_natd.c process_i, with
	// mobike defaulting to yes). Its ESP then stays BARE, because COND_NAT_ANY is false.
	// Reading that float as an encapsulation signal made Ze encapsulate toward a peer
	// that expects bare ESP, and scenario responder-psk recorded the result: the
	// tunnel established and strongSwan accepted no ESP at all.
	//
	// child.UDPEncap still carries the port term, and the inbound template above still
	// uses it. That asymmetry is deliberate: Ze RECEIVES the encapsulated form on any
	// floated SA, which is what RFC7296-2.23-11 requires, while SENDING the form the NAT
	// verdict calls for.
	if child.NATDetected {
		outbound.UDPEncap = true
		outbound.UDPEncapSPort = localPort
		outbound.UDPEncapDPort = remotePort
	}

	if err := dp.InstallSA(outbound); err != nil {
		_ = dp.RemoveSA(child.InboundSPI, child.LocalAddr, protoESP)
		return nil, fmt.Errorf("child-sa: install outbound: %w", err)
	}
	log.Debug("child-sa: installed outbound SA", "spi", child.OutboundSPI, "ifid", child.IfID)

	// The policies below can capture ze's own IKE traffic whenever the negotiated
	// selector covers the two addresses IKE runs between, which the ordinary
	// 0.0.0.0/0 site-to-site selector always does. The exemption that stops it is the
	// per-socket bypass each IKE socket carries from the moment it opens
	// (dataplane.BypassIKESocket), which the kernel consults before any SPD entry, so
	// nothing is installed for it here.
	//
	// RFC 4301 Section 4.4.2: every negotiated pair protects with this SA.
	// Linux checks decrypted transit traffic against FWD, not IN. Install both
	// receive paths before OUT so no traffic leaves before its reply is accepted,
	// and the outbound forward entries after OUT (RFC 4301 Section 5.1), so a
	// protected host's packet is admitted to the OUT lookup only once OUT protects it.
	policies := childInstalledPolicies(child)
	for i := range policies {
		p := &policies[i]
		err := dp.InstallPolicy(*p)
		if err == nil {
			// A policy that an earlier removal left behind is this Child SA's now.
			spdLeft.record(p, nil)
			continue
		}
		// RFC 7296 Section 2.8: a failed replacement must leave the old SA usable.
		left, rollbackErr := rollbackChildPolicies(previous, policies[:i], dp, log)
		_ = dp.RemoveSA(child.InboundSPI, child.LocalAddr, protoESP)
		_ = dp.RemoveSA(child.OutboundSPI, child.RemoteAddr, protoESP)
		return left, errors.Join(
			fmt.Errorf("child-sa: install %s policy %v -> %v: %w", dirLabel(p.Dir), p.Src, p.Dst, err),
			rollbackErr)
	}

	setChildRemoving(child, false)
	log.Info("child-sa: installed", "in-spi", child.InboundSPI, "out-spi", child.OutboundSPI, "ifid", child.IfID)
	return nil, nil
}

// rollbackChildPolicies restores shared policies and removes only new entries.
// RFC 7296 Section 2.8: "To rekey a Child SA within an existing IKE SA, create a new,
// equivalent SA (see Section 2.17 below), and when the new one is established,
// delete the old one." A replacement refused during installation is not established.
//
// previous is the Child SA the failed one replaces, or another one the same peer has
// installed, and nil when there is none. Each policy is given back to the Child SA that
// wrote it last (rollbackSurvivors), with that Child SA's own endpoints. One that no
// other Child SA has is removed.
func rollbackChildPolicies(previous *ChildSA, installed []dataplane.SPParams, dp dataplane.Dataplane, log *slog.Logger) ([]dataplane.SPParams, error) {
	survivors := rollbackSurvivors(previous)
	var left []dataplane.SPParams
	var rollbackErr error
	for i := len(installed) - 1; i >= 0; i-- {
		policy := &installed[i]
		if holder, old := survivorPolicy(survivors, policy); holder != nil {
			if err := dp.InstallPolicy(*old); err != nil {
				atomic.StoreUint32(&holder.policyRestoreFailed, 1)
				rollbackErr = errors.Join(rollbackErr, fmt.Errorf("%w: restore %s policy %v -> %v: %w",
					errChildPolicyRollback, dirLabel(old.Dir), old.Src, old.Dst, err))
				log.Warn("could not restore the existing tunnel policy; protected traffic may stop",
					"code", codeDoctorIPsecSPDUndoIncomplete,
					"peer", holder.Owner, "dir", dirLabel(old.Dir), "src", old.Src, "dst", old.Dst, "error", err,
					"fix", fixClearPeerSA(holder.Owner))
			}
			continue
		}
		if err := removeZePolicy(dp, *policy); !policyGone(err) {
			left = append(left, *policy)
			rollbackErr = errors.Join(rollbackErr, fmt.Errorf("%w: remove %s policy %v -> %v: %w",
				errChildPolicyRollback, dirLabel(policy.Dir), policy.Src, policy.Dst, err))
			log.Warn("could not remove a failed tunnel's policy; it still reserves the protected traffic",
				"code", codeDoctorIPsecSPDUndoIncomplete,
				"peer", policy.Owner, "dir", dirLabel(policy.Dir), "src", policy.Src, "dst", policy.Dst, "error", err,
				"fix", fixClearPeerSA(policy.Owner))
		}
	}
	return left, rollbackErr
}

// fixClearPeerSA is the command that takes a peer's tunnel down and sets it up again.
func fixClearPeerSA(peer string) string {
	var fix textbuf.Buffer
	return fix.Str("clear vpn ipsec sa peer ").Quoted(peer).String()
}

// rollbackSurvivors returns the Child SAs of previous's peer that are installed, the one
// installed last first: where two share a policy, that one wrote it. The Child SA whose
// install failed is not among them, because the registry counts it only once it is whole.
// previous comes last when the registry does not name it, which is a Child SA a test
// built by hand.
func rollbackSurvivors(previous *ChildSA) []*ChildSA {
	// refuse-by-default: guards rollbackChildPolicies -- with no other Child SA of the peer every policy of the failed one goes
	if previous == nil {
		return nil
	}
	survivors := previous.innerGuard.installedOf(previous.Owner)
	if previous.ESPInstalled && !slices.Contains(survivors, previous) {
		survivors = append(survivors, previous)
	}
	return survivors
}

// survivorPolicy returns the first of survivors that installs policy as well, and the
// policy as that Child SA installs it. Both are nil when none does.
func survivorPolicy(survivors []*ChildSA, policy *dataplane.SPParams) (*ChildSA, *dataplane.SPParams) {
	for _, survivor := range survivors {
		// RFC 4301 Sections 4.4.2 and 5.2.
		policies := childInstalledPolicies(survivor)
		for i := range policies {
			if sameInstalledPolicy(&policies[i], policy) {
				return survivor, &policies[i]
			}
		}
	}
	return nil, nil
}

// installChildTolerant installs a Child SA, tolerating platforms without XFRM/ESP
// support the same way createFirstChildSA does: on an ErrNotSupported install
// failure it logs and returns nil so the control plane proceeds (the rekey must
// not tear down a tunnel that the first Child SA was allowed to establish
// without a dataplane). Real install errors are returned; the caller clears keys.
func installChildTolerant(child *ChildSA, prop ipsec.ESPProposal, dp dataplane.Dataplane, log *slog.Logger) error {
	// RFC 3948 Section 5.1: with no dataplane the record is still taken, as
	// createFirstChildSA takes it.
	if dp == nil {
		child.installPrevious = nil
		return child.innerGuard.claim(child)
	}
	if err := installChildSA(child, prop, dp, log); err != nil {
		if isXFRMUnsupported(err) {
			warnDegraded(child, log, err)
			return nil
		}
		return err
	}
	child.ESPInstalled = true
	return nil
}

// childPolicies builds the Security Policies this Child SA installs for one direction:
// one per negotiated selector pair, every one protecting with the same SA.
//
// RFC 4301 Section 4.4.2: "For each of the selectors defined in Section 4.4.1.1, the
// entry for an inbound SA in the SAD MUST be initially populated with the value or
// values negotiated at the time the SA was created." A peer answer of several TSi/TSr
// pairs negotiates several values, and each reaches the dataplane as its own policy.
// XFRM resolves every one of them to the one state through the template (ReqID, SPI
// and addresses), and VPP through the SAD id, so several policies share one SA.
//
// A Child SA that negotiated no selector set (Selectors empty) installs the one policy
// its TSLocal and TSRemote describe, every protocol and every port.
//
// Install AND remove both go through it, so the delete selectors are the install
// selectors by construction.
func childPolicies(child *ChildSA, dir dataplane.SADir) []dataplane.SPParams {
	return appendChildPolicies(make([]dataplane.SPParams, 0, max(1, len(child.Selectors))), child, dir)
}

// childReceivePolicies includes the transit half of SPD-I when the backend needs it.
// Install, teardown, selector ownership and migration MUST use this same policy set.
//
// RFC 4301 Section 5.2: "Then match the packet against the inbound selectors
// identified by the SAD entry to verify that the received packet is appropriate
// for the SA via which it was received." Linux performs that lookup in FWD for a
// protected host, so an IN policy alone cannot authorize the decrypted packet.
func childReceivePolicies(child *ChildSA) []dataplane.SPParams {
	directions := 1
	if child.forwardPolicy {
		directions++
	}
	// RFC 4301 Section 5.2: include every inbound-selector lookup.
	return appendChildReceivePolicies(make([]dataplane.SPParams, 0,
		max(1, len(child.Selectors))*directions), child)
}

// appendChildReceivePolicies applies RFC 4301 Section 5.2:
// "Then match the packet against the inbound selectors identified by the SAD
// entry to verify that the received packet is appropriate for the SA via which
// it was received." Both Linux receive directions must enforce the same selectors.
func appendChildReceivePolicies(policies []dataplane.SPParams, child *ChildSA) []dataplane.SPParams {
	// RFC 4301 Sections 4.4.2 and 5.2.
	policies = appendChildPolicies(policies, child, dataplane.SADirIn)
	if child.forwardPolicy {
		// RFC 4301 Sections 4.4.2 and 5.2.
		policies = appendChildPolicies(policies, child, dataplane.SADirFwd)
	}
	return policies
}

// childInstalledPolicies builds the full install order, with receive paths first.
// RFC 4301 Section 4.4.2: "For each of the selectors defined in Section 4.4.1.1,
// the entry for an inbound SA in the SAD MUST be initially populated with the value
// or values negotiated at the time the SA was created." The complete installed set
// includes every receive lookup that enforces those selectors (Section 5.2), then the
// send path (childSendPolicies), whose outbound forward entries come last so no
// forwarded packet is admitted before the OUT entry that protects it exists.
func childInstalledPolicies(child *ChildSA) []dataplane.SPParams {
	// RFC 4301 Section 5.2.
	policies := childReceivePolicies(child)
	// RFC 4301 Sections 4.4.2 and 5.1.
	return appendChildSendPolicies(policies, child)
}

// childMigratedPolicies is the template-carrying part of childInstalledPolicies: the
// policies whose template names the tunnel endpoints a MOBIKE move or a NAT rebinding
// changes. The outbound forward entries (childOutboundForwardPolicy) and the delivery
// entries (appendChildDeliveryPolicy) name no endpoint, so they stay as
// they are and are not handed to the migrator, which refuses any policy that is not the
// tunnel's PROTECT entry.
func childMigratedPolicies(child *ChildSA) []dataplane.SPParams {
	// RFC 4301 Section 5.2.
	policies := childReceivePolicies(child)
	// RFC 4301 Section 4.4.2.
	return appendChildPolicies(policies, child, dataplane.SADirOut)
}

// childSendPolicies builds the OUT PROTECT policies and the entries without an SA that
// complete Linux's forwarding path: the outbound forward entries, then the delivery
// entries. removeChildSAOutgoing removes exactly
// this set, so install and teardown cannot disagree on it.
func childSendPolicies(child *ChildSA) []dataplane.SPParams {
	return appendChildSendPolicies(make([]dataplane.SPParams, 0, 3*max(1, len(child.Selectors))), child)
}

// appendChildSendPolicies appends childSendPolicies to policies.
func appendChildSendPolicies(policies []dataplane.SPParams, child *ChildSA) []dataplane.SPParams {
	// RFC 4301 Section 4.4.2.
	policies = appendChildPolicies(policies, child, dataplane.SADirOut)
	// RFC 4301 Section 5.1.
	policies = appendChildOutboundForwardPolicies(policies, child)
	// RFC 4301 Section 5.2.
	return appendChildDeliveryPolicies(policies, child)
}

// appendChildDeliveryPolicies appends, for each negotiated pair, the OUT entry that
// lets a decrypted packet forwarded to a protected host leave towards it.
//
// RFC 4301 Section 5.2 processes traffic arriving on the unprotected side: "Then match
// the packet against the inbound selectors identified by the SAD entry to verify that
// the received packet is appropriate for the SA via which it was received." That check
// is the packet's whole SPD verdict; Section 5.1's outbound steps apply to "traffic
// entering the implementation via a protected interface and exiting via an unprotected
// interface", which a packet leaving towards a protected host is not. Linux runs an OUT
// lookup on every forwarded packet (__xfrm_route_forward), and there only the catch-all
// matches the remote-to-local orientation: under `unmatched discard` it is BLOCK, so the
// decrypted packet was dropped as XfrmOutPolBlock after passing its FWD PROTECT check.
//
// The entry is the inbound selectors in OUT, a template-free allow at
// dataplane.PriorityTunnelDelivery, whatever the policy-priority of the peer. It names no
// output device, so what this tunnel brings for the network of another tunnel matches it
// too. That rank is behind every tunnel, every operator entry and every hold
// (tunnel_hold.go), so such a packet goes through the other tunnel or is dropped.
//
// It admits nothing the FWD check refused: a cleartext packet from the
// unprotected side with a remote source meets the Child SA's FWD PROTECT policy first
// and is refused for lacking its SA. A packet this node originates itself has no FWD
// check, so one whose source is inside the remote selector and whose destination is
// inside the local selector leaves in clear towards the protected side rather than
// meeting the catch-all. It is built under the conditions of the outbound forward entry
// (appendChildOutboundForwardPolicies), and skipped where it would carry the kernel
// identity of the pair's own OUT PROTECT policy.
func appendChildDeliveryPolicies(policies []dataplane.SPParams, child *ChildSA) []dataplane.SPParams {
	if !child.forwardPolicy {
		return policies
	}
	if child.IfID != 0 {
		return policies
	}
	if len(child.Selectors) == 0 {
		return appendChildDeliveryPolicy(policies, child, policyPair{
			local:  child.TSLocal,
			remote: child.TSRemote,
		})
	}
	for _, pair := range child.Selectors {
		// RFC 4301 Section 4.4.2.
		pp, ok := childPolicyPair(child, pair)
		if !ok {
			continue
		}
		policies = appendChildDeliveryPolicy(policies, child, pp)
	}
	return policies
}

// appendChildDeliveryPolicy appends the delivery entry of one pair, unless it would
// carry the same kernel selector as the pair's OUT PROTECT policy and replace it.
func appendChildDeliveryPolicy(policies []dataplane.SPParams, child *ChildSA, pair policyPair) []dataplane.SPParams {
	// RFC 4301 Section 5.2: the inbound selectors, the ones the FWD check enforced.
	inbound := childPairPolicy(child, dataplane.SADirFwd, pair)
	delivery := dataplane.SPParams{
		Src:        inbound.Src,
		Dst:        inbound.Dst,
		Dir:        dataplane.SADirOut,
		Action:     dataplane.SPActionBypass,
		Owner:      inbound.Owner,
		Role:       dataplane.PolicyRoleChildSA,
		IfID:       inbound.IfID,
		Priority:   dataplane.PriorityTunnelDelivery,
		UpperProto: inbound.UpperProto,
		SrcPort:    inbound.SrcPort,
		DstPort:    inbound.DstPort,
	}
	if samePolicyEntry(childPairPolicy(child, dataplane.SADirOut, pair), delivery) {
		return policies
	}
	return append(policies, delivery)
}

// appendChildOutboundForwardPolicies appends, for each negotiated pair, the forward
// entry that lets a packet a protected host sends towards the tunnel reach the OUT
// lookup that protects it.
//
// RFC 4301 Section 5.1: "First consider the path for traffic entering the
// implementation via a protected interface and exiting via an unprotected
// interface." Step 3a: "If there is a match, then process the packet as specified by
// the matching cache entry, i.e., BYPASS, DISCARD, or PROTECT using AH or ESP." That
// decision is the OUT lookup's (SPD-O and SPD-S). Linux checks a forwarded packet in
// FWD first (ip_forward calls xfrm4_policy_check for XFRM_POLICY_FWD, then
// xfrm4_route_forward), and under `unmatched discard` the namespace FWD default is
// block (installUnmatched), so without an entry of its own the packet is dropped as
// XfrmInNoPols before the SPD-O lookup ever runs, and the tunnel carries no transit
// from the protected side. The receive policies do not cover it: their FWD entry
// matches the remote-to-local orientation and requires the SA's template.
//
// The entry is strongSwan's "outbound" FWD policy (install_policies_outbound in
// src/libcharon/sa/child_sa.c): the OUT selectors in the forward direction, an allow with
// no reqid that only hands the packet on to the OUT lookup, which still decides it. It
// ranks one place below the Child SA's own rank, as strongSwan installs it at a reduced
// priority, so the inbound forward policy of the same Child SA comes first where the two
// overlap.
//
// Ze departs from strongSwan in one thing. The entry of one tunnel can come before the
// inbound forward policy of another one, and a packet that the other one brought then
// meets it. Linux refuses at an allow with no template each packet that came out of a
// tunnel, so what one spoke sends to another would be dropped. The XFRM backend therefore
// gives the entry one optional template (dataplane/forward_template_linux.go,
// forwardEntryTemplates). It accepts a packet in the clear, and one out of any tunnel. The
// SA that brought the packet has checked it against its own selectors before (RFC 4301
// Section 5.2).
//
// It is built only where the FWD lookup is the one Ze's Child SA policies answer: a
// tunnel-mode Child SA (childReceivePolicies' forwardPolicy) at if_id 0. Transport mode
// carries nothing forwarded. A Child SA bound to an XFRM interface sits at the
// interface's if_id, while a packet routed into the interface is checked in FWD at
// if_id 0, where xfrmInterfaceExemptions already admits it under `unmatched discard`.
func appendChildOutboundForwardPolicies(policies []dataplane.SPParams, child *ChildSA) []dataplane.SPParams {
	if !child.forwardPolicy {
		return policies
	}
	if child.IfID != 0 {
		return policies
	}
	if len(child.Selectors) == 0 {
		return appendChildOutboundForwardPolicy(policies, child, policyPair{
			local:  child.TSLocal,
			remote: child.TSRemote,
		})
	}
	for _, pair := range child.Selectors {
		// RFC 4301 Section 4.4.2.
		pp, ok := childPolicyPair(child, pair)
		if !ok {
			continue
		}
		policies = appendChildOutboundForwardPolicy(policies, child, pp)
	}
	return policies
}

// appendChildOutboundForwardPolicy appends the outbound forward entry of one pair
// (appendChildOutboundForwardPolicies), unless it would carry the same kernel selector
// as the pair's own inbound forward policy. That happens when the pair's two sides are
// equal (0.0.0.0/0 to 0.0.0.0/0, the usual site-to-site selector). The kernel tells
// policies apart by selector, direction and if_id, never by action or priority, so the
// entry would replace the inbound forward policy and admit decrypted transit without
// its template. strongSwan's policy manager keeps the higher-priority inbound mapping
// in that case, and so does this: the inbound forward policy stays, and a cleartext
// packet that matches it is refused for lacking the SA it requires.
func appendChildOutboundForwardPolicy(policies []dataplane.SPParams, child *ChildSA, pair policyPair) []dataplane.SPParams {
	inbound := childPairPolicy(child, dataplane.SADirFwd, pair)
	outbound := childOutboundForwardPolicy(child, pair)
	if samePolicyEntry(inbound, outbound) {
		return policies
	}
	return append(policies, outbound)
}

// childOutboundForwardPolicy builds the outbound forward entry of one pair: the OUT
// policy's selector, owner, role and if_id in the forward direction, as an allow that asks
// for no SA (dataplane.SPActionBypass), one rank below the Child SA's own.
// It names no mode, endpoint, reqid or SA, and maps no ICMP error, because it hands the
// packet to the OUT lookup rather than to a transform.
func childOutboundForwardPolicy(child *ChildSA, pair policyPair) dataplane.SPParams {
	// RFC 4301 Section 5.1: the selector is the one the OUT lookup decides on.
	out := childPairPolicy(child, dataplane.SADirOut, pair)
	return dataplane.SPParams{
		Src:        out.Src,
		Dst:        out.Dst,
		Dir:        dataplane.SADirFwd,
		Action:     dataplane.SPActionBypass,
		Owner:      out.Owner,
		Role:       dataplane.PolicyRoleChildSA,
		IfID:       out.IfID,
		Priority:   out.Priority + 1,
		UpperProto: out.UpperProto,
		SrcPort:    out.SrcPort,
		DstPort:    out.DstPort,
	}
}

// appendChildPolicies implements RFC 4301 Section 4.4.2:
// "For each of the selectors defined in Section 4.4.1.1, the entry for an inbound
// SA in the SAD MUST be initially populated with the value or values negotiated
// at the time the SA was created." Each negotiated pair reaches the requested
// policy direction without widening its prefixes, ports or protocol.
func appendChildPolicies(out []dataplane.SPParams, child *ChildSA, dir dataplane.SADir) []dataplane.SPParams {
	if len(child.Selectors) == 0 {
		// RFC 4301 Section 4.4.2.
		return append(out, childPairPolicy(child, dir, policyPair{
			local:  child.TSLocal,
			remote: child.TSRemote,
		}))
	}
	for _, pair := range child.Selectors {
		// RFC 4301 Section 4.4.2.
		pp, ok := childPolicyPair(child, pair)
		if !ok {
			continue
		}
		// RFC 4301 Section 4.4.2.
		out = append(out, childPairPolicy(child, dir, pp))
	}
	return out
}

// childPolicyPair converts one negotiated pair of child to this node's orientation. ok
// is false for a pair that installs no policy. childPolicies and the cross-peer registry
// (innerSelectorPairOf) both build from it, so what the registry compares is what the
// dataplane installs.
func childPolicyPair(child *ChildSA, pair tsPair) (policyPair, bool) {
	if !pair.I.Port.ProgrammableForProtocol(pair.I.Proto) {
		return policyPair{}, false
	}
	if !pair.R.Port.ProgrammableForProtocol(pair.R.Proto) {
		return policyPair{}, false
	}
	// Selectors are in TSi/TSr orientation, and SelectorsLocalIsTSi says which half
	// is ours. LocalIsInitiator answers a DIFFERENT question -- which KEYMAT half
	// keys this pair -- and it flips at a rekey the peer starts while the selectors
	// stay put.
	local, remote := pair.R, pair.I
	if child.SelectorsLocalIsTSi {
		local, remote = pair.I, pair.R
	}
	// RFC 4301 Section 4.4.2: "the entry for an inbound SA in the SAD MUST be
	// initially populated with the value or values negotiated at the time the SA
	// was created." A pair's two halves each carry a protocol, and a packet matches
	// the pair only when it matches both (RFC 7296 Section 3.13), so the protocol the
	// pair negotiated is their intersection: TSi "any" with TSr TCP is TCP. Reading
	// one half alone installs "any" for that pair, wider than the negotiation.
	//
	// A pair whose protocols are disjoint matches no packet, so it protects nothing
	// and installs no policy. crossPairs and acceptablePairs never produce one.
	proto, ok := intersectProto(pair.I.Proto, pair.R.Proto)
	if !ok {
		return policyPair{}, false
	}
	// An OPAQUE "port" under ICMP is RFC 4301 Section 4.4.1.3's "willing to send ...
	// but NOT receive" form, and selectorPort would hand it on as exactly 0, which an
	// ICMP selector reads as type 0 code 0 (echo reply). programmableSelector refuses
	// OPAQUE at every negotiation, so no pair should carry it; one that does installs
	// no PROTECT policy and its traffic meets the catch-all discard, never the wrong
	// ICMP type.
	if dataplane.IsICMPProto(proto) && (local.Port.Form == ipsec.PortOpaque || remote.Port.Form == ipsec.PortOpaque) {
		return policyPair{}, false
	}
	// RFC 4301 Section 7.3: a single port 0, or ICMP type 0 code 0, is the selector
	// every forwarded fragment presents to the kernel (portMatchesEveryFragment), so the
	// SA would carry fragments Ze never negotiated. programmableSelector narrows it away
	// at every negotiation; this is the second check, on the path that builds the policy,
	// and a pair that fails it installs no PROTECT policy.
	if portMatchesEveryFragment(local.Port) {
		return policyPair{}, false
	}
	if portMatchesEveryFragment(remote.Port) {
		return policyPair{}, false
	}
	return policyPair{
		local:      local.Net,
		remote:     remote.Net,
		upperProto: proto,
		localPort:  selectorPort(local),
		remotePort: selectorPort(remote),
	}, true
}

// policyPair is one negotiated selector pair in this node's orientation, in the form a
// policy is built from.
type policyPair struct {
	local, remote         *net.IPNet
	upperProto            uint8
	localPort, remotePort dataplane.PortMatch
}

// childPairPolicy builds the Security Policy this Child SA installs for one
// direction and one negotiated pair. The kernel identifies a policy by its whole selector and by
// nothing else, so a delete that rebuilt only some of the fields would either miss the
// policy or match a wider one than it meant to. It is also what carries the Owner the
// dataplane refuses a foreign takeover on (dataplane.SPParams.Owner).
//
// Src/Dst are the traffic selectors, the inner traffic the policy matches.
// TunnelSrc/TunnelDst are the tunnel endpoints, the outer IP header addresses the
// kernel resolves the policy to a state through. Both pairs reverse with the direction.
//
// A TRANSPORT-mode policy carries NEITHER endpoint. RFC 4301 Section 4.4.1.2 leaves a
// transport-mode template's addresses unused, and dataplane.tunnelEndpoints REJECTS a
// non-tunnel policy that carries any, so supplying them would fail the install outright
// rather than be ignored.
func childPairPolicy(child *ChildSA, dir dataplane.SADir, pair policyPair) dataplane.SPParams {
	// A Child SA built by a test that fills the struct literally carries the zero
	// value, which is not a mode in the dataplane vocabulary. Resolved here exactly as
	// installChildSA resolves it, so the two agree.
	mode := child.Mode
	if mode == 0 {
		mode = modeTunnel
	}

	// RFC 4301 Section 4.4.1: "Thus, a user or administrator MUST be able to order the
	// entries to express a desired access control policy."
	//
	// An unset rank resolves to the default the same way the mode above does, and it
	// MUST NOT be passed through. Rank 0 is outside the range the config enforces
	// (1 to 2147483647: spdRankMin and spdRankMax, ipsec/validate.go), so it is a rank
	// no committed peer holds.
	priority := int(child.PolicyPriority)
	if priority == 0 {
		priority = dataplane.PriorityChildSA
	}

	src, dst := pair.local, pair.remote
	tunnelSrc, tunnelDst := child.LocalAddr, child.RemoteAddr
	srcPort, dstPort := pair.localPort, pair.remotePort
	// The SA this policy protects with, for a dataplane that binds by SA id rather
	// than by template addresses (dataplane.SPParams.SAID). It is the SPI of the SA
	// installed for the SAME direction.
	said := child.OutboundSPI
	switch dir {
	case dataplane.SADirIn, dataplane.SADirFwd:
		src, dst = pair.remote, pair.local
		tunnelSrc, tunnelDst = child.RemoteAddr, child.LocalAddr
		srcPort, dstPort = pair.remotePort, pair.localPort
		said = child.InboundSPI
	case dataplane.SADirOut:
		// Outbound selectors and endpoints already have local-to-remote orientation.
	default:
		panic("BUG: Child SA policy has an unknown direction")
	}
	if mode == modeTransport {
		tunnelSrc, tunnelDst = nil, nil
	}
	// RFC 4301 Section 4.4.1.1
	if dataplane.IsICMPProto(pair.upperProto) {
		// The sender's side carries the message type and code: RFC 4301 Section
		// 4.4.1.3 gives Local's "port" selector as the ICMP type and code the system
		// sends, and Remote's as the one it receives.
		side := pair.localPort
		if dir != dataplane.SADirOut {
			side = pair.remotePort
		}
		srcPort, dstPort = icmpSelectorFromIKE(side)
	}
	// RFC 7296 Section 3.13.1: "MIPv6 MH Type values are treated as a single
	// 16-bit integer port number, with Type in the most significant eight bits
	// and the least significant eight bits set to zero."
	// Only an ANY MH Type reaches this point: childPolicyPair refuses an exact one
	// (ipsec.PortSelector.ProgrammableForProtocol), because Linux decode_session6 does
	// not fill the MH Type and a policy on an exact Type drops the matching packet. Both
	// ports are written as the ANY the kernel holds for MH (xfrm_flowi_dport returns zero
	// for it, include/net/xfrm.h), never as the IKE encoding's 0..65535 range.
	if pair.upperProto == ipsec.MobilityHeaderProtocol {
		srcPort, dstPort = dataplane.AnyPortMatch(), dataplane.AnyPortMatch()
	}

	return dataplane.SPParams{
		Src: src,
		Dst: dst,
		Dir: dir,
		// Stated rather than left to the zero value. SPActionProtect IS zero, chosen so a
		// caller who forgets the field protects traffic instead of passing it in the
		// clear (dataplane.go). Naming it here says the choice was made, and it keeps the
		// contrast with the template-free BYPASS and DISCARD entries legible.
		Action:     dataplane.SPActionProtect,
		Owner:      child.Owner,
		Role:       dataplane.PolicyRoleChildSA,
		Proto:      protoESP,
		Mode:       mode,
		IfID:       child.IfID,
		ReqID:      child.ReqID,
		Priority:   priority,
		UpperProto: pair.upperProto,
		SrcPort:    srcPort,
		DstPort:    dstPort,
		TunnelSrc:  tunnelSrc,
		TunnelDst:  tunnelDst,
		SAID:       said,

		// RFC 4301 Section 6.2: "If no SA exists that would carry the outbound ICMP
		// message in question, and if no SPD entry would allow carriage of this outbound
		// ICMP error message, then an IPsec implementation MUST map the message to the
		// SA that would carry the return traffic associated with the packet that
		// triggered the ICMP error message." The outbound policy is the one that lookup
		// finds (dataplane.SPParams.ICMPErrorReturn).
		ICMPErrorReturn: dir == dataplane.SADirOut && !child.SkipICMPErrorCheck,
	}
}

// icmpSelectorFromIKE converts a negotiated ICMP "port" into the type and code
// selector the dataplane takes.
//
// RFC 4301 Section 4.4.1.1: "For IKE, the message type is placed in the most
// significant 8 bits of the 16-bit selector and the code is placed in the least
// significant 8 bits." The kernel holds the two apart, the type in the selector's
// source port and the code in its destination port (dataplane.IsICMPProto), so the
// IKE value cannot be written as a port: programmed that way, a selector for echo
// request (type 8, code 0, IKE value 2048) would match only a message of type 2048,
// which no ICMP message has.
//
// selectorPort produces only ANY and one exact value, and ts_narrow refuses a range,
// so those are the two forms handled. ANY is any type and any code.
func icmpSelectorFromIKE(p dataplane.PortMatch) (typ, code dataplane.PortMatch) {
	if p.IsAny() {
		return dataplane.AnyPortMatch(), dataplane.AnyPortMatch()
	}
	if p.Mask != 0xffff {
		panic("BUG: a negotiated ICMP selector is neither any nor one exact type and code")
	}
	return dataplane.ExactPortMatch(p.Port >> 8), dataplane.ExactPortMatch(p.Port & 0xff)
}

// firstSharingSelector returns the Child SA in keep that still answers to most of child's
// policies, the first of those that answer to as many, or nil when none answers to any.
//
// It exists because a Child SA's policies can outlive it in more than one way. A
// make-before-break REKEY leaves the retired pair and the replacement on one selector,
// and a parallel RE-INITIATION (RFC 7296 Section 2.4) leaves the old owner's child and
// the new handshake's pending child on one selector.
//
// It answers ONE survivor. A survivor that shares a part of the policies is answered, and
// removeChildSAExcept keeps that part. With two survivors that each need a policy the
// other does not, one of the two policies goes: a caller that has two MUST hand both to
// removeChildSAKeeping instead.
func firstSharingSelector(child *ChildSA, keep ...*ChildSA) *ChildSA {
	policies := childInstalledPolicies(child)
	var most *ChildSA
	left := len(policies)
	for _, k := range keep {
		if remaining := len(policiesNotIn(policies, k)); remaining < left {
			most, left = k, remaining
		}
	}
	return most
}

// policiesNotIn returns the policies that no Child SA of keep installs as well. A nil
// Child SA installs none.
func policiesNotIn(policies []dataplane.SPParams, keep ...*ChildSA) []dataplane.SPParams {
	var kept []dataplane.SPParams
	for _, k := range keep {
		if k != nil {
			kept = append(kept, childInstalledPolicies(k)...)
		}
	}
	out := make([]dataplane.SPParams, 0, len(policies))
	for i := range policies {
		if !installsPolicy(kept, &policies[i]) {
			out = append(out, policies[i])
		}
	}
	return out
}

// installsPolicy reports whether installs holds the policy p (sameInstalledPolicy).
func installsPolicy(installs []dataplane.SPParams, p *dataplane.SPParams) bool {
	for i := range installs {
		if sameInstalledPolicy(&installs[i], p) {
			return true
		}
	}
	return false
}

// sameInstalledPolicy reports whether a and b are one entry of the dataplane: the same
// selector and direction, the same owner, and the same job. A PROTECT policy and a
// delivery entry can share a selector, and they are two entries there
// (dataplane/policy_final.go).
func sameInstalledPolicy(a, b *dataplane.SPParams) bool {
	if a.Dir != b.Dir {
		return false
	}
	if a.Owner != b.Owner {
		return false
	}
	if (a.Action == dataplane.SPActionProtect) != (b.Action == dataplane.SPActionProtect) {
		return false
	}
	return samePolicyEntry(*a, *b)
}

// samePolicySelector reports whether two Child SAs answer to the SAME pair of kernel
// policies.
//
// It compares exactly the fields installChildSA feeds into SPParams, because the
// kernel identifies a policy by its whole selector and by nothing else: the traffic
// selectors, the XFRM if_id, and the upper-layer protocol and ports the negotiated
// selector narrows to. The SPIs are deliberately absent -- they identify STATES, and
// a rekey replaces states while leaving the selector alone.
//
// A Child SA installs one policy per negotiated pair (childPolicies), so the two answer
// to the same policies only when every pair matches, in order. It says nothing about a
// part of them, so a removal does not ask it: removeChildSAKeeping judges each policy.
func samePolicySelector(a, b *ChildSA) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	pa, pb := childPolicies(a, dataplane.SADirOut), childPolicies(b, dataplane.SADirOut)
	if len(pa) != len(pb) {
		return false
	}
	for i := range pa {
		if !samePolicyEntry(pa[i], pb[i]) {
			return false
		}
	}
	return true
}

// samePolicyEntry reports whether two policies carry the same kernel selector. A
// policy with no prefix on either side is never the same as anything, because the
// selector it would install is not one this Child SA negotiated.
func samePolicyEntry(a, b dataplane.SPParams) bool {
	if a.Src == nil || a.Dst == nil || b.Src == nil || b.Dst == nil {
		return false
	}
	return a.Src.String() == b.Src.String() &&
		a.Dst.String() == b.Dst.String() &&
		a.IfID == b.IfID &&
		a.UpperProto == b.UpperProto &&
		a.SrcPort == b.SrcPort &&
		a.DstPort == b.DstPort
}

// removeChildSA tears down an installed Child SA from the dataplane, states and
// policies both. Use it when nothing else needs the selector.
func removeChildSA(child *ChildSA, dp dataplane.Dataplane, log *slog.Logger) {
	removeChildSAExcept(child, nil, dp, log)
}

// removeChildSAExcept is removeChildSAKeeping with one survivor, or none when keep is nil.
func removeChildSAExcept(child, keep *ChildSA, dp dataplane.Dataplane, log *slog.Logger) {
	removeChildSAKeeping(child, dp, log, keep)
}

// removeChildSAKeeping tears down a Child SA, keeping each of its POLICIES that another
// Child SA installs as well: one of keep, or any other that the registry records as
// installed for the same peer (innerSelectorGuard.installedOf). So a caller that knows of
// no parallel handshake does not take the policies of its Child SA.
//
// A make-before-break rekey puts two Child SAs on one pair of policies.
// newRekeyedChild (rekey.go) inherits TSLocal, TSRemote, IfID, ReqID and Mode from
// the retired pair, so the replacement's install upserts the SAME selector rather
// than adding a second one (xfrmBackend.InstallPolicy). The kernel then holds
// exactly one policy per direction, shared by both pairs.
//
// Removing the retired pair therefore removed the LIVE pair's policy, and the tunnel
// stopped forwarding at the moment a rekey SUCCEEDED. MEASURED against strongSwan:
// interop scenario child-rekey reported "no ESP traffic after the rekey" with both Child SAs
// installed and healthy, because the peer's Delete for the old SPI took the
// survivor's policy with it.
//
// EACH policy is judged alone. A peer may answer a rekey with more selector pairs than
// the retired pair has, {X} with {X, Y}, and the two Child SAs then share the policies of
// X and no others. Judged as a whole they share nothing, and the removal of X from a
// live tunnel is worse than an outage: another peer's delivery entry can wait on that
// selector (dataplane/policy_final.go), takes its place, and passes the tunnel's traffic
// in the clear until the next rekey.
//
// RFC 7296 Section 2.8: "To rekey a Child SA within an existing IKE SA, create a new,
// equivalent SA (see Section 2.17 below), and when the new one is established,
// delete the old one." What is deleted is the old one, and no policy of the new one.
//
// The states are always removed: they are keyed by SPI and are never shared.
//
// When the whole tunnel is going away its Child SAs are removed one after the other, so a
// shared policy survives the first call and is removed by the last -- once, in total.
func removeChildSAKeeping(child *ChildSA, dp dataplane.Dataplane, log *slog.Logger, keep ...*ChildSA) {
	beginDataplaneWrite()
	defer endDataplaneWrite()

	if child == nil {
		return
	}
	// RFC 3948 Section 5.1: with no dataplane nothing was installed, so the record is
	// all this Child SA holds and it goes at once.
	if dp == nil {
		child.innerGuard.release(child)
		return
	}
	for _, installed := range child.innerGuard.installedOf(child.Owner) {
		if installed != child {
			keep = append(keep, installed)
		}
	}
	outbound := policiesNotIn(childSendPolicies(child), keep...)
	inbound := policiesNotIn(childReceivePolicies(child), keep...)
	left := removeChildSAOutgoing(child, dp, log, outbound)
	left = append(left, removeChildSAIncoming(child, dp, log, inbound)...)
	// RFC 3948 Section 5.1: "Implementors MUST devise ways of preventing this from
	// occurring." The record outlives the kernel policy, never the other way round
	// (dataplane policyOwners.deleteThenRelease). Releasing it while a policy this Child
	// SA installed is still in the kernel would let another peer claim an overlapping
	// tunnel beside a live one, and one packet could then match either. A policy that
	// could not be removed therefore keeps the record, stranded with the policies left,
	// and innerSelectorRegistry.retryStranded removes them and releases it later.
	releaseInnerRecord(child, dp, left, log)
	child.Clear()
	// "Asked out", because a dataplane that leaves its rules at this end (RulesLeaver) keeps them
	// and answers no error.
	log.Info("child-sa: removed", "in-spi", child.InboundSPI, "out-spi", child.OutboundSPI,
		"policies-asked-out", len(outbound)+len(inbound) != 0)
}

// releaseInnerRecord releases child's cross-peer record when every policy it installed
// is gone (left is empty), and otherwise strands it with the policies left and says why
// (removeChildSAExcept).
//
// The removal is not tried again here: the failure that just answered is the freshest
// fact about the kernel, and a loop at teardown would hold the session's goroutine.
// retryStranded tries again when it matters, each time a peer proposes a tunnel and
// each time a configuration is committed (inner_selectors.go).
func releaseInnerRecord(child *ChildSA, dp dataplane.Dataplane, left []dataplane.SPParams, log *slog.Logger) {
	if len(left) == 0 {
		child.innerGuard.release(child)
		return
	}
	// The commands are the dataplane's own (policyDeleteCommand): ip xfrm for the kernel,
	// vppctl for VPP.
	stranded := newStrandedPolicies(dp, left, log)
	child.innerGuard.strand(child, stranded)
	commands := make([]string, 0, len(stranded.left))
	for i := range stranded.left {
		commands = append(commands, stranded.left[i].command)
	}
	log.Warn("child-sa: a policy could not be removed, so its tunnel selectors stay reserved and "+
		"another peer proposing an overlapping tunnel is refused (RFC 3948 Section 5.1); Ze retries "+
		"the removal each time a peer proposes a tunnel and each time a configuration is committed, "+
		"and releases the selectors once it succeeds; to release them now, run each command in "+
		"commands with the dataplane's own tool, and the next proposal releases them, or as a last "+
		"resort restart Ze",
		"peer", child.Owner, "in-spi", child.InboundSPI, "out-spi", child.OutboundSPI, "commands", commands)
}

// removeStrandedPolicies tries again to remove each policy s names, and returns the
// ones still in the dataplane (policyGone). It is the retry of the removals
// removeChildSAOutgoing and removeChildSAIncoming made, through the same
// removeZePolicy, so a success also takes the entry out of the SPD ledger.
func removeStrandedPolicies(s *strandedPolicies) []strandedPolicy {
	beginDataplaneWrite()
	defer endDataplaneWrite()

	var left []strandedPolicy
	for i := range s.left {
		err := removeZePolicy(s.dp, s.left[i].params)
		if policyGone(err) {
			continue
		}
		s.log.Debug("child-sa: retry remove policy", "dir", dirLabel(s.left[i].params.Dir), "error", err)
		left = append(left, s.left[i])
	}
	return left
}

// policyGone reports whether a policy removal leaves no policy of this Child SA in the
// kernel: it succeeded, the kernel holds no such policy (ENOENT), or another peer owns
// the selector, so this Child SA's policy was never installed there. It is also true
// when the dataplane answers that it offers no XFRM (isXFRMUnsupported), the answer
// that let installChildSA keep a degraded Child SA whose policies never reached the
// dataplane. These are the cases removeZePolicy drops from the SPD ledger or never
// records there (spd_left.go), and any other failure is the one it keeps.
func policyGone(err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, syscall.ENOENT) {
		return true
	}
	if isXFRMUnsupported(err) {
		return true
	}
	_, owned := errors.AsType[*dataplane.PolicyOwnedError](err)
	return owned
}

// saStateGone reports whether the removal of an SA answered that the kernel holds no such
// state.
func saStateGone(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ESRCH)
}

// removeChildSAOutgoing removes the half of a Child SA pair this node SENDS on.
//
// RFC 7296 Section 1.4.1 needs the two halves separable: in the crossing case a node
// deletes "the outgoing SAs while processing the request and the incoming SAs while
// processing the response". Callers that close a whole pair use removeChildSA above.
//
// It returns the policies it was asked to remove that are still in the dataplane (every
// one whose removal policyGone does not accept), which removeChildSAKeeping needs before
// it releases the cross-peer record. It returns none when it removes no policy: outbound
// empty, no dataplane, or no Child SA.
//
// outbound holds the policies to remove, in install order: those of childSendPolicies
// that no surviving Child SA needs.
func removeChildSAOutgoing(child *ChildSA, dp dataplane.Dataplane, log *slog.Logger, outbound []dataplane.SPParams) []dataplane.SPParams {
	beginDataplaneWrite()
	defer endDataplaneWrite()

	// refuse-by-default: guards removeChildSAExcept -- with no dataplane no policy was removed, so none is left behind
	if dp == nil {
		return nil
	}
	// refuse-by-default: guards removeChildSAExcept -- with no Child SA no policy was removed, so none is left behind
	if child == nil {
		return nil
	}
	setChildRemoving(child, true)
	var left []dataplane.SPParams
	// RemovePolicyParams, not the three-argument RemovePolicy: it names the whole
	// selector the install used, and it carries the Owner the dataplane refuses a
	// foreign delete on (dataplane.SPParams.Owner). A refusal here means another
	// peer owns the selector, which is a takeover the install should already have
	// stopped, so it is logged at Warn rather than swallowed.
	//
	// The send path is removed in the reverse of its install order: the outbound
	// forward entries first, so no forwarded packet is admitted once the OUT entry
	// that would protect it is gone.
	for i := len(outbound) - 1; i >= 0; i-- {
		p := &outbound[i]
		if err := removeZePolicy(dp, *p); err != nil {
			logPolicyRemoveFailure(log, dirLabel(p.Dir), child, err)
			if !policyGone(err) {
				left = append(left, *p)
			}
		}
	}
	if err := dp.RemoveSA(child.OutboundSPI, child.RemoteAddr, protoESP); err != nil {
		if saStateGone(err) {
			// refuse-by-default: guards removeChildSAExcept -- ENOENT/ESRCH means the outbound XFRM state is already absent during teardown
			log.Debug("child-sa: outbound SA already absent", "peer", child.Owner, "spi", child.OutboundSPI, "error", err)
		} else {
			reportAttr := raiseChildRemoveIssue(child.Owner, "outbound", child.OutboundSPI, err, log)
			log.Warn("child-sa: failed to remove outbound XFRM state; a stranded kernel state remains and can affect later installs or traffic accounting",
				"code", codeDoctorIPsecChildRemoveFailed,
				"peer", child.Owner,
				"direction", "outbound",
				"spi", child.OutboundSPI,
				"error", err,
				"fix", fixShowIPsecDataplaneSA,
				reportAttr)
		}
	}
	return left
}

// removeChildSAIncoming removes the half of a Child SA pair this node RECEIVES on.
// The companion of removeChildSAOutgoing above: inbound holds the policies of
// childReceivePolicies to remove, and it returns those left the same way.
func removeChildSAIncoming(child *ChildSA, dp dataplane.Dataplane, log *slog.Logger, inbound []dataplane.SPParams) []dataplane.SPParams {
	beginDataplaneWrite()
	defer endDataplaneWrite()

	// refuse-by-default: guards removeChildSAExcept -- with no dataplane no policy was removed, so none is left behind
	if dp == nil {
		return nil
	}
	// refuse-by-default: guards removeChildSAExcept -- with no Child SA no policy was removed, so none is left behind
	if child == nil {
		return nil
	}
	setChildRemoving(child, true)
	var left []dataplane.SPParams
	for i := range inbound {
		p := &inbound[i]
		if err := removeZePolicy(dp, *p); err != nil {
			logPolicyRemoveFailure(log, dirLabel(p.Dir), child, err)
			if !policyGone(err) {
				left = append(left, *p)
			}
		}
	}
	if err := dp.RemoveSA(child.InboundSPI, child.LocalAddr, protoESP); err != nil {
		if saStateGone(err) {
			// refuse-by-default: guards removeChildSAExcept -- ENOENT/ESRCH means the inbound XFRM state is already absent during teardown
			log.Debug("child-sa: inbound SA already absent", "peer", child.Owner, "spi", child.InboundSPI, "error", err)
		} else {
			reportAttr := raiseChildRemoveIssue(child.Owner, "inbound", child.InboundSPI, err, log)
			log.Warn("child-sa: failed to remove inbound XFRM state; a stranded kernel state remains and can affect later installs or traffic accounting",
				"code", codeDoctorIPsecChildRemoveFailed,
				"peer", child.Owner,
				"direction", "inbound",
				"spi", child.InboundSPI,
				"error", err,
				"fix", fixShowIPsecDataplaneSA,
				reportAttr)
		}
	}
	return left
}

// logPolicyRemoveFailure reports a policy that could not be removed, at the level the
// CAUSE deserves.
//
// A refusal on ownership is not routine cleanup noise. It means a different peer holds
// this selector, so this Child SA's policy was never installed and something upstream
// let two peers negotiate one selector. A netlink failure on teardown stays at Debug:
// ENOENT (the policy is already gone) is ordinary, and any other failure is recorded in
// the SPD ledger (removeZePolicy, spd_left.go), which releaseSPD reports at Warn on exit.
func logPolicyRemoveFailure(log *slog.Logger, dir string, child *ChildSA, err error) {
	if owned, ok := errors.AsType[*dataplane.PolicyOwnedError](err); ok {
		log.Warn("child-sa: refused to remove a policy another peer owns",
			"direction", dir, "peer", child.Owner, "owner", owned.HeldBy, "error", err)
		return
	}
	log.Debug("child-sa: remove policy", "direction", dir, "error", err)
}

// selectorPort maps a negotiated port form to the kernel's port-plus-mask selector.
//
// RFC 7296 Section 3.13.1 gives three port forms and each maps to exactly one selector:
//
//	ANY (0..65535)   -> no constraint. Mask 0, which is what every policy carried before
//	                    ports existed, so an unconfigured peer programs the same bytes.
//	single port N    -> Port N, Mask 0xffff.
//	OPAQUE (65535/0) -> Port 0, Mask 0xffff. An opaque port is one that is NOT VISIBLE in
//	                    the packet, and a packet with no visible transport port presents
//	                    port 0 to the selector. It is deliberately NOT mapped to Mask 0:
//	                    Section 3.13.1 records that ANY includes OPAQUE, so answering an
//	                    OPAQUE negotiation with an any-port policy would program more
//	                    traffic than was negotiated.
func selectorPort(side tsSelector) dataplane.PortMatch {
	switch side.Port.Form {
	case ipsec.PortSingle:
		return dataplane.ExactPortMatch(side.Port.Port)
	case ipsec.PortOpaque:
		return dataplane.ExactPortMatch(0)
	case ipsec.PortAny, 0:
		return dataplane.AnyPortMatch()
	default:
		panic("BUG: unknown traffic selector port form")
	}
}

// tunnelStateSelectorSupported reports whether the backend declares support and
// this tunnel's inbound policy set is one concrete same-family selector. Missing
// prefixes have no inner-family answer, so they retain the existing AF_UNSPEC path.
func tunnelStateSelectorSupported(dp dataplane.Dataplane, policies []dataplane.SPParams) bool {
	capable, ok := dp.(dataplane.InboundStateSelectorInstaller)
	if !ok {
		return false
	}
	if !capable.InboundStateSelectorSupported() {
		return false
	}
	if len(policies) != 1 {
		return false
	}
	p := &policies[0]
	if p.Src == nil {
		return false
	}
	if p.Dst == nil {
		return false
	}
	if p.Src.IP.To16() == nil {
		return false
	}
	if p.Dst.IP.To16() == nil {
		return false
	}
	return sameFamily(p.Src, p.Dst)
}

// inboundStateSelector builds an inbound state's selector from the inbound
// policies of the same Child SA.
//
// RFC 4301 Section 4.4.2: "For each of the selectors defined in Section 4.4.1.1, the
// entry for an inbound SA in the SAD MUST be initially populated with the value or
// values negotiated at the time the SA was created."
//
// The legacy XFRM selector (x->sel) holds exactly one pair (Linux limitation
// LL-XFRM-STATE-ONE-SELECTOR, docs/architecture/linux-limitations.md). This helper
// serves that legacy path; declared complete scopes use childStateScope instead.
// Both producers guarantee that in transport mode: the responder narrows to one pair
// (narrowChildSelectorsIn) and the initiator refuses an answer of several
// (recordInitiatorSelectorsIn, ts_narrow.go). The tunnel caller checks exact
// representability before calling. Several policies here are therefore a Ze defect,
// refused rather than widened: a selector wider than the pairs would admit a
// decrypted packet the SA never negotiated (RFC 4301 Section 5.2).
func inboundStateSelector(policies []dataplane.SPParams) (*dataplane.SASelector, error) {
	if len(policies) != 1 {
		return nil, fmt.Errorf("a transport-mode Child SA holds %d negotiated pairs, and its one state selector holds exactly one", len(policies))
	}
	p := policies[0]
	return &dataplane.SASelector{
		Src:        p.Src,
		Dst:        p.Dst,
		UpperProto: p.UpperProto,
		SrcPort:    p.SrcPort,
		DstPort:    p.DstPort,
	}, nil
}

func ipToFullNet(ip net.IP) *net.IPNet {
	if ip4 := ip.To4(); ip4 != nil {
		return &net.IPNet{IP: ip4, Mask: net.CIDRMask(32, 32)}
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)}
}
