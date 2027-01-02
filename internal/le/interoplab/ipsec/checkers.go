// Design: docs/architecture/testing/interop.md -- complete typed assertions for every checked-in strongSwan scenario.
// Detail: helpers.go -- bounded observations and fail-closed protocol queries.
package ipsec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

type scenarioChecker func(context.Context, *scenarioLab) error

// scenarioCheck is one scenario's typed checker and what it does to the lab
// beyond reading it.
type scenarioCheck struct {
	run scenarioChecker
	// writesPeerSysctl marks a checker that writes strongSwan's sysctls while
	// the scenario runs (dropFragmentsAtPeer, vtiIPv6PeerInner, icmpErrorRoutes). Only that
	// scenario's strongSwan gets /proc/sys writable, under the generic net
	// sysctl profile; every other strongSwan keeps Docker's read-only /proc/sys.
	writesPeerSysctl bool
	// networkIPv6 is the IPv6 /64 the scenario's lab network carries beside
	// networkPrefix. Docker disables IPv6 on eth0 of a container attached to a
	// network without IPv6, and a start-time --sysctl
	// net.ipv6.conf.all.disable_ipv6=0 does not undo it (the lab read eth0 back
	// disabled), so a scenario that needs IPv6 on Ze's eth0 asks for an IPv6
	// network, as the BGP lab does for OSPFv3 (needsIPv6, internal/le/interoplab/
	// bgp/prepare.go). Docker then numbers each peer's eth0 at its host number.
	// The zero prefix keeps the network IPv4-only. Ze never gets /proc/sys
	// writable.
	networkIPv6 netip.Prefix
	// restartsZe marks a checker that restarts Ze. Ze then runs under restartingZe, which
	// starts it again and keeps the container: without that the network namespace, and every
	// rule in it, would end with the process.
	restartsZe bool
}

var scenarioCheckers = map[string]scenarioCheck{
	"child-rekey":                      {run: checkChildRekey},
	"child-rekey-life-bytes":           {run: checkChildRekeyLifeBytes},
	"child-rekey-narrowing":            {run: checkChildRekeyNarrowing},
	"child-rekey-refused-keeps-the-sa": {run: checkChildRekeyRefusedKeepsTheSA},
	"childless-ike-sa-ze-initiator":    {run: checkChildlessIKESAZeInitiator},
	"childless-ike-sa-ze-responder":    {run: checkChildlessIKESAZeResponder},
	"clear-reestablish":                {run: checkClearReestablish},
	"cookie-challenge":                 {run: checkCookieChallenge},
	"dataplane-readback":               {run: checkDataplaneReadback},
	"delete-while-window-held":         {run: checkDeleteWhileWindowHeld},
	"eap-mschapv2":                     {run: checkEAPMSCHAPv2},
	"eap-nak-method-negotiation":       {run: checkEAPNakMethodNegotiation},
	"eap-tls":                          {run: checkEAPTLS},
	"eap-tls13":                        {run: checkEAPTLS13},
	"eap-tls13-unauthorized-server":    {run: checkEAPTLS13UnauthorizedServer},
	"esn-both-offered":                 {run: checkESNBothOffered},
	"esn-extended-only-refused":        {run: checkESNExtendedOnlyRefused},
	"esn-optional-fallback":            {run: checkESNOptionalFallback},
	"esn-optional-prefer-strongswan":   {run: checkESNOptionalPreferStrongSwan},
	"esn-required-strongswan":          {run: checkESNRequiredStrongSwan},
	"esp-3des-sha1":                    {run: checkESPKernel("3des", "cbc(des3_ede)", "hmac(sha1)")},
	"esp-aes-cbc-sha256":               {run: checkESPKernel("aes256", "cbc(aes)", "hmac(sha256)")},
	"esp-chacha20poly1305":             {run: checkESPKernel("chacha20poly1305", "rfc7539esp(chacha20,poly1305)")},
	"esp-form-change":                  {run: checkESPFormChange},
	// The same two disagreeing ESP forms under a Ze firewall rule that drops
	// protocol esp on input: the fast path keeps its gate shut, so the rule drops
	// strongSwan's bare ESP and nothing is delivered (espformfirewall.go).
	"esp-form-firewall-drop":                 {run: checkESPFormFirewallDrop},
	"esp-integrity-only-null":                {run: checkESPIntegrityOnlyNull},
	"ike-aes-ccm16":                          {run: checkIKEAESCCM16},
	"ike-padded-probe-strongswan":            {run: checkIKEPaddedProbeStrongSwan, writesPeerSysctl: true},
	"ike-proposal-esn-refused":               {run: checkIKEProposalESNRefused},
	"ike-rekey-retries-in-the-named-group":   {run: checkIKERekeyRetriesInTheNamedGroup},
	"initiator-rekey-answer-narrows":         {run: checkInitiatorRekeyAnswerNarrows},
	"invalid-ke-retry":                       {run: checkInvalidKERetry},
	"ipsec-auth-corrupt-response-strongswan": {run: checkInitiatorSurvivesUnprotectedAuthResponse},
	"ipsec-bgp-redistribute-frr":             {run: checkIPsecBGPRedistributeFRR},
	// Ze rekeys its IKE SA with strongSwan, and `show vpn ipsec` keeps the
	// SA's established-at and uptime and advances its created-at (rekeyuptime.go).
	"ipsec-rekey-uptime-strongswan":                   {run: checkIPsecRekeyUptimeStrongSwan},
	"local-address-auto-uses-interface":               {run: checkLocalAddressAutoUsesInterface},
	"mobike-initiator":                                {run: checkMOBIKEInitiator},
	"mobike-responder":                                {run: checkMOBIKEResponder},
	"mtu-nat-installed-endpoint":                      {run: checkMTUNATInstalledEndpoint},
	"mtu-negotiated-transform":                        {run: checkMTUNegotiatedTransform},
	"mtu-tunnel-sizing-strongswan":                    {run: checkMTUTunnelSizingStrongSwan},
	"multiple-auth-ze-initiator":                      {run: checkMultipleAuthZeInitiator},
	"multiple-auth-ze-responder":                      {run: checkMultipleAuthZeResponder},
	"natt-transport-inner-checksum":                   {run: checkNATTTransportInnerChecksum},
	"natt-tunnel-inner-checksum":                      {run: checkNATTTunnelInnerChecksum},
	"out-of-sa-request-notified-over-sa":              {run: checkOutOfSARequestNotifiedOverSA},
	"peer-reload-narrowing":                           {run: checkPeerReloadNarrowing},
	"psk-site-to-site":                                {run: checkPSKSiteToSite},
	"real-nat-port-translated-eap-ze-responder":       {run: checkRealNATPortTranslatedEAPZeResponder},
	"real-nat-port-translated-transport-ze-responder": {run: checkRealNATPortTranslatedTransportZeResponder},
	"real-nat-port-translated-ze-responder":           {run: checkRealNATPortTranslatedZeResponder},
	// Ze initiates from behind the port translation and strongSwan reauthenticates
	// through the mapping (reauth.go).
	"real-nat-port-translated-responder-reauths-ze-initiator": {run: checkRealNATPortTranslatedResponderReauthsZeInitiator},
	"real-nat-rebind-repeated-request-ze-responder":           {run: checkRealNATRebindRepeatedRequestZeResponder},
	"real-nat-transport-rekey-after-ike-rekey":                {run: checkRealNATTransportRekeyAfterIKERekey},
	"real-nat-transport-ze-initiator":                         {run: checkRealNATTransportZeInitiator},
	"real-nat-transport-ze-initiator-rekey-after-ike-rekey":   {run: checkRealNATTransportZeInitiatorRekeyAfterIKERekey},
	"real-nat-transport-ze-responder":                         {run: checkRealNATTransportZeResponder},
	"real-nat-tunnel-control":                                 {run: checkRealNATTunnelControl},
	"responder-accepts-reinit":                                {run: checkResponderAcceptsReinit},
	"responder-reauths-ze-initiator":                          {run: checkResponderReauthsZeInitiator},
	"responder-eap-mschapv2":                                  {run: checkResponderEAPMSCHAPv2},
	"responder-eap-survives-unprotected-auth":                 {run: checkResponderEAPSurvivesUnprotectedAuth},
	"responder-eap-tls12":                                     {run: checkResponderEAPTLS12},
	"responder-eap-tls13":                                     {run: checkResponderEAPTLS13},
	// The leaf-only client establishes exactly as responder-eap-tls13 does, so it
	// runs the same checker: the scenario differs in its chain alone (RFC 5216
	// Section 5.3, Ze's intermediate-certificate list completes the path).
	"responder-eap-tls13-leaf-only-client":    {run: checkResponderEAPTLS13},
	"responder-eap-tls13-revoked-client":      {run: checkResponderEAPTLS13RevokedClient},
	"responder-eap-tls13-unauthorized-client": {run: checkResponderEAPTLS13UnauthorizedClient},
	"responder-ike-rekey":                     {run: checkResponderIKERekey},
	"responder-psk":                           {run: checkResponderPSK},
	"responder-two-subnets":                   {run: checkResponderTwoSubnets},
	// Ze initiates the same two pairs, and strongSwan's answer of one TSi and two
	// TSr selectors must install both (RFC 7296 Section 3.13), so the same policy
	// read decides it.
	"initiator-answer-one-local-two-remote": {run: checkResponderTwoSubnets},
	// Address-group traffic selectors (@sites x @branches) in responder and
	// initiator roles: both negotiated pairs on both peers, bidirectional traffic
	// across both branches with advancing directional SA counters, and off-policy
	// probes leaving SA counters unchanged (address_group_subnets.go).
	"responder-address-group-subnets": {run: checkResponderAddressGroupSubnets},
	"initiator-address-group-subnets": {run: checkInitiatorAddressGroupSubnets},
	"responder-raises-child-rekey":    {run: checkResponderRaisesChildRekey},
	// RFC 4301 Section 4.4.3.1: a remote-id sub-tree admits strongSwan's ID_FQDN under
	// it and refuses one outside it, the only change being strongSwan's local id
	// (padsubtree.go).
	"pad-subtree-identity": {run: checkPADSubtreeIdentity},
	// RFC 4301 Section 4.4.1: an operator DISCARD entry, in the default configuration,
	// drops traffic the policy-based tunnel beside it would carry, in both
	// directions, and the tunnel stays up (spddiscard.go).
	"spd-discard-entry": {run: checkSPDDiscardEntry},
	// A hub with two spokes, one of them down: its traffic is dropped or carried in its
	// own tunnel, never clear. Under both values of `unmatched`, and with the spokes at
	// two policy-priorities (hubspoke.go).
	"hub-spoke-down-no-cleartext-leak":             {run: checkHubSpokeNoCleartextLeak},
	"hub-spoke-unmatched-bypass-no-cleartext-leak": {run: checkHubSpokeNoCleartextLeak},
	"hub-spoke-ranked-no-cleartext-leak":           {run: checkHubSpokeNoCleartextLeak},
	// A restart of the plugin and one of Ze, while a host behind Ze sends into a tunnel: no
	// packet is clear (plannedrestart.go), under `unmatched bypass` and under the default. The
	// OSPFv3 entry beside the tunnel needs IPv6.
	"planned-restart-no-cleartext-leak":                   {run: checkPlannedRestartNoCleartextLeak, restartsZe: true, networkIPv6: leakWANLink},
	"planned-restart-unmatched-discard-no-cleartext-leak": {run: checkPlannedRestartNoCleartextLeak, restartsZe: true, networkIPv6: leakWANLink},
	// RFC 4301 Section 8.1: the outer DF bit of Ze's ESP, counted by strongSwan
	// under df-bit clear and then df-bit copy (dftreatment.go).
	"tunnel-df-treatment": {run: checkTunnelDFTreatment},
	// RFC 4301 Section 6.2: an ICMP error to Ze on the Child SA, delivered when its
	// payload header matches the selectors and dropped when it does not. strongSwan
	// forwards Ze's TTL-1 echoes, so its checker turns ip_forward on (icmperror.go).
	"icmp-error-payload-check":         {run: checkICMPErrorPayloadCheck, writesPeerSysctl: true},
	"unbound-inner-address-uniqueness": {run: checkUnboundInnerAddressUniqueness},
	"virtual-ip-assignment":            {run: checkVirtualIPAssignment},
	"virtual-ip-uniqueness":            {run: checkVirtualIPUniqueness},
	// IPv6 inside an IPv4 Child SA on vti0: the checker enables IPv6 on strongSwan's
	// lab interface, where its policy-based tunnel decapsulates (vtiipv6.go).
	"vti-ipv6-inner-ipv4-outer": {run: checkVTIIPv6InnerIPv4Outer, writesPeerSysctl: true},
	// The SPD selection function and vti0's own final entry under `unmatched discard`
	// (vtispd.go). strongSwan decapsulates IPv6 onto its lab interface, as above.
	"vti-unmatched-discard-interface-spd": {run: checkVTIUnmatchedDiscardInterfaceSPD, writesPeerSysctl: true},
	// The tunnel-source guard, observed from strongSwan's side of the WAN (vtispd.go).
	// Both lab interfaces carry IPv6 for the WAN path: the lab network carries
	// leakWANLink, and strongSwan's checker also writes its sysctls for the tunnel.
	"vti-ipv6-tunnel-source-no-cleartext-leak": {run: checkVTIIPv6TunnelSourceNoCleartextLeak, writesPeerSysctl: true, networkIPv6: leakWANLink},
	// RFC 8247 Section 3.1 legacy signatures: strongSwan runs with RFC 7427 off, so
	// Ze signs and verifies the AUTH method of each key (legacysig.go).
	"x509-legacy-ecdsa-p256-signature": {run: checkLegacySignature("ECDSA-256 signature")},
	"x509-legacy-ecdsa-p384-signature": {run: checkLegacySignature("ECDSA-384 signature")},
	"x509-legacy-ecdsa-p521-signature": {run: checkLegacySignature("ECDSA-521 signature")},
	"x509-legacy-rsa-signature":        {run: checkLegacySignature("RSA signature")},
	// The same exchange with strongSwan initiating, so Ze signs as the responder
	// from the notify-free IKE_SA_INIT request it answered (responder.go).
	"x509-legacy-rsa-signature-ze-responder": {run: checkLegacySignature("RSA signature")},
	// RFC 8420 Ed25519 under RFC 7427 method 14: Ze signs with an Ed25519 leaf
	// against strongSwan's P-256 one, then the reverse with strongSwan initiating
	// (eddsa.go).
	"x509-ed25519-ze-initiator": {run: checkEd25519ZeSigns},
	"x509-ed25519-ze-responder": {run: checkEd25519ZeVerifies},
	// The same two directions with Ed448 (RFC 8420), the responder also refusing
	// an Ed448 leaf from a CA Ze does not trust (eddsa.go).
	"x509-ed448-ze-initiator": {run: checkEd448ZeSigns},
	"x509-ed448-ze-responder": {run: checkEd448ZeVerifies},
	// RFC 5280 Section 6.1.3 (a)(3) and RFC 4945 Section 5.1.3.12: Ze, as the
	// initiator, checks strongSwan's certificate against its pki ca's revocation
	// list and for its purpose. Each refusal has a twin that differs by one file
	// and establishes (certpolicy.go).
	"x509-crl-revoked-peer-ze-initiator":             {run: checkPeerCertificateRefused(zeRevokedCause)},
	"x509-crl-unrevoked-peer-ze-initiator":           {run: checkPeerCertificateAccepted},
	"x509-eku-server-auth-only-refused-ze-initiator": {run: checkPeerCertificateRefused(zeWrongPurposeCause)},
	"x509-eku-ipsec-ike-ze-initiator":                {run: checkPeerCertificateAccepted},
}

// ScenarioNames returns every typed checker name in lexical selection order.
func ScenarioNames() []string {
	names := make([]string, 0, len(scenarioCheckers))
	for name := range scenarioCheckers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func checkerAdapters() map[string]interoplab.Checker {
	adapters := make(map[string]interoplab.Checker, len(scenarioCheckers))
	for name := range scenarioCheckers {
		adapters[name] = func(context.Context, *interoplab.CheckContext) error { return nil }
	}
	return adapters
}

func establish(ctx context.Context, lab *scenarioLab) error {
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return err
	}
	return lab.waitChild(ctx, "")
}

// requireContains fails with message when text lacks needle, and the failure names
// the needle and carries the text it searched, bounded by interoplab.OutputExcerpt,
// so a red says what the peer printed and not only what the checker expected.
func requireContains(text, needle, message string) error {
	if !strings.Contains(text, needle) {
		return fmt.Errorf("%s: %q not found; searched output:\n%s", message, needle, interoplab.OutputExcerpt(text))
	}
	return nil
}

func checkPSKSiteToSite(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 2); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the XFRM tunnel")
}

// zeCCM16Transform is what ze answers for the transform of RFC 5282 Section 7.2 whose
// Transform ID is "16 for AES CCM with a 16-octet ICV". The string is produced by
// crypto.EncryptionID.String (internal/component/ike/crypto/transform.go) and reported
// by `show vpn ipsec` as the SA's encryption field.
const zeCCM16Transform = "aes-ccm-16"

