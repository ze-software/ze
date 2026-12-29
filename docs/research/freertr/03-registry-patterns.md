# Global Static Registry (freeRtr) vs Immutable Plugin Registry (Ze)

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr and Ze both have many components that must be found and managed at run time. freeRtr uses a single class, `cfgAll`, with static collections for everything. Ze uses a typed registry that plugins fill from `init()` and that `main` then seals.

The two do not hold the same thing. `cfgAll` holds **configured instances** (this VRF, that route map) and changes all the time. Ze's registry holds **what the binary can do** (this plugin, that address family) and never changes after start. Ze's configured instances live in the config tree and in each plugin.

## freeRtr: cfgAll, One Class for Every List

`cfgAll` (4,243 lines) has 47 `public final static tabGen<T>` fields, each holding every instance of one kind of configuration object, and 88 `servGenList<T>` fields, one per server type:

```java
// src/org/freertr/cfg/cfgAll.java
public class cfgAll {
    public final static tabGen<cfgVdc>    vdcs = new tabGen<cfgVdc>();
    public final static tabGen<cfgPrcss>  prcs = new tabGen<cfgPrcss>();
    public final static tabGen<cfgVrf>    vrfs = new tabGen<cfgVrf>();
    public final static tabGen<cfgIfc>    ifaces = new tabGen<cfgIfc>();
    public final static tabGen<cfgLin>    lines = new tabGen<cfgLin>();
    public final static tabGen<cfgBrdg>   bridges = new tabGen<cfgBrdg>();
    public final static tabGen<cfgBndl>   bundles = new tabGen<cfgBndl>();
    public final static tabGen<cfgRtr>    routers = new tabGen<cfgRtr>();
    public final static tabGen<cfgAceslst> accesslsts = new tabGen<cfgAceslst>();
    public final static tabGen<cfgPrfxlst> prefixlsts = new tabGen<cfgPrfxlst>();
    public final static tabGen<cfgRoump>   routemaps = new tabGen<cfgRoump>();
    public final static tabGen<cfgRouplc>  routeplcs = new tabGen<cfgRouplc>();
    public final static tabGen<cfgVpdn>    vpdns = new tabGen<cfgVpdn>();
    public final static tabGen<cfgTrack>   trackers = new tabGen<cfgTrack>();
    public final static tabGen<cfgSched>   schedulers = new tabGen<cfgSched>();
    // ... 47 in all

    // Service daemon lists
    public final static servGenList<servEchoS>    dmnEcho = new servGenList<>();
    public final static servGenList<servDiscard>   dmnDiscard = new servGenList<>();
    public final static servGenList<servCharGen>   dmnCharGen = new servGenList<>();
    public final static servGenList<servNetflow>   dmnNetflow = new servGenList<>();
    public final static servGenList<servUdpFwd>    dmnUdpFwd = new servGenList<>();
    // ... 88 in all
}
```

### Characteristics

**Static fields.** Every collection is `public final static`. There is one instance of each collection in the JVM, and any package can read and write it.

**Universal imports.** `cfgAll.java` has 127 imports, 90 of them from `serv`. In the other direction, 284 of the 977 source files mention `cfgAll`.

**Discovery by iteration.** To find a VRF by name:

```java
cfgVrf ntry = new cfgVrf(name);
ntry = cfgAll.vrfs.find(ntry);
```

To iterate all routers:

```java
for (int i = cfgAll.routers.size() - 1; i >= 0; i--) {
    cfgRtr rtr = cfgAll.routers.get(i);
    // ...
}
```

The `tabGen` class provides `find()`, `add()`, `del()`, `get(int)`, and `size()`. It is a sorted, block-structured list with binary search through `Comparable`. Every operation takes an internal lock, so single calls are thread-safe. A loop over `size()` and `get(i)` is not atomic, which is why callers test for `null`.

**Runtime mutability.** Collections change throughout the router's lifetime. CLI commands add/remove VRFs, interfaces, and protocols at will. There is no notion of a "registration phase": the system is always mutable.

## Ze: Plugin Registry: Typed, Validated, Sealed

