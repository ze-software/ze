# IKEv2 and IPsec (`internal/component/ike`)

Owns Ze's native IKEv2/IPsec subsystem: typed IPsec configuration model and YANG schemas, IKEv2 wire codec, pure-Go cryptographic primitives and proposal negotiation, UDP/NAT-T transport, initiator and responder IKEv2 state machines (including EAP, rekey, DPD, and route redistribution), XFRM and VPP Child SA dataplane seam, and IPsec CLI/diagnostic commands. Note that `crypto` and `dataplane` remain ungated outside `ze_ike` so OSPF RFC 4552 and `show mtu` can reuse them without importing `engine`, and IPsec state queries from outside reach the engine through `internal/core/ipsecinventory` and `internal/core/ikeprobe`.

## Primary design document (read first)

- `docs/architecture/ike/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and `ze_ike` compile-tag contracts |
| `ai/doors/access-security.md` | IKE/IPsec boundaries, ungated `crypto`/`dataplane` packages, `openProtected` invariant, and traps |
| `ai/digests/ipsec-ike.md` | End-to-end IKE SA negotiation, rekey, and XFRM installation flow |
| `docs/architecture/ike/ipsec-3-data-model.md` | Typed IPsec config model, parser, and PKI/interface cross-validation |
| `docs/architecture/ike/ipsec-6-ikev2-crypto.md` | Pure-Go IKEv2 DH, PRF, encryption, integrity, and proposal negotiation |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | IKEv2 FSM, `IKE_SA_INIT`/`IKE_AUTH`, and config reconciliation |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | ESP Child SA installation, kernel/VPP dataplane seam, DPD, and rekey |
| `docs/architecture/ike/ipsec-9-ikev2-eap-nat.md` | Road-warrior EAP authentication and UDP NAT traversal |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | IPsec show/clear commands, health checks, metrics, and diagnostics |
| `docs/architecture/ike/ipsec-14-responder.md` | IKEv2 responder loop and `connection-type respond` |
| `docs/architecture/testing/interop.md` | strongSwan interop suite (`interop-ipsec`) requirements |
| `standards/rfc/short/rfc7296.md` | Normative RFC 7296 IKEv2 requirements |
| `standards/rfc/short/rfc4301.md` | Normative RFC 4301 IPsec architecture requirements |
| `ai/rules/rfc-compliance.md` | RFC MUST/MUST NOT comments, wire diagrams, and discrimination records |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `cmd` | Operational command handlers (`show vpn ipsec`, `clear vpn ipsec`, monitor, and fleet metrics) |
| `crypto` | Pure-Go IKEv2 cryptographic transforms, DH groups, PRF/key derivation, and proposal negotiation (ungated) |
| `dataplane` | Child SA and security policy installation abstraction with Linux XFRM and `ze_vpp` backends (ungated) |
| `engine` | IKEv2 initiator/responder FSM, SA lifecycle, rekey, DPD, EAP, config apply, redistribution, and doctor checks |
| `ipsec` | Typed IPsec configuration model, parser, and cross-validation against PKI and interfaces |
| `ipsec/yang` | Embeds and registers the IPsec configuration YANG schema module |
| `transport` | IKE UDP socket transport on ports 500/4500 with NAT-T encapsulation and keepalives |
| `wire` | Zero-allocation buffer-first IKEv2 message, header, and payload encoder/decoder |
| `yang` | Embeds and registers the IPsec operational command YANG schema module |
