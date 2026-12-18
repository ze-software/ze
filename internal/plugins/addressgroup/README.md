# Sourced Address-Group Owner Plugin (internal/plugins/addressgroup)

Owns live member sourcing (`url` HTTP/HTTPS prefix lists, `dns` resolution, and `country` RIR delegated-extended statistics) for `policy address-group`, `system address-group` refresh and retry defaults, `system rir delegation-source` `file` and `verify-md5` augments, persistent raw datasets, pointers, generation counters, per-unit DNS answers, chunked RIR files and active manifests, bounded change history, `address-group:dataset-stored` notifications, live restore fencing and rebasing, `show firewall ruleset` provenance enrichment, doctor checks, metrics, and `show`/`update`/`clear policy address-group` commands with name and ISO 3166-1 alpha-2 completion. Registers `policygroup.RegisterExtraConfigRead("system/rir")` and adds that root to each consumer it returns, so consumers stay source-agnostic, and never imports or programs the firewall (`internal/component/firewall`): consumers read stored datasets through `internal/core/policygroup` and react to notices.

## Primary design document (read first)

`docs/architecture/address-group-owner.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and persistent state-store contracts |
| `docs/architecture/irr-owner.md` | Shared owner/consumer seam: stored datasets, pointers, generations, notices, and live restore |
| `docs/architecture/resolve.md` | Hub DNS resolver RPC contract and the no-`/etc/resolv.conf` rule |
| `docs/architecture/config/yang-config-design.md` | `policy address-group` schema, single-source rule, and inversion semantics |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, startup stages, `ConfigNeed` autoload, and SDK state RPCs |
| `docs/architecture/api/commands.md` | Command registration, default selector, and pipe filters |
| `docs/architecture/cli/command-completion.md` | Daemon-side argument completion and `ValueKind` enumeration |
| `docs/architecture/doctor-and-health-checks.md` | Post-config checks, Stage 1 runtime checks, and report-bus event codes |
| `ai/rules/plugins.md` | Plugin ownership, pure declarations, and process-boundary rules |

## Packages here

- `.` -- Address-group owner plugin lifecycle, URL fetcher and plain-text list parser, DNS answer cache and schedule, ISO 3166-1 alpha-2 country-code validation, RIR delegated-extended fetcher/local `os.Root` importer/parser/chunked store (`iso3166.go`, `rir_fetch.go`, `rir_parse.go`, `rir_store.go`), store publication, bounded change log, clear barrier coordination, CLI commands, completion, enricher, live restore, metrics, and doctor checks.
- `yang` -- Embedded compiled YANG configuration (`ze-address-group-conf.yang`) and command (`ze-address-group-cmd.yang`) schemas for sourced address groups.
