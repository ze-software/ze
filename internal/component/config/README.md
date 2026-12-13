# Configuration (internal/component/config)

Owns Ze's YANG-modeled configuration pipeline: schema compilation and linking, hierarchical and `set` parsing, tree representation, validation layers, stream-based config transactions, storage/artifact ownership, archives, confirmed commit, migration, environment extraction, and route redistribution rule registries. Does not own BGP peer pipeline internals (`internal/component/bgp/config/`) or domain-specific plugin logic, which register validators, blocks, and schema modules without `config` importing them.

## Primary design document (read first)

- `docs/architecture/config/yang-config-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/config/README.md` | Index of all configuration architecture design documents |
| `docs/architecture/config/transaction-protocol.md` | Stream-based verify, apply, rollback, and dependency ordering protocol |
| `docs/architecture/config/apply-ordering.md` | Operation graph for ordered configuration apply |
| `docs/architecture/config/syntax.md` | Configuration grammar, keywords, list keys, and section parsing |
| `docs/architecture/config/environment-block.md` | YANG `environment { }` container and service module augments |
| `docs/architecture/config/environment.md` | Environment variable keys and precedence rules |
| `docs/architecture/config/change-file-structural-ops.md` | First-class structural operations in per-user change files |
| `docs/architecture/storage-backends.md` | Live tree storage, locks, and blob artifact persistence |
| `docs/plugin-development/schema.md` | External plugin YANG declarations, augments, and join rules |
| `ai/patterns/config-option.md` | Step-by-step pattern for adding a configuration option |
| `ai/digests/config-pipeline.md` | End-to-end config loading, reload, and SIGHUP pipeline digest |
| `ai/doors/config-yang.md` | Subsystem boundaries, external contracts, traps, and verification gates |
| `ai/rules/config.md` | Rules for text manipulation, string coercion, env overrides, and help texts |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Core YANG-driven config parser, `Tree`, `Schema`, serializer, diff, loader, `Provider`, and validation orchestrator |
| `archive` | Saves committed configuration to file and HTTP destinations on commit, manual, and scheduled triggers |
| `archive/cmd` | Handles the config archive trigger RPC command |
| `archive/yang` | Embeds and registers the config archive API YANG module |
| `artifact` | Private artifact authority, directory management, upload/download transfers, and snapshot operations |
| `claims` | Audits that every writable YANG config subtree is claimed by a plugin, handler, daemon claim, or allowlist entry |
| `cli` | Provides the `ze config` subcommand (validate, fmt, diff, edit, migrate, archive, rollback, backup artifacts) |
| `configneedtest` | Test helpers for plugins declaring `registry.ConfigNeed` values |
| `confirm` | Owns the daemon's confirmed-commit timer window (`commit confirmed`, `commit accept`, `commit abort`) |
| `env` | Environment variable resolution with dot and underscore naming support |
| `infra` | Always-on daemon-startup contract and extractors between the hub and routing engines |
| `loginservice` | Stdlib-only leaf registry of login service names offered by the current build |
| `migration` | Rewrites deprecated configuration syntax into its current equivalent |
| `redistribute` | Route redistribution source/consumer registries, import rules, evaluator, and origin-based loop prevention |
| `redistribute/yang` | Embeds and registers the redistribution configuration YANG module |
| `schema/cli` | Provides the `ze schema` subcommand |
| `secret` | JunOS-compatible `$9$` reversible obfuscation for sensitive configuration values |
| `service/yang` | Embeds and registers the shared network service configuration YANG module |
| `storage` | Owns the live config tree store, reader/writer locking, and explicit blob artifacts |
| `storage/cli` | Offline and daemon-routed key operations over managed stores and blob artifacts |
| `storage/daemonroute` | Routes local store mutations through a running daemon when the daemon owns the store |
| `storage/yang` | Embeds and registers the store request data command YANG module |
| `system` | System-wide configuration extractors and appliers (identity, DNS, console, conntrack, kernel tuning, self-update) |
| `system/yang` | Embeds and registers the `ze-system-conf` YANG module |
| `transaction` | Stream-based config transaction coordinator (`TxCoordinator`) driving verify, apply, and rollback |
| `transaction/events` | Event constants for config transaction lifecycle messages |
| `yang` | Runtime linked YANG schema model, cursor navigation, external module join, reference/projection sources, and tree validator |
| `yang/cli` | Provides the `ze yang` CLI subcommand for YANG tree analysis |
| `yang/compiler` | YANG source compiler (goyang wrapper, extension/structure/ABNF checks, typed model emission, external compilation) |
| `yang/coreyang` | Foundation YANG modules (`ze-extensions.yang` and `ze-types.yang`) and generated registrations |
| `yang/internal/identifier` | RFC 7950 Section 14 lexical YANG identifier helpers |
| `yang/model` | Shared immutable YANG module, node, and type data structures between compiler and runtime readers |
