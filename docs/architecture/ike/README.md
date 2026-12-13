# IKE and IPsec Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for Ze's native IKEv2 engine, cryptographic primitives, Child SA dataplane, EAP, NAT-T, and diagnostics.

| Document | Summary |
|----------|---------|
| [ipsec-3-data-model.md](ipsec-3-data-model.md) | Typed IPsec config model, parser, and PKI and interface cross-validation |
| [ipsec-6-ikev2-crypto.md](ipsec-6-ikev2-crypto.md) | Pure-Go IKEv2 DH, PRF key derivation, encryption, integrity, and negotiation |
| [ipsec-7-ikev2-engine.md](ipsec-7-ikev2-engine.md) | Native IKEv2 state machine, IKE_SA_INIT, IKE_AUTH, and config reconciliation |
| [ipsec-8-ikev2-child-xfrm.md](ipsec-8-ikev2-child-xfrm.md) | ESP Child SA installation, kernel and VPP dataplane seam, DPD, and rekey |
| [ipsec-9-ikev2-eap-nat.md](ipsec-9-ikev2-eap-nat.md) | Road-warrior EAP authentication and UDP NAT traversal |
| [ipsec-10-cli-diag.md](ipsec-10-cli-diag.md) | IPsec show and clear commands, monitor, health checks, metrics, and web views |
| [ipsec-11-interop-eap.md](ipsec-11-interop-eap.md) | EAP-MSCHAPv2 and EAP-TLS initiator flow against strongSwan |
| [ipsec-13-rekey-wire.md](ipsec-13-rekey-wire.md) | Child SA and IKE SA CREATE_CHILD_SA wire rekey exchange |
| [ipsec-14-responder.md](ipsec-14-responder.md) | IKEv2 responder loop, packet dispatch, and `connection-type respond` |
| [ipsec-dataplane-inspection.md](ipsec-dataplane-inspection.md) | Reading back kernel SAD and SPD state and comparing it with engine state |
| [rfcgate-1b-rfc7296-pilot.md](rfcgate-1b-rfc7296-pilot.md) | Policy-based traffic-selector narrowing and transport-mode negotiation |

## Feature-Gate Boundary (`ze_ike`)

The IKEv2 control plane (`internal/component/ike`, `ipsec`, `cmd`, `engine`) compiles out under the `ze_ike` build tag (`feature-gates.txt`). Two packages under `internal/component/ike/` stay ungated on purpose:

- `internal/component/ike/dataplane`: the shared kernel XFRM programming seam that OSPF also uses for RFC 4552 authentication (`internal/plugins/ospf/ipsec_install.go`), independent of the IKE daemon (its GoVPP file is gated separately under `ze_vpp`).
- `internal/component/ike/crypto`: the IKEv2/ESP transform registry that `show mtu` reads to size kernel IPsec tunnels (`internal/component/mtu/cmd/overhead.go`).

<!-- source: feature-gates.txt -- ze_ike -->
