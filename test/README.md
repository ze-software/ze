# Functional, Interop & Stress Test Suites (`test`)

Checked-in `.ci` functional test suites, Docker interop and topology scenario trees, ExaBGP compatibility fixtures, performance and stress configurations, web UI fixtures, and the small Go helper packages built directly from `test/`. The functional runner engine, mock servers, and compiled Go fixtures live in `internal/test/`, and `./le test` launcher actions live in `internal/le/test/`.

## Primary design document (read first)

`docs/architecture/testing/ci-format.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide contracts, RFC/ExaBGP precedence, and process-boundary expectations |
| `docs/architecture/testing/ci-format.md` | `.ci` test file syntax, Tmpfs embedding, options, and BGP wire expectations |
| `docs/architecture/testing/runner-architecture.md` | How the runner discovers, schedules, and executes `.ci` and `.wb` tests |
| `docs/architecture/testing/interop.md` | Docker interop suites, named scenario directories, and discrimination walks |
| `docs/architecture/testing/ci-workflows.md` | GitHub Actions workflow mapping and CodeQL extraction sentinels |
| `docs/architecture/testing/README.md` | Index of testing architecture documents |
| `docs/functional-tests.md` | Release-gate suites, `./le test functional` usage, and stress profiles |
| `docs/contributing/testing.md` | Test authoring, determinism, and draft promotion conventions |
| `ai/patterns/functional-test.md` | Pattern for writing state-based `.ci` functional tests |
| `ai/rules/testing.md` | Drafting outside `test/`, load-proving, and no-weakening rules |
| `ai/rules/interop-and-goal-validation.md` | Interop scenario naming, peer-source verification, and discrimination rules |

## Packages here

Non-test Go packages under `test/`:

- `codeql` — Independently built authored-source sentinel (`package codeqlsentinel`) verifying CodeQL Go AST extraction in CI.
- `interop/freertr-entrypoint` — Container entrypoint (`package main`) that starts freeRtr and its raw Ethernet bridge inside the interop image.
- `interop-container/hello` — Minimal static Go HTTP greeting server (`package main`, zero Ze imports) built from `test/interop-container/Dockerfile.hello` serving HTTP `200` `"hello\n"` on port `8080` for container registry interop tests.

All other subdirectories hold non-Go test suites and fixtures: `.ci` functional suites (`encode/`, `decode/`, `parse/`, `plugin/`, `reload/`, `editor/`, `policy/`, `firewall/`, `static/`, `bfd/`, `dhcp/`, `ospf/`, `ospfv3/`, `isis/`, `ldp/`, `rsvpte/`, `ipsec/`, `l2tp/`, `pppoe/`, `vrrp/`, `vpp/`, `traffic/`, `flow-export/`, `managed/`, `health/`, `appliance/`, `install/`, `container/`, `chaos/`, `chaos-web/`, `exabgp/`, `exabgp-compat/`, `runner/`, `ui/`, `web/`), `draft/` work-in-progress suites, `interop*` Docker interop and topology scenarios, `integration/`, `mutation/`, `perf/`, `stress/`, `internet/`, and `vlan-qos-lab/`.