```go
// internal/component/plugin/registry/registry.go
var (
	plugins = make(map[string]*Registration)
	mu      sync.RWMutex
)
```

At this commit 99 production files register a plugin: 38 under `internal/component/bgp/plugins/`, 44 under `internal/plugins/`, and the rest under other components.

### Registration via init(), then a seal

Plugins register during Go's `init()` phase. `main` in `cmd/ze` then calls `registry.Seal()` before it dispatches any command. A later `Register` changes nothing and returns `ErrRegistrySealed` (`registry/seal.go`). The seal is what makes the registry immutable.

```go
// internal/component/bgp/plugins/role/register.go, shortened
reg := registry.Registration{
	Name:            rolePluginName,
	Description:     "RFC 9234 BGP Role capability",
	RFCs:            []string{"9234"},
	ConfigRoots:     []string{configRootBGP, instanceRootBGP},
	Dependencies:    []string{configRootBGP, policy.PluginName},
	Filters:         roleFilterDecls(),
	FilterInsertions: roleInsertions(),
	YANG:            roleyang.ZeRole,
	CapabilityCodes: []uint8{roleCapCode},
	RunEngine:       RunRolePlugin,
}
```

### Registration struct: typed contract

`Registration` is a large struct. By purpose:

| Group | Fields (examples) |
|-------|-------------------|
| Identity and entry | `Name`, `Description`, `RunEngine`, `CLIHandler` |
| Protocol claims | `RFCs`, `Families`, `CapabilityCodes`, `AttributeJSONDecoders` |
| Config | `YANG`, `ConfigRoots`, `ConfigReads`, `ConfigNeeds`, `InProcessConfigVerifier` |
| Ordering | `Dependencies`, `OptionalDependencies`, `StartAfter`, `ApplyStage`, `RoutingDistance` |
| Bus | `Sends`, `Receives`, `ParticipantNodes`, `Dissemination` |
| Policy | `FilterTypes`, `Filters`, `FilterInsertions` |
| Data plane | `DataPlane`, `ProgramsFIB`, `NeedsDataPlane`, `DataPlaneFeatures` |
| Operations | `Commands`, `Pipes`, `DoctorChecks`, `ConfigureMetrics`, `ReloadConformance` |
| Placement | `RunsInProcessOnly`, `SupportsNetworkInstance` |

Filters are declared in the registration, and attribute writers register with `filterapi.RegisterAttrModHandler`.

### Validation at registration time

`Register` refuses, among others: an empty or duplicate name, a nil `RunEngine`, a nil `CLIHandler` unless the plugin declares `RunsInProcessOnly`, a family without `/`, an empty or self dependency, a filter type two plugins claim, a data plane two plugins claim, and an attribute decoder two plugins claim. It stores a clone.

`cfgAll` has no equivalent step: `tabGen.add` inserts any object that sorts. Checks are in the CLI command that builds the object.

### Query API: purpose-built accessors

```go
func Lookup(name string) *Registration          // a deep clone
func All() []*Registration                      // clones, sorted
func Has(name string) bool
func FamilyMap() map[string]string              // family -> plugin
func CapabilityMap() map[uint8]string           // capability code -> plugin
func PluginForDataPlane(dataPlane string) (string, bool)
func DecodeNLRIByFamily(family, hexData string, addPath, withdraw bool) (json.RawMessage, error)
func ResolveDependencies(requested []string, external map[string]bool, needHolds NeedHolds) ([]string, error)
func TopologicalTiers(names []string, external map[string]bool) ([][]string, error)
```

Because `Lookup` and `All` return clones, a caller cannot change the registry through them. That has a price, so `LookupWithoutYANG`, `AllWithoutYANG` and value accessors such as `StartOrderEdges` exist for frequent callers.

### Dependency resolution

`ResolveDependencies` expands the requested set and refuses a missing dependency or a cycle. `TopologicalTiers` groups plugins into startup tiers. The `external` argument names plugins that run as external programs, which the compiled registry must not answer for.

freeRtr has no declared dependencies between components. Order comes from `cfgInit`, and some loops simply wait: `rtrBgp.run` sleeps until `cfgInit.booting` clears.

