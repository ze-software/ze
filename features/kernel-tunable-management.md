# Kernel Tunable Management

## Meta

| Field | Value |
|-------|-------|
| Name | Kernel Tunable Management |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/component/sysctl, internal/core/sysctl |
| Real-path tests | test/parse/sysctl-config.ci, test/parse/sysctl-config-override.ci, test/plugin/sysctl-list.ci, test/plugin/sysctl-describe-show.ci |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-12-27: `entry.effective` orders configuration above transient values and plugin defaults (including highest-floor default claims for `net.core.rmem_max` via `setFloorDefault`/`SetFloorDefaultNow`). `applyConfig` reconciles that winning layer, and core/sysctl/profiles.go registers named profiles. |
| Defect review | 2026-10-07: no open spec or journal row found naming sysctl |
| Extra criteria | supported: privileged functional test of the three precedence layers and restore on clean stop = none yet |

## Description

Sysctl plugin centralizes kernel parameter management with three-layer precedence (config > transient > default). Plugins declare required exact defaults (e.g., fib-kernel enables forwarding) or minimum numeric floor defaults (e.g., `net.core.rmem_max` via `SetFloorDefaultNow` or `"floor": true` default events), and users override via config or CLI. Among floor claims, the highest numeric floor wins without conflict warnings, pre-existing higher kernel values are preserved rather than lowered, and withdrawing a source promotes the next highest floor (or next remaining claim) before restoring the pre-Ze original on release or clean stop. Named profiles group co-dependent tunables (dsr, router, hardened, multihomed, proxy) applied per interface unit. User-defined profiles supported. CLI: `show sysctl`, `ze sysctl list`, `ze sysctl describe`, `set sysctl`, `ze sysctl list-profiles`, `ze sysctl describe-profile`. <!-- source: internal/component/sysctl/sysctl.go -- store, setDefault, setFloorDefault, setTransient, applyConfig, entry.dropDefaults --> <!-- source: internal/core/sysctl/default_now.go -- SetFloorDefaultNow, ClearSourceDefaultsNow --> <!-- source: internal/core/sysctl/profiles.go -- ProfileDef, MustRegisterProfile, builtinProfiles -->
