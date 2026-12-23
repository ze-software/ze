# gNMI

## Meta

| Field | Value |
|-------|-------|
| Name | gNMI |
| Kind | protocol |
| Subsystem | api-web |
| Scope | complete |
| Level | experimental |
| Components | internal/component/gnmi |
| Real-path tests | test/plugin/gnmi-show.ci, test/plugin/mgmt-guard-gnmi-token-allowed.ci, test/plugin/mgmt-guard-gnmi-nonloopback-refused.ci, test/plugin/gnmi-tls-unreadable-cert-not-started.ci, test/plugin/gnmi-set-enum-refusal.ci |
| Docs | docs/guide/gnmi.md |
| Doc review | 2026-12-03: `Server.Serve` installs auth interceptors inside the panic boundary and enforces non-loopback TLS + authentication; `auth.go` implements `auth-mode` (`user` default via AAA chain + `login-service`, `secret` via constant-time `secret`, loopback `none`), per-RPC RBAC (`show config running` + `api.AuthorizeConfigWrite`), real-actor commit auditing, STREAM revocation, and per-IP refused-login rate limiting (`ze_gnmi_login_refused_total`). `show gnmi` reports `auth-mode` and `secret-set`. |
| Defect review | 2026-12-03: `spec-login-identity-for-looking-glass-and-gnmi` implemented per-user AAA login, RBAC, real-actor audit, rate limiting, and explicit `auth-mode`; mutual TLS client certificates remain post-release (`plan/post-release/features/spec-mgmt-mtls-client-certificate.md`). |
| Extra criteria | supported: Capabilities, Get, Set and Subscribe STREAM against a running daemon = test/plugin/gnmi-get-set-subscribe.ci; supported: gnmic drives the daemon = test/interop/gnmi-gnmic.md |

## Description

Industry-standard gRPC Network Management Interface for YANG-modeled config. Capabilities, Get, Set (via segment-based paths preserving IP list keys), Subscribe ONCE and STREAM modes. Explicit `auth-mode` (`user` default authenticating `username`/`password` gRPC metadata via the live AAA chain with `Service: "gnmi"` and `login-service` sets, or `secret` comparing `authorization: Bearer <secret>` in constant time against `secret`), per-RPC read (`show config running`) and write (`config edit`/`set`/`delete`/`commit` via `api.AuthorizeConfigWrite`) RBAC, real-actor `config-commit` and credential-free `auth-fail` auditing under `audit.GNMI`, prompt STREAM revocation on local-user removal/`UserGeneration` change/`login-service` exclusion, refused-login rate limiting for each client, one IPv4 address or one IPv6 `/64` (`ResourceExhausted`, `ze_gnmi_login_refused_total{reason}`), a mandatory login on every listener, loopback included, mandatory TLS on non-loopback listeners, and pre-apply reload refusal for running auth/TLS/`enabled` changes. YANG config schema under `environment { gnmi {} }`, `show gnmi` CLI command (`auth-mode`, `secret-set`), Prometheus metrics (`ze_gnmi_requests_total`, `ze_gnmi_subscribe_active`, `ze_gnmi_errors_total`, `ze_gnmi_login_refused_total`, plus `ze_aaa_login_service_refused_total{service="gnmi"}`). External config commits (web, CLI, managed) notify STREAM subscribers. Env-var gated (`ze.gnmi.enabled`, `ze.gnmi.auth-mode`, `ze.gnmi.secret`), default port 9339. The service is default-on but compile-out-able with the `ze_gnmi` build tag: normal and appliance builds include it, while `ze-stripped` and bare `ze_core` builds drop `internal/component/gnmi`, its schema, and its `show gnmi` RPC. <!-- source: internal/component/gnmi/server.go -- gNMI gRPC server --> <!-- source: internal/component/gnmi/auth.go -- checkAuth, checkUserAuth, checkSecretAuth, authorizeConfigRead, streamCallerAllowed --> <!-- source: internal/component/gnmi/set.go -- Set write authorization and real-actor audit --> <!-- source: internal/component/gnmi/metrics.go -- ze_gnmi_login_refused_total --> <!-- source: internal/component/gnmi/yang/ze-gnmi-conf.yang -- YANG config --> <!-- source: feature-gates.txt -- ze_gnmi --> <!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiBuild --> <!-- source: internal/component/plugin/all/all_ze_gnmi.go -- gated gNMI imports -->
