# Stage-1 Declaration Validation and Schema Registry (`internal/component/plugin/stage1`)

Owns Ze's offline Stage-1 declaration validator (`stage1Checks`, `JudgeDeclaration`, pure declaration validators, and pure dependency-cycle graph helpers), early Stage-1 declaration reader (`HoldDeclaredPlugins`, `EarlyDeclaration`), `SchemaRegistry`, `ExternalConfigRoots`, and external schema reporting. Has zero dependency on `internal/component/plugin/server` or any protocol engine (`internal/component/bgp/*`); live daemon-state checks and startup registration writes stay in `internal/component/plugin/server/` behind the narrow `stage1.LiveSink` interface.

## Primary design document (read first)

- `docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and package-tier contracts |
| `internal/component/plugin/README.md` | Enclosing plugin infrastructure overview and sibling packages |
| `docs/architecture/api/process-protocol.md` | 5-stage startup handshake, Stage-1 declaration schema, and early Stage-1 reads |
| `docs/plugin-development/protocol.md` | External plugin author Stage-1 declaration contract |
| `docs/plugin-development/schema.md` | External YANG schema declaration and join rules |
| `docs/architecture/core-design.md` | Section 19 component import boundaries |
| `ai/rules/plugins.md` | Stage-1 purity, text sanitization, and interactive declaration rules |

## Key files

- `stage1_checks.go` — Single ordered `stage1Checks` table, `Site`, `CommandRouting`, `LiveSink`, `RefuseDriverChecks`, `RefuseSinkChecks`, and `JudgeDeclaration`
- `stage1_validators.go` — Pure Stage-1 validators (`ValidateDrainDecl`, `ValidateDoctorCheckDecls`, `ValidatePipeDecls`, `ValidateShapeDecls`, `ValidateTimeoutDecls`, `ValidateFailureDecls`, `ValidateExampleDecls`, `ValidateCommandDeclarations`, `ValidateResolverCacheDecls`, `ValidateReplayFenceDeclaration`, `ValidateDriftSubsystemDecls`, `ValidateRoutingDistanceDecl`, `ValidateEnricherDecls`, `ValidateCommandName`, `ValidateInteractiveDecls`)
- `stage1_commands.go` — `RefuseUnservedCommandNodes`, `RefuseNodelessCommands`, `DeclaresConfig`, `LongestReach`, and `CommandReaches`
- `stage1_help.go` — `RefuseUnsummarizedCommandNodes` and `RefuseNodeHelp`
- `stage1_providers.go` — `ValidateProtocolProviderDecls`, `ProtocolProviderFromDecl`, and `RegisterPluginProtocolProviders`
- `stage1_schema.go` — `RefuseChangedSchema`, `SchemaDifference`, `DeclaredModules`, and `ModuleDifference`
- `stage1_cycle.go` — Pure selected-edge dependency graph and cycle path detection (`SelectedEdgeGraph`, `PathReaches`, `DependencyCycleError`)
- `early_stage1.go` — Pre-parse external plugin declaration reader (`HoldDeclaredPlugins`, `DeclaredSpawner`, `EarlyDeclaration`, `StageTimeoutFromEnv`)
- `schema.go` — `SchemaRegistry`, `Schema`, `RegisteredRPC`, and `RegisteredNotification`
- `external_roots.go` — Running external plugin config root tracking (`RecordExternalConfigRoots`, `ForgetExternalConfigRoots`, `ExternalConfigRoots`, `SetExternalConfigRootsForTest`)
- `external_schema_report.go` — `SchemalessRefusal`, `ReportUndeclaredSchema`, `ReportRefusedSchema`, and `RefusalParts`
- `doctor_codes.go`, `register.go` — Schema diagnostic codes (`doctor-plugin-schema-*`) and `init()` registration into `diagnostic` and `plugin.SetDeclarationJudge`
