# Module Tiers: core, component, plugin

Where a Go package lives under `internal/` is decided by dependency direction,
not by size or age. This page is the reference for the three tiers, the two
mechanical axes that place a package, the non-engine category manifest, and
compile-out. The obligations are in `ai/rules/architecture.md`; the mechanics
are here.

This generalizes the "delete the folder" test in `ai/rules/plugins.md` into a
placement rule that a gate can audit.

## The three tiers

| Tier | Home | What it is | Examples |
|------|------|------------|----------|
| core / infra | `internal/core/` | A library you cannot run as a plugin. Foundational, with no config-driven lifecycle | family, events, metrics, diagnostic, textbuf |
| component | `internal/component/` | A platform plugin: other plugins or components depend on it, or plug into it | bgp, iface, firewall, traffic, vpp |
| plugin (edge) | `internal/plugins/` | An edge plugin: a config-driven engine that nothing else depends on | ntp, static, dhcpserver, l2tp-auth-* |

Two discipline rules follow directly from core sitting at the bottom of the import graph:

- **Invert upward dependencies through core-leaf registries:** When a core package or another component needs state a higher component owns, define a stdlib-only leaf registry in `internal/core/` (such as `internal/core/ipsecinventory`, `internal/core/ikeprobe`, or `internal/core/network/source`, which keeps DNS lookup registration and source-bound UDP helpers `vrfnet`-free so `slogutil`, `crashlog`, and `network` share them without an import cycle) that answers `ErrNotRegistered` (or refuses closed) when no provider is linked, and have the owning component register into it from `init()` or startup.
- **Tests that mutate a package registry must restore it:** Core and shared packages hold global registries; a test that registers into one without restoring it on cleanup poisons later tests in the same binary.
- **Register env keys beside their readers:** Core packages are linked into minimal and helper binaries that may not link every component. Any `env.Get` on an unregistered key exits the process with code 2 (`internal/core/env/env.go`, `mustBeRegistered`), so a core package must register every env key it reads rather than relying on a component's `init()` to register it (see [config/environment.md](config/environment.md)).
<!-- source: internal/core/ipsecinventory/registry.go -- Register, Tunnels, ErrNotRegistered -->
<!-- source: internal/core/network/source/lookup.go -- RegisterDNSClient, LookupHost -->
<!-- source: internal/core/env/env.go -- mustBeRegistered -->

## The two axes

| Axis | Mechanical test |
|------|-----------------|
| A. Is it a config-driven engine? | Does it call `sdk.NewWithConn(`? |
| B. Does a feature depend on it? | Does any `.go` file under `internal/component/` or `internal/plugins/` import it, excluding its own subtree, the generated composition root, `cmd/ze` dispatch, `internal/core`, `internal/chaos`, `internal/test`, and `_test.go`? |

<!-- source: pkg/plugin/sdk/sdk.go -- NewWithConn -->
<!-- source: internal/le/arch/tier/tier.go -- the placement gate and the reverse-dependency report -->

The normative rule follows from the two axes. A config-driven engine at a
top-level subsystem belongs in `internal/component/` when a feature depends on
it, and in `internal/plugins/` otherwise. A non-engine package outside
`internal/core/` is either classified by the existing registration mechanics or
carries a row in the non-engine manifest.

The "wired as a plugin" signal is mechanical. The gate reads the composition
roots (the generated `all.go`, the gated `all_<tag>.go` files, the `cmd/ze`
dispatch companions, and `cmd/ze/setup_features_*.go`) to tell a registered
package from a genuine core candidate. It catches every registration shape:
`registry.Register`, `RegisterRPCs`, `RegisterBackend`, doctor checks, `*-cmd`
verb providers, and setup-feature commands. There is no permanent allowlist.

## The non-engine category manifest

`internal/le/arch/tier/testdata/tier_non_engine_categories.txt` is the source of
truth for intentional non-engine placements outside `internal/core/`. It is
non-code data consumed by `./le arch tier check`, so an exception is never hidden in
Go code.

Each row is:

```text
<repo-relative package dir> <category> <rationale>
```