// swanCCM16Proposal is charon's own record of the IKE proposal it selected, written by
// ike_init.c through proposal_t's %P printer, which renders the transform type, the
// algorithm name and the key length it read off the wire. The "IKE:" prefix is
// load-bearing: charon logs the Child SA's proposal in the same words behind an "ESP:"
// prefix, and that one is AES GCM in this scenario.
//
// It is charon DECODING ze's Transform Substructure, so it is a fact about the octets
// ze sent rather than about ze's intent.
const swanCCM16Proposal = "selected proposal: IKE:AES_CCM_16_256/"

// checkIKEAESCCM16 proves that ze and strongSwan protect an IKE SA's Encrypted payload
// with AES CCM, and that the Child SA the exchange creates then carries traffic.
//
// RFC 5282 Section 7.2 assigns the transform "16 for AES CCM with a 16-octet ICV", and
// Section 3.2 says "AES CCM provides an encrypted ICV", so the transform carries its own
// integrity and the proposal offers INTEG NONE beside it. Section 4 fixes what the two
// implementations have to agree on for any of it to verify: "For the use of AES CCM with
// the IKEv2 Encrypted Payload, this default nonce format MUST be used and an 11 octet
// nonce MUST be used", the nonce being the three-octet salt from KEYMAT concatenated
// with the eight-octet IV on the wire.
//
// Three observations, and they are three events rather than one:
//
// 1. charon's selected-proposal line comes out of IKE_SA_INIT, which is not encrypted.
// It proves the two implementations agreed on Transform ID 16 at a 256-bit key, and it
// proves nothing about the CCM construction.
//
// 2. The IKE SA reaching ESTABLISHED and the Child SA INSTALLED is charon having
// DECRYPTED ze's IKE_AUTH request and verified its encrypted ICV, and ze having done the
// same to charon's response. A salt of the wrong width, an IV that is not eight octets,
// or an ICV of the wrong length breaks this one while leaving the first intact.
//
// 3. ze's own view of the SA names the transform it keyed. It is necessary and not
// sufficient, which is why it is asserted after the peer's line rather than instead of
// it: ze reporting AES CCM is ze's own claim about ze.
//
// The traffic check closes the path: an installed Child SA that carries no ESP in both
// directions is a control-plane result, and this lab has measured a lossless ping that
// no tunnel protected (helpers.go, verifyESPDirections).
func checkIKEAESCCM16(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if err := lab.waitLog(ctx, swanPeer, swanCCM16Proposal, lab.timeout); err != nil {
		return err
	}
	encryption, err := lab.zeIKEEncryption(ctx, swanConfigPeer)
	if err != nil {
		return err
	}
	if encryption != zeCCM16Transform {
		return fmt.Errorf("ze reports the IKE SA encryption as %q, want %q", encryption, zeCCM16Transform)
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the AES CCM tunnel")
}

// swanNullESPProposal is charon's record of the ESP proposal it selected: NULL
// encryption beside HMAC-SHA2-256-128. It is charon DECODING ze's SAi2 Transform
// Substructures, so it is a fact about the octets ze sent.
const swanNullESPProposal = "selected proposal: ESP:NULL/HMAC_SHA2_256_128/"

// zeNullESPEncryption is what `show vpn ipsec` reports as the Child SA's
// esp-encryption field for the null cipher (ipsec.EncryptionAlgo.String).
const zeNullESPEncryption = "null"

// checkESPIntegrityOnlyNull proves RFC 4303 Section 1 against strongSwan:
// "Integrity-only ESP MUST be offered as a service selection option, e.g., it must be
// negotiable in SA management protocols". ze initiates with one ESP proposal, NULL
// encryption with SHA-256 integrity, and charon accepts only that suite. charon's log
// names the ESP proposal it selected, ze's Child SA names the null cipher, both kernels
// hold the SAs, and the tunnel carries ESP in both directions, which proves the
// integrity keys agree.
func checkESPIntegrityOnlyNull(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if err := lab.waitLog(ctx, swanPeer, swanNullESPProposal, lab.timeout); err != nil {
		return err
	}
	encryption, err := lab.zeChildESPEncryption(ctx, swanConfigPeer)
	if err != nil {
		return err
	}
	if encryption != zeNullESPEncryption {
		return fmt.Errorf("ze reports the Child SA esp-encryption as %q, want the null cipher %q",
			encryption, zeNullESPEncryption)
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the integrity-only ESP tunnel")
}

// zeSecondESPProposal is what ze answers for the second configured ESP proposal of
// the scenario, in the configuration vocabulary that ipsec.EncryptionAlgo.String
// renders and `show vpn ipsec` reports as the Child SA's esp-encryption field.
const zeSecondESPProposal = "aes128gcm"

// swanSecondESPProposal is charon's own record of the ESP proposal it selected out of
// the two ze offered, written through proposal_t's %P printer with the "ESP:" prefix
// that tells it from the IKE proposal logged in the same words.
const swanSecondESPProposal = "selected proposal: ESP:AES_GCM_16_128/"

// checkMTUNegotiatedTransform proves that `show vpn ipsec` reports the ESP transform
// the peer ACCEPTED rather than the first one configured (AC-15 of
// spec-path-mtu-diagnostic). ze initiates with two ESP proposals and charon is
// configured to accept only the second, so charon's log names the second and ze's
// Child SA must name the same one. The tunnel then carries traffic, which proves the
// installed SA is keyed with what both sides report.
func checkMTUNegotiatedTransform(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if err := lab.waitLog(ctx, swanPeer, swanSecondESPProposal, lab.timeout); err != nil {
		return err
	}
	encryption, err := lab.zeChildESPEncryption(ctx, swanConfigPeer)
	if err != nil {
		return err
	}
	if encryption != zeSecondESPProposal {
		return fmt.Errorf("ze reports the Child SA esp-encryption as %q, want the accepted second proposal %q",
			encryption, zeSecondESPProposal)
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the tunnel keyed with the second proposal")
}

func checkEAPMSCHAPv2(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	state, err := lab.xfrmState(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(espSPIPattern.FindAllStringSubmatch(state, -1)) == 0 {
		return nil
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 2); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the EAP-MSCHAPv2 tunnel")
}

// eapNakFacts are strongSwan's own record of the refusal, in the order the
// exchange produces them.
//
// "initiating EAP_MD5 method" is charon offering Type 4: eap_authenticator.c
// logs "initiating %N method (id 0x%02X)" through eap_type_names. It is the
// positive evidence the absence assertions below need, because an exchange that
// never reached an EAP method Request would install no XFRM SA either.
//
// "EAP/RES/NAK" is charon's parsed-message summary for ze's Response: message.c
// renders an EAP payload as the payload name, the code short name and the type
// short name, so a Type-3 Response reads EAP/RES/NAK. charon decoded ze's octets
// to reach it, which is what makes it a fact about ze's bytes rather than about
// ze's intent.
//
// The lab-wide drop-in (test/interop-ipsec/strongswan-lab.conf) sets
// `flush_line = yes`, so both lines reach `docker logs` when charon writes them
// rather than when its stdio buffer fills. Without it a short exchange leaves
// them invisible and the wait below fails on charon's buffer instead of on
// charon's exchange.
var eapNakFacts = [...]string{
	"initiating EAP_MD5 method",
	"EAP/RES/NAK",
}

// checkEAPNakMethodNegotiation proves ze answers a Request for an authentication
// Type it does not run with a Nak another implementation parses as one.
//
// strongSwan is the authenticator and offers eap-md5, which RFC 7296 Section
// 2.16 puts out of ze's scope. ze runs eap-mschapv2 and answers with the legacy
// Nak of RFC 3748 Section 5.3.1.
//
// The scenario asserts the refusal rather than a tunnel, and the peer is the
// reason: the strongSwan image ships no eap-dynamic plugin, which is the only
// charon plugin that answers a received Nak by offering another method. So
// charon ends the exchange, and no XFRM SA appears at either end. That absence
// is read only after the two positive facts above, so a scenario that never got
// as far as EAP fails here instead of passing on an empty kernel.
func checkEAPNakMethodNegotiation(ctx context.Context, lab *scenarioLab) error {
	for _, fact := range eapNakFacts {
		if err := lab.waitLog(ctx, swanPeer, fact, lab.timeout); err != nil {
			return err
		}
	}
	if err := lab.checkXFRMCount(ctx, zePeer, 0); err != nil {
		return err
	}
	return lab.checkXFRMCount(ctx, swanPeer, 0)
}

var eapTLSRefusalFacts = [...]string{
	"cannot export the RFC 5216 Section 2.3 MSK",
	"for peer 172.28.0.3",
	"on TLS 1.2",
	"RFC 7627 extended master secret",
	"Move the peer to TLS 1.3 (RFC 9190)",
	"add RFC 7627 to its TLS 1.2 stack",
	"configure another EAP method",
	"crypto/tls: ExportKeyingMaterial is unavailable",
}

// checkEAPTLS drives strongSwan 5.9.14 as an EAP-TLS client on TLS 1.2 with no
// RFC 7627 extended master secret, and asserts ze refuses to derive the MSK.
//
// Each assertion is numbered, so a red run names which one failed and a
// discrimination record can cite it.
//
// RFC requirement: RFC7627-5.4-1 negative -- with strongSwan 5.9.14 completing
// an EAP-TLS handshake with ze on TLS 1.2 without the RFC 7627 extended master
// secret, ze logs that it cannot export the RFC 5216 Section 2.3 MSK, naming the
// peer, TLS 1.2, RFC 7627 and crypto/tls refusing ExportKeyingMaterial, and
// neither ze nor strongSwan installs an XFRM state.
// RFC requirement: RFC7627-5.4-2 negative -- on that same session the RFC 5705
// export EAP-TLS keys come from is refused: ze's log carries crypto/tls's
// "ExportKeyingMaterial is unavailable" with the refusal, and no XFRM state
// exists on either end, so EAP-TLS authenticates nothing.
func checkEAPTLS(ctx context.Context, lab *scenarioLab) error {
	const (
		// The grouped form is what `interopScenarioOf` (`internal/le/rfc`) reads to
		// learn which scenario a tagged checker drives.
		name = "eap-tls"
	)
	fail := func(assertion int, cause error) error {
		var tb textbuf.Buffer
		tb.Str("scenario ").Str(name).Str(" assertion ").Str(strconv.Itoa(assertion)).Str(": ").Err(cause)
		return errors.New(tb.String())
	}

	// Assertion 1. charon negotiated TLS 1.2, which is the condition under test.
	if err := lab.waitLog(ctx, swanPeer, "negotiated TLS 1.2", lab.timeout); err != nil {
		return fail(1, err)
	}
	// Assertion 2. charon completed the TLS handshake and derived its own MSK, so
	// the refusal below is ze's and not a failed handshake.
	if err := lab.waitLog(ctx, swanPeer, "EAP method EAP_TLS succeeded, MSK established", lab.timeout); err != nil {
		return fail(2, err)
	}
	// Assertion 3. ze logged that it cannot export the MSK.
	if err := lab.waitLog(ctx, zePeer, eapTLSRefusalFacts[0], lab.timeout); err != nil {
		return fail(3, err)
	}
	logs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return fail(4, err)
	}
	// Assertion 5. The refusal states every fact in eapTLSRefusalFacts, including
	// the crypto/tls sentence that names the refused export.
	for _, fact := range eapTLSRefusalFacts {
		if !strings.Contains(logs, fact) {
			return fail(5, interoplab.WithSearchedOutput(fmt.Errorf("ze's EAP-TLS refusal does not state: %s", fact), logs))
		}
	}
	// Assertion 6. ze installed no XFRM state from the refused exchange.
	if err := lab.checkXFRMCount(ctx, zePeer, 0); err != nil {
		return fail(6, err)
	}
	// Assertion 7. strongSwan installed none either.
	if err := lab.checkXFRMCount(ctx, swanPeer, 0); err != nil {
		return fail(7, err)
	}
	return nil
}

func checkEAPTLS13(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if err := requireContains(logs, "negotiated TLS 1.3", "strongSwan never logged negotiated TLS 1.3"); err != nil {
		return err
	}
	if strings.Contains(logs, "negotiated TLS 1.2") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan logged negotiated TLS 1.2; the version pin did not hold"), logs)
	}
	if err := requireContains(logs, "sending TLS cert request", "strongSwan's certificate_authorities list was empty"); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no traffic through the TLS 1.3 EAP-TLS tunnel")
}

func checkResponderPSK(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	spis, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(spis) == 0 {
		return nil
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 2); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic through the responder tunnel")
}

// RFC requirement: RFC9190-2.5-1 positive -- charon's client_process reads the
// protected success indication, requires it to be exactly one octet equal to
// 0, and logs this line only after it has accepted it
// (src/libcharon/plugins/eap_tls/eap_tls.c). Its presence is another
// implementation confirming, on the wire, that Ze sent the encrypted TLS
// record with application data 0x00 the section demands.
// RFC requirement: RFC9190-2.5-1 negative -- the same client refuses to
// produce an MSK when the indication is absent, and says so:
// get_msk logs "missing protected success indication for EAP-TLS with TLS
// 1.3" and returns FAILED. MEASURED 2026-08-12 with tlsMethod.indicateSuccess
// reverted: this line appears and wait_sa_established above times out, so the
// assertion below is what names the cause rather than leaving a bare timeout.
func checkResponderEAPTLS13(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if !strings.Contains(logs, "negotiated TLS 1.3") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan never logged negotiated TLS 1.3"), logs)
	}
	if strings.Contains(logs, "negotiated TLS 1.2") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan logged negotiated TLS 1.2"), logs)
	}
	if !strings.Contains(logs, "received protected success indication via TLS") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan never accepted the RFC 9190 Section 2.5 protected success indication"), logs)
	}
	if strings.Contains(logs, "missing protected success indication") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan reports a missing protected success indication"), logs)
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	_, err = lab.waitXFRM(ctx, zePeer)
	return err
}

// checkResponderEAPTLS13RevokedClient is the mirror of checkResponderEAPTLS13,
// and the only difference between the two scenarios is one file: the CRL ze
// holds for the CA lists the strongSwan client certificate's serial number.
//
// RFC requirement: RFC9190-5.4-1 positive -- "When EAP-TLS is used with TLS 1.3,
// the revocation status of all the certificates in the certificate chains MUST
// be checked (except the trust anchor)." Ze is the EAP-TLS server here. charon
// negotiates TLS 1.3, sends its client certificate, and gets back ze's fatal
// bad_certificate alert instead of the protected success indication its sibling
// scenario receives. No SA is established and neither end installs an XFRM
// state. The certificate is valid and issued by the trusted CA, and
// responder-eap-tls13 establishes with the same material, so the revocation is
// the only thing this refusal can be about.
//
// The assertions read BOTH accounts. Charon's is ze's wire output read by another
// implementation, which is the stronger evidence about the refusal itself. Ze's
// own log is what an operator has, and it is asserted here because charon
// abandons the exchange after the alert rather than answering it: the refusal
// therefore has to be reported on the round that sends the alert, and a report
// held back for the EAP-Failure round would leave this scenario with ze saying
// nothing at all
// (plan/journal/diagnosis-parked-until-a-round-the-peer-may-never-send.md).
func checkResponderEAPTLS13RevokedClient(ctx context.Context, lab *scenarioLab) error {
	const (
		// The grouped form is what `interopScenarioOf` (`internal/le/rfc`) reads to
		// learn which scenario a tagged checker drives. It cannot drive this suite
		// yet (plan/journal/gate-excludes-part-of-its-population.md, 2026-09-05
		// row), so the shape is here for the day it can.
		name = "responder-eap-tls13-revoked-client"
	)
	// Every assertion here is an ABSENCE on ze's side: no SA, no XFRM state. The
	// operator reading a red run therefore has nothing to look at unless the
	// failure carries the two peers' own accounts, so it does.
	fail := func(assertion int, cause error) error {
		var tb textbuf.Buffer
		tb.Str("scenario ").Str(name).Str(" assertion ").Str(strconv.Itoa(assertion)).Str(": ").Err(cause)
		// context.Background(), because the failure that brought us here is often
		// a wait that ran the scenario context out. Reading the logs under a dead
		// context would answer nothing exactly when the operator needs them.
		for _, peer := range []string{zePeer, swanPeer} {
			tb.Str("\n--- ").Str(peer).Str(" logs ---\n")
			logs, err := lab.logs(context.Background(), peer)
			if err != nil {
				// Say that the account is missing. Dropping the peer silently
				// would leave the operator reading a failure with no evidence and
				// no reason for its absence (ai/rules/principles.md).
				tb.Str("unavailable: ").Err(err)
				continue
			}
			tb.Str(strings.TrimSpace(logs))
		}
		return errors.New(tb.String())
	}

	// Assertion 1. The refusal ze REACHED is the positive fact. A run that merely
	// failed to establish proves nothing about which check refused it.
	if err := lab.waitLog(ctx, swanPeer, "received fatal TLS alert 'bad certificate'", lab.timeout); err != nil {
		return fail(1, err)
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return fail(2, err)
	}
	// Assertion 3. Section 5.4's obligation opens "When EAP-TLS is used with TLS
	// 1.3", so a run that fell back to TLS 1.2 would prove nothing about it.
	if !strings.Contains(logs, "negotiated TLS 1.3") {
		return fail(3, interoplab.WithSearchedOutput(errors.New("charon never logged negotiated TLS 1.3, so this run does not exercise the TLS 1.3 obligation"), logs))
	}
	// Assertion 4. The exchange reached the certificate. Without this, an earlier
	// failure carrying the same alert would pass for a revocation refusal.
	if !strings.Contains(logs, "sending TLS client certificate") {
		return fail(4, interoplab.WithSearchedOutput(errors.New("charon never sent its client certificate, so ze refused something earlier than the chain"), logs))
	}
	// Assertion 5. The method failed rather than the SA failing later for an
	// unrelated reason.
	if !strings.Contains(logs, "EAP_TLS method failed") {
		return fail(5, interoplab.WithSearchedOutput(errors.New("charon did not report the EAP-TLS method failing"), logs))
	}
	// Assertion 6. Its sibling's success marker is absent. responder-eap-tls13
	// asserts charon logs it, so this is the one observable that flips between
	// the two scenarios on the strength of the CRL alone.
	if strings.Contains(logs, "received protected success indication via TLS") {
		return fail(6, interoplab.WithSearchedOutput(errors.New("charon received the protected success indication, so ze concluded an exchange it had to refuse"), logs))
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return fail(7, err)
	}
	// Assertion 8. Nothing was keyed on either side, so no traffic can flow to a
	// peer whose certificate the CA has withdrawn.
	if strings.Contains(sas, "ESTABLISHED") {
		return fail(8, fmt.Errorf("strongSwan reports an established SA after ze refused a revoked client certificate: %s", sas))
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 0); err != nil {
		return fail(9, err)
	}
	if err := lab.checkXFRMCount(ctx, zePeer, 0); err != nil {
		return fail(10, err)
	}
	// Assertion 11. Ze told its own operator why. charon never answers the alert,
	// so this line is written on the round that sends it or it is never written at
	// all, and the operator is left with the 30s handshake timeout.
	if err := lab.waitLog(ctx, zePeer, "ike: EAP authentication failed", lab.timeout); err != nil {
		return fail(11, err)
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return fail(12, err)
	}
	// Assertion 13. The refusal names the revocation and not merely a failure.
	// Each fragment is one of the four facts an operator needs to act: which
	// certificate, which serial number, which CA withdrew it, and under which
	// obligation ze refused.
	for _, fragment := range []string{"was revoked", "(serial ", "revoked by", "RFC 9190 Section 5.4"} {
		if !strings.Contains(zeLogs, fragment) {
			return fail(13, interoplab.WithSearchedOutput(fmt.Errorf("ze's account of the refusal does not carry %q", fragment), zeLogs))
		}
	}
	return nil
}

