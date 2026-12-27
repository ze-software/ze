# YANG Schema Authoring

Plugins declare their configuration schema using YANG (RFC 7950). This guide covers the basics for plugin authors.

## What works today

| Plugin kind | Its own YANG module | Config it receives |
|-------------|---------------------|--------------------|
| Internal plugin, compiled into `ze` (package added to `internal/component/plugin/all`) | Compiled and validated at build time. Ze links the registered modules when it first reads the schema. | Its `WantsConfig` roots |
| External plugin (a separate process, SDK or any language) | Joined to the schema at `ze start` from the modules its Stage 1 declaration lists under `schemas` (config, command and rpc modules); with no daemon running, offline config commands start each declared external program in query mode (`ZE_PLUGIN_MODE=declare`, never its run loop) to join its modules and validate sections under its roots | The roots it declares, its own included |

At `ze start` the daemon reads the bus declarations first (the `bus`
block and the plugins named on the command line), runs each declared external
plugin, reads its Stage 1 declaration, joins every module it lists and only
then parses the full config. The plugin waits for its Stage 1 answer in the
meantime, so a plugin MUST NOT time out between sending its declaration and
receiving the answer. A module that does not compile, or that clashes with a
module Ze holds, refuses the start and names the plugin. A plugin and its
modules change only when `ze` restarts.

Ze enforces that rule while it runs:

- A reload whose config adds or removes an external plugin, or changes the
  `run`, `encoding`, `respawn`, `timeout` or `on-exit` of one, is refused whole. The
  message names each plugin and what changed, and its fix is `restart ze`.
  The rest of the config reloads without a restart, your own section
  included.
- When Ze starts your plugin again (it ended and declared `failure-policy
  restart`, or the operator ran `request plugin restart <name>`), the plugin
  MUST declare the same modules: each with the same name, namespace and text,
  none missing and none added, or none if it declared none. This holds for a
  command or rpc module as for a config module. Another schema refuses the
  plugin at Stage 1. Ze does not run it, keeps the config under its root, and
  raises the warning `doctor-plugin-schema-changed`, which `ze show doctor`
  reports with the first module that differs. To ship a new schema, install
  the new program and restart `ze`.
<!-- source: internal/component/plugin/stage1/stage1_schema.go -- RefuseChangedSchema, SchemaDifference -->

Ze compiles the declared modules and their import and include dependencies at
startup. A full-featured `576551c809` build on an Apple M4 Max reached ready in
140.2 ms without an external plugin and 207.4 ms with the external leafref
fixture. The figures are medians of 20 interleaved starts per config. The
median paired increase was 67.7 ms, including the fixture process launch,
schema compilation and join, and plugin configuration.
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins -->
<!-- source: internal/component/config/yang/compiler/external.go -- loadExternalClosure -->

A plugin that cannot be run, or that sends no declaration within its stage
timeout, declares nothing: a config section only its module defines is then
refused as `unknown top-level keyword: <root>`, and the refusal names the
plugin, why it did not declare and the command that checks it
(`ze show plugin conformance run '<command>'`). The same holds for a plugin
that sends its declaration with no YANG module: it defines no config section,
and a section written for it is refused with a message that says so.

Each of these outcomes has a doctor code:

| Code | When | Where you read it |
|------|------|-------------------|
| `doctor-plugin-schema-undeclared` | Ze holds no config schema of your plugin: it could not be run, it sent no declaration in time, or it declared no module and the config holds a section no schema defines | On the refusal and in the log when the start is refused, and then in `ze doctor`, from the record Ze wrote before it exited, until Ze next starts cleanly. In `ze show doctor` when the config holds no section of your plugin, so Ze starts |
| `doctor-plugin-schema-refused` | Ze refused your module at start: it does not compile, it clashes with a module Ze holds, it redefines a top-level node, it names a `ze:validate` validator or a `ze:reference` source Ze does not hold, it declares a command or a wire method another module declares, a `ze:rpc` names an rpc no module defines, or it adds nothing | On the refusal and in the log. Ze does not start, and `ze doctor` reports the refusal from the record Ze wrote before it exited, until Ze next starts cleanly |
| `doctor-plugin-schema-changed` | Your plugin was started again with other YANG modules (a config, command or rpc module) | In `ze show doctor` |