| Category | Meaning | Allowed home |
|----------|---------|--------------|
| `framework` | Wiring substrate or setup feature that exists to register, configure, command, audit or orchestrate other packages | `internal/component/`, or a setup package under `internal/plugins/` |
| `host-service` | Listener, appliance, host API or platform service pinned to composition by startup or by doctor and platform registration | `internal/component/` |
| `domain-library` | Non-engine package belonging to a real domain cluster. Today that means BNG and VPN only | `internal/component/` |
| `planned-violation` | A known placement scheduled to move or disappear. A new row needs a spec reference in its rationale | `internal/component/` or `internal/plugins/` |

The manifest classifies; it does not allow. A row may not point at an engine,
must use the correct home for its category, and may not go stale.

## Compile-out

Axis B also decides whether a feature can be compiled out of the binary. A
feature is compile-out-able exactly when nothing always-compiled depends on it:
it is reached only through build-tag-gated registration. A direct functional
import from always-on, untagged code pins the package into every binary and
defeats the compile-out. Only a blank or gated registration import can be
dropped by a build tag.

Two construction shapes keep a compile-out feature out of always-on code.
Listener services such as looking-glass, web and MCP register factories in
`cmd/ze/hub/service_registry.go`. Dedicated seams such as
`cmd/ze/hub/ssh_infra.go`, `gnmi_infra.go`, `api_infra.go`, and the core
metrics hook carry inputs that do not fit that registry. Each gated service
keeps its direct package and YANG imports behind the matching `ze_<feature>`
build tag.