// eapTLSRefusalError formats a numbered negative EAP-TLS assertion failure with
// both peers' logs attached under a fresh context so a timeout still carries
// diagnostic evidence.
func eapTLSRefusalError(name string, lab *scenarioLab, assertion int, cause error) error {
	var tb textbuf.Buffer
	tb.Str("scenario ").Str(name).Str(" assertion ").Str(strconv.Itoa(assertion)).Str(": ").Err(cause)
	for _, peer := range []string{zePeer, swanPeer} {
		tb.Str("\n--- ").Str(peer).Str(" logs ---\n")
		logs, err := lab.logs(context.Background(), peer)
		if err != nil {
			tb.Str("unavailable: ").Err(err)
			continue
		}
		tb.Str(strings.TrimSpace(logs))
	}
	return errors.New(tb.String())
}

// checkResponderEAPTLS13UnauthorizedClient is the mirror of checkResponderEAPTLS13
// with one line changed in ze.conf: allowed-identities expects
// "other-client.example.com" instead of strongSwan's valid CA-signed client SAN
// ("swan-eap-client"). Ze must refuse the client certificate with a fatal TLS
// bad_certificate alert, log the extracted SAN identity, and install zero XFRM SAs
// (RFC 5216 Section 5.2 and Section 5.3).
func checkResponderEAPTLS13UnauthorizedClient(ctx context.Context, lab *scenarioLab) error {
	const name = "responder-eap-tls13-unauthorized-client"
	fail := func(assertion int, cause error) error {
		return eapTLSRefusalError(name, lab, assertion, cause)
	}

	if err := lab.waitLog(ctx, swanPeer, "received fatal TLS alert 'bad certificate'", lab.timeout); err != nil {
		return fail(1, err)
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return fail(2, err)
	}
	if !strings.Contains(logs, "negotiated TLS 1.3") {
		return fail(3, interoplab.WithSearchedOutput(errors.New("charon never logged negotiated TLS 1.3"), logs))
	}
	if !strings.Contains(logs, "sending TLS client certificate") {
		return fail(4, interoplab.WithSearchedOutput(errors.New("charon never sent its client certificate, so ze refused something earlier than identity authorization"), logs))
	}
	if !strings.Contains(logs, "EAP_TLS method failed") {
		return fail(5, interoplab.WithSearchedOutput(errors.New("charon did not report the EAP-TLS method failing"), logs))
	}
	if strings.Contains(logs, "received protected success indication via TLS") {
		return fail(6, interoplab.WithSearchedOutput(errors.New("charon received the protected success indication, so ze accepted an unauthorized client identity"), logs))
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return fail(7, err)
	}
	if strings.Contains(sas, "ESTABLISHED") {
		return fail(8, fmt.Errorf("strongSwan reports an established SA after ze refused an unauthorized client identity: %s", sas))
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 0); err != nil {
		return fail(9, err)
	}
	if err := lab.checkXFRMCount(ctx, zePeer, 0); err != nil {
		return fail(10, err)
	}
	if err := lab.waitLog(ctx, zePeer, "ike: EAP authentication failed", lab.timeout); err != nil {
		return fail(11, err)
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return fail(12, err)
	}
	for _, fragment := range []string{"swan-eap-client", "is not authorized by allowed-identities", "RFC 5216 Section 5.3"} {
		if !strings.Contains(zeLogs, fragment) {
			return fail(13, interoplab.WithSearchedOutput(fmt.Errorf("ze's account of the refusal does not carry %q", fragment), zeLogs))
		}
	}
	return nil
}

// checkEAPTLS13UnauthorizedServer is the mirror of checkEAPTLS13 with one line
// changed in ze.conf: server-identity expects "other-server.example.com" instead of
// strongSwan's valid CA-signed server SAN ("172.28.0.3"). Ze must refuse the server
// certificate with a fatal TLS bad_certificate alert, log both the presented and
// expected Server-Id, and install zero XFRM SAs (RFC 5216 Section 5.3 / RFC 2818
// Section 3.1).
func checkEAPTLS13UnauthorizedServer(ctx context.Context, lab *scenarioLab) error {
	const name = "eap-tls13-unauthorized-server"
	fail := func(assertion int, cause error) error {
		return eapTLSRefusalError(name, lab, assertion, cause)
	}

	if err := lab.waitLog(ctx, swanPeer, "received fatal TLS alert 'bad certificate'", lab.timeout); err != nil {
		return fail(1, err)
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return fail(2, err)
	}
	if !strings.Contains(logs, "negotiated TLS 1.3") {
		return fail(3, interoplab.WithSearchedOutput(errors.New("charon never logged negotiated TLS 1.3"), logs))
	}
	if !strings.Contains(logs, "sending TLS cert request") {
		return fail(4, interoplab.WithSearchedOutput(errors.New("charon never sent its TLS server flight and cert request"), logs))
	}
	if !strings.Contains(logs, "EAP method EAP_TLS failed") {
		return fail(5, interoplab.WithSearchedOutput(errors.New("charon did not report the EAP-TLS method failing"), logs))
	}
	if strings.Contains(logs, "EAP method EAP_TLS succeeded") {
		return fail(6, interoplab.WithSearchedOutput(errors.New("charon reported EAP-TLS success despite mismatched server-identity"), logs))
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return fail(7, err)
	}
	if strings.Contains(sas, "ESTABLISHED") {
		return fail(8, fmt.Errorf("strongSwan reports an established SA after ze refused an unauthorized server identity: %s", sas))
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 0); err != nil {
		return fail(9, err)
	}
	if err := lab.checkXFRMCount(ctx, zePeer, 0); err != nil {
		return fail(10, err)
	}
	if err := lab.waitLog(ctx, zePeer, "ike: EAP failed", lab.timeout); err != nil {
		return fail(11, err)
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return fail(12, err)
	}
	for _, fragment := range []string{"172.28.0.3", "other-server.example.com", "does not match expected server-identity", "RFC 2818 Section 3.1"} {
		if !strings.Contains(zeLogs, fragment) {
			return fail(13, interoplab.WithSearchedOutput(fmt.Errorf("ze's account of the refusal does not carry %q", fragment), zeLogs))
		}
	}
	return nil
}

func checkResponderEAPMSCHAPv2(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.exec(ctx, swanPeer, cmdSwanctl, "--terminate", "--ike", "ze"); err != nil {
		return err
	}
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 30 * time.Second, Interval: time.Second, Description: "first responder EAP SA termination",
	}, func(probe context.Context) (string, error) { return lab.listSAs(probe) }, func(output string) bool {
		return !strings.Contains(output, "ESTABLISHED")
	})
	if err != nil {
		return err
	}
	swanLogs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return err
	}
	retransmitsBefore := strings.Count(swanLogs, "retransmit 1 of request")
	reprocessedBefore := strings.Count(zeLogs, "EAP round missing EAP payload")
	if _, err := lab.exec(ctx, swanPeer, iptablesCommand, "-I", netfilterChainInput, "1", "-s", zeIP, "-p", "udp", "--sport", "4500", "-j", "DROP"); err != nil {
		return err
	}
	defer lab.execQuiet(context.Background(), swanPeer, iptablesCommand, "-D", netfilterChainInput, "-s", zeIP, "-p", "udp", "--sport", "4500", "-j", "DROP")
	if err := lab.check.Lab.ExecDetached(ctx, swanPeer, []string{cmdSwanctl, "--initiate", "--child", "ze-child"}, nil); err != nil {
		return err
	}
	if err := waitDuration(ctx, 8*time.Second); err != nil {
		return err
	}
	lab.execQuiet(ctx, swanPeer, iptablesCommand, "-D", netfilterChainInput, "-s", zeIP, "-p", "udp", "--sport", "4500", "-j", "DROP")
	zeLogs, err = lab.logs(ctx, zePeer)
	if err != nil {
		return err
	}
	if strings.Count(zeLogs, "EAP round missing EAP payload") > reprocessedBefore {
		return interoplab.WithSearchedOutput(fmt.Errorf("ze re-processed retransmitted IKE_AUTH instead of replaying its cached response"), zeLogs)
	}
	if err := lab.waitSA(ctx, 60*time.Second); err != nil {
		return err
	}
	if err := lab.waitChild(ctx, ""); err != nil {
		return err
	}
	swanLogs, err = lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if strings.Count(swanLogs, "retransmit 1 of request") <= retransmitsBefore {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan retransmitted nothing during the blackout; duplicate replay assertion is vacuous"), swanLogs)
	}
	return nil
}

func checkChildRekey(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	initial, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if err := waitRekeyAndDelete(ctx, lab, 90*time.Second, false); err != nil {
		return err
	}
	if len(initial) == 0 {
		return nil
	}
	if err := waitDuration(ctx, 3*time.Second); err != nil {
		return err
	}
	after, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(after) == 0 || sameStrings(initial, after) {
		return fmt.Errorf("ESP SPIs did not change after rekey")
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic after the rekey")
}

func checkResponderRaisesChildRekey(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	initial, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if err := waitRekeyAndDelete(ctx, lab, 120*time.Second, true); err != nil {
		return err
	}
	if len(initial) == 0 {
		return nil
	}
	if err := waitDuration(ctx, 3*time.Second); err != nil {
		return err
	}
	after, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(after) == 0 || sameStrings(initial, after) {
		return fmt.Errorf("ESP SPIs did not change after responder-role Ze rekey")
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic after the rekey Ze raised")
}

func waitRekeyAndDelete(ctx context.Context, lab *scenarioLab, timeout time.Duration, responderRole bool) error {
	outOfWindow := regexp.MustCompile(`expected \d+, ignored`)
	logs, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: timeout, Interval: 2 * time.Second, Description: "strongSwan CREATE_CHILD_SA rekey and old-SA delete",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(logs string) bool {
		rejected := outOfWindow.MatchString(logs) || strings.Contains(logs, "INVALID_MESSAGE_ID")
		completed := strings.Contains(logs, "parsed CREATE_CHILD_SA request") &&
			strings.Contains(logs, "REKEY_SA") &&
			strings.Contains(logs, "received DELETE for ESP CHILD_SA")
		return rejected || completed
	})
	if err != nil {
		// err already carries the wait's last logs, bounded by OutputExcerpt.
		if !strings.Contains(logs, "parsed CREATE_CHILD_SA request") || !strings.Contains(logs, "REKEY_SA") {
			return fmt.Errorf("strongSwan never parsed a CREATE_CHILD_SA REKEY_SA request from Ze: %w", err)
		}
		if !strings.Contains(logs, "received DELETE for ESP CHILD_SA") {
			return fmt.Errorf("strongSwan never received Ze's Delete for the old ESP SA: %w", err)
		}
		return err
	}
	if outOfWindow.MatchString(logs) || strings.Contains(logs, "INVALID_MESSAGE_ID") {
		role := "initiator-role"
		if responderRole {
			role = "responder-role"
		}
		return fmt.Errorf("strongSwan rejected a Message ID from %s Ze", role)
	}
	return nil
}

func checkResponderIKERekey(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	logs, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 120 * time.Second, Interval: 3 * time.Second, Description: "strongSwan peer-initiated IKE-SA rekey",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(logs string) bool {
		failed := strings.Contains(logs, "INVALID_SYNTAX") || strings.Contains(logs, "no IKE config found")
		completed := strings.Contains(logs, "rekeyed") && strings.Contains(logs, "IKE_SA ze[")
		return failed || completed
	})
	if err != nil {
		return err
	}
	if strings.Contains(logs, "INVALID_SYNTAX") || strings.Contains(logs, "no IKE config found") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan reported an error during IKE rekey"), logs)
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	return requireContains(sas, "ESTABLISHED", "strongSwan IKE SA is not ESTABLISHED after the rekey")
}

func checkClearReestablish(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	before, err := lab.espSPIs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if len(before) == 0 {
		return fmt.Errorf("empty ESP SPI snapshot before clear")
	}
	if _, err := lab.zeCLI(ctx, "clear vpn ipsec sa all"); err != nil {
		return err
	}
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 30 * time.Second, Interval: 2 * time.Second, Description: "new ESP SA after clear",
	}, func(probe context.Context) (map[string]struct{}, error) { return lab.espSPIs(probe, swanPeer) }, func(after map[string]struct{}) bool {
		return newStrings(before, after)
	})
	if err != nil {
		return err
	}
	return lab.waitSA(ctx, lab.timeout)
}

func checkResponderAcceptsReinit(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	before, err := lab.espSPIs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if len(before) == 0 {
		return fmt.Errorf("empty ESP SPI snapshot before re-init")
	}
	if err := lab.breakLink(ctx); err != nil {
		return err
	}
	lab.execQuiet(ctx, swanPeer, cmdSwanctl, "--terminate", "--ike", "ze")
	lab.restoreLink(ctx)
	if _, err := lab.exec(ctx, swanPeer, cmdSwanctl, "--initiate", "--child", "ze-child"); err != nil {
		return err
	}
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 30 * time.Second, Interval: 2 * time.Second, Description: "new ESP SA after responder re-init",
	}, func(probe context.Context) (map[string]struct{}, error) { return lab.espSPIs(probe, swanPeer) }, func(after map[string]struct{}) bool {
		return newStrings(before, after)
	})
	if err != nil {
		return err
	}
	return lab.waitSA(ctx, lab.timeout)
}

func checkCookieChallenge(ctx context.Context, lab *scenarioLab) error {
	if err := lab.waitLog(ctx, swanPeer, "parsed IKE_SA_INIT response 0 [ N(COOKIE) ]", lab.timeout); err != nil {
		return fmt.Errorf("strongSwan never parsed a COOKIE notification from Ze: %w", err)
	}
	if err := lab.waitLog(ctx, swanPeer, "generating IKE_SA_INIT request 0 [ N(COOKIE) SA KE No", lab.timeout); err != nil {
		return fmt.Errorf("strongSwan did not rebuild IKE_SA_INIT with COOKIE first: %w", err)
	}
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the tunnel built after the COOKIE challenge")
}

func checkInvalidKERetry(ctx context.Context, lab *scenarioLab) error {
	if err := lab.waitLog(ctx, zePeer, "retrying IKE_SA_INIT", lab.timeout); err != nil {
		return err
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return err
	}
	if !strings.Contains(zeLogs, "cause=invalid-ke-payload") {
		return interoplab.WithSearchedOutput(fmt.Errorf("ze retried IKE_SA_INIT for another cause"), zeLogs)
	}
	swanLogs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if !strings.Contains(swanLogs, "generating IKE_SA_INIT response 0 [ N(INVAL_KE) ]") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan never sent INVALID_KE_PAYLOAD; retry assertion is vacuous"), swanLogs)
	}
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "traffic did not flow through the retried IKE_SA_INIT tunnel")
}

