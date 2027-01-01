# Configuration and YANG

**When:** adding or changing a config option, YANG module, env var, listener endpoint, or code that reads config values
**Severity:** blocking
**Related:** go-standards, cli, architecture, evidence, plugins

## Directives

**Config content MUST be manipulated by one of two methods only: a parsed YANG tree when a loaded tree is in memory, or `set` command lines when building or merging config text.** Raw text surgery, a custom merge function that parses config syntax outside the config system, and any manipulation that infers structure from text patterns MUST NOT be used. An unknown key MUST fail at every level with the closest valid key suggested, and MUST NOT be ignored.

**Read configs structurally, never by text matching** (including `le`, interop labs, and tests). Text regexes miss nested blocks and misfire on comments or sibling sections. Use Ze's config parser for Ze configs and section-path parsers for foreign files like `strongswan.conf`, testing nested, wrong-section, and commented cases.

**Default tunable settings to a YANG leaf in their owning block.** Reserve env-only settings for emergency overrides, debug flags, pre-config bootstrap values, or internal safety caps. **Add nothing to `environment { ... }`: that block is legacy and is to be removed** (a service of the router goes under `system`). Every leaf outside it accepts `ze.<path>` overrides (dot and underscore separators, dot wins). Precedence: CLI option > env var > config file > YANG default, naming the env var in the leaf `description`. Keep YANG leaf, env var, Go field, and auto-derived CLI option names derivable and spelled out in full. Scan `ze.*` at startup (warn on invalid/unknown/overlapping keys; log normal overrides at `Info`). Template: `ai/patterns/config-option.md`, `docs/architecture/config/yang-config-design.md`.

**Handle JSON string values in every config coercion** — never bare `v.(bool)` or `v.(float64)` assertions (`./le config coercion check`). Read `leaf-list` via `configvalue.LeafList`, `list` via `configvalue.ListEntries`, `ordered-by user` via `configorder.Entries`, and lower plugin config via `Tree.ToPluginMap` (not `Tree.ToMap` or slice assertions). See `docs/architecture/config/yang-config-design.md`.

**Give every config node both `ze:help` and a distinct `description`.** `ze:help` renders on one completion row (`command.MaxSummaryChars` = 96, `ste.MaxDescriptiveWords` = 25); `description` fills the `?` popup (bounded by `command.MaxDescriptionBytes`). Enum values carry `ze:help` only. Schema-only nodes (`module`, `revision`, `grouping`, `typedef`, `import`) are unbounded — keep their prose in `description`. Enforced by `./le doc yang-contract help-shape`.
