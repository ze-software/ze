# Spec: doctor-reports-failed-plugin-startup-3-essential-service-warning

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | The operator may let ze start without any plugin, the firewall included. A router that can come up without its firewall, its routing or its route filters because of one config line must say so every time the operator asks what is wrong, or the line is forgotten until the day the plugin fails. |
| RFC gaps | - |
| Depends | spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration, spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot |
| Phase | Child 3 of the set `plan/release/fixes/spec-doctor-reports-failed-plugin-startup.md`, split on 2026-11-30 from the design of commit 7114ff7df0. Design written from requirement 12 of the ruling of 2026-11-29. On 2026-11-30 the seven items the judge refused (digest e29dd0e92b5c) were fixed: `ai/rules/plugins.md` and `plugin-relationships.md` rows read and given verdicts; the check's population is every registration and every written endpoint, through child 1's resolver; AC-18 covers an endpoint written `no` only; the fix is `set plugin mandatory <name> yes`; `policy` declares `route-filter` (Subsystems gains `internal/component/policy`, whose one derived page, `docs/guide/bgp-policy.md`, was read whole); `irr`, `kernel`, `routing-table` and `policy-routes` join C-6; A-2 decided. `./le spec design check` then leaves one line, that no judge has judged this text. Owed next: a new `ze-design-judge` pass, which still reads the `silent` rows of the earlier text that were written without a read of their pages; then the presentation to Thomas with choice C-6, whose options (b) and (c) add Subsystems rows and their derived pages. Child 4's AC-22 lists the words child 3 writes; `route-filter` joins them (any well-formed word is accepted there). Implementation waits on child 4 (the two declaration fields and their comparison) and child 1 (the resolver); on 2026-11-30 the text that gave child 1 the fields was repointed to child 4 |
| Handoff | - |
| Updated | 2026-11-30 |

## Task

Implement requirement 12 of the owner ruling
`plan/records/ruling-essential-services-hold-boot.md` (2026-11-29), which the
boot bullet of `ai/META-DECISIONS.md`, "Goal and scope", states as a rule:
the operator may write `no` under `plugin { mandatory { } }` for any plugin,
and while a plugin of an essential service is set to `no`, `ze doctor` warns.

1. Each plugin of an essential service declares, in its own registration and
   in its Stage 1 declaration when it runs external, the essential service it
   provides. No central list names these plugins. The essential services are
   those of requirements 1, 4 and 5: the interfaces, the firewall, the FIB,
   the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter
   (every `filter_*` plugin under `internal/component/bgp/plugins/`,
   `filter_modify` and `filter_irr` included, and the `policy` plugin, which
   runs the Loc-RIB evaluators of the prefix, modify and family filters:
   Key Design Decisions, "The policy plugin declares an essential service").
2. A config-phase `ze doctor` check reports one warning, under the new code
   `doctor-plugin-essential-not-mandatory`, for each plugin that declares an
   essential service and whose value under `plugin > mandatory`, as child 1's
   one resolver answers it, is `no`: a written `no`, or a declared default of
   `no` with nothing written, for a compiled-in plugin and for an external
   endpoint alike. The warning says in plain words which plugin, which
   service, that the router may come up without it, and the exact command
   that restores it, `set plugin mandatory <name> yes`
   (`ai/rules/user-facing-errors.md`).
3. The warning is the same with and without a running daemon, and it is gone
   once the value is `yes` again.

The registration field and the Stage 1 field that carry the declaration, and
the comparison of a plugin's two declarations, are child 4's:
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`.
The `plugin { mandatory }` section, its validation and the one function that
resolves a plugin's value are child 1's:
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`.
This child writes the values into the plugins and adds the check. The
`| implied` display is child 2's:
`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-2-mandatory-implied-display.md`.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling this spec implements
  → Decision: requirement 12 is the whole of this child: a `ze doctor` warning while a plugin of a service requirements 1, 4 and 5 name is set to `no`, declared by each plugin, with no central list. Requirement 11 fixes the outcome of the commit: accepted, never refused.
  → Constraint: requirement 6 makes RPKI (`rpki`, `rpki_decorator`) additional, so neither declares an essential service and `no` for them raises no warning.
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/bgp-plugins.md`, `ai/doors/bgp-engine.md`, `ai/doors/forwarding.md`, `ai/doors/routing-protocols.md`, `ai/doors/system-plugins.md`
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus, so a plugin run external states the same essential service at Stage 1 as its `registry.Registration` does, and `./le plugin declarations check` compares the two (child 4 adds that comparison).
  → Constraint: a doctor check takes one route. A check over the config tree is a config-phase check and runs in whichever process answers, so this check reads the tree and the declarations, never a running plugin's state.
  → Constraint: no list of FIB plugin names, of filter plugin names or of any other plugin names is written anywhere; the check learns the plugins from their declarations.
- [ ] `docs/architecture/doctor-and-health-checks.md` - "The phase decides what a check may read", "Three severities", "Every finding names the command that fixes it"
  → Constraint: a config phase runs in the operator's process on the local route and in the daemon on the daemon route, so one `post-config` check gives the same answer with and without a daemon.
  → Decision: the finding is a `warning`: the box stays ready and `ze doctor` exits 0, which matches requirement 11 (the commit is accepted).
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: the message says the problem, then why it matters, then the fix alone on its line; the fix is a config statement the operator can paste.

**Key insights:**
- The check has a model in the same package: the data-plane writer check reads the parsed tree at `post-config`, keys on a registration field and names no plugin.
- The declaration exists once child 4 lands, and the resolver of a plugin's value once child 1 does. This child adds no second reader of the section.
- An external program's declaration is reachable with no daemon, through query mode, which starts nothing.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/registry/doctor.go` - `DoctorCheckDef` is the check a plugin declares in its registration; `validateDoctorCheckDef` refuses a `runtime` phase there. The plugin infrastructure's own checks do not use it: they register with `diagnostic.RegisterDoctorCheck`.
- [ ] `internal/component/plugin/doctor/register_reload_dataplane.go` - the `init` registers `plugin-dataplane-writer` at `diagnostic.DoctorPhasePostConfig` with the dependency on the parsed config tree, beside two runtime checks.
- [ ] `internal/component/plugin/doctor/check_dataplane_writer.go` - `checkDataPlaneWriter` takes the `*config.Tree` from the check context, answers a warning row when no tree was parsed, and judges through a registry function that reads a registration field (`NeedsDataPlane`, `ProgramsFIB`); `dataPlaneWriterRows` builds the row with its code, severity, message and fix.
- [ ] `internal/component/plugin/declarations.go` - `QueryDeclaration` starts one plugin's run string in query mode under a budget, in its own process group, and answers the declaration read from its output, whether one was read, the decoder's refusal and how the run ended.

Searches made on 2026-11-30, as evidence of the plugins and their names:
`registry.Registration{` under the directories of `## Subsystems changed`
finds one registration in each, with the names of the table under AC-11, and
`sdk.Registration{` finds one Stage 1 declaration in each of the same
directories.

**What exists today:** no `plugin { mandatory }` section, no essential-service
declaration and no code `doctor-plugin-essential-not-mandatory`. Nothing tells
an operator that a config line lets the router start without a service.