In a running Ze your config module is part of the schema every surface reads: the
session editor parses and completes under your root, `show config running`
answers your section, `show yang tree config` shows your nodes with their
types and descriptions, and `show schema list` lists your module with the
roots your plugin wants. Type them in a `ze cli` session or send them over
SSH: both reach the running Ze, while `ze cli -c` answers these two in its own
process, from the modules compiled into `ze`. A running Ze has no command that
prints the YANG text of one module; `ze schema show <module>` prints it for a
module compiled into `ze` only. The doctor check for config that reaches no plugin counts the roots
your running plugin declared, so your section is not reported as having no
effect.

A change to your section that an operator commits in the session editor
reaches your plugin as verify then apply, and Ze saves it: the next `ze start`
on the same config directory runs your plugin, reads your modules again and
configures your plugin with the committed value.
<!-- source: test/ui/external-yang-session-save.ci -- a commit under an external root survives a restart -->

Your plugin's process reads the settings of the config's `environment` block
in its own environment, although Ze starts it before it has parsed the whole
config and applied that block to itself. A variable set in the environment Ze
was started from wins over the block, as it does for Ze. A plugin Ze starts
again later inherits Ze's environment, which holds the block by then.
<!-- source: internal/component/config/apply_env.go -- EnvironmentEntries -->
<!-- source: internal/component/plugin/process/process.go -- SetConfigEnvironment -->
<!-- source: internal/core/env/env.go -- WithDefaults -->

With no daemon, `ze schema` shows the modules compiled into `ze` only. A
`--plugin` that names your program does not start it: the answer is followed
by a warning that your module is not available with no running Ze, whose fix
is `ze cli`: typed in that session, `show schema list` lists your module and
`show yang tree config` shows its nodes.

With no daemon running, a command that parses a config (`ze config validate`,
`fmt`, `dump`, `diff`, `graph`, `migrate`, `completion`, `ze config edit`, and
`ze plugin test`) calls `config.SchemaWithDeclaredPlugins` (or
`config.PublishDeclaredSchemas`), which starts each declared external program
in query mode (`ZE_PLUGIN_MODE=declare`, never its run loop), reads its Stage 1
declaration, joins its `schemas` and bus declarations, and validates sections
under its roots offline. If a declared program cannot be asked (missing binary,
non-zero exit, bad declaration, or timeout), the command fails closed naming
the endpoint, its `run` line, the cause, and `ze show plugin conformance run
'<command>'` (run from the directory of the config file, when it has one). It never accepts or prints a partial config as complete.

Offline diagnostic commands (`ze doctor`, the support report, and `ze show
plugin declarations config <file>`) use `PublishDeclaredSchemasForInspection`,
so they can still inspect a config whose external binary is missing or broken
and report the diagnostic rather than aborting before their checks run.

Inside a running daemon (`yang.ModuleSetFixed()`), commands start no program:
the daemon joined the modules of its plugins at `ze start`, and every served
command (editor commit, web upload, served `show`, `show config supplied
validation`) validates against that published module set. A config declaring an
external endpoint the daemon did not start with is refused naming `restart ze`.

Because offline commands rely on query mode, every external plugin that defines
a YANG schema or bus declarations MUST answer `ZE_PLUGIN_MODE=declare` cleanly
without starting its run loop (`sdk.RunOrDeclare` handles this automatically).
<!-- source: internal/component/config/declared_schemas.go -- SchemaWithDeclaredPlugins, PublishDeclaredSchemas, PublishDeclaredSchemasForInspection -->
<!-- source: internal/component/command/local_data.go -- ServeLocal -->
<!-- source: internal/component/plugin/declarations.go -- QueryDeclaration -->
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidation -->
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins, undeclaredPluginLines -->
<!-- source: internal/component/plugin/stage1/early_stage1.go -- HoldDeclaredPlugins -->
<!-- source: internal/component/config/first_pass.go -- FirstPass -->
<!-- source: internal/component/config/plugin_verify.go -- BuildPluginConfigSections -->