// The strongSwan log lines checkChildRekeyNarrowing waits for after the reload.
// swanLogPeerDeletedIKE is logged at DBG1 by process_r (ike_delete.c, strongSwan 6.1.0),
// which runs only on a Delete the PEER sent, so it cannot be strongSwan's own deletion.
const (
	swanLogChildClosed    = "closing CHILD_SA ze-child{"
	swanLogPeerDeletedIKE = "received DELETE for IKE_SA ze["
)

func checkChildRekeyNarrowing(ctx context.Context, lab *scenarioLab) error {
	const wideLocal, wideRemote = "10.1.0.0/24", "10.2.0.0/24"
	const narrowLocal = "10.1.0.0/25"
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return err
	}
	if err := lab.waitChild(ctx, "ze-child"); err != nil {
		return err
	}
	if err := lab.waitChildSelectors(ctx, wideLocal, wideRemote); err != nil {
		return err
	}
	for _, peer := range []string{zePeer, swanPeer} {
		if err := lab.waitPolicyPair(ctx, peer, wideLocal, wideRemote, 90*time.Second); err != nil {
			return err
		}
	}
	if err := lab.assertZeSelectors(ctx, wideRemote, wideLocal); err != nil {
		return err
	}
	narrowConfig := "connections {\n    ze {\n        children {\n            ze-child {\n                local_ts = 10.1.0.0/25\n            }\n        }\n    }\n}\n"
	var tb textbuf.Buffer
	command := tb.Str("cat > /etc/swanctl/conf.d/zz-narrow.conf <<'EOF'\n").
		Str(narrowConfig).Str("EOF").String()
	if _, err := lab.exec(ctx, swanPeer, "sh", "-c", command); err != nil {
		return err
	}
	// The waits after the reload count only lines logged after it: the container's log
	// holds the whole run, where an earlier exchange can carry the same line.
	closedMark, err := lab.logMark(ctx, swanPeer, swanLogChildClosed)
	if err != nil {
		return err
	}
	deleteMark, err := lab.logMark(ctx, swanPeer, swanLogPeerDeletedIKE)
	if err != nil {
		return err
	}
	loaded, err := lab.query(ctx, swanPeer, cmdSwanctl, "--load-conns")
	if err != nil {
		return err
	}
	if !strings.Contains(loaded, "loaded connection 'ze'") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan did not load narrowed connection"), loaded)
	}
	// The reload has to take the wide Child SA down, or the narrowed selectors below could
	// never be negotiated. strongSwan (replace_children, vici_config.c) closes the Child
	// SA and re-creates it in place with CREATE_CHILD_SA, and logs the close as this line.
	if err := lab.waitLogAfter(ctx, swanPeer, swanLogChildClosed, closedMark, lab.timeout); err != nil {
		return err
	}
	// Ze answers a peer Delete of its only Child SA by reconnecting (owner decision Q-5),
	// and it MUST tell the peer it closed the IKE SA first (RFC 7296 Section 2.4), or
	// strongSwan sends its in-place CREATE_CHILD_SA into an IKE SA Ze no longer holds and
	// gets an unprotected INVALID_IKE_SPI back. Only process_r (ike_delete.c), which
	// handles the PEER's Delete, logs this line. "deleting IKE_SA" is also logged when
	// strongSwan deletes the IKE SA on its own initiative (build_i), so it proves nothing.
	if err := lab.waitLogAfter(ctx, swanPeer, swanLogPeerDeletedIKE, deleteMark, lab.timeout); err != nil {
		return fmt.Errorf("strongSwan logged no Delete from Ze for the IKE SA of the closed Child SA. "+
			"Ze may have dropped it without one, or the reload or the log read failed; "+
			"rerun with IPSEC_INTEROP_SCENARIO=child-rekey-narrowing ./le test integration interop-ipsec "+
			"and read both peers' logs: %w", err)
	}
	if err := lab.waitChildSelectors(ctx, narrowLocal, wideRemote); err != nil {
		return err
	}
	for _, peer := range []string{zePeer, swanPeer} {
		if err := lab.waitPolicyPair(ctx, peer, narrowLocal, wideRemote, 90*time.Second); err != nil {
			return err
		}
	}
	zePairs, err := lab.espPolicyPairs(ctx, zePeer)
	if err != nil {
		return err
	}
	swanPairs, err := lab.espPolicyPairs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if !sameStrings(zePairs, swanPairs) {
		return fmt.Errorf("the two ends hold different SPDs: Ze %v, strongSwan %v", zePairs, swanPairs)
	}
	return lab.assertZeSelectors(ctx, wideRemote, narrowLocal)
}

func checkPeerReloadNarrowing(ctx context.Context, lab *scenarioLab) error {
	const wideLocal, wideRemote = "10.1.0.0/24", "10.2.0.0/24"
	const narrowRemote = "10.2.0.0/25"
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return err
	}
	if err := lab.waitChild(ctx, "ze-child"); err != nil {
		return err
	}
	if err := lab.waitChildSelectors(ctx, wideLocal, wideRemote); err != nil {
		return err
	}
	for _, peer := range []string{zePeer, swanPeer} {
		if err := lab.waitPolicyPair(ctx, peer, wideLocal, wideRemote, 90*time.Second); err != nil {
			return err
		}
	}
	if err := lab.assertZeSelectors(ctx, wideRemote, wideLocal); err != nil {
		return err
	}
	if err := lab.reloadZe(ctx, filepath.Join(lab.check.Source.Directory, "ze-narrowed.conf")); err != nil {
		return err
	}
	if err := lab.waitChildSelectors(ctx, wideLocal, narrowRemote); err != nil {
		return err
	}
	for _, peer := range []string{zePeer, swanPeer} {
		if err := lab.waitPolicyPair(ctx, peer, wideLocal, narrowRemote, 90*time.Second); err != nil {
			return err
		}
	}
	zePairs, err := lab.espPolicyPairs(ctx, zePeer)
	if err != nil {
		return err
	}
	swanPairs, err := lab.espPolicyPairs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if !sameStrings(zePairs, swanPairs) {
		return fmt.Errorf("the two ends hold different SPDs")
	}
	return lab.assertZeSelectors(ctx, narrowRemote, wideLocal)
}

func checkInitiatorRekeyAnswerNarrows(ctx context.Context, lab *scenarioLab) error {
	const zeHalf = "10.2.0.0/24"
	const peerHalf = "10.1.0.0/24"
	const narrowedHalf = "10.2.0.0/25"
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return err
	}
	if err := lab.waitChild(ctx, "ze-child"); err != nil {
		return err
	}
	var tb textbuf.Buffer
	if err := lab.waitLog(ctx, swanPeer, tb.Str(peerHalf).Str(" === ").Str(zeHalf).Slice(), lab.timeout); err != nil {
		return err
	}
	if err := lab.waitPolicyPair(ctx, zePeer, zeHalf, peerHalf, 60*time.Second); err != nil {
		return err
	}
	if err := lab.assertZeSelectors(ctx, zeHalf, peerHalf); err != nil {
		return err
	}
	before, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(before) == 0 {
		return fmt.Errorf("ze holds no ESP state before narrowed rekey answer")
	}
	if err := lab.waitLog(ctx, swanPeer,
		tb.Reset().Str(peerHalf).Str(" === ").Str(narrowedHalf).Slice(), lab.timeout); err != nil {
		return err
	}
	refusal := tb.Reset().Str("narrows the scope in use ").Str(zeHalf).Str(" <-> ").
		Str(peerHalf).Str(" down to ").Str(narrowedHalf).Str(" <-> ").Str(peerHalf).String()
	if err := lab.waitLog(ctx, zePeer, refusal, lab.timeout); err != nil {
		return err
	}
	after, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if !sameStrings(before, after) {
		return fmt.Errorf("ze installed a replacement Child SA for a narrowed answer")
	}
	pairs, err := lab.espPolicyPairs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(pairs) != 1 {
		return fmt.Errorf("ze holds unexpected ESP policies: %v", pairs)
	}
	if _, ok := pairs[policyPair(zeHalf, peerHalf)]; !ok {
		return fmt.Errorf("ze no longer holds the original ESP policy")
	}
	return lab.assertZeSelectors(ctx, zeHalf, peerHalf)
}

func checkDeleteWhileWindowHeld(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	established := time.Now()
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	rekeysBefore := strings.Count(logs, "CREATE_CHILD_SA request")
	if err := lab.breakLink(ctx); err != nil {
		return err
	}
	defer lab.restoreLink(context.Background())
	informationals := strings.Count(logs, "parsed INFORMATIONAL request")
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 40 * time.Second, Interval: time.Second, Description: "unanswered Ze liveness probe at strongSwan",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(current string) bool {
		return strings.Count(current, "parsed INFORMATIONAL request") > informationals
	})
	if err != nil {
		return fmt.Errorf("request window was never proven held: %w", err)
	}
	for time.Since(established) < 20*time.Second {
		current, readErr := lab.logs(ctx, swanPeer)
		if readErr != nil {
			return readErr
		}
		if strings.Count(current, "CREATE_CHILD_SA request") > rekeysBefore {
			return interoplab.WithSearchedOutput(fmt.Errorf("ze sent CREATE_CHILD_SA while its liveness probe was unanswered"), current)
		}
		if err := waitDuration(ctx, time.Second); err != nil {
			return err
		}
	}
	lab.restoreLink(ctx)
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 12 * time.Second, Interval: time.Second, Description: "deferred rekey after request window frees",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(current string) bool {
		return strings.Count(current, "CREATE_CHILD_SA request") > rekeysBefore && strings.Contains(current, "REKEY_SA")
	})
	if err != nil {
		return err
	}
	return lab.waitLog(ctx, swanPeer, "received DELETE for ESP CHILD_SA", 15*time.Second)
}

// The window a refused Child SA rekey is resent in, as strongSwan logs it. Ze waits 15 s
// less up to 10% (refuseRekey, internal/component/ike/engine/inbound.go), then sends on
// the next one-second owner-loop tick: 13.5 to 16 s. The gap is measured between the
// timestamps charon writes on its two N(NO_PROP) lines (the scenario's strongswan.conf
// sets time_format and time_add_ms), never by when the checker reads them: a line can
// reach `docker logs` late, so a read time cannot tell a late line from a fast resend.
// The upper bound allows half a second for scheduling past the next tick.
const (
	childRekeyRefusedGapMin = 13500 * time.Millisecond
	childRekeyRefusedGapMax = 16500 * time.Millisecond
	// swanLogClock is the layout of the time_format and time_add_ms prefix the scenario
	// configures: "%H:%M:%S" followed by ".mmm".
	swanLogClock = "15:04:05.000"
)

var (
	// swanChildRekeyRefused matches strongSwan answering a CREATE_CHILD_SA with
	// NO_PROPOSAL_CHOSEN alone, and captures the timestamp charon wrote on the line.
	swanChildRekeyRefused = regexp.MustCompile(`(?m)^(\d{2}:\d{2}:\d{2}\.\d{3}) .*generating CREATE_CHILD_SA response \d+ \[ N\(NO_PROP\) \]`)
	// swanRekeyInvalidKE matches strongSwan answering a CREATE_CHILD_SA with
	// INVALID_KE_PAYLOAD alone.
	swanRekeyInvalidKE = regexp.MustCompile(`generating CREATE_CHILD_SA response \d+ \[ N\(INVAL_KE\) \]`)
	// swanIKERekeyed matches charon's line for a completed IKE SA rekey (ike_rekey.c).
	swanIKERekeyed = regexp.MustCompile(`IKE_SA ze\[\d+\] rekeyed between`)
)

// checkChildRekeyRefusedKeepsTheSA holds ze to the owner's rule for a Child SA rekey a
// real peer refuses (refuseRekey): the current Child SA stays in use, and the refused
// rekey is sent again only after 15 s less up to 10%, never on each one-second
// owner-loop tick. strongSwan's esp_proposals carry no Diffie-Hellman group while Ze's
// esp-group enables PFS, so strongSwan answers every rekey NO_PROPOSAL_CHOSEN. The
// checker proves traffic over the Child SA, times the first two refusals at strongSwan,
// and reads Ze's ESP SPIs before the first refusal and after the second.
//
// RFC 7296 Section 1.3.1: "A failed attempt to create a Child SA SHOULD NOT tear down
// the IKE SA".
func checkChildRekeyRefusedKeepsTheSA(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	initial, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(initial) == 0 {
		return errors.New("ze installed no ESP SA, so there is no Child SA to keep")
	}
	// Traffic is proven here, before the soft lifetime at 39 s. A ping run between the
	// two refusals would move the time the second one is read, and so the gap.
	if err := lab.verifyTunnelTraffic(ctx, "no ESP traffic over the Child SA before its rekey"); err != nil {
		return err
	}
	if _, err := waitChildRekeyRefusals(ctx, lab, 1, 75*time.Second); err != nil {
		return fmt.Errorf("strongSwan never refused Ze's Child SA rekey, so the scenario proves nothing: %w", err)
	}
	logs, err := waitChildRekeyRefusals(ctx, lab, 2, childRekeyRefusedGapMax+2*time.Second)
	if err != nil {
		return fmt.Errorf("ze did not send the refused Child SA rekey again after its wait: %w", err)
	}
	gap, err := childRekeyRefusalGap(logs)
	if err != nil {
		return err
	}
	if gap < childRekeyRefusedGapMin {
		return fmt.Errorf("ze resent the refused Child SA rekey %v after strongSwan refused it, under the owner's wait of 13.5 to 15 s", gap)
	}
	if gap > childRekeyRefusedGapMax {
		return fmt.Errorf("ze resent the refused Child SA rekey %v after strongSwan refused it, over the owner's wait of 13.5 to 15 s", gap)
	}
	kept, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if !sameStrings(initial, kept) {
		return fmt.Errorf("ze's ESP SAs changed while strongSwan refused every rekey: before %v, after %v", initial, kept)
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return err
	}
	if strings.Contains(zeLogs, "missing Nr") {
		return interoplab.WithSearchedOutput(errors.New("ze read strongSwan's NO_PROPOSAL_CHOSEN as a malformed response"), zeLogs)
	}
	return requireContains(zeLogs, "rekey refused for every configured proposal",
		"ze did not log strongSwan's answer as a refused rekey")
}

// waitChildRekeyRefusals waits until strongSwan has refused count Child SA rekeys, and
// answers the log that holds them.
func waitChildRekeyRefusals(ctx context.Context, lab *scenarioLab, count int, timeout time.Duration) (string, error) {
	logs, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: timeout, Interval: time.Second, Description: "strongSwan N(NO_PROP) answer to a Child SA rekey",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(logs string) bool {
		return len(swanChildRekeyRefused.FindAllStringIndex(logs, -1)) >= count
	})
	return logs, err
}

// childRekeyRefusalGap answers the time between strongSwan's first two N(NO_PROP) answers
// to a Child SA rekey, read from the timestamps charon wrote on those lines. The
// timestamps carry no date, so a second line stamped earlier than the first crossed
// midnight. It fails when the log holds fewer than two refusals or a stamp does not
// parse, because then no gap was measured.
func childRekeyRefusalGap(logs string) (time.Duration, error) {
	matches := swanChildRekeyRefused.FindAllStringSubmatch(logs, 2)
	if len(matches) < 2 {
		return 0, fmt.Errorf("strongSwan's log holds %d timestamped N(NO_PROP) answers, the gap needs 2: check that the scenario's strongswan.conf sets time_format and time_add_ms", len(matches))
	}
	first, err := time.Parse(swanLogClock, matches[0][1])
	if err != nil {
		return 0, fmt.Errorf("strongSwan's first refusal timestamp %q does not parse: %w", matches[0][1], err)
	}
	second, err := time.Parse(swanLogClock, matches[1][1])
	if err != nil {
		return 0, fmt.Errorf("strongSwan's second refusal timestamp %q does not parse: %w", matches[1][1], err)
	}
	gap := second.Sub(first)
	if gap < 0 {
		gap += 24 * time.Hour
	}
	return gap, nil
}

// checkIKERekeyRetriesInTheNamedGroup holds ze to the owner's rule for an IKE SA rekey
// a real peer answers INVALID_KE_PAYLOAD: ze rekeys at once in the group the peer named,
// because the operator configured it. strongSwan runs ecp256 only and Ze's rekey starts
// in group 14, its first configured proposal. The checker reads strongSwan's refusal,
// then its completed rekey, in that order; that no new IKE_SA_INIT came between, so the
// SA was rekeyed and not set up again; that the IKE SA runs ECP_256; and that traffic
// still flows.
//
// RFC 7296 Section 1.3: "In the case of such a rejection, the CREATE_CHILD_SA exchange
// fails, and the initiator will probably retry the exchange with a Diffie-Hellman
// proposal and KEi in the group that the responder gave in the INVALID_KE_PAYLOAD
// Notify payload." Ze retries there only because the operator configured that group.
func checkIKERekeyRetriesInTheNamedGroup(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	inits := strings.Count(logs, "parsed IKE_SA_INIT request")
	logs, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 90 * time.Second, Interval: 2 * time.Second, Description: "strongSwan IKE SA rekey after INVALID_KE_PAYLOAD",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, func(current string) bool {
		return swanIKERekeyed.MatchString(current)
	})
	if logs == "" {
		return err
	}
	refusal := swanRekeyInvalidKE.FindStringIndex(logs)
	if refusal == nil {
		return fmt.Errorf("strongSwan never answered Ze's IKE SA rekey INVALID_KE_PAYLOAD, so the scenario proves nothing: %w", err)
	}
	if err != nil {
		return fmt.Errorf("ze's IKE SA rekey did not complete after strongSwan named group 19: %w", err)
	}
	if swanIKERekeyed.FindStringIndex(logs)[0] < refusal[0] {
		return interoplab.WithSearchedOutput(errors.New("the IKE SA was rekeyed before strongSwan refused group 14, so the retry was not exercised"), logs)
	}
	if strings.Count(logs, "parsed IKE_SA_INIT request") != inits {
		return interoplab.WithSearchedOutput(errors.New("ze set up a new IKE SA instead of rekeying the current one"), logs)
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	if err := requireContains(sas, "ESTABLISHED", "strongSwan's IKE SA is not ESTABLISHED after the rekey"); err != nil {
		return err
	}
	if err := requireContains(sas, "ECP_256", "the rekeyed IKE SA does not run ECP_256, group 19"); err != nil {
		return err
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return err
	}
	if err := requireContains(zeLogs, "rekey refused, retrying in the group the peer named",
		"ze did not log a retry in the group strongSwan named"); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic after the IKE SA rekey")
}