**Behavior to preserve:**
- Every other check of `internal/component/plugin/doctor` and its order.
- A commit that writes `no` for an essential plugin is accepted (requirement 11).
- A `no` for a plugin that declares no essential service raises nothing.

**Behavior to change:**
- Each plugin of an essential service declares that service.
- `ze doctor` gains one config-phase check and one code.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The essential-service declaration | `registry.Registration` and `rpc.DeclareRegistrationInput`, the two fields child 4 adds (`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md`) | After child 4: carried, compared by `./le plugin declarations check`, set by no plugin | Extends: each plugin of an essential service sets it, in both declarations |
| The value of a plugin | The one resolver child 1 adds to the plugin server (its Data Flow step 3): the written entry, else the declared default, else `yes` | After child 1: decides a start failure | Extends: the check asks the same function, so the warning and the boot never disagree about a value |
| Config-phase checks of the plugin infrastructure | `diagnostic.RegisterDoctorCheck` in `internal/component/plugin/doctor` (`register_reload_dataplane.go`), `checkDataPlaneWriter` | A `post-config` check reads the parsed tree and a registration field, on both routes | Extends: the new check is one more of these, registered the same way, beside its own code |
| A plugin's own config-phase check | `registry.DoctorCheckDef` (door `bgp-plugins.md`, "A doctor check takes one route") | A plugin declares a check over the tree | Does not apply: twenty plugins would each carry a copy of one check and one message. The plugin declares the fact, and the owner of the `plugin` section checks it once |
| Code metadata of the package | `doctorDiagnosticCodes` (`register_doctor_codes.go`) | Title, description and examples of each code the package owns, shown by `ze show diagnostic <code>` | Extends: one entry for the new code |
| Lookup of a registration | `registry.Lookup`, `zeplugin.RegistryNames` | Answers the registration a name or an endpoint resolves to | Extends: the check reads the declared service through them |
| Query mode | `plugin.QueryDeclaration` (`internal/component/plugin/declarations.go`), `ai/doors/plugin-infra.md` "Query Mode" | Starts a declared external program in declare mode and reads its Stage 1 line, with no daemon | Extends: the source of an external endpoint's declared default and service on both routes |
| Runtime stop record | `doctor-plugin-stopped` (child 1, AC-4) | Reports a `no` plugin that was left out | Does not apply: that row exists only after the failure. This warning exists before it, from the config alone |
| Commit-time refusal | The validator of `plugin > mandatory` (child 1, AC-2) | Refuses an unknown name or value | Does not apply: requirement 11 accepts `no` for an essential plugin; the answer is a warning |

## Design documents

