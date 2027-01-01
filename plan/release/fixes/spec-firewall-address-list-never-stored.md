# Spec: firewall-address-list-never-stored

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | After a start with an empty store, a firewall table that names a list from a URL, DNS or IRR is missing whole, and every port that it closes is open until the list is downloaded |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A firewall rule can name an address list that Ze downloads: from a URL, from DNS names, from the registries of a country, or from IRR. This spec settles what Ze does with such a rule while nothing is stored for its list.

A commit refuses a rule on a list with no stored data. Three ways lead there all the same, by reading:

- a start with a configuration that no commit checked (a fresh installation);
- a start that has lost its store;
- `clear policy address-group` or `clear irr` on a running router.

Today the whole table of the rule stays out of the kernel then. Its other rules and its `policy drop` are out with it, so the router is open until the list is there. The same holds for a port that is bound to an IRR list: it lets everything in.

The proposal: a list with no stored data is an empty list. Its table is loaded, and only the rule on the list has no effect. What this costs is the question to Thomas (`C-4`), and nothing is built before his answer.

This is the third of three specs that were one until 2027-01-01. `plan/release/fixes/spec-firewall-follows-the-interface-name.md` makes a rule find its card. `plan/release/fixes/spec-cards-wait-for-their-rules.md` keeps a card off until its rules are in. This one does not need the other two, and they do not wait for it.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/firewall/firewall-irr.md`, `docs/architecture/address-group-owner.md` ("Firewall verify, cold start, hold-back, and restore") - what a list with no stored data does today
  → Constraint: a commit refuses such a list. A start does not, and the whole table that names it stays out of the kernel, its `policy drop` included.
  → Constraint: an address list whose data is missing never matches everybody, also with `invert yes` (decision of 2026-12-12).
- [ ] `docs/architecture/config/yang-config-design.md` - "Design decisions", the rows of 2026-12-11 and 2026-12-12 on empty groups
  → Constraint: Thomas decided that a commit refuses a rule that blocks and names an empty group, because it silently blocks nothing.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - "Empty interval sets"
  → Decision: an empty set matches no packet. The page records a run.

**Key insights:**
- Ze cannot hold the cards for such a list: the download needs a card, and Ze cannot tell which one. The source address can be `auto`, the routes are not there yet, and the name of the server has to be looked up first.
- A drop rule on an empty list drops nobody. An accept rule on it accepts nobody. So the same empty list opens in one rule and closes in the other.

## Current Behavior (MANDATORY)

**Source files read (by reading, nothing run):**
- [ ] `internal/component/firewall/registry.go` - `dropTablesMissingAProvidedSet` leaves a table out while no owner has registered a set that one of its rules names
- [ ] `internal/component/firewall/plugins/irr/sets.go` - `buildTermSets` registers no set for a list with no data, so the table of the rule stays out. `buildIfaceTables` writes no rule for a binding with no data, so that port is unfiltered
- [ ] `internal/component/firewall/sourced_reader.go` - `runPassLocked` takes a table out of the kernel when one of its groups has nothing stored, at a start and after `clear policy address-group`. A group that cannot be read leaves a running table as it is, and at a start leaves the table out
- [ ] `internal/component/firewall/sourced_group.go` - `resolveSourcedMemberIntoContribution` already has the answer "nobody", for a DNS name with no address. It returns before the complement is made, so it holds with `invert yes` too

**Behavior to preserve:**
- A commit that names a list with no stored data is refused.
- A table waits while the owner of one of its sets has not registered yet.
- A refresh that fails keeps the list that is stored.

**Behavior to change (when Thomas agrees):**
- A list with no stored data is an empty list: its table is loaded, and the rule on the list matches nothing.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| A table that waits for its set | `internal/component/firewall/registry.go` `dropTablesMissingAProvidedSet` | Leaves it out until an owner registers the set | does not change. The IRR plugin then registers an empty set for a list with no data, so a table waits for the plugin and no longer for the download |
| An address list that means nobody | `internal/component/firewall/sourced_group.go` `resolveSourcedMemberIntoContribution`, `resolveSourcedAddressList`; `internal/component/firewall/plugins/irr/sets.go` `familySet` | A DNS name with no address, and an address family with no prefix, give an empty set that matches nobody | reuses, for a list with no stored data |
| Report of a list with no stored data | `doctor-firewall-sourced-group-pending`; `show firewall irr`, which says `missing` | Names the table, the list and the command that fetches it | extends: the text says what the rule does now, and no longer that the table is held back |

## Design documents

The rows here are those that say something about a list with no data. The decision rows of the other derived pages are still owed. They get their verdicts after the answer to `C-4`, and before the judge.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/firewall/firewall-irr.md` | A table term declares both families or neither | page of `internal/component/firewall` | "An entry announcing nothing at all still yields no set. A cold cache therefore" | departs | A list with no data yields two empty sets, so the table is in and the rule matches nothing. "Documents departed from", 1 |
| `docs/architecture/firewall/firewall-irr.md` | An interface binding with no prefixes produces no table | page of `internal/component/firewall` | "therefore emits nothing for a binding with no prefixes, and logs it." | departs | The closing drop stays, so the port passes nothing until the list is there. "Documents departed from", 2 |
| `docs/architecture/address-group-owner.md` | Firewall verify, cold start, hold-back, and restore | page of `internal/component/firewall` | "naming an unpopulated sourced group is held back whole (matching" | departs | The table is in, and the group holds nobody. "Documents departed from", 1 |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Empty interval sets | page of `internal/component/firewall` | "Start with empty interval sets of type ipv4_addr and ipv6_addr." | agrees | The page records a run: a drop rule on an empty set dropped nothing, and counted nothing. `C-4` rests on that |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | A commit stays refused. The row was made for a group that the operator wrote empty. It forbids a rule that "silently blocks nothing", so at a start and after `clear` the rule is reported with an alarm. Whether that is enough is a part of `C-4` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Empty or unavailable source data must never yield a universal match" | agrees | A list with no data matches nobody, also with `invert yes` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "when one fails at boot, ze does not start in service" | agrees | The row forbids a start with a part of the firewall left out. A table that is left out for a missing list is such a start, and this design ends it. Other such starts are D-2 in `plan/release/fixes/spec-cards-wait-for-their-rules.md` |
| `plan/records/ruling-essential-services-hold-boot.md` | Static routes, RPKI and the BGP filters | owner ruling | "An IRR server that cannot be reached at boot is missing data, not a plugin that failed to start, so it does not hold the boot." | agrees | The sentence is about the BGP filters. The same is done for the firewall: missing data does not hold the start |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list is downloaded" | agrees | It is about BGP peers, and does not change. A firewall rule that accepts by a list with no data accepts nobody, which is the same direction |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group: a list fed by DNS names becomes a member source" | agrees | The groups and their sources stay |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A start, and `clear policy address-group` or `clear irr`, with a rule or an IRR binding whose list has nothing stored.