## Registering a Schema

Schemas are declared via the `Schemas` field of `sdk.Registration`, which is passed to
`p.Run()`. It lists one `sdk.SchemaDecl` for each module the plugin brings: a
module whose name ends in `-conf` adds config roots, one that augments another
module extends it, one whose name ends in `-cmd` adds the commands its
`ze:command` nodes declare, and the rpc statements of a module (an `-api`
module, as compiled-in plugins pair them) supply the parameter metadata for a
command without typed CLI leaves. A command path with typed CLI leaves publishes
those names and types instead, including for each alias. Its `ze:rpc` still
names the RPC contract. Ze judges each module by the rules the
modules compiled into `ze` obey; it also refuses a command path or a wire
method that another module already declares, and a `ze:rpc` that names an rpc
no module defines. A plugin that answers a command also declares it in
`Commands`, and Ze refuses the start when a `ze:command` node of its modules
is reached by no command it declares there. Defining a command in a `-cmd` module, with a worked example and
the refusals, is [commands.md](../commands/index.md), "Defining a Command in YANG".
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput, SchemaDecl -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, SchemaDecl -->

```go
p := sdk.NewWithConn("my-plugin", conn)

p.Run(ctx, &sdk.Registration{
    Schemas: []sdk.SchemaDecl{{
        Module:    "ze-my-plugin-conf",
        Namespace: "urn:ze:my-plugin",
        YANGText:  myPluginYANG,        // YANG module text (string)
        Handlers:  []string{"my-plugin"},
    }},
    WantsConfig: []string{"my-plugin"},
})
```
<!-- source: pkg/plugin/sdk/sdk.go -- Run -->

### SchemaDecl Fields

| Field | Type | Purpose |
|-------|------|---------|
| `Module` | `string` | YANG module name, as the text states it |
| `Namespace` | `string` | YANG namespace URI |
| `YANGText` | `string` | Full YANG module text |
| `Handlers` | `[]string` | Config path prefixes; read only by the subsystem handler |

<!-- source: pkg/plugin/rpc/types.go -- SchemaDecl -->

### Supplying YANG source

An external plugin passes its module source in `SchemaDecl.YANGText`. It
can read a file, use a constant, or embed the file with Go's `//go:embed`.
At declaration time Ze compiles the module against the sources selected by
its imports and includes, then links it with the built-in schema.

For an in-tree plugin, put the module in the component's `yang/` package
and run `./le repo update`. The generator writes its declaration and
registration as Go. Link the generated module from the plugin's
`registry.Registration.YANG` field.
<!-- source: internal/component/config/yang/compiler/external.go -- CompileExternal -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- init -->

## Minimal Schema

```yang
module my-plugin {
    namespace "urn:my-company:my-plugin";
    prefix mp;

    container my-plugin {
        leaf enabled {
            type boolean;
            default true;
        }
    }
}
```

## Extending a shared configuration container

Import the module that owns the target and attach your configuration
with `augment`. An external plugin can declare the following module and
request `service/acme-monitor` in `WantsConfig`.

```yang
module acme-monitor-conf {
    namespace "urn:acme:monitor:conf";
    prefix acme;

    import ze-service-conf { prefix svc; }

    augment "/svc:service" {
        container acme-monitor {
            presence "The monitor is configured";
            leaf target {
                type string;
                mandatory true;
            }
        }
    }
}
```

| Config path | Owning module | Prefix |
| ----------- | ------------- | ------ |
| `service` | `ze-service-conf` | `svc` |
| `environment` | `ze-hub-conf` | `hub` |
| `environment/api-server` | `ze-api-conf` | `api` |
| `system` | `ze-system-conf` | `sys` |
| `system/authentication` | `ze-authz-conf` | `authz` |
| `interface` | `ze-iface-conf` | `iface` |
| `l2tp` and `l2tp/auth` | `ze-l2tp-conf` | `l2tp` |