The rows marked "untouched" stand against a decision this design neither
reads nor changes: the page is derived because a directory of
`## Subsystems changed` holds a file that names it. A `silent` row stands for
a derived page with no decision row; its Section is the page's first section
and its reason was written from what the design changes under the deriving
directory, without a read of the page, so the judge reads each one.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin states its essential service in its own registration; the check reads the declarations and names no plugin |
| `ai/doors/plugin-infra.md` | Boundaries | `internal/component/plugin/doctor` | "A compiled-in and an external plugin differ only in how they reach the" | agrees | An external program declares the service at Stage 1 and the check reads it through query mode; the warning is the same for both |
| `ai/doors/bgp-plugins.md` | Boundaries | the `filter_*` directories and `internal/component/bgp/plugins/rib` | "A doctor check takes one route, never both." | agrees | One config-phase check, owned by the plugin infrastructure; no plugin declares a runtime twin |
| `ai/doors/bgp-engine.md` | Boundaries | `internal/component/bgp/plugin` | "Never name a plugin package from the reactor." | agrees | BGP's registration gains one declaration; the reactor is untouched |
| `ai/doors/forwarding.md` | Boundaries | `internal/component/iface`, `internal/component/firewall`, `internal/component/sysrib`, `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp` | "Never add a list of FIB plugin names anywhere." | agrees | Each FIB writer declares the service itself; nothing lists them |
| `ai/doors/routing-protocols.md` | Where it sits | `internal/plugins/ospf`, `internal/plugins/isis` | "Each protocol is an edge plugin that owns its whole engine" | agrees | Each IGP's own registration carries its declaration |
| `ai/doors/system-plugins.md` | Boundaries | `internal/plugins/static` | "A plugin owns its whole surface." | agrees | The static plugin's declaration lives in its folder |
| `docs/architecture/doctor-and-health-checks.md` | The phase decides what a check may read | `internal/component/plugin/doctor`; this spec changes the page | "A config phase runs in whichever process answers" | agrees | The check is `post-config` and reads the tree and declarations, which read the same from both routes; "Plugin lifecycle checks" gains its description |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived page | "starts each declared external program in query mode" | agrees | The check learns an external program's declared default and service the same way, and never starts its run loop |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived page | "Every engine operation names the message it carries" | agrees | untouched: no engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "never drops events on queue overflow" | agrees | untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | same page | "is dropped when it fails, and ze starts without it under" | agrees | This child changes nothing at boot: it adds a warning from the config. The departure from this row is child 1's |
| `docs/architecture/core-design.md` | Design decisions | derived page | "Ze always starts. The configuration of one service never makes" | agrees | The check stops and refuses nothing; it is a `ze doctor` finding with its fix, as the row asks of a problem |
| `docs/architecture/core-design.md` | Design decisions | same page | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "is published through one queryable implied-filter seam" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "The VPP firewall verifier, not a YANG annotation" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Every data-plane selector names the plane it programs" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "Egress export chains configure next-hop rewriting through one underlying" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "are BGP engine steps compiled into" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "use standard last-write-wins folding" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | untouched |
| `docs/architecture/core-design.md` | Design decisions | same page | "applies only to forwarded routes" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | derived page | "One display shows every registered default beside what the operator wrote" | agrees | untouched: the display of the section is child 2's |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "it keeps the line intact and places an inline" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "Everything on the bus is a participant named by its configuration path" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "replaces the destinations its messages have by registration" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "limits who may address a participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "absent means everything declared, empty means nothing" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "compile into one filter per participant" | agrees | untouched |
| `docs/architecture/api/architecture.md` | Design decisions | same page | "The bus does not arbitrate between participants" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived page | "The pipe wins" | agrees | untouched: no command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A command may override any generic pipe operation" | agrees | untouched |
| `docs/architecture/api/commands.md` | Design decisions | same page | "A pipe operation works on the answer of the command before it" | agrees | untouched |
| `docs/architecture/route-selection.md` | Design decisions | derived page | "It loads the connected routes source itself, as a dependency its own registration declares" | agrees | untouched: whether `connected` declares an essential service is choice C-6 |
| `docs/architecture/fleet-config.md` | Design decisions | derived page | "installs it on the running listener at that reload" | agrees | untouched |
| `docs/architecture/fleet-config.md` | Design decisions | same page | "An authorized operator can commit the first or a later version" | agrees | untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived page | "For a declared device that has never connected" | agrees | untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "claims every discovered device by default" | agrees | untouched |
| `docs/features/interfaces.md` | Design decisions | same page | "takes only an explicit answer" | agrees | untouched |
| `docs/architecture/testing/interop.md` | Design decisions | derived page | "checks only the kernel capabilities it actually requires" | agrees | untouched |
| `docs/architecture/update-building.md` | Design decisions | derived page | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | untouched |
| `docs/guide/graceful-restart.md` | Design decisions | derived page | "use symmetric `short-lived` and `long-lived` containers" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP is post-release" | agrees | `fib-vpp` declares what it is, a FIB writer; no first-release page presents VPP as supported because of it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze refuses to run VPP unmanaged" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze knows how to manage and restart an external VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "After a failure, when the VPP process is alive" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "When VPP could have crashed or stopped forwarding" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "One timer: the alive test and the loss declaration use the same time" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "As soon as a loss is declared" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "has exactly two forms" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Blackholing during the restart is accepted" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "systemd configuration: Ze cannot be sure" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Two limits." | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Form (1) adopts on the presence of data" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "A recovery deadline and a crash-loop limit" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "After a withdrawal Ze keeps retrying recovery" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "The VPP loss itself triggers no withdrawal" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "is reported, never refused or killed" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze's own VPP build is always installed with Ze" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Ze starts only its own VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Every Ze patch is ported to VPP version 26" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "Every appliance image carries Ze's VPP" | agrees | untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | same page | "nFPM stays the tool that assembles the package" | agrees | untouched |
| `docs/guide/plugins.md` | When a Plugin Fails | derived page; this spec changes the page | "Run `ze show warnings` to read the original cause and exit outcome." | agrees | The section tells the operator how to read what is wrong with a plugin; it gains the essential-service warning beside the `no` example child 1 writes there |
| `docs/plugin-development/protocol.md` | Wire Format | `internal/component/sysrib` | - | silent | Untouched here: the description of the Stage 1 field is child 4's |
| `docs/guide/configuration.md` | Syntax Rules | `internal/component/iface` | - | silent | Untouched here: the syntax of the `plugin` section is child 1's |
| `docs/features/ai-first.md` | Shared Registrations | `internal/component/plugin/doctor` | - | silent | Untouched: the package gains one more `post-config` check, registered as its siblings are |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/plugin/doctor` | - | silent | Untouched: the package gains one more `post-config` check; the static plugin gains one declared value |
| `ai/rules/plugins.md` | Directives | `internal/plugins/static` | "A text a plugin declares that reaches an operator MUST be bounded, and MUST be refused when it carries a control character its shape does not allow." | agrees | The warning prints the essential-service word a plugin declares, so that word is a declared text an operator sees. Child 4's AC-22 bounds it and refuses any other at Stage 1 (`rpc.DecodeDeclaration`, before the declaration is stored) and at `registry.Register`: lower-case letters, digits and hyphens, starting with a letter, at most 32 characters, so no control character can reach the message. This child prints the word only inside a fixed sentence (A-2) and adds no second declared text. The directive's other points (YANG for every RPC, a pure declaration, a runtime check answered by the plugin) are kept: no RPC is added, the declaration stays a value, and the check is a config-phase check of the infrastructure |
| `docs/architecture/api/birdwatcher-compat.md` | Status of this document | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/ipc_protocol.md` | Overview | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/json-format.md` | Overview | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/text-format.md` | Current Format | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/api/wire-format.md` | Transport | `internal/component/bgp/plugins/rib/yang` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/behavior/fsm-established.md` | TL;DR | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | `internal/component/bgp/plugin` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/egress-attribute-rules.md` | The two rules | `internal/component/bgp/plugins/filter_modify` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `internal/component/bgp/plugins/filter_irr` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/filter-path-asn.md` | The config | `internal/component/bgp/plugins/filter_path_asn` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/replay-cursor.md` | The decisions | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/buffer-architecture.md` | Implementation Progress | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/cli/root-namespace-grammar.md` | The command shape, and what each feeder checks | `internal/plugins/ospf/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/command-ownership.md` | The Folder Test | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/apply-ordering.md` | The requirement | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` | Why stage 2 exists | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ddos/ddos-detect-enhancements.md` | The bandwidth trigger is a second baseline instance | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/decisions/001-pull-model-metrics.md` | The Question | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/diagnostics/active-probes.md` | No shelling out | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/diagnostics/production-diagnostics.md` | CLI first, MCP for free | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/edge-cases/extended-message.md` | TL;DR | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Where the SID comes from | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | `internal/plugins/fib/vpp` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/firewall/firewall-domain-group.md` | Why a plugin | `internal/component/firewall/plugins/domain` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/firewall/firewall-irr.md` | Decisions | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | What VPP programs, everything else rejected at commit | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1: the backend loads on demand | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/flowexport/flow-export-0-umbrella.md` | Single collection, many consumers | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/management.md` | Two layers, not one flat list | `internal/component/iface/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/netlink-monitor.md` | Decisions | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/offload.md` | Absence means "keep the OS default" | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/iface/vlan-qos-map.md` | Decision: two maps, because the kernel has two | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Redistribution source identity | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/irr-owner.md` | What is in place, and what is not | `internal/component/firewall/plugins/irr` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-10-auth.md` | Decision: the crypto backend is runtime-free | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-11-redistribution.md` | Decision: one `isis` identity, not per-level identities | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-12-ipv6.md` | Decision: one SPF tree, a second leaf and install pass | `internal/plugins/isis/circuit` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-13-cli-diag-interop.md` | Decision: show and clear are dispatcher proxies | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-1-types.md` | Decision: fixed arrays for the identifiers | `internal/plugins/isis/packet` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-3-l2-transport.md` | Decision: the transport is a pure byte pipe | `internal/plugins/isis/transport` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: registration, never a switch | `internal/plugins/isis/circuit` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-5-adjacency.md` | Decision: the state machine is pure | `internal/plugins/isis/adjacency` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-6-lsdb.md` | Decision: store raw bytes, parse TLVs lazily | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-7-flooding.md` | Decision: the Flooder holds no storage and no imports | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-8-dis-broadcast.md` | Decision: election is pure | `internal/plugins/isis/circuit` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/isis/isis-9-spf-rib.md` | Decision: install is Loc-RIB insertion, not a redistribute event | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | RFC obligations carried by this code | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/linux-limitations.md` | What belongs here | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/meta/filter-community.md` | Keys Set | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/meta/role.md` | Keys Set | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/mpls/mpls-kernel.md` | Decision: reuse the IP-route plumbing for the push | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/mrt.md` | Packages | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/bfd-client.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-11-stub-nssa.md` | Decisions | `internal/plugins/ospf/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-12-auth.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-13-cli-diag-interop.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-1-types.md` | Decisions | `internal/plugins/ospf/types` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-2-wire.md` | Decisions | `internal/plugins/ospf/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | `internal/plugins/ospf/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-4-component-config.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-5-interface-ism.md` | Decisions | `internal/plugins/ospf/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-6-neighbor-nsm.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-7-lsdb-flooding.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-8-spf-rib.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-9-inter-area-abr.md` | Decisions | `internal/plugins/ospf/spf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-af-unify.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-12-multi-instance.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-14-debug-introspection.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-15-multi-af.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-1-opaque-framework.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-2-traffic-engineering.md` | Decisions | `internal/plugins/ospf/packet` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-3-router-information.md` | Decisions | `internal/plugins/ospf/lsdb` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-4-extended-link-prefix.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Decisions | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-7-virtual-links.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospf-ext-9-graceful-restart.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-1-types.md` | Decisions | `internal/plugins/ospf/v3/types` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-2-wire.md` | Decisions | `internal/plugins/ospf/v3/packet` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-5-nssa-redist.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/ospfv3-6-interop-coverage.md` | Decisions | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/ospf/README.md` | Base engine | `internal/plugins/ospf/lsdb` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/overview.md` | 1. What is Ze? | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/perf-round-3.md` | 1. Lock-Free EBGP Variant Cache Hits (deleted 2026-08-17) | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/plugin/plugin-relationships.md` | 1. System Plugins | `internal/component/iface`; this spec changes the page | "These are top-level plugins that own config roots and manage OS or routing resources." | agrees | The section lists each system plugin's registration fields in a Field and Value table, and this child adds a field to four of them: `bgp`, `interface`, `rib` and `fib-kernel` each gain an `Essential service` row with the declared word (`bgp`, `interfaces`, `rib`, `fib`), planned under AC-19. Its other tables (`fib-p4`, `fib-dummy`, `iface-dhcp`, `iface-netlink`) gain nothing: those plugins declare no service unless C-6 adds them, and then their row is added in the same phase. Section 2's tables of BGP sub-plugins carry no registration field table, so they gain nothing |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/policyroute/policy-routing.md` | Decisions | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/pool-architecture.md` | TL;DR (Read This First) | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/provisioning/dhcp-server.md` | Decisions | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rib/forward-handle.md` | The decisions | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rib-transition.md` | Executive Summary | `internal/component/sysrib/yang` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rsvpte/mpls-rsvp-te-fast-reroute.md` | Decision: bypass paths are configured, not computed | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/rsvpte/mpls-rsvp-te.md` | Decision: every node refreshes, not only the ingress | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/system-architecture.md` | System RIB process boundary | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/traffic/cos-dynamic.md` | Decisions | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/traffic/cos-plugin.md` | Decisions | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | Decisions | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Why the codec was written from the RFC tables alone | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` | The problem | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/attributes.md` | TL;DR (Read This First) | `internal/component/bgp/plugins/filter_community` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/isis.md` | Layering | `internal/plugins/isis/cli` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri-evpn.md` | Common Header | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri-flowspec.md` | Wire Format Overview | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/nlri.md` | TL;DR (Read This First) | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/ospf.md` | IPv4 transport | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/architecture/wire/ospfv3.md` | IPv6 transport | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/features/dns-resolver.md` | Configuration | `internal/component/iface` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/bfd.md` | When to use it | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/command-catalogue.md` | How to read this | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/command-reference.md` | Conventions | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/firewall.md` | Backend | `internal/component/firewall` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/isis.md` | Routing capabilities | `internal/plugins/isis` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/monitoring.md` | Live Peer Dashboard | `internal/component/bgp/plugins/rib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/mpls.md` | Enabling MPLS | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/ospf.md` | Interface network types | `internal/plugins/fib/kernel` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/pppoe.md` | Architecture | `internal/component/iface/cmd` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/redistribution.md` | Route Filters | `internal/plugins/ospf` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/route-policy.md` | The shared `policy` root | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/guide/bgp-policy.md` | Policy model | `internal/component/policy` | - | silent | Every section read (Policy model through Related guides): the page describes the `policy` root and the BGP chains that name its instances, filter outcomes, the shipped filter types, communities, redistribution and how to verify a policy. It says nothing of a plugin's `mandatory` value or of what happens when the `policy` plugin fails at start, and its `ze doctor` findings (`doctor-bgp-atomic-aggregate-policy`, `doctor-bgp-learned-export-no-policy`) are other checks this child leaves unchanged. Only the `policy` registration gains a declared word, which no sentence of the page describes |
| `docs/guide/static-routes.md` | Configuration | `internal/plugins/static` | - | silent | Untouched: only a registration's declared value changes under this directory |
| `docs/plugin-development/metrics.md` | Implementation Pattern | `internal/component/sysrib` | - | silent | Untouched: only a registration's declared value changes under this directory |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor` with no daemon, and `ze show doctor` or `ze doctor` answered by the daemon.
- The config's `plugin { mandatory { <name> yes|no; } }` entries and its written endpoints.
- Each plugin's declaration of its essential service.