// checkESNExtendedOnlyRefused holds ze to its answer when a real peer asks for a Child SA
// it cannot key. What the refusal prevents is the quiet failure: an accepted proposal
// answered with value 0 leaves strongSwan counting 64 bits of sequence number against a
// peer counting 32, so the tunnel establishes and its anti-replay window drops every
// packet ze sends.
//
// RFC requirement: RFC7296-2.7-1 negative -- strongSwan 5.9.14 offers
// esp_proposals = aes256gcm16-esn, the "single ESN transform with value 1" of RFC 7296
// Section 3.3.2, and ze answers no suite: "The responder MUST accept a single proposal or
// reject them all and return an error. The error is given in a notification of type
// NO_PROPOSAL_CHOSEN" (Section 2.7). MEASURED 2026-08-29 with the ESN comparison in
// espProposalMatches reverted: ze accepts that proposal, logs no refusal, and this
// scenario times out, so the assertion names the acceptance rather than a bare absence.
func checkESNExtendedOnlyRefused(ctx context.Context, lab *scenarioLab) error {
	// The refusal ze REACHED is the positive fact, and the pre-fix responder reaches it
	// on no run at all.
	if err := lab.waitLog(ctx, zePeer, "NO_PROPOSAL_CHOSEN", lab.timeout); err != nil {
		return err
	}
	// Nothing was keyed on either side, so no traffic can be silently dropped later.
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	if strings.Contains(sas, "INSTALLED") {
		return fmt.Errorf("strongSwan reports an installed CHILD_SA after ze refused the proposal: %s", sas)
	}
	if err := lab.checkXFRMCount(ctx, swanPeer, 0); err != nil {
		return err
	}
	return lab.checkXFRMCount(ctx, zePeer, 0)
}

// checkESNBothOffered is what makes the refusal above a selection rather than a blanket
// rejection of Transform Type 5. RFC 7296 Section 3.3.2 calls an offer of both values the
// usual one from an initiator that supports Extended Sequence Numbers.
//
// RFC requirement: RFC7296-2.7-1 positive -- the same peer offering both values gets one
// of them back: "The accepted cryptographic suite MUST contain exactly one transform of
// each type included in the proposal" (Section 2.7). Traffic is what proves the two ends
// selected the SAME one, because a peer that keyed 64-bit sequence numbers against ze's
// 32-bit state would establish this tunnel and carry nothing through it.
func checkESNBothOffered(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	state, err := lab.xfrmState(ctx, swanPeer)
	if err != nil {
		return err
	}
	if strings.Contains(state, "esn") {
		return fmt.Errorf("strongSwan installed an ESN state after ze answered value 0: %s", state)
	}
	return lab.verifyTunnelTraffic(ctx, "no traffic after ze selected non-extended sequence numbers")
}

// espFormChangeDirections follows the request and reply through both kernels.
// Ze's fast path rewrites whole bare ESP before XFRM, whose inbound SA decrypts it.
var espFormChangeDirections = []espDirection{zeEncrypts, swanDecrypts, swanEncrypts, zeDecrypts}

func checkESPFormChange(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	zeState, err := lab.xfrmState(ctx, zePeer)
	if err != nil {
		return err
	}
	if strings.TrimSpace(zeState) == "" {
		return fmt.Errorf("ze has no XFRM state to verify the ESP form disagreement")
	}
	if !strings.Contains(zeState, "encap type espinudp") {
		return interoplab.WithSearchedOutput(fmt.Errorf("ze inbound state carries no ESP-in-UDP template; forms do not disagree"), zeState)
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	if strings.Contains(sas, "TUNNEL-in-UDP") {
		return interoplab.WithSearchedOutput(fmt.Errorf("strongSwan sends UDP-encapsulated ESP; forms agree"), sas)
	}
	inbound, err := lab.inboundXFRMState(ctx, zePeer, swanIP, zeIP)
	if err != nil {
		return err
	}
	if !strings.Contains(inbound, "encap type espinudp") {
		return fmt.Errorf("ze inbound state carries no ESP-in-UDP template; forms do not disagree")
	}
	zeStates, err := parseESPFormStates(zeState)
	if err != nil {
		return fmt.Errorf("ze ESP identity before form change: %w", err)
	}
	swanStates, err := readESPFormStates(ctx, lab, swanPeer)
	if err != nil {
		return err
	}
	for swanKey := range swanStates {
		matched := false
		for zeKey := range zeStates {
			if zeKey.source != swanKey.source {
				continue
			}
			if zeKey.target != swanKey.target {
				continue
			}
			if zeKey.spi != swanKey.spi {
				continue
			}
			matched = true
			break
		}
		if !matched {
			return fmt.Errorf("ze and strongSwan do not share the same directed Child SA SPIs")
		}
	}
	return runESPFormPhases(ctx, lab, zeStates, swanStates)
}

func zeXFRMStateMismatch(ctx context.Context, lab *scenarioLab) (uint64, error) {
	const name = "XfrmInStateMismatch"
	output, err := lab.query(ctx, zePeer, "cat", "/proc/net/xfrm_stat")
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		if fields[0] != name {
			continue
		}
		return strconv.ParseUint(fields[1], 10, 64)
	}
	return 0, fmt.Errorf("%s absent from /proc/net/xfrm_stat in %s", name, zePeer)
}

func rawESPDrops(ctx context.Context, lab *scenarioLab) (uint64, error) {
	output, err := lab.query(ctx, zePeer, "cat", "/proc/net/raw")
	if err != nil {
		return 0, err
	}
	pattern := regexp.MustCompile(`^\s*\d+:\s+\S+:0032\s`)
	for line := range strings.SplitSeq(output, "\n") {
		if !pattern.MatchString(line) {
			continue
		}
		fields := strings.Fields(line)
		return strconv.ParseUint(fields[len(fields)-1], 10, 64)
	}
	return 0, fmt.Errorf("ze holds no raw ESP socket; receive watcher never ran")
}

func checkIPsecBGPRedistributeFRR(ctx context.Context, lab *scenarioLab) error {
	const remoteSite = "10.200.0.0/24"
	if err := lab.waitFRRSession(ctx, zeIP); err != nil {
		return err
	}
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	var tb textbuf.Buffer
	description := tb.Str("Ze XFRM policy for ").Str(remoteSite).String()
	if _, err := lab.waitOutput(ctx, zePeer, []string{"ip", xfrmCommand, "policy"}, 30*time.Second, description, func(output string) bool {
		return strings.Contains(output, "10.200.0.0")
	}); err != nil {
		return err
	}
	if err := lab.waitFRRRoute(ctx, remoteSite, true); err != nil {
		return err
	}
	if err := lab.check.Lab.Stop(ctx, swanPeer, 10); err != nil {
		return err
	}
	if err := lab.waitFRRRoute(ctx, remoteSite, false); err != nil {
		return err
	}
	output, err := lab.frrOutput(ctx, tb.Reset().Str("show bgp neighbor ").Str(zeIP).Slice())
	if err != nil {
		return err
	}
	return requireContains(output, "BGP state = Established", "BGP session dropped after tunnel down")
}

func waitDuration(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// nattMarker is the payload the natt-* scenarios carry over the Child SA. It is compared
// byte for byte, so a decapsulated packet that arrives truncated or altered fails the
// scenario rather than passing on its length alone.
const nattMarker = "ZE-NATT-FLOW"

// innerChecksumProbe names one crafted datagram and the two counters that answer what a
// receiving stack did with it.
//
// accepted moves when the packet reached the transport layer: a UDP datagram for a closed
// port is counted in Udp.NoPorts, and a TCP SYN for a closed port is answered with a reset
// counted in Tcp.OutRsts. refused moves when the stack dropped the packet for its
// checksum. Exactly one of the two moves for each probe, so neither verdict is read from
// an absence (ai/rules/evidence.md).
//
// Both ports are closed on purpose. A closed port is answered by the stack itself, so no
// listener has to survive between probes for the counters to mean what they say.
type innerChecksumProbe struct {
	protocol     string
	port         int
	accepted     string
	refused      string
	wrongVerdict error
}

var (
	errUDPChecksumVerdict = errors.New("opposite UDP checksum verdict")
	errTCPChecksumVerdict = errors.New("opposite TCP checksum verdict")
)

// TCP goes first. The RFC 3948 Section 3.1.2 tags speak of TCP, and the first opposite
// verdict ends the scenario, so UDP in front would hide the TCP verdict behind its own.
var innerChecksumProbes = [...]innerChecksumProbe{
	{protocol: "tcp", port: 5556, accepted: "Tcp.OutRsts", refused: "Tcp.InCsumErrors", wrongVerdict: errTCPChecksumVerdict},
	{protocol: protocolUDP, port: 5555, accepted: "Udp.NoPorts", refused: "Udp.InCsumErrors", wrongVerdict: errUDPChecksumVerdict},
}

// checkNATTTransportInnerChecksum measures inner TCP and UDP delivery after
// transport-mode ESP-in-UDP decapsulation. RFC 3948 Section 3.1.2
// (rfc/full/rfc3948.txt) describes checksum handling when NAT changes addresses.
// Its third alternative sets the UDP checksum field to zero and permits a
// stack flag to suppress TCP checksum computation for integrity-protected
// transport traffic. The scenario measures neither the UDP field after
// decapsulation nor an internal TCP flag.
//
// Ze selects the Child SA mode and encapsulation in createFirstChildSA
// (internal/component/ike/engine/child.go). xfrmStateFromParams builds the
// state Ze installs in Linux XFRM (internal/component/ike/dataplane/xfrm_linux.go).
// The checker reads back the ESP-in-UDP template, verifies that TCP and UDP
// flows carry their application payloads intact, sends the probes, and reads
// back the inbound mode last.
//
// The lab keeps the IP addresses unchanged. strongSwan forces encapsulation
// with encap = yes, and rawprobe supplies correct and deliberately incorrect
// inner checksums. For each protocol, both probes advance the transport
// delivery counter and leave the checksum-error counter unchanged. The paired
// tunnel scenario sends the same probes and expects the incorrect checksums
// to advance the error counters.
//
// RFC requirement: RFC3948-3.1.2-1 positive -- a TCP segment sent with an incorrect
// inner checksum reaches the TCP layer after transport-mode ESP-in-UDP decapsulation:
// Tcp.OutRsts advances while Tcp.InCsumErrors stays unchanged.
// RFC requirement: RFC3948-3.1.2-2 negative -- outside the RFC's tunnel-mode condition,
// a TCP segment sent with an incorrect inner checksum reaches the transport layer.
// natt-tunnel-inner-checksum checks the required tunnel-mode verification.
func checkNATTTransportInnerChecksum(ctx context.Context, lab *scenarioLab) error {
	const name = "natt-transport-inner-checksum"
	fail := func(assertion int, cause error) error {
		return fmt.Errorf("scenario %s assertion %d: %w", name, assertion, cause)
	}
	if _, err := establishNATT(ctx, lab, "mode transport"); err != nil {
		return err
	}
	if err := lab.deliverMarker(ctx, "tcp", 5001); err != nil {
		return err
	}
	if err := lab.deliverMarker(ctx, "udp", 5002); err != nil {
		return err
	}
	err := lab.checkInnerChecksums(ctx, true)
	switch {
	case errors.Is(err, errUDPChecksumVerdict):
		return fail(1, err)
	case errors.Is(err, errTCPChecksumVerdict):
		return fail(2, err)
	case err != nil:
		return err
	}
	// The mode is judged last and read again. A Child SA in the other mode then fails on
	// the checksum verdict the tags claim, and not on this text.
	state, err := lab.inboundXFRMState(ctx, zePeer, swanIP, zeIP)
	if err != nil {
		return err
	}
	return requireContains(state, "mode transport",
		"ze's INBOUND state is not transport mode, so RFC 3948 Section 3.1.2 never applies: "+state)
}

// checkNATTTunnelInnerChecksum measures the tunnel-mode control for
// checkNATTTransportInnerChecksum. RFC 3948 Section 3.1.2 requires that
// "Tunnel mode TCP checksums MUST be verified." Ze selects the mode in
// createFirstChildSA (internal/component/ike/engine/child.go) and maps it
// to XFRM_MODE_TUNNEL in kernelXFRMMode (internal/component/ike/dataplane/
// dataplane.go). The checker reads the mode back from the inbound state.
//
// RFC requirement: RFC3948-3.1.2-2 positive -- the correct TCP probe reaches the
// transport layer. The incorrect TCP checksum advances Tcp.InCsumErrors while
// Tcp.OutRsts stays unchanged after tunnel-mode ESP-in-UDP decapsulation.
// RFC requirement: RFC3948-3.1.2-1 negative -- in tunnel mode the correct TCP probe
// reaches the TCP layer, and the TCP segment with an incorrect inner checksum is
// refused: Tcp.InCsumErrors advances while Tcp.OutRsts stays unchanged.
func checkNATTTunnelInnerChecksum(ctx context.Context, lab *scenarioLab) error {
	const name = "natt-tunnel-inner-checksum"
	fail := func(assertion int, cause error) error {
		return fmt.Errorf("scenario %s assertion %d: %w", name, assertion, cause)
	}
	state, err := establishNATT(ctx, lab, "mode tunnel")
	if err != nil {
		return err
	}
	if err := requireContains(state, "mode tunnel",
		"ze's INBOUND state is not tunnel mode, so this scenario measures the wrong mode: "+state); err != nil {
		return err
	}
	if err := lab.deliverMarker(ctx, "tcp", 5001); err != nil {
		return err
	}
	if err := lab.deliverMarker(ctx, "udp", 5002); err != nil {
		return err
	}
	err = lab.checkInnerChecksums(ctx, false)
	switch {
	case errors.Is(err, errUDPChecksumVerdict):
		return fail(1, err)
	case errors.Is(err, errTCPChecksumVerdict):
		return fail(2, err)
	default:
		return err
	}
}

// establishNATT brings both peers up and returns Ze's XFRM state once it carries the
// ESP-in-UDP template RFC 3948 Section 2.1 defines. The mode is named by the caller and
// appears in the failure text, because a scenario that measured the other mode would
// otherwise report a passing SA and a meaningless verdict.
func establishNATT(ctx context.Context, lab *scenarioLab, mode string) (string, error) {
	if err := establish(ctx, lab); err != nil {
		return "", err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return "", err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return "", err
	}
	state, err := lab.inboundXFRMState(ctx, zePeer, swanIP, zeIP)
	if err != nil {
		return "", err
	}
	if err := requireContains(state, "encap type espinudp sport 4500 dport 4500",
		"ze's INBOUND state carries no ESP-in-UDP template beside "+mode+", so the kernel never reaches RFC 3948 Section 3.1.2: "+state); err != nil {
		return "", err
	}
	return state, nil
}

// checkInnerChecksums sends each crafted probe over the Child SA twice, once with a correct
// inner checksum and once with a corrupt one, and reads Ze's stack counters for the verdict.
//
// decapsulatorSkips selects the expected counter for the corrupt probe. The
// transport fixture expects delivery and the tunnel fixture expects a checksum error.
//
// THE CONTROL IS THE OTHER SCENARIO, and it has to be, because "the corrupt datagram was
// accepted" would also be the reading if rawprobe had never corrupted anything. The tunnel
// scenario runs the same sender, the same tool and the same flag against the same receiver,
// and differs from the transport scenario in the Child SA's MODE alone. Its REJECTION is
// what proves the corruption is real, so a -b that silently did nothing turns that
// scenario red rather than turning this one falsely green.
//
// A control inside one scenario was tried first and removed: sending the same crafted
// datagram from strongSwan to its own address measures the kernel's local delivery path,
// whose checksum handling is not the decapsulation path under test, and it did not answer
// the same way inside the lab as it did on its own.
func (l *scenarioLab) checkInnerChecksums(ctx context.Context, decapsulatorSkips bool) error {
	for _, probe := range innerChecksumProbes {
		if err := l.assertProbeVerdict(ctx, probe, zePeer, zeIP, false, probe.accepted, probe.refused); err != nil {
			return err
		}
		expected, forbidden := probe.refused, probe.accepted
		if decapsulatorSkips {
			expected, forbidden = probe.accepted, probe.refused
		}
		if err := l.assertProbeVerdict(ctx, probe, zePeer, zeIP, true, expected, forbidden); err != nil {
			return err
		}
	}
	return nil
}

// assertProbeVerdict sends one crafted datagram, waits for expected to move, and refuses
// the run when forbidden moved as well. A counter absent from either snapshot is an error,
// so a misspelled name cannot read as "it did not move".
func (l *scenarioLab) assertProbeVerdict(ctx context.Context, probe innerChecksumProbe, observed, target string, badChecksum bool, expected, forbidden string) error {
	before, err := l.snmpCounters(ctx, observed)
	if err != nil {
		return err
	}
	if err := l.craftedProbe(ctx, probe.protocol, probe.port, target, badChecksum); err != nil {
		return err
	}

	checksum := "a correct inner checksum"
	if badChecksum {
		checksum = "a corrupt inner checksum"
	}
	var tb textbuf.Buffer
	description := tb.Str(observed).Str(" counter ").Str(expected).Str(" to move for one ").
		Str(probe.protocol).Str(" datagram with ").Str(checksum).String()
	text, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: probeWaitTimeout, Interval: time.Second, Description: description,
	}, func(poll context.Context) (string, error) {
		return l.exec(poll, observed, "cat", "/proc/net/snmp")
	}, func(text string) bool {
		after, parseErr := parseSNMPCounters(text)
		if parseErr != nil {
			return false
		}
		moved, ok := counterDelta(before, after, expected)
		return ok && moved > 0
	})
	if err != nil {
		// Only the opposite measured verdict on the corrupt probe is citable.
		// A failed control, a missing counter or a quiet stack has no assertion number.
		if badChecksum && ctx.Err() == nil {
			after, parseErr := parseSNMPCounters(text)
			if parseErr == nil && observedOppositeChecksum(before, after, expected, forbidden) {
				return fmt.Errorf("%w: %s advanced while %s stayed unchanged: %w", probe.wrongVerdict, forbidden, expected, err)
			}
		}
		return err
	}

	after, err := parseSNMPCounters(text)
	if err != nil {
		return fmt.Errorf("%s /proc/net/snmp after the %s probe: %w", observed, probe.protocol, err)
	}
	moved, ok := counterDelta(before, after, forbidden)
	if !ok {
		return fmt.Errorf("%s /proc/net/snmp carries no %s counter, so the %s probe proves nothing",
			observed, forbidden, probe.protocol)
	}
	if moved != 0 {
		return fmt.Errorf("%s answered the %s datagram with %s on both counters: %s advanced by %d as well",
			observed, probe.protocol, checksum, forbidden, moved)
	}
	return nil
}