## Import Isolation

### freeRtr: a shared hub

Any class can import `cfgAll` and reach any other subsystem. Adding a type still touches few files. `servTunDst`, for example, needed its own class, a field in `cfgAll` and a line in `serv/servGenList.java`. A new interface layer needs its class and `cfgIfc`. A routing protocol such as RIFT needs its classes, an enum value and several `switch` cases in `cfg/cfgRtr.java`.

### Ze: leaf with respect to plugins

The registry imports no plugin, no reactor and no FSM. It is not import-free: it uses core leaves (`internal/core/family`, `metrics`, `events`, `networkinstance`, `textbuf`), the YANG model package, `config/storage` and `pkg/plugin/rpc`.

`internal/component/plugin/all/` triggers the registrations with 389 generated blank imports. `all.go` holds the always-on ones, and 42 `all_ze_<tag>.go` files hold those behind build tags, so a feature can be compiled out. `./le arch tier check` refuses a production import into another plugin's implementation.

## Testing Implications

### freeRtr: whole-router tests

Static fields are shared by everything in a JVM, so `cfgAll` cannot be isolated inside one process. freeRtr does not try: the tree has no JUnit tests. It has 4,530 `cfg/*.tst` scenarios, which `user/userTester.java` ("process image tester") runs against real router processes. Isolation comes from the process, and coverage of real behaviour is broad.

### Ze: snapshot and restore

`registry.Snapshot()`, `Restore()` and `Reset()` give each unit test its own registry, seal state included. `WrapRunnerForTest` wraps one plugin's connection. Ze also has 1,911 `test/plugin/*.ci` files that drive the built program. The two approaches are complementary, and freeRtr's scenario count is far larger.

## Discovery Patterns Compared

| Operation | freeRtr | Ze |
|-----------|---------|-----|
| Find by name | `cfgAll.vrfs.find(new cfgVrf(name))` | `registry.Lookup(name)` |
| Iterate all | `for (i=0; i<cfgAll.vrfs.size(); i++) cfgAll.vrfs.get(i)` | `for _, r := range registry.All()` |
| Count | `cfgAll.vrfs.size()` | `len(registry.Names())` |
| Check exists | `cfgAll.vrfs.find(x) != null` | `registry.Has(name)` |
| Add | `cfgAll.vrfs.add(vrf)`, any time | `registry.Register(reg)`, validated, before the seal |
| Remove | `cfgAll.vrfs.del(vrf)` | Not supported. A plugin may be left out of the build or not loaded |
| Dispatch by type | `switch` or `if` chain | `FamilyMap()`, `CapabilityMap()`, `PluginForFamily()` |

## Trade-Offs

| Dimension | freeRtr (cfgAll) | Ze (registry) |
|-----------|-----------------|---------------|
| **Simplicity** | One class, one place | Large registration struct, many query functions |
| **Coupling** | 284 files share one hub | Leaf with respect to plugins, checked by a gate |
| **Runtime change** | Add or remove at any time | Capabilities fixed at start; configuration changes elsewhere |
| **Type safety** | Generic `tabGen<T>`, no contract | Typed contract with validation |
| **Unit isolation** | None in process | Snapshot and restore |
| **Discovery** | Binary search in a sorted list | Maps by family, capability, data plane |
| **Dependencies** | None declared | Declared, with cycle detection |
| **Scale** | 47 object lists, 88 server lists | 99 plugins |
| **External code** | Must be compiled in | An external program declares itself at Stage 1 |

freeRtr's approach is simpler and more direct, and it has carried a very wide feature set with little ceremony. A reader can find every kind of object in one file.

Ze pays for its guarantees. The `Registration` struct is large enough that a new author has to learn which fields matter, and a misuse is found when the program starts rather than when it compiles. In return, a duplicate claim or a missing dependency is refused with a name, a feature can be left out of the build, and code from outside the tree meets the same checks.

Ze's configured objects have no single place equal to `cfgAll`. For someone debugging a live router, freeRtr's one hub is easier to inspect.