### Transformation Path
1. The doctor runner reaches the `post-config` phase with the parsed tree and calls the check.
2. The check collects every plugin whose value can be `no`: every compiled-in registration (a registration may declare the default `no` with nothing written, child 4 AC-20), and every external endpoint the config writes (its Stage 1 declaration may state `no` with nothing written, child 1 AC-9). Every name the section writes is one of these, because child 1's validator refuses any other name (its AC-2). The check holds no second list: the registry and the config's endpoints are the population.
3. For each, it asks child 1's one resolver for the value, the same function the boot and the reload ask: the written entry, else the default the registration or the Stage 1 declaration states, else `yes`. The check reads the section's text nowhere else. A value of `yes` ends the judgement of that plugin.
4. For a value of `no`, it reads the declared essential service: from the compiled registration the name resolves to, or, for an external program, from its Stage 1 declaration read in query mode.
5. A plugin that declares a service yields one warning row. A plugin that declares none yields nothing. An external endpoint written `no` whose program cannot be asked yields one warning row that says it could not be asked (AC-18). An external endpoint with nothing written whose program cannot be asked resolves to `yes` (child 1 AC-8, a plugin that failed before it declared anything), so this check yields nothing for it and never calls it set to `no`; its unreachable program is the finding of the existing `plugin-binaries` check (`doctor-plugin-missing`, `internal/component/plugin/doctor/register.go`) when the program is missing; a program that is present and does not answer fails at start, where its value `yes` stops ze (child 1 AC-8 and AC-3), which no `no` line hides.
6. The runner prints the rows with the others; a warning keeps the box ready.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin ↔ plugin infrastructure | The essential-service field of the registration | No |
| External plugin ↔ doctor | The same field of the Stage 1 declaration, read in query mode | No |
| Config ↔ doctor | The parsed tree in the check context | No |

### Changed-Wire Census

