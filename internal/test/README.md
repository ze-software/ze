# Functional Test Runner, Mocks & Fixtures (`internal/test`)

Owns Ze's `.ci` functional test runner, compiled Go fixtures, deterministic protocol mock servers, QEMU/namespace/container test harnesses, and `zetest`-gated fake plugins. Checked-in `.ci` test suites and Docker interop scenario directories live under `test/`, and `./le test` launcher actions live under `internal/le/test/`.

## Primary design document (read first)

`docs/architecture/testing/runner-architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries, compile tags (`zetest`), and plugin process-boundary rules |
| `docs/architecture/testing/runner-architecture.md` | Runner discovery, scheduling, execution engines, editor IPC, and fixture declarations |
| `docs/architecture/testing/ci-format.md` | `.ci` file format, Tmpfs embedding, options, and BGP wire expectations |
| `docs/architecture/testing/interop.md` | Live Docker interop scenarios, placeholders, and discrimination rules |
| `docs/architecture/testing/qemu-integration.md` | QEMU guest fixtures, user namespaces, and syscall fault injection |
| `docs/architecture/testing/smoke-run.md` | Plugin smoke-run behavior and `zetest` fault-injection plugins |
| `docs/architecture/testing/test-health.md` | Test-health reporting and mutation sensitivity checks |
| `docs/functional-tests.md` | Release-gate functional suites, mock servers, and runner usage |
| `docs/contributing/testing.md` | Go test helpers, conditional skipping, and tool-stub conventions |
| `docs/contributing/rfc-conformance-gates.md` | `rfcgap` demonstrated gaps and RFC discrimination requirements |
| `ai/patterns/functional-test.md` | Pattern for authoring deterministic `.ci` tests |
| `ai/rules/testing.md` | State-based assertions, test-weakening bans, and runner rules |
| `ai/rules/interop-and-goal-validation.md` | Interop and goal-validation proof requirements |

## Packages here

No root Go package; all runner, mock, fixture, and test-plugin packages live in subdirectories:

- `buildflavor` — Reads Ze's shipped build flavors for RFC exclusion-evidence ratchets.
- `ci` — Shared `.ci` test file parsing utilities (`package ciformat`).
- `cirunner` — Leaf `.ci` suite subcommand runner (`CIRunnerConfig`, `RunCISubcommand`) shared by `internal/le/test/harnesstool`, suite `register.go` packages, and `internal/test/cli` without pulling `plugin/all`.
- `cli` — Shared `.ci` runner CLI commands, engine-step executors, and ExaBGP predecessor runners.
- `commandflag` — Flag-result helpers for mock servers and forwarded test commands.
- `containerprobe` — Standalone probe binary (`package main`) verifying container runtime confinement, networking, and firewall policy.
- `containerprobe/shellprobe` — Root kernel probe binary verifying container-5 shell entry assumptions (A-1 through A-8).
- `decode` — Shared BGP message and attribute decode helpers for test display.
- `dhcpprobe` — DHCPv4 client probe driven by functional tests against Ze's DHCP server.
- `dnsquery` — DNS query client behind `le dns query` for functional tests.
- `editorcase` — Subprocess file-descriptor protocol and fail-closed result IPC for CLI editor tests.
- `exabgpnative` — Classifies fixtures under `test/exabgp-compat/native`.
- `ext4fixture` — Builds small host-side ext4 filesystems attached to QEMU guest tests.
- `externalyang` — Pure YANG and request metadata shared by external-plugin test fixtures.
- `failsyscall` — Fails one named syscall for a launched guest test process.
- `fixture` — Compiled functional-test fixtures exercising real daemon sockets, configs, and protocols.
- `fixturedecl` — Metadata declarations compiled fixtures expose to the runner.
- `golden` — Compares captured HTTP/HTML/byte outputs against committed golden fixtures with volatile-span normalization.
- `gptfixture` — Writes GPT disk images matching the gokrazy packer layout for installer tests.
- `instanceroutes` — Interface backend for a Go test, with other routes and other addresses in each network instance, so a reader that asks for the wrong instance gives a wrong answer.
- `kernelfeature` — Reports missing Linux kernel options (nft flowtable, tc actions) in kernel-test failure messages.
- `labconfig` — Placeholder grammar renderer, shared browser/auth fixtures for interop labs, and the name of the scenario file that belongs to another router.
- `labconfig/homecpe` — Renders the converted home-CPE lab topology for config validation and interop tests.
- `layout` — Suite layout constants (`EditorSuiteDir`, `EditorTestSuffix`, `PredecessorTestDir`, `BgpRunnerDir`, `BigRunnerCIDirs`) shared between runners and `internal/le` without pulling `internal/test/cli`.
- `localdatacoverage` — End-to-end entry-to-pipe coverage helpers for local-data and `doctor` CLI commands.
- `markupcheck` — Static checks ensuring web markup stays in `.templ` rather than Go code.
- `mock/cymru` — Deterministic Team Cymru DNS mock server for functional tests.
- `mock/dns` — Deterministic DNS mock server (`le mock dns`) for functional tests.
- `mock/irr` — Deterministic IRR whois mock server for functional tests.
- `mock/peeringdb` — Deterministic PeeringDB HTTP mock server for functional tests.
- `mock/radius` — Deterministic mock RADIUS server (RFC 2865) for AAA tests.
- `mock/rpki` — Deterministic RPKI/RTR mock server for functional tests.
- `mock/rtr` — File-driven mock RTR cache server for RPKI snapshot tests.
- `mock/tacacs` — Deterministic mock TACACS+ server for AAA tests.
- `msslab` — Crafts and forwards TCP SYNs through a real Linux router to test `tcp-mss` clamping.
- `ociregistry` — In-process OCI container registry serving layout directories for image-store tests.
- `peer` — BGP test peer implementation, `.ci` option parsing, and wire expectation matching.
- `perfrunner` — Containerized multi-DUT benchmark runner built on `internal/perf` and `interoplab`.
- `pluginengine` — In-process test engine driving the engine side of a single plugin connection.
- `plugins/all` — Blank-imports `zetest`-gated test-only internal plugins.
- `plugins/fakeas112` — Test-only internal plugin driving the AS112 redistribution source.
- `plugins/fakeas112/yang` — Generated YANG glue for `fakeas112`.
- `plugins/fakecopy` — Test-only plugin whose one command answers the network instance and the word of its block, written against `pkg/plugin/sdk`.
- `plugins/fakecopy/cmd/ze-fakecopy` — `fakecopy` as a program of its own (`package main`), with its own YANG modules.
- `plugins/fakecopy/compiledin` — Registers `fakecopy` as a compiled-in `zetest` plugin.
- `plugins/fakecopy/dependency` — Registers the two test-only plugins that `fakecopy` depends on.
- `plugins/fakecopy/yang` — YANG modules and generated YANG glue of the compiled-in `fakecopy`.
- `plugins/fakecrash` — `zetest`-only fault-injection plugin for smoke selftests.
- `plugins/fakeddos` — Test-only plugin emitting synthetic DDoS events for `ddos-local` tests.
- `plugins/fakeddos/yang` — Generated YANG glue for `fakeddos`.
- `plugins/fakedrain` — Drain-capable test plugin exercising the stop-drain RPC.
- `plugins/fakedrain/drain` — Shared drain responder used by `fakedrain` and drain tests.
- `plugins/fakeenrich` — In-process test enricher plugin for `show` enricher tests.
- `plugins/fakeenrich/yang` — Generated YANG glue for `fakeenrich`.
- `plugins/fakefib` — Test-only `sysrib` event emitter for FIB functional tests.
- `plugins/fakefib/yang` — Generated YANG glue for `fakefib`.
- `plugins/fakefibwriter` — Test-only FIB writer (`fib-fake`) that programs nothing and can refuse its next start.
- `plugins/fakefibwriter/yang` — Generated YANG glue for `fakefibwriter`.
- `plugins/fakefilter` — Test-only BGP route filter plugin written against `pkg/plugin/sdk`.
- `plugins/fakefilter/cmd/ze-fakefilter` — External subprocess binary (`package main`) for `fakefilter`.
- `plugins/fakefilter/compiledin` — Registers `fakefilter` as a compiled-in `zetest` plugin.
- `plugins/fakefilter/compiledin/yang` — Generated YANG glue for compiled-in `fakefilter`.
- `plugins/fakeinprocess` — Test-only plugin declared in-process-only for `external`-block refusal tests.
- `plugins/fakel2tp` — Test-only internal plugin emitting synthetic L2TP route-change and pool reload events.
- `plugins/fakel2tp/yang` — Generated YANG glue for `fakel2tp`.
- `plugins/fakelifecycleignore` — Test-only plugin declaring `failure-policy: ignore` for lifecycle tests.
- `plugins/fakelifecycleignore/yang` — Generated YANG glue for `fakelifecycleignore`.
- `plugins/fakeopenpolicy` — Test-only BGP OPEN-policy plugin for per-peer policy lifecycle tests.
- `plugins/fakeopenpolicy/yang` — Generated YANG glue for `fakeopenpolicy`.
- `plugins/fakeowner` — Test-only plugin exercising owned interface devices and firewall table contributions.
- `plugins/fakeowner/yang` — Generated YANG glue for `fakeowner`.
- `plugins/fakeredist` — Test-only internal plugin acting as a `redistevents` producer/consumer.
- `plugins/fakeredist/yang` — Generated YANG glue for `fakeredist`.
- `plugins/fakestate` — Compiled-in test plugin exercising `statestore` runtime state persistence.
- `plugins/filterwirecases` — `zetest` filter evaluator exercising `filter-update` wire fields, sets, and batches.
- `plugins/flowspecdisconnect` — In-daemon fixture verifying doctor reporting after responder disconnect.
- `plugins/lateregister` — Test-only plugin verifying that registries seal after startup.
- `plugins/optionalboot` — Test-only owner plugin testing optional-dependency boot loading (`fake-optional-owner`).
- `plugins/optionalboot/provider` — Test-only provider plugin paired with `optionalboot` (`fake-optional-provider`).
- `plugins/optionalboot/yang` — Generated YANG glue for `optionalboot`.
- `plugins/recordplugin/yang` — Generated YANG command glue (`ze-record-plugin-cmd`) for record-plugin tests.
- `pppcpefault` — Fixed denying filters injecting syscall refusals into isolated native CPE tests.
- `pppoeac` — Scripted PPPoE Access Concentrator wire peer for CPE kernel tests.
- `rfcgap` — Helper allowing Go tests to record demonstrated RFC gaps.
- `runner` — Core `.ci` functional test runner (discovery, scheduling, background commands, `await=` fences, and reporting).
- `sessionpath` — Resolves per-AI-session build and test artifact paths.
- `sim` — Fake clock and network interface implementations for deterministic simulation tests.
- `syslog` — UDP syslog capture server (`package testsyslog`) for functional tests.
- `templcheck` — Static verification of generated `.templ` component packages.
- `testcond` — OS- and environment-conditional test-skipping helpers, a copy of the test binary another uid can start, and whether a stopped process can still run.
- `tlsprobe` — Hand-built TLS 1.2 ClientHello probe verifying BCP 195 cipher-suite policy.
- `tmpfs` — Virtual filesystem unpacking embedded `.ci` test files into temporary directories.
- `toolstub` — Recording test tool stub runtime and `go list std cmd` comparison helper.
- `toolstub/cmd` — `argv[0]`-dispatched binary (`package main`) invoking `toolstub.Run`.
- `trace` — Formats per-step functional-test trace output.
- `userns` — Runs Go tests inside isolated Linux user, network, and mount namespaces.
- `vppcleartext` — Declares the inbound SPD/SA cleartext probe for real VPP IPsec interop scenarios.
- `vrftest` — Makes VRF devices and their members in the network namespace of a Go test (Linux only).
- `yangsource` — Linked YANG module source oracle for declaration assertions.
- `yangtest` — Prepares isolated local YANG schema fixtures for repository tests.
