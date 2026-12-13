# RADIUS Client and Admin AAA Backend (internal/component/radius)

Owns Ze's RFC 2865/2866/3579 RADIUS client and admin AAA backend (`ze_radius` feature gate): buffer-first packet and attribute codec, attribute dictionary, pooled UDP transport with retransmit, failover, and BlastRADIUS Message-Authenticator enforcement, PAP/CHAP/EAP-MSCHAPv2 admin authentication, Prometheus metrics, doctor checks, and YANG configuration schema. Does not own subscriber RADIUS accounting/CoA handlers (`internal/component/l2tp/plugins/authradius`) or the AAA chain orchestrator (`internal/component/aaa`).

## Primary design document (read first)

- `docs/architecture/aaa-tacacs.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/access-security.md` | AAA priority chain (RADIUS priority 50), reject-vs-unreachable semantics, `ze_radius` gate, and EAP-TLS notes |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Shared RADIUS attribute dictionary conventions used by BNG consumers |
| `docs/architecture/l2tp/cos-vendor-radius.md` | Vendor-specific RADIUS attribute handling |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic code metadata |
| `docs/guide/radius.md` | Operator RADIUS configuration, BlastRADIUS discard behavior, and EAP admin login |
| `docs/guide/authentication.md` | Operator login surfaces consuming the AAA chain |
| `ai/digests/aaa-auth.md` | End-to-end login flow through the AAA chain to RBAC |
| `standards/rfc/short/rfc2865.md` | RFC 2865 RADIUS authentication requirements |
| `standards/rfc/short/rfc2866.md` | RFC 2866 RADIUS accounting requirements |
| `standards/rfc/short/rfc3579.md` | RFC 3579 RADIUS EAP support and Message-Authenticator requirements |
| `ai/rules/rfc-compliance.md` | Normative RFC comment quoting and wire diagram rules |
| `ai/rules/performance.md` | Buffer-first encoding (`WriteTo`) and pool discipline |

## Packages here

- `.` (`internal/component/radius`) -- Buffer-first RADIUS packet/attribute codec, dictionary, pooled UDP client, PAP/CHAP/EAP admin authenticator, AAA backend registration, metrics, and doctor checks
- `yang` -- Embedded and registered RADIUS configuration YANG module
