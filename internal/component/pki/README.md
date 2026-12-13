# PKI Certificate Store and Local CA (internal/component/pki)

Owns Ze's shared X.509 PKI certificate and CA store: YANG configuration parsing and validation, in-memory certificate/CA store, local CA authority lifecycle and directory ownership, TLS listener material assembly, `ze:reference` sources (`pkiref`), `show pki` handlers, certificate expiry health/report/Prometheus monitoring, and doctor checks. Does not own TLS servers (`web`, `api`, `lg`, `gnmi`, `dns`) or external plugin acceptors (`internal/component/plugin`).

## Primary design document (read first)

- `docs/architecture/pki/pki-store.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/access-security.md` | PKI consumers, external plugin TLS authority, and security boundaries |
| `docs/architecture/pki/README.md` | PKI architecture directory index |
| `docs/architecture/pki/tls-listeners.md` | Serving PKI certificates and full chains on HTTPS, LG, fleet, and DNS listeners |
| `docs/architecture/doctor-and-health-checks.md` | Doctor checks, report bus issues, and diagnostic code metadata |
| `docs/architecture/config/yang-config-design.md` | `ze:reference` completion and commit-time validation across optional modules |
| `ai/rules/config.md` | YANG schema and secret/sensitive leaf handling rules |

## Packages here

- `.` (`internal/component/pki`) -- Certificate and CA config parser, in-memory store, local CA lifecycle and directory ownership, TLS listener material builder, `show pki` handlers, expiry health/metrics, and doctor checks
- `pkiref` -- Leaf `ze:reference` sources (`pki-certificate` and `pki-ca`) registered without importing consumer modules
- `yang` -- Embedded and registered PKI configuration and API YANG modules
