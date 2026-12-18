# PKI Certificate Store

## Meta

| Field | Value |
|-------|-------|
| Name | PKI Certificate Store |
| Kind | daemon |
| Subsystem | mgmt-security |
| Scope | complete |
| Level | experimental |
| Components | internal/component/pki, internal/component/plugin/leaf.go, internal/appliance/ca.go |
| Real-path tests | test/plugin/pki-ca-root-export.ci, test/plugin/pki-local-ca-boot.ci, test/plugin/pki-local-ca-inline.ci, test/plugin/pki-local-ca-legacy-recovery.ci, test/parse/pki-local-ca-validation.ci, test/reload/pki-local-ca-reload.ci, test/ui/doctor-pki-ca-root-configured.ci, test/plugin/pki-certificate-export-show.ci, test/reload/pki-reference-reload.ci, test/reload/pki-reference-reload-broken.ci, test/ui/doctor-pki-cert.ci, test/ui/test-pki-certificate-forms-are-separate-commands.ci |
| Docs | docs/guide/configuration.md, docs/guide/ipsec.md |
| Doc review | 2026-12-03: Checked the configuration and IPsec guides against `ParseLocalCASource`, `LocalCASource.Inspect`, `certificateDER`, `privateKeyDER` and `ServerTLSMaterial`. The configuration guide describes the startup issuer. The IPsec guide uses named certificate and CA entries through `pki.GetCertificate` and `pki.GetCA`. |
| Defect review | 2026-10-07: audit found no open immediate spec against the PKI store; journal rows naming a Component, not each re-verified here: concurrent-session-corruption.md:12, declared-format-contradicts-payload.md:33, deferral-sized-from-the-visible-half.md:2, documentation-shows-config-the-parser-refuses.md:27, full-disk-false-red.md:25, lint-contract-not-applied.md:20, material-expires-with-no-renewal-path.md:3 |
| Extra criteria | supported: an intermediate chain served by a TLS listener is asserted end to end = test/plugin/lg-pki-certificate.ci; supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

YANG `pki {}` config for CA certificates and device certificates with private keys. Every certificate and key leaf takes a PEM document or base64 DER, PKCS8/SEC1/PKCS1 private key detection, `$9$` sensitive encoding for keys, chain validation, expiry checking, atomic reload. PEM export for IPsec and TLS consumers. `ServerTLSMaterial` gives a TLS listener the leaf plus every stored intermediate, so the web/API HTTPS listener (`environment.web.certificate`), the looking glass (`environment.looking-glass.certificate`) and the as112/geodns DoT/DoH listeners (`tls { certificate }`) can serve an operator certificate with its full chain. A configured name that does not resolve is an error, and no listener falls back to the self-signed certificate. Health check (degraded at 30 days, down when expired). Report bus warnings for approaching expiry. `show pki certificates`, `show pki certificate \| limit name <name>`, and one command per export form: `pem`, `bundle pem` and `fingerprint`. Shared infrastructure for IPsec, TLS, and future mutual-auth features.

Ze issues its own plugin transport and unnamed managed listener certificates
from the local authority selected at startup. The normal default is a root
kept in the daemon's ZeFS store. Set `pki local-ca` to select a directory with
an existing pair, bootstrap an empty private directory, or supply an inline
PEM pair. A directory must belong to the startup account and restrict access to
that account. An inline private key is sensitive config data and is excluded
from plugin config delivery. Appliance initialisation uses its own stored root
for the appliance web leaf.

Clients that trust the CA can verify each new leaf as `ServingLeaf` renews it.
Export the running CA's public PEM with `show pki local-ca pem` and install it
in the client's `pki { ca <name> { certificate ... } }` block. A named managed
certificate takes precedence for that listener. The daemon uses its startup
CA until restart. If it discovers an incomplete pair, `ze doctor` identifies
the source and tells the operator how to restore the matching half.

<!-- source: internal/component/pki/config.go -- PKI config parser --> <!-- source: internal/component/pki/store.go -- in-memory certificate store --> <!-- source: internal/component/pki/health.go -- health check and report bus expiry warnings --> <!-- source: internal/component/pki/tls.go -- ServerTLSMaterial full-chain PEM + CheckCertReference doctor helper --> <!-- source: internal/component/pki/local_ca_source.go -- LocalCASource.Inspect, LocalCAInspection.Activate --> <!-- source: internal/component/plugin/leaf.go -- ServingLeaf, renewalDeadline --> <!-- source: internal/component/pki/show.go -- handleShowPKILocalCAPEM --> <!-- source: internal/appliance/ca.go -- issueWebLeaf --> <!-- source: cmd/ze/hub/service_tls.go -- listenerTLSMaterial, the one precedence rule both hub listeners call -->