### Transformation Path
1. For a group, the reader of the firewall finds nothing stored. It gives the table the answer "nobody" that it has for a DNS name with no address, and the table is loaded.
2. For IRR, the plugin registers two empty sets, and the table of the rule is no longer left out.
3. The interface binding of the IRR plugin is a rule that accepts by a list, and then drops. With no data only the drop is left, so that port passes nothing until the list is there.
4. When the list arrives, the table is written with it, as at each refresh.

A list that is stored and cannot be read counts as empty at a start. On a running router it stays as it was, as today. The warning and the `ze doctor` finding name the rule's table, the list and the command that fetches it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Firewall to kernel | One nftables batch, as today | No |

### Changed-Wire Census

**Search evidence:** no message, file format or stored value changes. The stored lists are read as today (`ErrNotStored` and the pointer of a set), searched in the Go files of `internal/component/firewall` on 2027-01-01. Positive control: the search finds `internal/component/firewall/plugins/irr/stored.go`.

### Integration Points
- `runPassLocked` for the groups, and `buildTermSets` and `buildIfaceTables` for IRR.

## Risks & Assumptions

The numbers are those of the spec before the split.

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-16 | The download of a list works while its table is in with an empty list | The table with the full list is the normal state, and each refresh runs under it. So only a server that the list itself lets in is cut off | The list never comes until the operator changes the rule (`R-11`) | `firewall-irr-cold-cache-recovers`, and the same for a URL list in `firewall-missing-list` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-11 | A rule that accepts by a list with no data locks out the people it is for, and a server that only this list lets in cannot deliver the list | SSH is refused from the office after a start with an empty store | The warning names the list and the command that fetches it. The guide says to write the server of a list, and the addresses for management, as a rule of their own. Today such a router is open instead |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A start with a list from a URL and an empty store | → | `runPassLocked` | `test/firewall/firewall-missing-list.ci` |