**Search evidence:** child 1's census (its "Changed-Wire Census") lists every writer and reader of the Stage 1 declaration and of the config section, from searches of `internal/`, `cmd/`, `pkg/`, `test/` and `docs/` for `declare-registration`, `failure-policy` and `DeclareRegistrationInput`; on 2026-11-30 a search for `sdk.Registration{` under the directories of `## Subsystems changed` found the writers this child changes, and a search of `internal/` for `QueryDeclaration` the query-mode reader. Positive control: the search finds the known writer in `internal/plugins/static`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 declaration (JSON) | writer | The `sdk.Registration` of each plugin of the AC-11 table, run external | one `sdk.Registration{` in each directory | Change: each states in `essential-service` the same service as its `registry.Registration` |
| Stage 1 declaration (JSON) | writer | Every other plugin of the tree, the Python plugin of `test/plugin/filter-wire-python-plugin.ci`, third-party plugins | child 1's census | Preserve: the field is optional and absent reads as not essential |
| Stage 1 declaration (JSON) | reader | The daemon's Stage 1 readers, `registrationFromRPC` and `readEarlyDeclaration` | child 1's census | Preserve: child 1 carries the field into the registration |
| Stage 1 declaration (JSON) | reader | Query mode, `plugin.QueryDeclaration` | `internal/component/plugin/declarations.go` | Preserve the reader; the new doctor check is one more caller of it |
| Config file | writer | The operator, the editor's `set`, the configs in the repository | child 1's census: no config in the repository holds a `plugin` section | Preserve: this child writes and converts nothing |
| Config file | reader | The new check, through child 1's resolver of a plugin's value | child 1's Data Flow step 3 | Preserve: no new reader of the section's text |

### Integration Points
- `diagnostic.RegisterDoctorCheck` - the check's registration.
- Child 1's resolver of a plugin's value - the one place the value is asked.
- `registry.Lookup` and `plugin.QueryDeclaration` - the declared service.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value comes from the resolver the boot uses |
| No unintended coupling (components stay isolated) | Yes | The doctor package already imports the registry, the plugin package and the server; no plugin is imported |
| No duplicated functionality (extends existing, does not recreate) | Yes | One more `post-config` check in the package that owns the section |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path is touched |
| Registration over hardcoding, outbound | Yes | Each plugin declares its service in its own registration |
| Registration over hardcoding, inbound | Yes | Asked of the check: a plugin arrives and nobody edits the check. It warns when that plugin declares a service and stays silent when it declares none. The service's name in the message is the declared word, so no table of services exists |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Child 4 lands the two fields and the comparison of the two declarations, and child 1 one exported resolver of a plugin's value | Child 4's Subsystems; child 1's Data Flow step 3 | This child cannot start; a missing field is asked of child 4 and the resolver's export of child 1, never copied here | The closures of children 4 and 1 | unvalidated |
| A-2 | The message prints the declared essential-service word inside a fixed sentence, and no second declared text exists | Decided here, by the simplest correct form (Key Design Decisions, "The declared word is printed inside a fixed sentence"): child 4's AC-22 bounds the word (lower-case letters, digits and hyphens, starting with a letter, at most 32 characters) and refuses any other at Stage 1, so it is safe to print; the fixed sentence says the consequence ("the router runs without that service") for every service alike, so a second text would add one more operator-visible declared text to bound and check (`ai/rules/plugins.md`, Directives) and one more Stage 1 field, and say nothing the sentence does not | A service word reads poorly in the sentence: the word is the plugin's own, corrected in its registration, never by a second field | The unit test of AC-10 asserts the sentence with the word of two plugins; the judge reads before and after example 1 | confirmed |
| A-3 | `plugin.QueryDeclaration` can be called from a `post-config` check in the daemon as well as offline | It is exported and takes the run string the daemon itself starts; a declaration is a pure value | On the daemon route the check reads the declaration the daemon holds instead, which adds a reader in `internal/component/plugin/server` | A unit test of the check with an external endpoint, written first | unvalidated |
| A-4 | Every plugin of the AC-11 table has its Stage 1 declaration in the directory of its registration | The search of 2026-11-30 | One more Subsystems row | The search, repeated at implementation | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A new `filter_*` plugin is added and declares nothing, so `no` for it warns nobody | A filter plugin in the tree with no essential service | `ai/patterns/plugin.md` and `ai/doors/bgp-plugins.md` state the declaration; the per-package test of AC-11 is the model the new plugin copies. No central test lists the filters, by the ruling |
| R-2 | A plugin's two declarations disagree, so the warning differs between a compiled-in and an external run | `./le plugin declarations check` red | Child 4's comparison refuses it; AC-11 asserts both in each package |
| R-3 | An external program cannot be asked (missing binary), and its `no` is read as "not essential" | A silent doctor on a config naming a missing program | AC-18: for an endpoint written `no` the check says it could not ask, under the same code; it never answers "not essential" for a plugin it did not read. An endpoint with nothing written resolves to `yes` (child 1 AC-8), so no warning depends on its declaration and the check never calls it set to `no` |
| R-7 | The check judges only the names the section writes and misses a compiled-in plugin whose registration declares the default `no` with nothing written (child 4 AC-20 allows it) | A registration declaring `no` and a service, and no row | Data Flow step 2: the population is every registration and every written endpoint, and `TestEssentialCompiledInDeclaredNoWarns` sets such a registration in a registry snapshot |
| R-4 | The check and the boot resolve a value differently | A warning for a plugin the boot treats as `yes` | One resolver (A-1) |
| R-5 | Query mode from the daemon on every `show doctor` costs one process start per external endpoint not written `yes` | A slow `show doctor` | Only those endpoints are asked, each under the query budget; A-3's fallback reads the held declaration |
| R-6 | The warning is raised for a service a build compiled out | A warning naming a plugin the build lacks | Child 1 refuses the entry at commit (its R-4), so the check never sees it; on a hand-edited file the dropped section leaves nothing to warn about |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A missing warning, or a warning for a plugin that is not essential. Neither changes what ze does at boot |
| How is it reverted? | A revert of the implementation commits; nothing is stored |
| Who else touches this path? | The registrations of the plugins of the AC-11 table (one field each) and the doctor package of the plugin infrastructure |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `plugin { mandatory { firewall no; } }` committed, then `ze doctor` with no daemon | → | the essential-service check on the local route | `test/plugin/mandatory-essential-no-doctor.ci` |
| The same config running, then `ze show doctor` | → | the same check on the daemon route | `test/plugin/mandatory-essential-no-doctor.ci` |

## Acceptance Criteria