// observedOppositeChecksum requires both counters in both snapshots. A counter reset is
// inconclusive, even though counterDelta treats it as zero movement.
func observedOppositeChecksum(before, after map[string]uint64, expected, forbidden string) bool {
	previous, hadExpected := before[expected]
	current, hasExpected := after[expected]
	other, hasOther := counterDelta(before, after, forbidden)
	return hadExpected && hasExpected && current == previous && hasOther && other > 0
}

// The three real-NAT scenarios of RFC 7296 Section 2.23.1, and the addresses they turn on.
//
// The lab's NAT box owns one secondary address for each peer, so Ze runs on 172.28.0.2 and
// dials 172.28.0.7 while strongSwan runs on 172.28.0.3 and dials 172.28.0.6. Both ends are
// therefore translated, which is the section's own two-NAT figure and what makes all four
// NAT_DETECTION comparisons mismatch.
//
// The two transport scenarios differ in ROLE and in nothing else, because the substitution
// has two producers and a single scenario cannot fail on one of them. The tunnel control
// differs from them in MODE and in nothing else, and it is what makes their verdicts
// readable: a red transport scenario with no control is equally explained by a broken NAT
// topology.
const (
	// natTransportZeLocal and natTransportZeRemote are the selectors Ze must hold after
	// the Section 2.23.1 substitution, on either role: its own address, and the address it
	// dials. Neither is what the peer put on the wire.
	natTransportZeLocal  = zeIP + "/32"
	natTransportZeRemote = swanPublicIP + "/32"

	// natSwanLocal and natSwanRemote are the same pair in strongSwan's address space, and
	// swanctl reports them as the Child SA's local and remote selectors.
	natSwanLocal  = swanIP + "/32"
	natSwanRemote = zePublicIP + "/32"

	// The tunnel control's inner addresses. The NAT box never sees them, so they are the
	// one selector pair in the lab a translation cannot move.
	natTunnelZeInner   = "10.10.0.1"
	natTunnelSwanInner = "10.20.0.1"
)

// checkRealNATTransportZeInitiator proves the CLIENT half of RFC 7296 Section 2.23.1
// across a netfilter box that really rewrites both addresses.
//
// RFC 7296 Section 2.23.1, for the client: "If the client is behind a NAT, substitute the
// IP address in the TSi entries with the local address of the IKE SA." and "If the server
// is behind a NAT, substitute the IP address in the TSr entries with the remote address of
// the IKE SA." and "Do address substitution before using those Traffic Selectors for
// anything other than storing original content of them. This includes verification that
// Traffic Selectors were narrowed correctly by the other end, creation of the SAD entry,
// and so on."
//
// strongSwan answers in ITS address space, so the TSi it returns is 172.28.0.6 and the TSr
// is 172.28.0.3. Neither address exists on Ze's node. Before this substitution Ze refused
// that answer with TS_UNACCEPTABLE and deleted the SA, so the scenario cannot pass at all
// without it and there is no weaker reading of a green run.
//
// Three things are asserted, and the third is what makes the first two evidence:
//
//  1. Ze recorded a NAT on the path AND recorded which side each translation is on. A
//     scenario that asserted reachability alone would pass with both side fields false.
//  2. `show vpn ipsec` reports the SUBSTITUTED selectors: Ze's own address and the
//     address it dials, rather than the pair strongSwan answered with.
//  3. ESP bytes advance on all four simplex SAs while a ping across the translated path
//     completes without loss. Transport mode puts one IP header on the wire and the NAT
//     rewrites it, so traffic flows only when the two ends programmed the addresses their
//     own kernels see.
func checkRealNATTransportZeInitiator(ctx context.Context, lab *scenarioLab) error {
	return checkRealNATTransport(ctx, lab)
}

// checkRealNATTransportZeResponder proves the SERVER half of the same section, with
// strongSwan dialing in from behind the translation and Ze answering.
//
// RFC 7296 Section 2.23.1, for the responder: "If the client is behind a NAT, substitute
// the IP address in the TSi entries with the remote address of the IKE SA." and "If the
// server is behind a NAT, substitute the IP address in the TSr entries with the local
// address of the IKE SA." and "Do PAD and SPD lookup using the ID and substituted Traffic
// Selectors."
//
// This is the arm narrowChildSelectors produces. strongSwan proposes its own 172.28.0.3
// and the 172.28.0.6 it dials, and Ze's configured policy names neither: it names the
// addresses Ze's own stack sees. Without the substitution the policy match finds no
// intersection and Ze answers TS_UNACCEPTABLE.
//
// It asserts what the initiator scenario asserts, over the same topology, because the
// two roles are two code paths and a single scenario cannot fail on one of them.
func checkRealNATTransportZeResponder(ctx context.Context, lab *scenarioLab) error {
	return checkRealNATTransport(ctx, lab)
}

// checkRealNATTransport is the body both transport scenarios run. The role is a property
// of the two fixture files, and the assertions are identical on purpose: a substitution
// present on one role and absent on the other is the half fix this scenario pair exists to
// catch, and it shows as one of the two going red.
func checkRealNATTransport(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if err := lab.waitChildSelectors(ctx, natSwanLocal, natSwanRemote); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if err := lab.assertNATVerdict(ctx); err != nil {
		return err
	}
	if err := lab.assertZeSelectors(ctx, natTransportZeLocal, natTransportZeRemote); err != nil {
		return err
	}

	// The installed state has to be transport mode, or the scenario measured tunnel mode
	// across a NAT and says nothing about Section 2.23.1.
	state, err := lab.inboundXFRMState(ctx, zePeer, swanPublicIP, zeIP)
	if err != nil {
		return err
	}
	if err := requireContains(state, "mode transport",
		"ze's INBOUND state is not transport mode, so this scenario measured the wrong mode: "+state); err != nil {
		return err
	}

	return lab.verifyESPDirectionsToward(ctx,
		"traffic did not cross the transport-mode Child SA through the NAT",
		pingProbe{peer: zePeer, target: swanPublicIP}, natESPDirections)
}

// checkRealNATTransportRekeyAfterIKERekey proves the RESPONDER half of a transport-mode
// Child SA rekey that follows an IKE SA rekey, behind the lab NAT.
//
// RFC 7296 Section 2.8: the new IKE SA "inherits all of the original IKE SA's Child
// SAs", and Section 1.3.3: "when rekeying a transport mode SA, the USE_TRANSPORT_MODE
// notification will be used". strongSwan rekeys the IKE SA, then the Child SA, and Ze
// answers both: the Child SA rekey arrives on the successor IKE SA, which carries no
// IKE_AUTH mode decision. Before the fix Ze judged that request with no transport-mode
// substitution and answered TS_UNACCEPTABLE, so the Child SA expired at its lifetime.
//
// After the rekey the ESP SPIs changed, Ze's selectors are still the substituted pair,
// Ze's inbound state is still transport mode, and ESP crosses both directions.
func checkRealNATTransportRekeyAfterIKERekey(ctx context.Context, lab *scenarioLab) error {
	initial, err := realNATTransportBeforeRekey(ctx, lab)
	if err != nil {
		return err
	}
	if err := lab.swanRekeyChild(ctx, "ze-child"); err != nil {
		return err
	}
	return realNATTransportAfterRekey(ctx, lab, initial, 60*time.Second, "strongSwan's Child SA rekey on the successor IKE SA")
}

// checkRealNATTransportZeInitiatorRekeyAfterIKERekey proves the INITIATOR half: Ze
// dials from the client side, strongSwan rekeys the IKE SA, and Ze's own Child SA
// lifetime then rekeys the transport Child SA on the successor (initiateChildRekey, then
// applyChildRekeyResponse).
//
// It proves that this rekey works over a real NAT after an IKE SA rekey. It does not
// discriminate the fix against strongSwan: charon's rekey answer already names Ze's own
// addresses, so it needs no substitution, and this scenario passes with the fix broken.
// The proof that goes red without the fix is two unit tests in
// internal/component/ike/engine, whose peer answers in its own address space (its real
// address, and Ze's address as the NAT shows it):
// TestTransportChildRekeyAfterIKERekeySubstitutesBehindNAT/ze_rekeys at the rekey
// producers, and TestTransportChildRekeyAfterIKERekeyThroughSession/ze_rekeys through
// the session entry point.
func checkRealNATTransportZeInitiatorRekeyAfterIKERekey(ctx context.Context, lab *scenarioLab) error {
	initial, err := realNATTransportBeforeRekey(ctx, lab)
	if err != nil {
		return err
	}
	return realNATTransportAfterRekey(ctx, lab, initial, 90*time.Second, "Ze's lifetime Child SA rekey on the successor IKE SA")
}

// realNATTransportBeforeRekey establishes the transport Child SA through the NAT with
// every checkRealNATTransport assertion, rekeys the IKE SA from strongSwan, waits until
// strongSwan logs the IKE SA rekeyed, and only then snapshots Ze's ESP SPIs.
//
// The snapshot follows the IKE SA rekey on purpose: a Child SA rekey that ran on the
// ORIGINAL IKE SA (Ze's 30 second lifetime can fire during the establishment checks)
// changes the SPIs too, and a snapshot taken before it would let that rekey satisfy the
// wait. Taken after, only a Child SA rekey on the successor IKE SA can.
func realNATTransportBeforeRekey(ctx context.Context, lab *scenarioLab) (map[string]struct{}, error) {
	if err := checkRealNATTransport(ctx, lab); err != nil {
		return nil, err
	}
	if err := lab.swanRekeyIKE(ctx); err != nil {
		return nil, err
	}
	logs, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 60 * time.Second, Interval: 2 * time.Second, Description: "strongSwan IKE SA rekey through the NAT",
	}, func(probe context.Context) (string, error) { return lab.logs(probe, swanPeer) }, swanIKERekeyed.MatchString)
	if err != nil {
		return nil, err
	}
	if strings.Contains(logs, "INVALID_SYNTAX") {
		return nil, interoplab.WithSearchedOutput(fmt.Errorf("strongSwan reported an error during the IKE SA rekey"), logs)
	}
	initial, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return nil, err
	}
	if len(initial) == 0 {
		return nil, fmt.Errorf("ze holds no ESP SPI after the IKE SA rekey, so a changed SPI would prove nothing")
	}
	return initial, nil
}

// realNATTransportAfterRekey waits until none of Ze's ESP SPIs is one held before the
// rekey, refusing early when strongSwan logs TS_UNACCEPTABLE, then repeats the
// selector, mode and traffic assertions over the replacement Child SA.
func realNATTransportAfterRekey(ctx context.Context, lab *scenarioLab, initial map[string]struct{}, timeout time.Duration, what string) error {
	refused := "TS_UNACCEPTABLE"
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: timeout, Interval: 2 * time.Second, Description: what,
	}, func(probe context.Context) (string, error) {
		logs, err := lab.logs(probe, swanPeer)
		if err != nil {
			return "", err
		}
		if strings.Contains(logs, refused) {
			return refused, nil
		}
		after, err := lab.espSPIs(probe, zePeer)
		if err != nil {
			return "", err
		}
		return strings.Join(slices.Sorted(maps.Keys(after)), " "), nil
	}, func(state string) bool {
		if state == refused {
			return true
		}
		after := strings.Fields(state)
		if len(after) == 0 {
			return false
		}
		for _, spi := range after {
			if _, held := initial[spi]; held {
				return false
			}
		}
		return true
	})
	if err != nil {
		return err
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if strings.Contains(logs, refused) {
		return interoplab.WithSearchedOutput(fmt.Errorf("%s was answered TS_UNACCEPTABLE", what), logs)
	}
	if err := lab.assertZeSelectors(ctx, natTransportZeLocal, natTransportZeRemote); err != nil {
		return err
	}
	state, err := lab.inboundXFRMState(ctx, zePeer, swanPublicIP, zeIP)
	if err != nil {
		return err
	}
	if err := requireContains(state, "mode transport",
		"ze's INBOUND state after the rekey is not transport mode: "+state); err != nil {
		return err
	}
	return lab.verifyESPDirectionsToward(ctx,
		"traffic did not cross the rekeyed transport-mode Child SA through the NAT",
		pingProbe{peer: zePeer, target: swanPublicIP}, natESPDirections)
}

// checkRealNATTunnelControl is the control for the two transport scenarios, and it is also
// the test that the substitution stays out of tunnel mode.
//
// RFC 7296 Section 2.23.1 governs transport mode alone: "Transport mode used with NAT
// traversal requires special handling of the Traffic Selectors used in the IKEv2." A
// tunnel-mode Child SA over the identical topology therefore negotiates the selectors its
// operator configured, untouched.
//
// The inner addresses are what makes that observable. Tunnel mode carries an inner header
// the NAT box never sees, so 10.10.0.1 and 10.20.0.1 are the one selector pair in this lab
// a translation cannot move. A substitution that leaked past its mode gate would replace
// them with the outer addresses, and nothing else in the suite would notice.
//
// Its second job is to make a red transport scenario readable. It runs the same three
// containers, the same rules and the same round trip, and differs from the transport
// scenarios in the Child SA's MODE alone. A broken topology turns this one red too.
func checkRealNATTunnelControl(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if err := lab.assertNATVerdict(ctx); err != nil {
		return err
	}
	if err := lab.assertZeSelectors(ctx, natTunnelZeInner+"/32", natTunnelSwanInner+"/32"); err != nil {
		return err
	}

	state, err := lab.inboundXFRMState(ctx, zePeer, swanPublicIP, zeIP)
	if err != nil {
		return err
	}
	if err := requireContains(state, "mode tunnel",
		"ze's INBOUND state is not tunnel mode, so the control measures the wrong mode: "+state); err != nil {
		return err
	}

	if err := lab.natInnerAddress(ctx, zePeer, natTunnelZeInner, natTunnelSwanInner); err != nil {
		return err
	}
	if err := lab.natInnerAddress(ctx, swanPeer, natTunnelSwanInner, natTunnelZeInner); err != nil {
		return err
	}
	return lab.verifyESPDirectionsToward(ctx,
		"traffic did not cross the tunnel-mode Child SA through the NAT",
		pingProbe{peer: zePeer, target: natTunnelSwanInner, source: natTunnelZeInner}, natESPDirections)
}