## Acceptance Criteria

The numbers are shared with the other two specs, so a number has one owner. Both change with the answer to `C-4`.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-16 | A start, with nothing stored for a list from a URL. One table has `policy drop`, a rule that accepts port 22 from the list, a rule that accepts port 443, and a rule that drops by the list. Then the same with an IRR list, with `invert yes`, and with `clear policy address-group` on a running router | The table is in. Port 443 is open, and port 22 is closed for everybody. The drop rule counts nothing. The log and `ze doctor` name the table, the list and the command that fetches it. When the list arrives, both rules work, with no commit | The traffic that only the drop rule on the missing list would stop: no address is known yet |
| AC-17 | A start with an interface binding of the IRR plugin on `printer`, and nothing stored for its list | `printer` passes nothing in. The log and `ze doctor` name the binding and the command that fetches the list. When the list arrives, its addresses pass | Every other card, because the binding names one interface |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestListWithNoDataMatchesNobody` (`internal/component/firewall`) | AC-16 for a group: accept, drop, `invert yes`, a list beside a literal address, a list that cannot be read at a start, and `clear` | |
| `TestIRRListWithNoDataIsAnEmptySet` (`internal/component/firewall/plugins/irr`) | AC-16 for an IRR term, and AC-17 for a binding | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-missing-list` | `test/firewall/firewall-missing-list.ci` (`needs-linux`) | AC-16 with a URL list: a start with an empty store, then the list arrives | |
| `firewall-irr-cold-cache-recovers`, `address-group-clear` | `test/plugin/` (both exist) | AC-16, AC-17. By its header, the first asserts today that the table is absent. The second was not read. An assertion that changes, to a table that is in with an empty list, goes to an independent agent (`ze-test-judge`) | |

## Subsystems changed
- `internal/component/firewall` - the empty list for a list with no stored data, in the reader of groups and in its IRR plugin, and the text of the two reports

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new setting |
| CLI commands/flags | No | None |
| Functional test for new RPC/API | Yes | `test/firewall/firewall-missing-list.ci` |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | A list with no stored data: the codes of today, with a text that says what the rule does now |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/firewall-irr.md` and `docs/architecture/address-group-owner.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | none: a search for `firewall` in `features/` found no page. To be confirmed with `./le doc pages list` | nothing | 1 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md` | The guide says in two places that a table with a missing list filters nothing ("IRR" and "Hold-back blast radius"), and that an unfiltered port beats a closed one | 1 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/faq/faq.md` names the firewall. Its text was not read | To be read in the phase | 1 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: no `firewall` in `docs/comparison.md`. `website/compare/nos.md` was not read | To be read in the phase | 1 |
| Wiki (`grep -il "firewall" ../wiki/*.md`) | the pages that follow `docs/guide/firewall.md` | the same as the guide | wiki sync |

## Design presentation

### What changes

A list with no stored data is an empty list, in every rule, until it is downloaded. Its table is in the kernel, with all its other rules and its policy.

### Before and after

The three cases of `C-4`, below.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| The card stays off until the list is there | The download needs a card, and Ze cannot tell which one. A table belongs to no card, so every card waits, and the list never comes. The router is reached by its console only |
| The table stays out, as today | Everything that any rule or `policy drop` of that table stops is open until the list is there |
| The rule matches everybody where it accepts | The decision of 2026-12-12 forbids it: "Empty or unavailable source data must never yield a universal match" |

### Documents departed from

No decision row of a page is departed from. Three sections of two pages are. They carry no words of Thomas on this point, and change only if he agrees:

