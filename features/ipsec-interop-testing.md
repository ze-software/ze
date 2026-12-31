# IPsec Interop Testing

## Meta

| Field | Value |
|-------|-------|
| Name | IPsec Interop Testing |
| Kind | test-infra |
| Subsystem | ipsec |
| Scope | complete |
| Level | experimental |
| Components | internal/le/interoplab/ipsec, test/interop-ipsec |
| Docs | docs/functional-tests.md |
| Doc review | 2026-12-31: the five ESN scenarios exist, `xfrmWaitTimeout` is 30 seconds, and the functional guide names the same lab and selector. Earlier, 2026-12-27: The functional guide names the native strongSwan lab and its scenario selector. `waitXFRM` checks installed ESP state. `requireIKEMeasured` checks the measured and confirmed size, exchange count and empty caveats for the shared NAT-T path. `docs/architecture/testing/interop.md` documents all five strongSwan 6.1.0 ESN scenarios. |
| Defect review | 2026-10-07: journal balance-assertion-vacuous-without-a-loan.md row unfixed |
| Extra criteria | supported: a dated record of the suite's pass count = none yet |

## Description

Docker-based interop test infrastructure against strongSwan as the remote IKE peer, covering Ze as initiator (PSK, EAP-MSCHAPv2, EAP-TLS, EAP method negotiation by Nak, BGP redistribute, child rekey, RFC 4739 multiple authentication, IPv6 carried inside an IPv4 Child SA on an xfrm interface once strongSwan narrows a two-family proposal to `::/0`, the RFC 4301 Section 4.4.1 SPD selection function and the xfrm interface SPD's own final DISCARD entry under `unmatched discard`, and the tunnel-source guard observed from strongSwan's side of the WAN) and as responder (PSK, EAP-MSCHAPv2, IKE-SA rekey, RFC 4739 multiple authentication) via `test/interop-ipsec/scenarios/`. The dataplane checks require Linux XFRM: a scenario waits up to 30 seconds for the ESP state on each peer and fails when none appears. Five strongSwan 6.1.0 ESN scenarios (`esn-extended-only-refused`, `esn-both-offered`, `esn-required-strongswan`, `esn-optional-fallback`, and `esn-optional-prefer-strongswan`) prove default refusal, optional fallback, ESN preference, bidirectional XFRM `flag esn`, encrypted traffic, and live `show` readback. <!-- source: internal/le/interoplab/ipsec/ipsec.go -- native interop lab runner --> <!-- source: internal/le/interoplab/ipsec/helpers.go -- waitXFRM, xfrmWaitTimeout --> <!-- source: internal/le/interoplab/ipsec/esn.go -- checkESNRequiredStrongSwan, checkESNOptionalFallback, checkESNOptionalPreferStrongSwan --> <!-- source: internal/le/interoplab/ipsec/vtiipv6.go -- checkVTIIPv6InnerIPv4Outer --> <!-- source: internal/le/interoplab/ipsec/vtispd.go -- checkVTIUnmatchedDiscardInterfaceSPD, checkVTIIPv6TunnelSourceNoCleartextLeak -->

The manual `./le test qemu vpn-kernel` additionally proves the kernel
facilities for AES-GCM, AES-CBC/SHA256, ChaCha20-Poly1305, 3DES/SHA1 and
NULL/SHA256 against strongSwan. It requires installed ESP states and received
tunnel traffic with module loading disabled. Native amd64/KVM and arm64/HVF
receipts cover that five-scenario subset; they are not a pass count for the
whole IPsec suite and do not promote this feature's maturity.
<!-- source: internal/le/test/qemu/vpnproof.go -- runVPNKernelHere, vpnGuestPreparation -->
<!-- source: internal/le/test/deployment/vpnproof.go -- runVPNKernelAt -->
<!-- source: internal/le/interoplab/ipsec/vpnproof.go -- checkESPKernel -->