// checkDataplaneReadback proves Ze reads its OWN dataplane back, against the
// kernel and against strongSwan, and that what it reads follows a rekey.
//
// It compares directed byte and packet counters before and after traffic,
// waits for every pre-rekey SPI to disappear, and exercises the live drift,
// health and Prometheus surfaces against controlled kernel faults.
func checkDataplaneReadback(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}

	zeSPIs, kernelSPIs, err := readbackSPIs(ctx, lab)
	if err != nil {
		return err
	}
	if err := requireSameSPISet(zeSPIs, kernelSPIs, "show vpn ipsec dataplane sa", "ip xfrm state in the ze container"); err != nil {
		return err
	}

	swanSPIs, err := lab.espSPIValues(ctx, swanPeer)
	if err != nil {
		return err
	}
	if err := requireSameSPISet(zeSPIs, swanSPIs, "show vpn ipsec dataplane sa", "ip xfrm state in the strongswan container"); err != nil {
		return err
	}

	if err := requireZeCountersAdvanced(ctx, lab); err != nil {
		return err
	}

	before := zeSPIs
	if err := waitRekeyAndDelete(ctx, lab, 180*time.Second, false); err != nil {
		return err
	}
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: xfrmWaitTimeout, Interval: time.Second, Description: "every old ESP SPI removed and replacement readers agreeing",
	}, func(probe context.Context) (bool, error) {
		afterZe, afterKernel, err := readbackSPIs(probe, lab)
		if err != nil {
			return false, err
		}
		if err := requireSPISetChanged(before, afterKernel); err != nil {
			return false, err
		}
		if err := requireSPISetChanged(before, afterZe); err != nil {
			return false, err
		}
		if err := requireSameSPISet(afterZe, afterKernel, "Ze after rekey", "Ze kernel after rekey"); err != nil {
			return false, err
		}
		afterSwan, err := lab.espSPIValues(probe, swanPeer)
		if err != nil {
			return false, err
		}
		if err := requireSameSPISet(afterZe, afterSwan, "Ze after rekey", "strongSwan kernel after rekey"); err != nil {
			return false, err
		}
		return true, nil
	}, func(ready bool) bool { return ready })
	if err != nil {
		return err
	}
	return checkDataplaneMonitoring(ctx, lab)
}

// readbackSPIs reads the SPI set from BOTH readers in the ze container: Ze's own
// dataplane dump, and iproute2 over the same kernel.
func readbackSPIs(ctx context.Context, lab *scenarioLab) (zeSPIs, kernelSPIs map[uint32]struct{}, err error) {
	answer, raw, err := lab.dataplaneSAs(ctx)
	if err != nil {
		return nil, nil, err
	}
	zeSPIs = make(map[uint32]struct{}, len(answer))
	for i := range answer {
		zeSPIs[answer[i].SPI] = struct{}{}
	}
	kernelSPIs, err = lab.espSPIValues(ctx, zePeer)
	if err != nil {
		return nil, nil, fmt.Errorf("%w; ze dump answered: %s", err, raw)
	}
	return zeSPIs, kernelSPIs, nil
}

// requireZeCountersAdvanced compares both directions with the kernel on both
// sides of traffic. Each of the four counters MUST advance on the same SA.
func requireZeCountersAdvanced(ctx context.Context, lab *scenarioLab) error {
	before, _, err := lab.readbackCounters(ctx)
	if err != nil {
		return err
	}
	if err := lab.verifyTunnelTraffic(ctx, "no ESP traffic across the tunnel before the counter read"); err != nil {
		return err
	}
	if err := readbackAsymmetricTraffic(ctx, lab); err != nil {
		return err
	}
	after, _, err := lab.readbackCounters(ctx)
	if err != nil {
		return err
	}
	return requireCounterAdvancement(before, after)
}

func requireCounterAdvancement(before, after zeChildCounters) error {
	if before.InboundSPI != after.InboundSPI || before.OutboundSPI != after.OutboundSPI || before.IfID != after.IfID {
		return errors.New("the Child SA changed during the counter measurement")
	}
	for _, counter := range []struct {
		name   string
		before *uint64
		after  *uint64
	}{
		{"bytes-in", before.BytesIn, after.BytesIn},
		{"bytes-out", before.BytesOut, after.BytesOut},
		{"packets-in", before.PacketsIn, after.PacketsIn},
		{"packets-out", before.PacketsOut, after.PacketsOut},
	} {
		if counter.before == nil || counter.after == nil || *counter.after <= *counter.before {
			return fmt.Errorf("%s did not advance on the measured Child SA", counter.name)
		}
	}
	if *after.BytesIn == *after.BytesOut || *after.PacketsIn == *after.PacketsOut {
		return errors.New("directed counters remain symmetric, so swapped directions would be indistinguishable")
	}
	return nil
}

func readbackAsymmetricTraffic(ctx context.Context, lab *scenarioLab) (result error) {
	rule := []string{"OUTPUT", "-d", zeIP, "-p", "icmp", "--icmp-type", "echo-reply", "-j", "DROP"}
	if _, err := lab.exec(ctx, swanPeer, append([]string{iptablesCommand, "-I"}, rule...)...); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), probeWaitTimeout)
		defer cancel()
		_, err := lab.exec(cleanup, swanPeer, append([]string{iptablesCommand, "-D"}, rule...)...)
		result = errors.Join(result, err)
	}()
	// Requests still cross ESP, but the peer drops only their echo replies.
	// The earlier lossless bidirectional probe remains a separate assertion.
	output := lab.execQuiet(ctx, zePeer, cmdPing, "-c", "3", "-W", "1", swanIP)
	loss, err := pingLoss(output)
	if err != nil {
		return err
	}
	if loss != 100 {
		return fmt.Errorf("one-way counter probe lost %g%%, want every echo reply suppressed", loss)
	}
	return nil
}

func checkDataplaneMonitoring(ctx context.Context, lab *scenarioLab) error {
	child, kernel, err := lab.readbackCounters(ctx)
	if err != nil {
		return err
	}
	clean := dataplaneGauges{count: make(map[string]float64), drift: map[string]float64{swanConfigPeer: 0}}
	for key := range kernel {
		clean.count[strconv.FormatUint(uint64(key.ifID), 10)]++
	}
	if err := lab.waitDataplaneGauges(ctx, clean); err != nil {
		return err
	}
	if err := requireLiveDataplaneHealth(ctx, lab, false); err != nil {
		return err
	}
	deleted := readbackSAKey{zeIP, swanIP, child.OutboundSPI, child.IfID}
	command := []string{"ip", xfrmCommand, "state", "delete", "src", deleted.source, "dst", deleted.target,
		"proto", "esp", "spi", strconv.FormatUint(uint64(deleted.spi), 10)}
	if deleted.ifID != 0 {
		command = append(command, xfrmWordIfID, strconv.FormatUint(uint64(deleted.ifID), 10))
	}
	if _, err := lab.exec(ctx, zePeer, command...); err != nil {
		return err
	}
	remaining, err := lab.exec(ctx, zePeer, "ip", "-s", xfrmCommand, "state")
	if err != nil {
		return err
	}
	remainingSAs, err := readbackLifetimes(remaining)
	if err != nil {
		return err
	}
	if _, present := remainingSAs[deleted]; present || len(remainingSAs) != len(kernel)-1 {
		return fmt.Errorf("directed kernel SA deletion did not remove exactly %+v", deleted)
	}
	if err := requireLiveDataplaneHealth(ctx, lab, true); err != nil {
		return err
	}
	drifted := dataplaneGauges{count: make(map[string]float64), drift: map[string]float64{swanConfigPeer: 1}}
	for key := range remainingSAs {
		drifted.count[strconv.FormatUint(uint64(key.ifID), 10)]++
	}
	if err := lab.waitDataplaneGauges(ctx, drifted); err != nil {
		return err
	}
	if err := lab.requireUnreadableDataplane(ctx, drifted); err != nil {
		return err
	}
	// The existing clear/re-establish path reinstalls kernel state through IKE.
	if err := checkClearReestablish(ctx, lab); err != nil {
		return err
	}
	if err := lab.waitChild(ctx, ""); err != nil {
		return err
	}
	if err := lab.waitDataplaneGauges(ctx, clean); err != nil {
		return err
	}
	if err := requireLiveDataplaneHealth(ctx, lab, false); err != nil {
		return err
	}
	if err := lab.reloadZe(ctx, filepath.Join(lab.check.Source.Directory, "ze-no-peers.conf")); err != nil {
		return err
	}
	var lastAnswer string
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: xfrmWaitTimeout, Interval: time.Second, Description: "peer removal deleting kernel ESP labels",
	}, func(probe context.Context) (bool, error) {
		kernel, err := lab.espSPIValues(probe, zePeer)
		if err != nil {
			return false, err
		}
		reported, _, err := lab.dataplaneSAs(probe)
		if err != nil {
			return false, err
		}
		answer, err := lab.zeCLI(probe, "show vpn ipsec | status | json")
		if err != nil {
			return false, err
		}
		lastAnswer = answer
		var status struct {
			ConfiguredPeers *int `json:"configured-peers"`
		}
		if err := json.Unmarshal([]byte(answer), &status); err != nil {
			return false, err
		}
		return len(kernel) == 0 && len(reported) == 0 && status.ConfiguredPeers != nil && *status.ConfiguredPeers == 0, nil
	}, func(removed bool) bool { return removed })
	err = interoplab.WithLastAnswer(err, lastAnswer)
	if err != nil {
		return err
	}
	return lab.waitDataplaneGauges(ctx, dataplaneGauges{})
}

func requireLiveDataplaneHealth(ctx context.Context, lab *scenarioLab, drifting bool) error {
	answer, commandErr := lab.zeCLI(ctx, "show vpn ipsec dataplane drift | json")
	if drifting {
		detail := answer
		if commandErr != nil {
			detail += commandErr.Error()
		}
		if commandErr == nil || !strings.Contains(detail, "dataplane drift") || !strings.Contains(detail, swanConfigPeer) {
			return fmt.Errorf("CLI failed to report swan dataplane drift: %s", detail)
		}
	} else {
		if commandErr != nil {
			return commandErr
		}
		var findings []json.RawMessage
		if err := json.Unmarshal([]byte(answer), &findings); err != nil || len(findings) != 0 {
			return fmt.Errorf("CLI clean drift answer is not an empty list: %s", answer)
		}
	}
	answer, err := lab.zeCLI(ctx, "show health | json")
	if err != nil {
		return err
	}
	var health struct {
		Components []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(answer), &health); err != nil {
		return err
	}
	for _, component := range health.Components {
		if component.Name != "ipsec" {
			continue
		}
		if drifting {
			if component.Status != "degraded" || !strings.Contains(component.Reason, "dataplane drift") ||
				!strings.Contains(component.Reason, swanConfigPeer) {
				return fmt.Errorf("live IPsec health did not report swan drift: %s", answer)
			}
		} else if component.Status != "healthy" {
			return fmt.Errorf("live IPsec health failed to recover: %s", answer)
		}
		return nil
	}
	return fmt.Errorf("live health omitted the IPsec probe: %s", answer)
}

// The path MTU diagnostic over the NAT box (spec-path-mtu-diagnostic).
//
// mtuClampedPath is the route MTU the checker installs on the NAT box for each peer's
// real address. Linux honors a route's MTU when it FORWARDS (the kernel comment on
// ip_dst_mtu_maybe_forward says the forwarding case always takes it), so every datagram the
// box relays that is larger than this and carries Don't Fragment is answered with an
// ICMP frag-needed naming it, while the box's own eth0 stays at 1500 and still
// receives the full-size probe. The box's OWN address answers at 1500, which is what
// makes it the reference address of the sizing scenario.
const (
	mtuClampedPath      = 1400
	mtuXfrmInterface    = "xa"
	mtuXfrmInterfaceMTU = 1500
	// mtuGCMUDPCeiling and mtuGCMUDPRecommended are the aes256gcm figures over an
	// IPv4 underlay WITH UDP encapsulation at a 1400 path: 20 IP + 8 UDP + 8 ESP +
	// 8 IV + 16 ICV = 60 octets of overhead, 1340 aligned to the 4-octet AEAD
	// boundary, less the 2-octet trailer, and the recommended value 32 below it.
	mtuGCMUDPCeiling     = 1338
	mtuGCMUDPRecommended = 1306
	// mtuPingHeaders is what ping adds to -s: the IPv4 header and the ICMP header.
	mtuPingHeaders = 28
	mtuPingCount   = 3
)

// checkMTUTunnelSizingStrongSwan proves `show mtu` against a real peer over a clamped
// path: the strongSwan peer's path MTU is measured at the clamp, the tunnel bound to
// xa (MTU 1500) is reported oversized with the recommended value derived from the
// transform the two daemons negotiated, and that recommended value carries a
// Don't Fragment ping through the tunnel where a packet the current interface MTU
// admits is refused by the path (AC-1, AC-3, AC-4, AC-12 of spec-path-mtu-diagnostic).
//
// The failing size is the clamp itself, 1400 inner octets: the outer datagram is 1460,
// which Ze's eth0 at 1500 sends and the NAT box refuses. A 1500-octet inner packet
// would be refused by Ze's own kernel before it reached the box, so it says nothing
// about the path.
func checkMTUTunnelSizingStrongSwan(ctx context.Context, lab *scenarioLab) error {
	if err := lab.clampForwardedPath(ctx); err != nil {
		return err
	}
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if err := lab.natInnerAddress(ctx, swanPeer, natTunnelSwanInner, natTunnelZeInner); err != nil {
		return err
	}
	if err := lab.xfrmInnerAddress(ctx, natTunnelZeInner, natTunnelSwanInner); err != nil {
		return err
	}

	run, answer, err := lab.zeShowMTU(ctx)
	if err != nil {
		return err
	}
	if err := requireMeasurement(run, "peer", swanPublicIP, mtuClampedPath); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireReference(run, natIP, mtuXfrmInterfaceMTU); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	tunnel, err := tunnelRowOf(run, swanConfigPeer)
	if err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireOversizedTunnel(tunnel); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireCommand(run, "set interface xfrm "+mtuXfrmInterface+" mtu "+strconv.Itoa(mtuGCMUDPRecommended)); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireUnderlayAdvice(run, "not-clamped"); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}

	// The recommended MTU carries traffic where the current one does not.
	oversized := pingProbe{peer: zePeer, target: natTunnelSwanInner, source: natTunnelZeInner, size: mtuClampedPath - mtuPingHeaders}
	if err := lab.requireLossyPing(ctx, oversized); err != nil {
		return err
	}
	sized := pingProbe{peer: zePeer, target: natTunnelSwanInner, source: natTunnelZeInner, size: mtuGCMUDPRecommended - mtuPingHeaders}
	return lab.requireLosslessPingFrom(ctx, sized, mtuPingCount)
}

// checkMTUNATInstalledEndpoint proves that `show mtu` probes the endpoint the Child SA
// is INSTALLED on. strongSwan sits behind the NAT box, so the ESP rides to the address
// the box presents and not to the address strongSwan's own stack holds. The
// measurement's target and the tunnel row's remote MUST both equal the remote-address
// `show vpn ipsec` reports for the Child SA, and that address MUST be the
// translated one (A-3, AC-17 of spec-path-mtu-diagnostic).
func checkMTUNATInstalledEndpoint(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if err := lab.assertNATVerdict(ctx); err != nil {
		return err
	}
	installed, err := lab.zeChildRemoteAddress(ctx, swanConfigPeer)
	if err != nil {
		return err
	}
	if installed != swanPublicIP {
		return fmt.Errorf("the Child SA is installed on %s, want the NAT box's %s; %s sees no ESP", installed, swanPublicIP, swanIP)
	}
	run, answer, err := lab.zeShowMTU(ctx)
	if err != nil {
		return err
	}
	if err := requireMeasurement(run, "peer", installed, mtuXfrmInterfaceMTU); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	tunnel, err := tunnelRowOf(run, swanConfigPeer)
	if err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if tunnel["remote"] != installed {
		return fmt.Errorf("the tunnel row names remote %v, want the installed endpoint %s; answer: %s", tunnel["remote"], installed, answer)
	}
	return nil
}