Augment paths use the prefix of the module that supplies each node. For
example, `/sys:system/authz:authentication` uses the imports of both
`ze-system-conf` and `ze-authz-conf`. A target must be available in the
daemon build that will load the plugin.

<!-- source: internal/component/config/service/yang/ze-service-conf.yang -- service owner -->
<!-- source: internal/test/externalyang/externalyang.go -- augmentText -->
<!-- source: test/plugin/external-yang-augment-shared-root.ci -- external service subtree -->

## Module Structure

```yang
module name {
    namespace "urn:...";  // Unique namespace URI
    prefix prefix;        // Short prefix for references

    // Content: containers, lists, leafs
}
```

## Common Types

| YANG Type | Go Type | Example |
|-----------|---------|---------|
| `string` | `string` | `"hello"` |
| `boolean` | `bool` | `true`/`false` |
| `uint8/16/32/64` | `uintN` | `42` |
| `int8/16/32/64` | `intN` | `-42` |

## Constraints

### Range (Numbers)

```yang
leaf port {
    type uint16 {
        range "1..65535";
    }
}

leaf hold-time {
    type uint16 {
        range "0 | 3..65535";  // 0 or 3+
    }
}
```

### Length (Strings)

```yang
leaf name {
    type string {
        length "1..64";
    }
}
```

### Pattern (Regex)

```yang
leaf ipv4-address {
    type string {
        pattern '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+';
    }
}
```

### Enumeration

```yang
leaf action {
    type enumeration {
        enum allow;
        enum deny;
        enum log;
    }
}
```

## Containers and Lists

### Container (Single Instance)

```yang
container settings {
    leaf timeout { type uint32; }
    leaf retries { type uint8; }
}
```

Config:
```
settings {
    timeout 30;
    retries 3;
}
```

### List (Multiple Instances)

```yang
list endpoint {
    key "name";

    leaf name { type string; }
    leaf url { type string; }
    leaf enabled { type boolean; default true; }
}
```

Config:
```
endpoint api {
    url "https://api.example.com";
}
endpoint backup {
    url "https://backup.example.com";
    enabled false;
}
```

## Mandatory and Default

```yang
leaf required-field {
    type string;
    mandatory true;  // Must be provided
}

leaf optional-field {
    type uint32;
    default 100;     // Used if not provided
}
```

## References

Ze checks the three YANG reference types. A `leafref` value must have the
type of the leaf its path names and, unless the type says
`require-instance false`, equal an instance of that leaf somewhere in the
config, or its default where the default is in use. An `identityref` value
must name an identity derived from the base, unprefixed or with the defining
module's prefix. An `instance-identifier` value is a path with every node
prefixed by its module's prefix, and must name a node the config holds. The
loader refuses a leafref whose path names no leaf, a config leafref pointing
at state, and a loop of leafrefs (`ErrLeafrefPath`).

```yang
// In your module: a reference to a class of the same qdisc
leaf default-class {
    type leafref { path "../class/name"; }
}
```

A reference no YANG path can express, such as one into state a plugin holds,
stays a string checked by a `ze:validate` function.
<!-- source: internal/component/config/yang/loader_reference.go -- Resolved.CheckReferences -->
<!-- source: internal/component/config/yang/validator_reference.go -- validateLeafref, validateInstanceIdentifier -->
<!-- source: internal/component/config/yang/compiled_identity_validation.go -- validateIdentityref -->
<!-- source: internal/component/config/yang/validator_instance.go -- ValidateReferences -->

## Using Policy Address Groups

An external plugin can accept operators' `policy address-group` definitions without
writing Go code in the daemon or reading the `policy` section directly. Import
`ze-policy-conf` and give your leaf, leaf-list, or list key the shared
`policy:address-member` type (directly, through a derived typedef, or as a
member of a `union`, including inside `augment` and `uses` blocks):

```yang
module acme-guard-conf {
    namespace "urn:acme:guard";
    prefix guard;
    import ze-policy-conf { prefix policy; }

    container acme-guard {
        leaf-list allow {
            type policy:address-member;
        }
    }
}
```
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- typedef address-member, list address-group -->