The ids AC-10 and AC-11 are those of the design of commit 7114ff7df0, kept so
a citation of one still finds it. AC-18 and AC-19 are new in this child.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-10 | The value of a plugin that declares an essential service is `no`, as child 1's one resolver answers it: a written `no` entry; the declared default `no` of a compiled-in registration with nothing written (child 4 AC-20); or the declared default `no` of an external program with nothing written (child 1 AC-9) | `ze doctor` with no daemon, and `ze doctor` and `ze show doctor` answered by the daemon, each report one warning per such plugin under `doctor-plugin-essential-not-mandatory`: the plugin, the service it declares, that ze starts without it when it fails at start so the router may run without that service, and as the fix, alone on its line, the command that restores it, `set plugin mandatory <name> yes`, with the name filled in (the set form child 2's AC-27 prints, which loads when pasted into the editor and committed). `ze doctor` exits 0. Once the value is `yes` the row is gone | A `no` for a plugin that declares no essential service (RPKI, BMP) raises no warning: the ruling warns for the named services only. A plugin whose value is `yes` raises none whatever it declares |
| AC-11 | Each plugin of the table below | Its `registry.Registration`, and its `sdk.Registration` when run external, declare the essential service of the table. A test in the plugin's own package asserts both | A plugin outside the table declares none. Choice C-6 decides whether the borderline plugins join the table |
| AC-18 | An external endpoint written `no` whose program cannot be asked for its declaration (missing, not executable, no declaration within the query budget, a declaration the decoder refuses) | One warning under the same code says that ze could not ask the program of that plugin whether it provides an essential service, with the reason the query gave (`QueryDeclaration`'s exit and cause, or the decoder's refusal), that it is set to `no` so if it does provide one the router may run without it when it fails at start, and as the fix, alone on its line, `ze show plugin conformance run "<run string>"` with the endpoint's run string, which names what the program does wrong in declare mode | An endpoint written `yes` is never asked: its value is known and no warning depends on its declaration. An endpoint with nothing written whose program cannot be asked resolves to `yes` (child 1 AC-8), so this check gives it no row and never says it is set to `no`: a missing program is already `doctor-plugin-missing`, and a program present that does not answer stops ze at start under its value `yes` |
| AC-19 | The pages that describe the checks and the declaration | `docs/architecture/doctor-and-health-checks.md` ("Plugin lifecycle checks") describes the check and its code; `docs/guide/plugins.md` shows the warning beside the `no` example; `ai/patterns/plugin.md` says a plugin of an essential service declares it; `docs/architecture/plugin/plugin-relationships.md`, "1. System Plugins", gains an `Essential service` row in the field tables of `bgp`, `interface`, `rib` and `fib-kernel`, and of any plugin C-6 adds that has a table there | The Stage 1 field's own description in `docs/plugin-development/protocol.md` is child 4's (its AC-24) |

**The plugins of AC-11** (the registration names and directories found on 2026-11-30):

| Service of the ruling | Declared word | Plugin (registration name) | Directory |
|-----------------------|---------------|----------------------------|-----------|
| The interfaces | `interfaces` | `interface` | `internal/component/iface` |
| The firewall | `firewall` | `firewall` | `internal/component/firewall` |
| The FIB | `fib` | `fib-kernel` | `internal/plugins/fib/kernel` |
| The FIB | `fib` | `fib-vpp` | `internal/plugins/fib/vpp` |
| The RIB | `rib` | `rib` | `internal/component/sysrib` |
| The RIB | `rib` | `bgp-rib` | `internal/component/bgp/plugins/rib` |
| The IGPs | `igp` | `ospf` | `internal/plugins/ospf` |
| The IGPs | `igp` | `isis` | `internal/plugins/isis` |
| BGP | `bgp` | `bgp` | `internal/component/bgp/plugin` |
| Static routes | `static-routes` | `static` | `internal/plugins/static` |
| The BGP filters | `bgp-filter` | `bgp-filter-aspath` | `internal/component/bgp/plugins/filter_aspath` |
| The BGP filters | `bgp-filter` | `bgp-filter-aspath-length` | `internal/component/bgp/plugins/filter_aspath_length` |
| The BGP filters | `bgp-filter` | `bgp-filter-community` | `internal/component/bgp/plugins/filter_community` |
| The BGP filters | `bgp-filter` | `bgp-filter-community-match` | `internal/component/bgp/plugins/filter_community_match` |
| The BGP filters | `bgp-filter` | `bgp-filter-family` | `internal/component/bgp/plugins/filter_family` |
| The BGP filters | `bgp-filter` | `bgp-filter-irr` | `internal/component/bgp/plugins/filter_irr` |
| The BGP filters | `bgp-filter` | `bgp-filter-modify` | `internal/component/bgp/plugins/filter_modify` |
| The BGP filters | `bgp-filter` | `bgp-filter-path-asn` | `internal/component/bgp/plugins/filter_path_asn` |
| The BGP filters | `bgp-filter` | `bgp-filter-prefix` | `internal/component/bgp/plugins/filter_prefix` |
| The BGP filters | `bgp-filter` | `bgp-filter-remove-private-as` | `internal/component/bgp/plugins/filter_remove_private_as` |
| The BGP filters, run on Loc-RIB import chains | `route-filter` | `policy` | `internal/component/policy` |

`fib-vpp` declares the service like the kernel writer: the declaration states
what the plugin is, and it presents VPP as nothing (VPP stays unsupported in
the first release).

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 4 | Sets the firewall optional and asks doctor, before and after starting ze | written entry → resolver → declared service → warning row, on the local and the daemon route | `mandatory-essential-no-doctor.ci` |

Story 4 keeps its number from the parent design.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEssentialNoWarnsPerPlugin` | AC-10: two essential plugins written `no` give two rows, each with its plugin, its service inside the fixed sentence, and the fix line `set plugin mandatory <name> yes` | |
| `TestNonEssentialNoDoesNotWarn` | AC-10: a `no` for a plugin that declares no service gives no row | |
| `TestEssentialYesDoesNotWarn` | AC-10: an essential plugin written `yes`, and one with nothing written whose default is `yes`, give no row | |
| `TestEssentialCompiledInDeclaredNoWarns` | AC-10: a compiled-in registration (in a `registry.Snapshot` restored in `t.Cleanup`) that declares the default `no` and a service warns with nothing written | |
| `TestEssentialExternalDeclaredNoWarns` | AC-10: an external program that declares `no` and a service warns with nothing written | |
| `TestEssentialExternalUnaskedSaysSo` | AC-18: an endpoint written `no` whose program is missing gives the could-not-ask row, with the query's reason and the conformance command as its fix | |
| `TestEssentialExternalUnaskedUnwrittenNoRow` | AC-18 survivor: an endpoint with nothing written whose program is missing gives no row of this check, and no row says it is set to `no` | |
| `TestEssentialCheckWithoutTreeSaysSo` | The check given no parsed tree answers that it did not check, as its siblings do | |
| One `TestRegistrationDeclaresEssentialService` in each directory of the AC-11 table | AC-11: the registration and the Stage 1 declaration both state the table's word | |
| The package's code-metadata test (`doctor_codes_test.go`), which reads the registered codes | The new code has its metadata | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N-A: the feature takes no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mandatory-essential-no-doctor` | `test/plugin/` | `firewall no;` and `bgp-rpki no;` commit; `ze doctor` with no daemon warns for the firewall alone and exits 0; with ze running `ze show doctor` gives the same row; after `firewall yes;` is committed the row is gone | |

## Subsystems changed
- `internal/component/plugin/doctor` - the config-phase check, its registration, the code `doctor-plugin-essential-not-mandatory` and its metadata.
- `internal/component/iface` - the `interface` plugin declares `interfaces`.
- `internal/component/firewall` - the `firewall` plugin declares `firewall`.
- `internal/component/sysrib` - the `rib` plugin declares `rib`.
- `internal/plugins/fib/kernel` - `fib-kernel` declares `fib`.
- `internal/plugins/fib/vpp` - `fib-vpp` declares `fib`.
- `internal/plugins/ospf` - `ospf` declares `igp`.
- `internal/plugins/isis` - `isis` declares `igp`.
- `internal/plugins/static` - `static` declares `static-routes`.
- `internal/component/bgp/plugin` - `bgp` declares `bgp`.
- `internal/component/bgp/plugins/rib` - `bgp-rib` declares `rib`.
- `internal/component/bgp/plugins/filter_aspath` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_aspath_length` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_community` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_community_match` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_family` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_irr` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_modify` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_path_asn` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_prefix` - declares `bgp-filter`.
- `internal/component/bgp/plugins/filter_remove_private_as` - declares `bgp-filter`.
- `internal/component/policy` - `policy` declares `route-filter`.