1. `docs/architecture/firewall/firewall-irr.md`, "A table term declares both families or neither" ("A cold cache therefore keeps holding the table back until prefixes arrive") and the cold cache in "One table waits for a set nobody has registered yet". `docs/architecture/address-group-owner.md`, "Firewall verify, cold start, hold-back, and restore", says the same of an address group.
   - Before: a table with `policy drop` and a rule on `@office` is out of the kernel, and every port of the router is open.
   - After: the table is in the kernel, `policy drop` works, and the rule on `@office` accepts nobody until the list is there.
   - The pages say after this work: "A list with no stored data is an empty list. Its table is loaded. A table waits only for an owner that has not registered yet."
2. `docs/architecture/firewall/firewall-irr.md`, "An interface binding with no prefixes produces no table": "An unfiltered port beats a blackholed one".
   - Before: the port `printer`, bound to a list with no data, lets everything in.
   - After: `printer` lets nothing in until the list is there, and the log and `ze doctor` say so. The page gives as its reason that such a port goes dark with no error anywhere. That reason no longer holds.

### Choices for Thomas

**`C-4`. What does a rule do while its address list was never downloaded?** He was not shown this case when he approved that a card that cannot be protected stays off. The judge found that the question of the spec before the split showed the first case alone, and left out two costs (D-4).

The router starts with an empty store. In each case the list is downloaded some time later, and everything then works as written. An alarm names the list and the command that fetches it, until it is there.

| | The configuration | Today, until the list is there | Proposed, until the list is there |
|---|---|---|---|
| 1. A rule that drops by the list | The table has `policy drop`, accepts port 443, and drops the addresses of a blocklist from a URL | The whole table is missing. Every port of the router is open, to the blocked addresses too | Port 443 is open and every other port is closed. The blocklist blocks nobody: a blocked address reaches port 443 |
| 2. A rule that accepts by the list | The table has `policy drop`, and accepts SSH from the addresses of `@office`, which come from a URL | The whole table is missing. SSH is open to everybody | SSH is closed to everybody, the office included. An operator who can come in by this rule alone needs the console until the list is there |
| 3. A port with an IRR binding | `printer` lets in only the addresses that an IRR set lists | `printer` lets everything in | `printer` lets nothing in |

His own decision of 2026-12-11 is near to case 1. He was asked what a commit does with a rule that drops, denies or rejects and names an empty address group, and was given two options: refuse the commit, or accept the rule as one that matches nothing. He chose "Refuse the commit". The proposal keeps that for a commit. At a start and after `clear` it accepts such a rule for the time of the download, with an alarm, because there is no commit to refuse.

The questions, one for each line:

| # | Question | Recommended | The other answer |
|---|----------|-------------|------------------|
| C-4.1 | Case 1: is the table loaded, with a blocklist that blocks nobody yet and an alarm? | Yes. It leaves less open than today | As today: the table is missing, and every port is open |
| C-4.2 | Case 2: is SSH closed to everybody until `@office` is there? | Yes, and the guide says to write the management addresses as a rule of their own | As today: SSH is open to everybody |
| C-4.3 | Case 3: does a port with an IRR binding let nothing in until its list is there? | Yes. It is the rule that the operator wrote, and the alarm says why the port is dark | As today: the port lets everything in |

His answer: none yet.

## Implementation Steps

1. **Phase: A list with no stored data is an empty list** -- the reader of address groups, and the IRR plugin with its bindings. It waits for the answer to `C-4`
   - Tests: `TestListWithNoDataMatchesNobody`, `TestIRRListWithNoDataIsAnEmptySet`, `firewall-missing-list`, `firewall-irr-cold-cache-recovers`, `address-group-clear`
   - Verify: AC-16 and AC-17

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | Each list with no data: it matches nobody, with `invert yes` too |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

None.

## Known Limitations
- Until the list is there, a rule that drops by it drops nothing, and a rule that accepts by it accepts nobody.

## Checklist

### Goal Gates (MUST pass)
- [ ] Thomas has answered `C-4`, and a judge approved the design
- [ ] AC-16 and AC-17 demonstrated
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path internal/component/firewall/`, `./le test functional firewall` and `./le test functional plugin`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