Request only your own enclosing root in Stage 1 `WantsConfig`—for example,
`"acme-guard"` for a top-level container, `"service/acme-monitor"` when
augmenting a container under `service`, or `"service"` when augmenting a leaf
directly onto `service` (`wants-config` paths can name a container or a YANG
`list`, but cannot descend below a `list`, with one exception:
`"network/instance/*/<block>"` asks for your block in each network instance, and each
section then has the references of its own instance). Do not add `"policy"` to `WantsConfig`. When Ze
joins your module, it discovers every projected branch in the schema
(`yang.NewProjectionPlan`) and attaches each path to the most specific
requested root that covers it, recording an inferred read dependency on
`policy` for your endpoint alone. That inferred read never grants ownership of
`policy`, never adds doctor claims or auto-load edges, and never delivers raw
`policy` data or diffs. If your module declares a projected leaf under a root
that your Stage 1 `wants-config` omits, Ze refuses the declaration naming the
module, the schema path, and the root to add. Offline commands such as
`ze config validate` run your binary in query mode (`ZE_PLUGIN_MODE=declare`)
and execute the same reference walk and host projection check
(`Validator.ValidateProjections`) without starting your run loop.
<!-- source: internal/component/config/yang/projection.go -- NewProjectionPlan, ProjectionPlan.CheckRoots, ProjectionPlan.Reads, Validator.ValidateProjections -->
<!-- source: internal/component/policy/register_projection.go -- init, projectAddressGroup -->

### Resolved Projection Format

On Stage 2 `configure` and reload `config-verify`, each `ConfigSection` carries
`root`, `data` (the original configuration tokens unchanged), and optional
`resolved` (`json:"resolved,omitempty"`). On reload `config-apply`, each
`ConfigDiffSection` carries `root`, `added`, `removed`, `changed`, and the same
optional `resolved` field. A section of a network instance also carries
`network-instance`, `table` and `interface`. All these sections have the same
`root`, so find a section by `root` and `network-instance` together. For any root with a projection contract, `resolved`
is a JSON string containing a deterministic JSON array of records ordered by
schema path and then instance order; an empty array (`"[]"`) clears all previous
answers for that root, and roots with no projection contract omit `resolved`.

| Level | JSON field | Meaning |
|-------|------------|---------|
| Record | `source` | Reference source name (`"policy-address-group"`) |
| Record | `path` | Array of qualified path segments from root to leaf; a list key leaf includes both its entry segment and key leaf segment |
| Record | `values` | Ordered array of projected values for the selected `policy:address-member` branch tokens |
| Segment | `module`, `name`, `keys` | Owning YANG module name, node name, and (for list segments) canonical `keys` in schema key order, each `{module, name, value}` |
| Value | `position`, `token` | Zero-based index in the original leaf-list (preserving gaps for other union branches such as `any`) and the original stored token |
| Value | `kind` | One of `"literal"`, `"literal-none"`, `"group"`, `"group-none"`, or `"empty-group"` |
| Value | `ipv4`, `ipv6` | Ordered canonical masked prefix arrays (`[]` when empty); when `inverted` is `true`, already complemented within each represented family |
| Value | `inverted`, `has-ipv4`, `has-ipv6` | Whether the group carries `invert yes`, and which address families held members before inversion |