The registration type itself (the registry package and the public `rpc`
package) is child 4's and is not changed here. Under choice C-6, option (c)
adds the directories of `firewall-domain`, `firewall-irr` and `iface-dhcp`,
and option (b) those and the directories of every other plugin of its table.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | The section is child 1's |
| YANG validation constraints | No | Child 1's |
| YANG custom validators | No | Child 1's; `no` for an essential plugin is accepted |
| CLI commands/flags | No | No command is added; `ze doctor` and `ze show doctor` gain a row |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | No | Child 1's |
| Functional test for new RPC/API | Yes | `test/plugin/mandatory-essential-no-doctor.ci` |
| Pipe completeness | N-A | No command output is added |
| Env var registration | No | None is added |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | Yes | An essential plugin whose value is `no`, and an external endpoint written `no` whose program cannot be asked: `doctor-plugin-essential-not-mandatory`, `post-config` phase, warning, in the doctor package of the plugin infrastructure |
| Prometheus counters/metrics | No | A config fact, not an event |
| BGP family surface | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope changed? | Yes | The plugin-infrastructure feature page under `features/`, with child 1 |
| 2 | Config syntax changed? | No | Child 1's |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`: the warning beside the `no` example |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md` |
| 7 | Wire format changed? | No | The Stage 1 field is child 4's |
| 8 | Plugin SDK/protocol changed? | No | Child 4's; `ai/patterns/plugin.md` gains the declaration a plugin of an essential service owes |
| 9 | RFC behavior implemented? | No | none |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md`, "Plugin lifecycle checks"; `docs/architecture/plugin/plugin-relationships.md`, "1. System Plugins": an `Essential service` row in the field tables of `bgp`, `interface`, `rib` and `fib-kernel` (AC-19) |
| 13 | Route metadata keys? | No | none |
| 14 | Prometheus counters? | No | none |
| 15 | Registered plugin, command, capability or inventory changed? | Yes | The doctor code inventory: one code added |
| 16 | Changed source files referenced by doc source anchors? | Yes | Derived at implementation by `./le spec citation anchors` |
| 17 | Existing docs show examples for this area? | Yes | `ai/doors/bgp-plugins.md`: a new filter plugin declares the service (R-1) |

## Design presentation

### What changes

Each plugin of an essential service says so in its own registration: the
interface plugin, the firewall, the two FIB writers, the system RIB and BGP's
RIB, OSPF, IS-IS, BGP, static routes, the ten BGP filter plugins and the
`policy` plugin that runs their Loc-RIB evaluators. `ze doctor` gains one
check. For every such plugin whose value under `plugin > mandatory` is `no`
(written, or the default a registration or an external program declares), it
prints one warning that names the plugin and the service, says the router may
come up without it, and gives the command that makes the plugin mandatory
again. The commit that writes `no` is
still accepted, `ze doctor` still exits 0, and the warning stays until the
value is `yes`. Nothing lists the essential plugins: the check reads what
each one declares.

### Before and after

1. **`firewall no;` is committed, then `ze doctor`** (no daemon, or answered by the daemon). Before: nothing. After, one row:
   `WARN  [doctor-plugin-essential-not-mandatory] plugin firewall is set to no under plugin > mandatory. It provides an essential service (firewall): if it fails at start, ze starts without it and the router runs without that service.`
   `      fix: set plugin mandatory firewall yes`
2. **`bgp-filter-prefix no;` and `bgp-rpki no;` are committed.** After: one row for `bgp-filter-prefix`, with `(bgp-filter)` as the service; none for `bgp-rpki`, which the ruling makes additional.
3. **`firewall yes;` is committed, or the line is removed.** After: the row is gone.
4. **A plugin declares an essential service and the default `no`, and the config writes nothing for it**, whether it is compiled in (child 4 AC-20) or an external program (child 1 AC-9). After: the same row, for that plugin's name, worded "its value under plugin > mandatory is no" in place of "is set to no".
5. **An external endpoint `myfilter` is written `no` and its program is not installed.** After: `WARN  [doctor-plugin-essential-not-mandatory] ze could not ask the program of plugin myfilter whether it provides an essential service: <the reason the query gives, the text `QueryDeclaration` answers for a run that never started>. It is set to no under plugin > mandatory, so if it provides one, the router runs without that service when it fails at start.`
   `      fix: ze show plugin conformance run "/usr/local/bin/myfilter"`
   With nothing written for `myfilter`, this check prints nothing: its value is `yes` (child 1 AC-8), and the missing program is the existing `doctor-plugin-missing` row.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Each essential plugin declares its own `registry.DoctorCheckDef` that warns about itself | Twenty copies of one check and one message, and an external program would need a check of its own. It builds beside the declaration child 4 adds instead of reading it |
| The check holds the list of essential plugins | The ruling forbids it ("no central list names them"), and a new filter plugin would need an edit to the check |
| Refuse the commit | Requirement 11: Thomas chose the warning |
| A second declared field with the consequence in words ("the router runs unfiltered") | One more field on the wire and one more declared text to bound for one sentence. The declared word in a fixed sentence says the same; A-2 records the decision |
| Judge only the names the section writes, plus external endpoints | Misses a compiled-in registration that declares the default `no` (child 4 AC-20); the population is every registration and every written endpoint, each asked of child 1's resolver |
| Derive "essential" from what the plugin already declares (`ProgramsFIB`, `FilterTypes`) | Covers the FIB and the filters only, and makes a second meaning of fields that decide other things |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-6 | Which borderline plugins declare an essential service, and so are warned about when set to `no`. The table below names each one and what the router loses when it is left out. Example: an operator's firewall drops traffic from an address set that `firewall-irr` fills from an IRR prefix list. He writes `firewall-irr no;` so a broken IRR cache never stops the boot. Months later the plugin fails at start: ze starts, the firewall plugin runs, the set is empty, and the rule that used it matches nothing. Under (a) `ze doctor` never warned him about that line; under (b) and (c) it warned from the day he wrote it | (a) none of them: the warning stays on the plugins the ruling names; (b) all of the table; (c) recommended: the three whose absence changes what the firewall admits or whether the box has an address, `firewall-domain`, `firewall-irr` and `iface-dhcp`. `firewall-irr` and `firewall-domain` are to the firewall what `filter_irr` is to BGP, which requirement 5 already makes essential; a router whose uplink address comes from DHCP is unreachable without `iface-dhcp` | |

**The borderline plugins of C-6:**

| Plugin | What it does | What the router loses when it is left out | (c) |
|--------|--------------|-------------------------------------------|-----|
| `firewall-domain` | Fills firewall address groups from DNS names | Rules that match those groups match nothing | essential (`firewall`) |
| `firewall-irr` | Fills firewall prefix lists from IRR data | Rules that match those lists match nothing | essential (`firewall`) |
| `iface-dhcp` | DHCP client of the interfaces | An interface configured by DHCP has no address | essential (`interfaces`) |
| `iface-ra` | Sends IPv6 Router Advertisements on a LAN | Hosts behind the router lose IPv6 autoconfiguration; the router itself is reachable | not essential |
| `flowspec-firewall` | Turns BGP FlowSpec routes into firewall rules | Mitigation rules learned from BGP are not installed; the configured firewall holds | not essential |
| `bgp-adj-rib-in` | Stores received routes for replay | Replay of received routes; BGP and best path run | not essential |
| `connected` | Offers connected prefixes for redistribution | Connected prefixes are not redistributed; forwarding is unchanged | not essential |
| `redistribute-orchestrator` | Passes route events between protocols | No redistribution between protocols; each protocol runs | not essential |
| `fib-dummy` | Holds routes in memory and programs no data plane, by the operator's choice | Nothing is forwarded with or without it | not essential |
| `fib-p4` | FIB writer for a P4 switch, with no data plane yet | Nothing a first-release router forwards with | not essential |
| `irr` | The IRR data owner behind `filter_irr` and `firewall-irr`: fetches, schedules and stores the IRR prefix lists they enforce (`internal/plugins/irr`). It is not itself a filter, so requirement 5 does not name it | Both consumers name it in `Dependencies` (`bgp-filter-irr` and `firewall-irr` registrations), so a failed `irr` takes a dependent whose value is `yes` down with it and refuses the boot (child 1 AC-5); the router comes up without IRR filtering only when the consumer is `no` too, which the consumer's own row already warns about | not essential |
| `kernel` | Redistributes externally installed kernel routes (DHCP, PPP, manual) into BGP | Those routes are not redistributed; forwarding is unchanged | not essential |
| `routing-table` | Named routing table registry: maps names to kernel table IDs | A config that names a routing table cannot resolve it; the main table is unaffected | not essential |
| `policy-routes` | Policy-based routing: nftables packet marking and `ip rule` table selection | Traffic the policy would steer follows the main table instead; the firewall itself holds | not essential |

The "loses" column is read from each plugin's registered description and
dependencies, not from a run with the plugin left out; the implementation
confirms a row before a plugin of option (c) declares its service.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the check is registered with its code and metadata and answers for one plugin whose registration a test sets essential.
   - Tests: `TestEssentialNoWarnsPerPlugin`, `TestNonEssentialNoDoesNotWarn`, `TestEssentialYesDoesNotWarn`, `TestEssentialCheckWithoutTreeSaysSo`
   - Verify: AC-10 for compiled-in plugins.
2. **Phase: External programs** -- the declared default and service read in query mode, and the row for a program that cannot be asked.
   - Tests: `TestEssentialExternalDeclaredNoWarns`, `TestEssentialExternalUnaskedSaysSo`
   - Verify: AC-10 for external programs, AC-18; A-3 settled.
3. **Phase: Declarations** -- each plugin of the AC-11 table states its service in both declarations, with its test; the plugins C-6 adds follow the same step.
   - Tests: the per-package `TestRegistrationDeclaresEssentialService`; `./le plugin declarations check`
   - Verify: AC-11.
4. **Phase: End to end and pages** -- the functional test, and each page of AC-19 in the phase that makes it wrong; this phase checks none is left.
   - Tests: `mandatory-essential-no-doctor`
   - Verify: AC-10 on both routes, AC-19.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| No central list | No file outside a plugin's own package names that plugin to make it essential, the check and its tests included |
| One resolver | The check asks child 1's function for the value and reads the section's text nowhere else |
| Both transports | A plugin run external declares the same service as compiled in |
| Refuse by default | A plugin the check could not read is reported as not read, never as not essential |
| The message | Problem, why, then the fix alone on its line, and the fix commits when pasted |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The check on both routes | `mandatory-essential-no-doctor`, run by the main thread |
| The declarations | The per-package tests and `./le plugin declarations check` |
| The code's metadata | `ze show diagnostic doctor-plugin-essential-not-mandatory` in the functional test |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Silent exposure | Any path on which an essential plugin set to `no` produces no row: an unread declaration, an alias endpoint, a tree that was not parsed |
| External declaration | An external program's declaration changes only its own row |
| Query mode | The check starts a program in declare mode only, never its run loop |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Child 4's fields or child 1's resolver are not as A-1 assumes | Back to that child; nothing is copied here |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The ruling's essential services no longer decide anything at boot (requirement 10). Their only remaining effect is this warning, so the declaration is information for the operator and never a guard.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One check in the package that owns the `plugin` section | A check per essential plugin | One message, one code, and an external program is covered with no code of its own |
| The check asks child 1's resolver for the value | Read the written entries only | A declared default of `no` must warn too (child 1 AC-9), and the boot and the warning must agree |
| The declared word is printed in the message | A table of services in the check | No central enumeration; a third-party plugin's service prints like ours |
| The declared word is printed inside a fixed sentence (A-2, decided here, not an owner question) | A second declared text carrying the consequence | The simplest correct form: the word is already bounded by child 4's AC-22, the sentence states the consequence for every service, and a second text would be one more declared operator-visible text and Stage 1 field |
| The policy plugin declares an essential service, the word `route-filter` | Leave `policy` out (the former Known Limitations line, written without asking) | `docs/guide/route-policy.md`, "The shared `policy` root": the Loc-RIB evaluators of the `prefix-list`, `modify` and `family-filter` filters "are linked into the daemon and run inside the policy plugin". Thomas ruled every BGP filter essential, "BGP filtering: yes", and confirmed "yes include all plugins" (`plan/records/ruling-essential-services-hold-boot.md`, requirement 5, voice-transcribed), so the plugin that runs those filters on the Loc-RIB import chains provides that service. Its word is `route-filter`, not `bgp-filter`, because a Loc-RIB chain filters OSPF, IS-IS, static and connected routes too and runs with no `bgp { }` block; any well-formed word is accepted (child 4 AC-22), and the word its survivor clause lists as child 3's gains this one |
| The check's population is every registration and every written endpoint | The names the section writes | A compiled-in registration may declare the default `no` (child 4 AC-20) with nothing written; only child 1's resolver decides the value |
| An endpoint the config writes nothing for, whose program cannot be asked, gets no row | A "could not be asked" row for it too | Its value is `yes` under child 1 AC-8, so no essential-service exposure depends on its declaration; a row would either say "set to no", which is false, or repeat `doctor-plugin-missing` |
| A program that cannot be asked is reported under the same code | Silence, or a second code | The fault the operator must act on is the same line of config; silence would read as "not essential" |

## Known Limitations

- The warning speaks of a failure at start only, like the value it reads. What a crash of a running essential plugin does stays with its failure policy (child 1, C-3).
- No plugin is left out of the warning without a source: `policy` declares a service by the ruling (Key Design Decisions), and `irr`, `kernel`, `routing-table` and `policy-routes` are put to Thomas in C-6 with the borderline plugins found earlier.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [ ] Design judged by `ze-design-judge`, then approved by Thomas
- [ ] AC-10, AC-11, AC-18 and AC-19 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/doctor/` and the same for each directory of the AC-11 table, with `-tags ze_bgp` for the BGP ones, then `./le test functional plugin` for `mandatory-essential-no-doctor`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove` of this spec's path