`feature-gates.txt` at the repository root is the source of truth, declaring
gates as `<tag> <pkg>` rows, and a dependent gate whose packages nest under no
package of its parent as a `<tag> requires <parent-tag>` row
([feature-gates.md](plugin/feature-gates.md), "Dependent gates and dependent
files"). `./le repo feature-tags update` updates the static
consumers and `./le repo feature-tags check` refuses drift.

## What the gate enforces

`./le arch tier check` enforces engine placement, the non-engine manifest, core
import direction, disable-ability, build-tag drift, plugin import ownership,
test-only helper imports, and the docker route.
Grandfathered core import pairs are non-code data in
`internal/le/arch/tier/testdata/core_import_baseline.txt`; a new pair and a stale
row both fail. A row can name Go that is generated from YANG and that git
ignores (`compiled.go` and `register.go` of a schema package). In a checkout
where nothing has generated those files, the check refuses with code 2 and names
the command that generates them. It does not call the row stale, because an
absent file does not show that its import is gone. CI generates them before the
check runs. Grandfathered plugin ownership edges use the same mechanism and
format in `internal/le/arch/tier/testdata/plugin_ownership_baseline.txt`, which
holds no rows, so every ownership edge is refused ("Plugin import ownership").

`internal/le/arch/tier/testdata/tier_migration_baseline.txt` lists engines scheduled
to move. The gate fails on a new violation and on a stale entry, so the file
can only shrink. An empty baseline means zero exceptions.
<!-- source: internal/le/arch/tier/gates.go -- coreDirectionGate, splitUngenerated -->
<!-- source: internal/le/yang/glue/sources.go -- DaemonGeneratedFiles -->

The **placement** check excludes nested sub-plugin namespaces, which it reads
from `PluginSearchRoots` in `internal/le/plugin/imports/pluginimports.go`.
The **ownership** check includes them. Both use the composition generator's
policy roots rather than maintaining another list.

### Test-only helpers

`Packages` in `internal/le/arch/testonly/testonly.go` names the helper
packages reserved for tests and development tooling.
`internal/component/command/commandtest` builds validated test arguments
and checks command payloads and declared answer shapes.
`internal/core/authlimit/authlimittest` starts overlapping logins against a login
surface, for the tests of the refused-login limit.
`internal/core/certpath/certpathtest` serves certificate chains that `crypto/x509`
accepts and Ze refuses, for the tests of a TLS client.
`internal/le/interoplab/labtest` runs container labs;
`internal/test/ext4fixture` prepares filesystem images on the host and attaches
them in guest tests;
`internal/test/gptfixture` writes GPT disk images for partition tests;
`internal/test/pluginengine` drives the engine side of one plugin connection;
`internal/test/testcond` skips a test whose condition does not hold, copies the
test binary where another user can start it, and answers whether a stopped
process can still run;
`internal/test/vrftest` makes VRF devices and their members in the network
namespace of a test. These helpers may import `testing` and manage test
resources. The `test-only-imports` check refuses a shipped file outside
`internal/le` that imports one, naming the file and the package. A `_test.go`
file anywhere may import it, and so may tooling under `internal/le`, which is
outside production. The check has no baseline.
<!-- source: internal/le/arch/testonly/testonly.go -- Packages, Owner -->
<!-- source: internal/le/arch/tier/testonly.go -- testOnlyImportGate -->

The added-symbol wiring check in `./le doc wiring` reads the same list. An
export of a test-only package needs no production caller: the tier check
confines its importers to tests and development tooling. The list is a leaf
package, so both checks import it and neither keeps a copy.
<!-- source: internal/le/doc/wiring/wiring.go -- checkWiring -->

`./le repo check` still requires a caller in another package for a
reserved helper's export. Under `internal/test/` the check looks for a test
that imports the helper and names the export, including methods on returned
values. For reserved helpers elsewhere the test must select the export
through the helper's import name or its alias. A comment or a selector on
a local variable that shadows the import cannot supply that evidence.
<!-- source: internal/le/repo/wiring.go -- hasCrossPackageRef, selectsTestHelper -->

### The docker route

The `docker-exec-route` check refuses an `exec.Command` or `exec.CommandContext`
whose program is the docker binary, outside `internal/le/interoplab`, in any
Go file the tier walk reads, tests included. The walk skips `vendor`, `tmp`,
`testdata` and the other names in `skipWalk`, `third_party/gokrazy/modcache`, and the
top-level build cache `cache/` (`buildCacheDir`, `internal/le/arch/tier/tier.go`),
whose patched GOROOT holds standard library generators that exec docker. The
program is caught as a string literal
(`"docker"` or a path ending in `/docker`), as a string constant of the file's
own package, or as an imported package's constant such as
`interoplab.DockerExecutable`, and through any chain of constants defined from
one another (`const x = interoplab.DockerExecutable`), including a const spec
that repeats the previous spec's value implicitly. An unaliased import is
matched by the package clause of its directory, so a package named apart from
its directory is still followed. A package-level `var` initialized to the
docker binary, by literal or by such a constant, is refused at its declaration,
because what reads the var is not a call-site fact. Inside a function, a
`const`, a `var`, a `:=` or an `=` to a bare name is followed too, through
chains of such locals: the walk keeps every expression the enclosing top-level
declaration assigns the name, closures included, and refuses the exec when any
of them names docker. A local shadows a package-level name of the same
spelling. A program reached through a function parameter, a struct field or a
multi-value call is not judged. The route is
`interoplab.Docker`, which labels what it creates so
`./le test integration clean` removes what a killed run left, and bounds
every command; a package test starts its server with `labtest.Start`. The
check has no exemption list and no baseline.
<!-- source: internal/le/arch/tier/dockerexec.go -- DockerRoute, dockerExecScan, dockerExecGate -->

### Name resolution route (`./le arch name-resolution`)

Companion architecture gate `./le arch name-resolution` (`internal/le/arch/nameresolution`) scans every shipped Go file and every linked vendored package (`LinkedVendorPackages`) to enforce that no shipped program calls Go's default resolver or lookup functions, constructs a `net.Dialer` or `http.Transport` without Ze's shared dial function, opens a listener outside Ze's shared listener, dials syslog via stdlib `log/syslog`, or reads `/etc/resolv.conf` (except the explicit one-shot `ze config import-host-dns` allowlist entry). Every allowlist entry carries a file, symbol, and reason, and `VerifyAllowlistLive` fails when a stale entry no longer matches or when the scan reads fewer files than its floor.
<!-- source: internal/le/arch/nameresolution/nameresolution.go -- Check, ScanShipped, ScanVendor, LinkedVendorPackages, VerifyAllowlistLive, Answer -->

Companion architecture gate `./le arch exposed-surface` (`internal/le/arch/exposedsurface`) scans every shipped Go file for a listener, a raw socket or a datagram read, and refuses one that its list does not declare with its limits and its fuzz target. `./le arch exposed-surface list` prints the list. It does not find a plain `Read` on a connection that Ze dials.
<!-- source: internal/le/arch/exposedsurface/exposedsurface.go -- Check, CheckCheckout, Answer -->

### Plugin import ownership

The ownership check rejects production imports into another plugin's
implementation. It reads actual Go import declarations, including aliases, dot
imports and blank imports, without filtering platform files or build tags.
Unreadable or malformed source fails the check; comments and string literals
are not import edges. Dependency direction is checked throughout production
source, so routing an import through a shared helper still fails at the helper's
edge into the plugin.

Ownership follows the existing registration layout:

- Under a `plugins` search root, the first non-schema `register.go` on a package's
  ancestry defines its owner. This distinguishes grouped plugins such as
  `bgp/plugins/nlri/ls` and `bgp/plugins/nlri/flowspec`, while keeping `rib/pool`
  and a registered owner's command packages inside their owner. Without a
  registration, the immediate child of the namespace owns its subtree.
- A nested standalone search root, such as `bgp/reactor/filter`, owns its subtree.
  A more deeply declared search root starts a separate ownership boundary.
- Top-level component search roots, such as BFD and iface, remain host
  infrastructure, not edge-plugin owners. Their shared APIs remain valid
  dependencies; a registered descendant still owns its implementation.

Within-owner imports and shared contracts outside an owned subtree remain
allowed. A package called `api` inside a plugin does not become shared by name.
Registration is allowed only for an actual blank-import edge from `cmd/ze`'s
main package or the import-only `internal/component/plugin/all` composition
files. A `dispatch` or `all.go` filename alone grants no exemption. Named and dot
imports from those roots still fail, and an arbitrary production package's
blank import still pins the plugin and fails. One more blank edge is allowed: a
schema package (a `yang` directory) importing another schema package, which is
how a module's YANG `import` of a module another plugin registers is mirrored
in Go (`command-ownership.md`, "YANG as Data, Not Code"). A schema package holds
modules and no implementation, and the owner approved schema packages
importing each other on 2026-10-09. The engine-placement gate admits the same
edge: a blank import between two schema packages does not make the imported
plugin engine a component (`engineDepended`, `schemaImport`).

Test files, test/chaos/performance harnesses, `internal/le` and `bin` tools are not
production importers. The shared scanner excludes fixture `testdata` directories,
vendored dependencies, scratch trees and the existing module-cache/worktree
exclusions. It parses the remaining Go files in full.

`./le arch tier check` already runs in regular worktree verification.
`./le arch tier selftest` includes clean ownership and forbidden platform-helper
fixtures; package tests also dispatch the registered command and distinguish
registration from functional imports. Ownership failures name each importing
file and imported package in deterministic order.

The edges are compared against
`internal/le/arch/tier/testdata/plugin_ownership_baseline.txt`, read by the
core import-direction check's reader in its format: one
`<importer-file> <imported-package> <fix-route>: <rationale>` row per pair, the
fix route one of `hand-fixable`, `generator-fixable` and `needs-design`. The
file can only shrink. An edge it does not name fails, a row whose import is gone
fails as stale, and a row without a legal fix route fails as malformed. The
baseline held the edges that existed when it was added, and there were none, so
the file holds no rows and every crossing edge is refused.
`TestPluginOwnershipBaselineIsShrinkOnly` proves the new, stale and malformed
verdicts through the complete check.

This graph check does **not** prove full feature ownership or runtime
removeability. In particular, copied role policy such as reactor logic reading
`RSClient` can violate the plugin rule without importing the route-server plugin.
The process-local-call heuristic and generated-import freshness check enforce
different properties; neither substitutes for ownership checks.

<!-- source: internal/le/plugin/imports/pluginimports.go -- PluginSearchRoots -->
<!-- source: internal/le/arch/tier/ownership.go -- pluginOwner, pluginOwnershipGate, pluginOwnershipViolations, compositionRegistration, schemaDependency -->
<!-- source: internal/le/arch/tier/gates.go -- PluginOwnershipBaseline, readPairBaseline, pairsNotIn -->
<!-- source: internal/le/arch/tier/ownership_test.go -- TestPluginOwnershipBaselineIsShrinkOnly -->

## Related documents

- `ai/rules/architecture.md` -- the placement obligations
- `ai/rules/plugins.md` -- the delete-the-folder invariant, registration patterns, the Proximity Principle
- `docs/architecture/core-design.md` -- component boundaries