Treat `resolved` as a complete replacement for the projected values of that
section: of the root, or of the root in one network instance.
Refuse the callback if a projected root arrives with a missing or malformed
`resolved` payload; never fall back to interpreting `@name` tokens from `data`
or granting access when resolution is absent. See
[Stage 2](../protocol/index.md#stage-2-config-engine-to-plugin) for wire details.
<!-- source: pkg/plugin/rpc/types.go -- ConfigSection, ConfigDiffSection -->
<!-- source: internal/component/config/yang/projection_walk.go -- projectionRecord, projectionSegment, projectionKey, projectionValue -->
<!-- source: internal/component/config/yang/projection.go -- ProjectionAnswer, ProjectionPlan.Project -->
<!-- source: internal/core/policygroup/resolve.go -- Contribution, Resolution -->

### Group-Only Reloads, Rollback, and Static Limits

At commit, SIGHUP reload, and config restore, Ze compares running and candidate
projections whenever either your requested root or `policy` changes. If an
operator edits a referenced `policy address-group` without changing your own
section, Ze still runs `config-verify` (with candidate `data` and `resolved`)
and `config-apply` (a `ConfigDiffSection` carrying `root` and the full
replacement `resolved`, with `added`, `removed`, and `changed` omitted). Changes
to unrelated groups trigger no callback. If verification rejects, apply fails,
or post-apply compensation restores the previous configuration, Ze re-evaluates
the projection against the previous snapshot and delivers the previous `data`
and previous `resolved` together so your plugin never observes a newer group
mixed with older data.
<!-- source: internal/component/config/plugin_verify.go -- BuildEndpointSections, BuildEndpointDiffs, BuildReloadSections -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections, restoreReload -->

Host projection resolves through `policygroup.ResolveStatic`: only static `cidr`
groups (including `none`, `invert yes`, and empty placeholders beside other
members) are projected. A reference to a group backed by a live source (such as
`dns` or `url`) is refused by the static reader with an operator error naming
the group and its source.
<!-- source: internal/component/policy/register_projection.go -- projectAddressGroup -->
<!-- source: internal/core/policygroup/resolve.go -- ResolveStatic, Contribution.expand -->

## Extensions that name a registration

Four `ze:` extensions name something registered inside Ze rather than
something your module defines. A name is held only when the component that
registers it is compiled into the `ze` you run. When `ze start` joins your
module, Ze checks the names of two of them:

| Extension | What it names | A name Ze does not hold |
|-----------|---------------|-------------------------|
| `ze:validate` | A validator function | Ze refuses the start, naming your plugin, your module, the extension, the name and the schema path, with the code `doctor-plugin-schema-refused` |
| `ze:reference` | A source of names that a component registered | The same refusal |
| `ze:decorate` | A display decorator of the web UI | Ze accepts the module. The web UI shows the value with no decoration and no message |
| `ze:backend` | The backends that support a node | Ze accepts the module. At commit, the components of `interface`, `firewall` and `traffic control` compare the list with the backend the config selects, and a name no backend answers to never matches: a node under those roots that lists only such names is refused whenever a config uses it, and completion does not offer it. Under any other root Ze does not read the extension |

To check a value with logic Ze does not hold, check it in the config verify
step of your plugin: the refusal names that fix.

For `ze:validate` and `ze:reference` the rule is the same for a module
compiled into `ze`: a name that `ze` does not hold refuses the start. Your
module's refusal names your plugin. A compiled-in module's refusal says that
this `ze` was built wrong and that the config is not at fault. It names the
module, the extension, the name and the schema path, with the code
`doctor-build-registration-unheld`. A test over the shipped module set keeps
such a build from shipping.
<!-- source: internal/component/config/yang/join.go -- refuseUnheldRegistrations, unheldRegistration, unheldRegistrationRefusal -->
<!-- source: internal/component/config/yang/registration_held.go -- unheldName, RefuseUnheldCompiledRegistrations -->
<!-- source: cmd/ze/hub/build_registrations.go -- refuseWronglyBuilt -->
<!-- source: internal/component/web/decorator.go -- DecoratorRegistry.Get -->
<!-- source: internal/component/config/backend_gate.go -- validateBackendFeatures -->
<!-- source: internal/component/cli/completer.go -- backendAllowed -->

## Best Practices

1. **Use meaningful namespaces** -- include your organization
2. **Add both help texts** -- a `ze:help` one-line summary for the completion row, and a `description` paragraph for the `?` box
3. **Set sensible defaults** -- reduce required config
4. **Validate early** -- use YANG constraints, not just code
5. **Use the `Handlers` field** -- list the config path prefixes your plugin manages

## Example: Complete Plugin with Schema

This plugin runs as an external process and defines its own root,
`acme-monitor`. Ze joins its module when `ze start` runs the plugin, and
offline commands that parse the config start it in declare mode
(`ZE_PLUGIN_MODE=declare`, never its run loop) to join and validate the section
(see "What works today" above). `sdk.RunOrDeclare` is the entry that answers
declare mode for offline validation and the conformance check alike.

A complete example showing YANG schema registration with the SDK. The plugin
reads leaves of its root, so it registers a config transaction: Stage 2
installs the parsed config, and a reload verifies, applies and, when the commit
fails, rolls back the same value. A plugin that declares `WantsConfig` and
registers only `OnConfigure` refuses every reload that changes its root (see
`handlers.md`, "A plugin with no apply handler").

```go
package main

import (
    "context"
    _ "embed"
    "encoding/json"
    "fmt"
    "log"
    "os"
    "os/signal"
    "sync"

    "github.com/ze-software/ze/pkg/plugin/sdk"
)

//go:embed acme-monitor.yang
var acmeMonitorYANG string

// monitorConfig is the part of the acme-monitor container the plugin acts on.
type monitorConfig struct {
    Endpoint string      `json:"endpoint"`
    Interval json.Number `json:"interval"`
}

// parseMonitor reads the plugin's config from one delivery. It changes no
// state, because a refused verify and a CLI validate run it too.
func parseMonitor(sections []sdk.ConfigSection) (monitorConfig, bool, error) {
    for _, s := range sections {
        if s.Root != "acme-monitor" {
            continue
        }
        var data struct {
            Monitor monitorConfig `json:"acme-monitor"`
        }
        if err := json.Unmarshal([]byte(s.Data), &data); err != nil {
            return monitorConfig{}, true, fmt.Errorf("acme-monitor: %w", err)
        }
        return data.Monitor, true, nil
    }
    return monitorConfig{}, false, nil
}

// monitor holds the running config the poller reads.
type monitor struct {
    mu  sync.Mutex
    cfg monitorConfig
}

// install makes cfg the running config. A failed install must leave the
// running config as it was.
func (m *monitor) install(cfg monitorConfig) error {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.cfg = cfg
    log.Printf("monitoring %s every %ss", cfg.Endpoint, cfg.Interval)
    return nil
}

func main() {
    p, err := sdk.NewFromEnv("acme-monitor")
    if err != nil {
        log.Fatal(err)
    }

    m := &monitor{}
    sdk.NewConfigTx(monitorConfig{}, parseMonitor, m.install).Register(p)

    p.OnEvent(func(event string) error {
        log.Printf("event: %s", event)
        return nil
    })

    ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
    defer cancel()

    if err := p.Run(ctx, &sdk.Registration{
        Schemas: []sdk.SchemaDecl{{
            Module:    "acme-monitor-conf",
            Namespace: "urn:acme:monitor",
            YANGText:  acmeMonitorYANG,
            Handlers:  []string{"acme-monitor"},
        }},
        WantsConfig: []string{"acme-monitor"},
    }); err != nil {
        log.Fatal(err)
    }
}
```
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv, Run -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent -->
<!-- source: pkg/plugin/sdk/config_tx.go -- NewConfigTx, ConfigTx.Register, ConfigParser, ConfigInstaller -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, SchemaDecl, ConfigSection -->

### Example YANG Schema

```yang
module acme-monitor-conf {
    namespace "urn:acme:monitor";
    prefix acme;
    import ze-extensions { prefix ze; }

    description "ACME endpoint monitoring plugin";

    container acme-monitor {
        ze:help "Monitor configuration.";
        description "Every endpoint the plugin polls, and where it sends an alert.";

        leaf endpoint {
            type string;
            mandatory true;
            ze:help "HTTPS endpoint to monitor.";
            description "The plugin issues one GET to this URL at every interval.";
        }

        leaf interval {
            type uint32 {
                range "10..3600";
            }
            default 60;
            ze:help "Check interval in seconds.";
            description "The pause between two polls of the endpoint, from 10 seconds to one hour.";
        }

        list alert {
            key "name";
            ze:help "Alert destinations.";
            description "One entry for each address that receives a failure notice.";

            leaf name {
                type string {
                    length "1..64";
                }
            }

            leaf email {
                type string;
            }
        }
    }
}
```