// checkIKEPaddedProbeStrongSwan proves the padded IKE path probe against a real
// responder over a real NAT (spec ike-padded-path-probe). The box floats IKE to 4500
// and clamps every forwarded UDP and ESP datagram at 1400, but it carries ICMP over
// an unclamped route and drops every Fragmentation Needed toward Ze, so the ICMP
// search measures 1500 and cannot see the clamp. The padded INFORMATIONAL then asks
// 1500 on the SA's own channel: the DF copy is refused in silence, the DF-clear
// retransmission crosses the box fragmented and strongSwan answers it (A-2, A-3),
// the ask is refuted, and the descent settles on the clamp with `prober: ike` and
// `ike-confirmed` 1400 (AC-1, AC-7). charon parses every request and keeps the SA,
// which carries traffic afterwards (R-1).
//
// Two more steps follow. A rekey strongSwan raises during a second run (AC-10, R-5):
// the SA survives it and the row is either the same IKE figure or a refusal by name,
// never an SA deemed failed. Then the peer drops the fragments of every DF-clear copy
// (A-6, R-7, AC-13; its reassembly memory is cut so no fragmented datagram is ever
// reassembled): the SA fails exactly once, the row keeps the ICMP figure with
// `ike-declined` naming sa-failed and the 1500 the SA failed under, no second size is
// tried, and the SA is re-established once the fragments pass again.
func checkIKEPaddedProbeStrongSwan(ctx context.Context, lab *scenarioLab) error {
	if err := lab.clampForwardedPath(ctx); err != nil {
		return err
	}
	if err := lab.exemptICMPFromClamp(ctx); err != nil {
		return err
	}
	if err := lab.dropTooBigToward(ctx, zeIP); err != nil {
		return err
	}
	if err := establish(ctx, lab); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	if err := lab.natInnerAddress(ctx, swanPeer, natTunnelSwanInner, natTunnelZeInner); err != nil {
		return err
	}
	if err := lab.xfrmInnerAddress(ctx, natTunnelZeInner, natTunnelSwanInner); err != nil {
		return err
	}

	// Step 1: the probe refutes the ICMP figure and measures the clamp.
	run, answer, err := lab.zeShowMTUDetached(ctx, nil)
	if err != nil {
		return err
	}
	row, err := measurementRowOf(run, "peer", swanPublicIP)
	if err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireIKEMeasured(row, mtuClampedPath); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireReference(run, natIP, mtuUnclampedPath); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	tunnel, err := tunnelRowOf(run, swanConfigPeer)
	if err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireOversizedTunnel(tunnel); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireCommand(run, "set interface xfrm "+mtuXfrmInterface+" mtu "+strconv.Itoa(mtuGCMUDPRecommended)); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if err := requireCharonParsedProbes(logs); err != nil {
		return err
	}
	if err := lab.requirePaddedProbeSAAlive(ctx); err != nil {
		return fmt.Errorf("after the padded probe: %w", err)
	}

	// Step 2: a rekey strongSwan raises while the probe runs (AC-10, R-5).
	run, answer, err = lab.zeShowMTUDetached(ctx, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rekeyRaceDelay):
		}
		return lab.swanRekeyIKE(ctx)
	})
	if err != nil {
		return err
	}
	row, err = measurementRowOf(run, "peer", swanPublicIP)
	if err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireProbeSurvivedRekey(row, mtuClampedPath); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := lab.requirePaddedProbeSAAlive(ctx); err != nil {
		return fmt.Errorf("after the rekey race: %w", err)
	}

	// Step 3: the peer drops the fragments of the DF-clear copy (A-6, AC-13).
	restoreFragments, err := lab.dropFragmentsAtPeer(ctx)
	if err != nil {
		return err
	}
	run, answer, err = lab.zeShowMTUDetached(ctx, nil)
	if err != nil {
		return err
	}
	row, err = measurementRowOf(run, "peer", swanPublicIP)
	if err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := requireProbeFailedSA(row, mtuUnclampedPath, mtuUnclampedPath); err != nil {
		return fmt.Errorf("%w; answer: %s", err, answer)
	}
	if err := restoreFragments(ctx); err != nil {
		return err
	}
	if err := lab.waitZeIKEEstablished(ctx); err != nil {
		return fmt.Errorf("after the SA failed under the probe: %w", err)
	}
	if err := lab.requirePaddedProbeSAAlive(ctx); err != nil {
		return fmt.Errorf("after the SA was re-established: %w", err)
	}
	return nil
}

// requireProbeSurvivedRekey refuses unless the row read across the rekey is one of
// the two outcomes AC-10 allows: the IKE figure at the clamp (the dropped copy was
// absorbed as a too-big and retried), or a refusal by name (the probe met the rekey
// hold before it was sent). An SA deemed failed is the one outcome it forbids.
func requireProbeSurvivedRekey(row map[string]any, pathMTU int) error {
	declined, present := row["ike-declined"].(string)
	if !present {
		return requireIKEMeasured(row, pathMTU)
	}
	if strings.HasPrefix(declined, probeRefusedMark) {
		return nil
	}
	return fmt.Errorf("the probe across the rekey was declined %q, want the IKE figure or a refusal by name, never an SA deemed failed", declined)
}

// requirePaddedProbeSAAlive refuses unless both daemons list an established IKE SA
// and the tunnel carries a lossless Don't Fragment ping at the recommended size.
//
// The ping waits for ze to list the Child SA first. After a re-establishment ze
// lists the IKE SA before it installs the Child SA (waitZeSelectors), and a ping
// sent in between meets no XFRM state and reads as tunnel loss.
func (l *scenarioLab) requirePaddedProbeSAAlive(ctx context.Context) error {
	if err := l.requireZeIKEEstablished(ctx); err != nil {
		return err
	}
	sas, err := l.listSAs(ctx)
	if err != nil {
		return err
	}
	if err := requireContains(sas, "ESTABLISHED", "strongSwan lists no ESTABLISHED IKE SA"); err != nil {
		return err
	}
	if err := l.waitZeSelectors(ctx, natTunnelZeInner+"/32", natTunnelSwanInner+"/32"); err != nil {
		return err
	}
	sized := pingProbe{peer: zePeer, target: natTunnelSwanInner, source: natTunnelZeInner, size: mtuGCMUDPRecommended - mtuPingHeaders}
	return l.requireLosslessPingFrom(ctx, sized, mtuPingCount)
}

// waitZeIKEEstablished waits for ze to list an established IKE SA for the peer
// again, which is the reconnect PeerSession.run performs after the SA was deemed
// failed.
func (l *scenarioLab) waitZeIKEEstablished(ctx context.Context) error {
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: l.timeout, Interval: 2 * time.Second, Description: "ze to re-establish the IKE SA",
	}, func(probe context.Context) (bool, error) {
		// A missing SA is a transient Wait absorbs until the timeout; the last
		// error names what ze listed instead.
		if err := l.requireZeIKEEstablished(probe); err != nil {
			return false, err
		}
		return true, nil
	}, func(established bool) bool { return established })
	return err
}

// swanIKESAIdentity reads the unique id strongSwan gives the `ze` IKE SA in
// `swanctl --list-sas` ("ze: #3, ESTABLISHED, ..."). A new IKE_SA_INIT gets a new
// id, so an equal id before and after proves the same IKE SA carried both.
var swanIKESAIdentity = regexp.MustCompile(`ze: #(\d+), ESTABLISHED`)

// swanCreateChildRequest is strongSwan's own trace of a CREATE_CHILD_SA request it
// sent, with the payload list it carried.
var swanCreateChildRequest = regexp.MustCompile(`generating CREATE_CHILD_SA request \d+ \[ ([^\]]*)\]`)

// swanParsedChildRequest is strongSwan's trace of a CREATE_CHILD_SA request it
// received, with the payload list it read. charon logs it at its default level 1.
var swanParsedChildRequest = regexp.MustCompile(`parsed CREATE_CHILD_SA request \d+ \[ ([^\]]*)\]`)

// swanNewChildWithKE answers whether a strongSwan trace (trace is
// swanCreateChildRequest or swanParsedChildRequest) shows a CREATE_CHILD_SA request
// for a NEW Child SA with PFS: SA, nonce, KE and both traffic selectors, and no
// N(REKEY_SA). The payload list is read as a set, because strongSwan may add
// notifies around it. It also answers every request line it read, for the error.
func swanNewChildWithKE(logs string, trace *regexp.Regexp) (bool, []string) {
	var seen []string
	for _, match := range trace.FindAllStringSubmatch(logs, -1) {
		seen = append(seen, match[0])
		payloads := strings.Fields(match[1])
		if slices.Contains(payloads, "N(REKEY_SA)") {
			continue
		}
		wanted := true
		for _, payload := range []string{"SA", "No", "KE", "TSi", "TSr"} {
			if !slices.Contains(payloads, payload) {
				wanted = false
			}
		}
		if wanted {
			return true, seen
		}
	}
	return false, seen
}

func (l *scenarioLab) swanIKESAID(ctx context.Context) (string, error) {
	output, err := l.listSAs(ctx)
	if err != nil {
		return "", err
	}
	match := swanIKESAIdentity.FindStringSubmatch(output)
	if match == nil {
		return "", fmt.Errorf("strongSwan lists no ESTABLISHED IKE SA ze: %s", output)
	}
	return match[1], nil
}

// checkChildlessIKESAZeResponder proves AC-13 of
// spec-ike-create-child-sa-on-established-ike-sa against strongSwan as initiator.
//
// strongSwan initiates `refused`, whose ESP proposal (aes128gcm16) Ze's esp-group
// does not hold. Ze authenticates the IKE SA and answers the Child SA with
// NO_PROPOSAL_CHOSEN, and strongSwan keeps the IKE SA (child_create.c
// handle_child_sa_failure). The checker then initiates `wanted`, which strongSwan
// sends on the SAME IKE SA as a CREATE_CHILD_SA request with KE (PFS, modp2048),
// and Ze creates the Child SA: both kernels hold ESP state and traffic passes.
//
// RFC 7296 Section 2.21.2: "If the failure is related to creating the IKE SA (for
// example, an AUTHENTICATION_FAILED Notify error message is returned), the IKE SA
// is not created. However, if the failure is related to creating the Child SA,
// the IKE SA is created and the Child SA is not created." RFC 7296 Section 1.3.1
// is the exchange `wanted` arrives in.
func checkChildlessIKESAZeResponder(ctx context.Context, lab *scenarioLab) error {
	lab.execQuiet(ctx, swanPeer, cmdSwanctl, "--initiate", "--child", "refused")
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return fmt.Errorf("strongSwan holds no IKE SA after Ze refused its first Child SA: %w", err)
	}
	// strongSwan 5.9.14 abbreviates the notify in the payload list of the IKE_AUTH
	// response it parsed ("parsed IKE_AUTH response 1 [ IDr AUTH N(NO_PROP) ... ]",
	// MEASURED 2026-10-10), which ties the refusal to the IKE_AUTH exchange.
	if err := lab.waitLog(ctx, swanPeer, "AUTH N(NO_PROP)", lab.timeout); err != nil {
		return fmt.Errorf("strongSwan never read Ze's refusal of the `refused` Child SA: %w", err)
	}
	before, err := lab.swanIKESAID(ctx)
	if err != nil {
		return err
	}
	spis, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(spis) != 0 {
		return fmt.Errorf("ze installed ESP state %v for a Child SA it refused", spis)
	}
	lab.execQuiet(ctx, swanPeer, cmdSwanctl, "--initiate", "--child", "wanted")
	if err := lab.waitChild(ctx, "wanted"); err != nil {
		return fmt.Errorf("ze never created the `wanted` Child SA on the childless IKE SA: %w", err)
	}
	after, err := lab.swanIKESAID(ctx)
	if err != nil {
		return err
	}
	if after != before {
		return fmt.Errorf("the `wanted` Child SA came up on IKE SA #%s, not on the childless #%s: a new IKE_SA_INIT, not CREATE_CHILD_SA", after, before)
	}
	swanLogs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if sent, requests := swanNewChildWithKE(swanLogs, swanCreateChildRequest); !sent {
		return fmt.Errorf("strongSwan never sent a CREATE_CHILD_SA request with KE for a new Child SA; its CREATE_CHILD_SA requests: %q", requests)
	}
	if strings.Contains(swanLogs, "deleting IKE_SA ze[") {
		return interoplab.WithSearchedOutput(errors.New("strongSwan deleted the IKE SA during the scenario"), swanLogs)
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic through the Child SA Ze created on the childless IKE SA")
}

// childlessCreateWait bounds the wait for Ze's scheduled CREATE_CHILD_SA after the
// fix loads. Ze retries 30 s after the IKE SA came up and then doubles the wait,
// so the attempt after the first refusal comes about 60 s later.
const childlessCreateWait = 150 * time.Second

// checkChildlessIKESAZeInitiator proves AC-14 of
// spec-ike-create-child-sa-on-established-ike-sa against strongSwan as responder.
//
// strongSwan's child proposal (aes128gcm16) is one Ze does not offer, so strongSwan
// authenticates the IKE SA and refuses the Child SA in IKE_AUTH. Ze keeps the IKE
// SA, and its first scheduled creation is refused too. The checker then loads a
// child proposal Ze offers. strongSwan's vici merge_config takes the "updated
// vici connection" branch when only the children differ: replace_children swaps
// the child configs inside the peer_cfg the existing IKE SA references. Since
// strongSwan 6.0 ("The behavior when reloading or unloading connections that
// include `start` in their `start_action` has been improved", NEWS) that branch
// also deletes every IKE SA of the connection that holds no Child SA, unless an
// added child carries start in its start_action ("keep empty IKE_SAs only if we
// are to initiate any CHILD_SAs", replace_children in vici_config.c of 6.1.0).
// So the fix also adds ze-keep, a pass shunt with start_action trap|start:
// run_start_action installs a shunt for a pass child and returns before it
// initiates anything, so strongSwan sends no request of its own. The IKE SA
// stays, and Ze's next scheduled CREATE_CHILD_SA (with KE, PFS on) installs the
// Child SA on the SAME IKE SA.
//
// RFC 7296 Section 2.21.2: "However, if the failure is related to creating the
// Child SA, the IKE SA is created and the Child SA is not created".
func checkChildlessIKESAZeInitiator(ctx context.Context, lab *scenarioLab) error {
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return fmt.Errorf("strongSwan holds no IKE SA after refusing Ze's first Child SA: %w", err)
	}
	if err := lab.waitLog(ctx, zePeer, "peer authenticated and refused the Child SA, keeping the IKE SA", lab.timeout); err != nil {
		return fmt.Errorf("ze did not keep the IKE SA strongSwan refused a Child SA on: %w", err)
	}
	before, err := lab.swanIKESAID(ctx)
	if err != nil {
		return err
	}
	if err := lab.waitLog(ctx, zePeer, "child-sa: creation refused, keeping the IKE SA", 60*time.Second); err != nil {
		return fmt.Errorf("ze never retried the refused Child SA with CREATE_CHILD_SA: %w", err)
	}
	fixConfig := "connections {\n    ze {\n        children {\n            ze-child {\n                esp_proposals = aes256gcm16-modp2048\n            }\n" +
		"            ze-keep {\n                mode = pass\n                start_action = trap|start\n" +
		"                local_ts = 0.0.0.0/0[udp/9]\n                remote_ts = 0.0.0.0/0[udp/9]\n            }\n        }\n    }\n}\n"
	var tb textbuf.Buffer
	command := tb.Str("cat > /etc/swanctl/conf.d/zz-fix.conf <<'EOF'\n").Str(fixConfig).Str("EOF").String()
	if _, err := lab.exec(ctx, swanPeer, "sh", "-c", command); err != nil {
		return err
	}
	loaded, err := lab.query(ctx, swanPeer, cmdSwanctl, "--load-conns")
	if err != nil {
		return err
	}
	if !strings.Contains(loaded, "loaded connection 'ze'") {
		return fmt.Errorf("strongSwan did not load the fixed connection: %s", loaded)
	}
	if err := lab.waitLog(ctx, zePeer, "child-sa: created via CREATE_CHILD_SA", childlessCreateWait); err != nil {
		return fmt.Errorf("ze never created the Child SA after strongSwan accepted its proposal: %w", err)
	}
	if err := lab.waitChild(ctx, "ze-child"); err != nil {
		return err
	}
	after, err := lab.swanIKESAID(ctx)
	if err != nil {
		return err
	}
	if after != before {
		return fmt.Errorf("the Child SA came up on IKE SA #%s, not on the childless #%s", after, before)
	}
	swanLogs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if strings.Contains(swanLogs, "deleting IKE_SA ze[") {
		return interoplab.WithSearchedOutput(errors.New("strongSwan deleted the IKE SA during the scenario"), swanLogs)
	}
	// Ze's esp-group runs pfs. RFC 7296 Section 1.3.1: "The initiator sends SA offer(s)
	// in the SA payload, a nonce in the Ni payload, optionally a Diffie-Hellman value in
	// the KEi payload, and the proposed Traffic Selectors for the proposed Child SA in the
	// TSi and TSr payloads."
	if received, requests := swanNewChildWithKE(swanLogs, swanParsedChildRequest); !received {
		return fmt.Errorf("strongSwan never received a CREATE_CHILD_SA request with KE for a new Child SA from Ze; its CREATE_CHILD_SA requests: %q", requests)
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic through the Child SA Ze created on the childless IKE SA")
}

// checkResponderTwoSubnets proves Ze installs every traffic selector pair a peer
// negotiates, not the first one only.
//
// strongSwan initiates one Child SA proposing two local subnets (10.1.0.0/24 and
// 10.3.0.0/24) toward 10.2.0.0/24, and Ze's two configured traffic selectors accept
// both. RFC 4301 Section 4.4.2: "the entry for an inbound SA in the SAD MUST be
// initially populated with the value or values negotiated at the time the SA was
// created." The assertion reads Ze's own kernel: its ESP policy pairs must be exactly
// the two negotiated pairs, and strongSwan's must agree, so the two ends hold the same
// scope. Before the fix Ze installed the first pair only, and this check waited for a
// second pair that never appeared.
func checkResponderTwoSubnets(ctx context.Context, lab *scenarioLab) error {
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return err
	}
	if err := lab.waitChild(ctx, "ze-child"); err != nil {
		return err
	}
	want := map[string]struct{}{
		policyPair("10.1.0.0/24", "10.2.0.0/24"): {},
		policyPair("10.3.0.0/24", "10.2.0.0/24"): {},
	}
	for _, peer := range []string{swanPeer, zePeer} {
		_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
			Timeout: 90 * time.Second, Interval: 2 * time.Second, Description: peer + " ESP policies for both negotiated pairs",
		}, func(probe context.Context) (map[string]struct{}, error) {
			return lab.espPolicyPairs(probe, peer)
		}, func(pairs map[string]struct{}) bool {
			return maps.Equal(pairs, want)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
