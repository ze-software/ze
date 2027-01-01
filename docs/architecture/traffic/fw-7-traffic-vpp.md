# VPP Traffic-Control Backend

A second traffic-control backend beside kernel, registered as
`traffic.RegisterBackend("vpp", ...)`, programming VPP policers from the same
`traffic-control { }` config the kernel backend consumes.

The test seam and the context plumbing are in
[backend hardening](fw-7b-backend-hardening.md). DSCP policing and multi-class
steering, which this design rejected, landed later in
[the VPP traffic follow-up](followup-vpp-traffic.md).

## Exact or reject

<!-- source: internal/plugins/traffic/vpp/verify.go -- backend verifier -->
<!-- source: internal/component/traffic/backend.go -- Verifier, RegisterVerifier, RunVerifier -->

If a backend cannot apply EXACTLY what the operator's config asks for, the
verifier fails at commit with a clear error. No silent approximation, no
truncation, no best-effort mapping. The rule is `ai/rules/protocol.md`, and it
was codified from this work's review findings.

Five silent approximations were found in review here:

| What shipped in a draft | Why it was silently wrong |
|--------------------------|---------------------------|
| `egressMapFromPrioClasses` | discarded classes beyond 256 |
| a DSCP-filter path | each filter issued its own `QosEgressMapUpdate`, so only the last entry survived |
| `filter protocol` | the classify table was never attached to an interface |
| `filter dscp` | QoS mark with no ingress `QosRecordEnableDisable` |
| multiple policers on the output feature arc | they run IN SERIES per packet, so "fast class 10 Mbps, slow class 1 Mbps" becomes "everything at 1 Mbps" |

The last one is the most insidious shape of this bug: tests pass, the verifier
accepts, the backend programs VPP successfully, the operator sees "commit
applied", and the runtime behavior is wrong. Only reasoning about VPP's
feature-arc semantics exposed it.

**"Tests compile and pass" is not proof a backend feature works.** The unit tests
for `egressMapFromPrioClasses` and `protocolMatchBytes` passed on a translation
that was structurally wrong at the VPP API layer. A unit test validates the
translator's internal consistency, never that its output is what the external
system acts on. For a backend talking to an external system, the test must
exercise that system or the reviewer must read its semantics.

**The ingress policer is rejected under this rule.** `InterfaceQoS.Ingress`
carries a per-interface upload rate that the kernel backend installs as a
`matchall` filter with a `police` action on the `clsact` ingress hook. VPP binds
policers to the egress output arc, and to the ingress classify pipeline for
classes that carry a steering filter, so there is no faithful translation of an
interface-wide upload rate here. `Verify` refuses it at commit and
`applyWithOps` refuses it again, before it changes VPP, for a caller that reached
`Apply` without passing through `OnConfigVerify`. Programming the egress half and reporting
success would reproduce, one backend over, the exact defect the ingress policer
was built to close.

<!-- source: internal/plugins/traffic/vpp/verify.go -- errIngressPolicerNotSupportedByBackend -->

### A per-backend verifier, not a YANG gate

The YANG `ze:backend` gate annotates LEAVES, not enum values. "Reject
`qdisc hfsc` and accept `qdisc htb`" needs per-value logic.
`traffic.RegisterVerifier` and `RunVerifier` are called from `OnConfigVerify`
after the schema gate passes. Any future backend that accepts a subset of what
the schema permits uses the same hook.

**`ze config validate` (offline) does not invoke plugin `OnConfigVerify`
callbacks.** A `.ci` test for a verifier-driven rejection must run the daemon,
not the offline CLI.

## Recording config on a missing connection

<!-- source: internal/component/traffic/backend.go -- ErrBackendNotReady -->
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- backend.Apply -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- source: internal/component/traffic/reapply.go -- CodeDoctorTrafficPending, ReapplyBackend, raisePendingTraffic, clearPendingTraffic -->
<!-- test: internal/component/traffic/reapply_test.go TestTrafficWithoutVPPIsRecorded -->
<!-- test: internal/plugins/traffic/vpp/apply_test.go TestApplyWithoutVPPAnswersAtOnce -->

When VPP is not connected at the start of `Apply`, the VPP backend returns
`traffic.ErrBackendNotReady` (wrapped with `traffic.DataplaneUnreachable`)
immediately with no polling wait. At startup (`OnConfigure`) or at a commit
(`OnConfigApply`), the traffic component records the desired configuration in
`engineState.active`, answers success without blocking, and raises
`doctor-traffic-pending`. When VPP connects and the interface component emits
`iface.FollowDataplaneRestored`, `ReapplyBackend("vpp")` applies the recorded
configuration and clears `doctor-traffic-pending`.

Because `ErrBackendNotReady` also satisfies `ErrDataplaneUnreachable`, a commit
that switches away from VPP while VPP is disconnected is never held by the
absent VPP: `emptyBackend` proceeds, reports `doctor-traffic-left-behind`, and
clears `doctor-traffic-pending` once the new backend takes over.

Traffic control holds no VPP links admin down: packets forwarded without rate
limiting are not a firewall exposure. Verify still runs at commit time even when
VPP is not connected.

## The policer plugin

VPP v26.06 serves policers from `policer_plugin.so`, and Ze writes
`plugin default { disable }` in the startup.conf of a VPP it starts. This
backend therefore registers the startup feature `traffic-policer`, which loads
the plugin whenever an active `traffic control` block selects `backend vpp`.
The configured interfaces do not decide, because the first apply lists VPP's
policers to remove the ones an earlier Ze left. `ze doctor` reports a running
VPP without the plugin as `doctor-vpp-traffic-policer-plugin`.
<!-- source: internal/plugins/traffic/vpp/register_startup.go -- init, policerPluginRequired -->
<!-- test: internal/plugins/traffic/vpp/startup_test.go TestTrafficConfigEnablesPolicerPlugin -->

VPP loads plugins only when it starts. The commit that selects this backend
restarts a VPP that Ze started, unless a firewall `limit-rate` or PPPoE access
already loaded the plugin.

## State ownership

<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyAll, applyInterface, reconcileRemovals -->

The traffic component's reactor holds `previousCfg` and calls `Apply(desired)`
with the full new state. The backend tracks which policer names it bound to which
interface, so it can diff and remove what the new state no longer references.
Neither layer duplicates the other's state.

Each `Apply` opens and closes its own GoVPP channel. The backend holds the
connector accessor and its last successful binding trackers, not a channel.
This matches fibvpp's per-call channel pattern.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- backend, Apply -->

### A Ze restart against a running VPP

Startup discovers live policers through `PolicerDump`. Its `PolicerDetails`
reply has a name and configuration but **no policer index**. `PolicerDumpV2`
returns the same reply type, so switching dump versions does not supply one.
The backend cannot adopt an index from dump order.
<!-- source: internal/plugins/traffic/vpp/ops_linux.go -- dumpPolicers -->

Before the first apply, Ze unbinds and deletes discovered names in its
`ze/<interface>/<class>` namespace. This includes names still in the config:
`PolicerAddDel(IsAdd=true)` creates, it does not update an existing name.
The apply then recreates desired policers and records the returned indices.
Foreign names are not deleted. An unbind or delete failure aborts startup
rather than declaring cleanup successful.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- cleanupStartupOrphans, applyInterface -->

Classify tables have no name. Every session this backend writes carries the
opaque index `0x5a655443`, so the first apply asks VPP for its tables and their
sessions, takes each tagged table out of the slots of every interface, and
deletes it. This comes before the policers, because the sessions name them. A
table with no tagged session is another owner's and stays.
<!-- source: internal/plugins/traffic/vpp/classify_linux.go -- removeOrphanTables -->
<!-- source: internal/plugins/traffic/vpp/ops_classify_linux.go -- steerTables, steerSessionTag -->
<!-- test: internal/plugins/traffic/vpp/scenarios_linux_test.go TestScenarioZeRestartOnALiveVPP -->

This retains the existing exclusive-interface ownership assumption: a Ze-owned
name identifies an interface whose policing Ze manages. VPP 26.06's output
unbind clears that interface's slot without checking which policer occupies it.
Unrelated names and interfaces remain untouched, but another writer replacing
policing on the same managed interface is not protected by this API.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- cleanupStartupOrphans, ifaceNameFromPolicerName -->

This reconciliation has an unpoliced interval between unbind and rebind.
It is not index-preserving adoption or an atomic replacement. Startup cleanup
precedes the apply undo list, so a later failure does not restore the removed
startup objects. Same-process updates use `PolicerUpdate` after confirming that
the cached index still names the intended policer.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyWithOps, applyInterface -->

The corrected daemon-restart proof exposed duplicate creation on pinned amd64
VPP 26.06. The earlier v25.10 apply evidence did not prove real Ze replacement:
stopping a `docker exec` client had left its daemon and VPP state alive.
The source correction needs a fresh full `./le test deployment vpp` run.
<!-- source: internal/le/test/deployment/vppevidencerun.go -- runTrafficInterface -->

### Undo list for a partial failure

New policers, output bindings, classify tables and sessions append undo closures
to a per-Apply list. Before updating an existing policer, its indexed ownership
readback also captures the actual live configuration. On failure, undo runs in
reverse and restores that configuration in place, without deleting the existing
policer. Prior tracked classify bindings and migrated or renamed output bindings
are also restored. A successful output-class rename retains the new binding
while deleting the old policer: VPP has one output slot per interface, so
unbinding the old name would clear the replacement too. Every recovery error
is returned alongside the original apply error; recovery is not an atomic
dataplane transaction and may itself fail.

The component journal records its undo only after `Apply` succeeds, so the
backend undoes its own failed `Apply`, and the component does not undo it again.
The kernel backend does not undo its own: see
[undoing a failed commit](#undoing-a-failed-commit). The removal of the previous state is on
the same list: a slot it released is filled again.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyWithOps, applyInterface, undoApply -->

Ze no longer knows that VPP holds the previous config in each of these cases:

- a step of the undo fails;
- a reply does not come in time, or the connection breaks under a request;
- an output bind fails between its requests;
- the output slot of a deleted policer cannot be emptied;
- the removal deleted a table or a policer and then failed;
- the startup cleanup, which has no undo, removed what an earlier Ze left.

A request that GoVPP refuses to send (`core.ErrNotConnected`) had no effect and is
not such a case.
<!-- source: internal/plugins/traffic/vpp/answer_linux.go -- connectionBroke, noAnswer -->
<!-- test: internal/plugins/traffic/vpp/answer_linux_test.go TestRemovalOverABrokenConnectionSaysTheConfigIsLost -->

It then forgets its trackers, the memory of the slots of deleted interfaces
included, and the next apply starts as the first one of a new Ze does: it asks VPP
and removes what it finds. The error wraps
`sdk.ErrRunningConfigLost`, so the transaction rollback calls the component, and
the component makes that next apply with the previous config. The backend keeps no
copy of that config. When no commit made the apply, at startup or after a VPP
restart, only the cause is reported, because nothing rolls back.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- undoApply, errPreviousDeleted -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- source: internal/component/traffic/reapply.go -- outsideCommit -->
<!-- test: internal/plugins/traffic/vpp/removal_linux_test.go TestRemovalThatLosesThePreviousConfigSaysSo, TestFailedApplyAfterTheStartupCleanupSaysTheConfigIsLost -->
<!-- test: internal/component/traffic/reapply_test.go TestTrafficRollbackOfALostConfigAppliesTheOneThatRan, TestReapplyBackendPromisesNoRollback -->

An output bind of unknown result is released before its new policer is deleted,
because VPP keeps the index of a deleted policer in the slot and reads it for
every packet.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyInterface, mayHaveTakenEffect -->
<!-- source: internal/plugins/traffic/vpp/restored_linux.go -- forgetApplied -->
<!-- test: internal/plugins/traffic/vpp/scenarios_linux_test.go TestScenarioOutputBindOfUnknownResult -->

### Removing the previous state

VPP checks neither that a table has left every slot nor that no slot or session
names a policer, so the order is fixed: the output and classify slots, then the
tables, then the policers of the classes that are gone. An object that VPP does
not let go of stops the removal and fails the apply, and the undo list puts the
previous config back. An object VPP no longer holds is logged and passed over.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- reconcileRemovals, releaseOutputs -->
<!-- source: internal/plugins/traffic/vpp/classify_linux.go -- releaseClassifyTables, releaseClassify -->
<!-- test: internal/plugins/traffic/vpp/removal_linux_test.go TestRefusedRemovalPutsThePreviousConfigBack, TestRefusedTableDeletePutsThePreviousConfigBack -->
<!-- test: internal/plugins/traffic/vpp/scenarios_linux_test.go TestScenarioFailedRemovalIsFinishedNextTime, TestScenarioRemovalOfWhatIsAlreadyGone -->

VPP gives the index of a deleted policer to the next one it creates, and
`PolicerDel` takes only an index. So the backend reads which policer has the
index before each delete, and leaves one with another name alone. When someone
deleted Ze's policer by hand, the unbind answers `NO_SUCH_ENTRY` and the slot
keeps the index. The policer also stays on for bridged output, in the L2 output
bitmap of the interface, which only an unbind clears (`policer_input`, VPP
v26.06). The backend therefore makes a policer of the same name that drops
nothing, releases the output with it, and deletes it. When that fails, the
removal fails.
<!-- source: internal/plugins/traffic/vpp/ops_linux.go -- policerDelete, policerOutput, clearStaleOutput -->
<!-- test: internal/plugins/traffic/vpp/answer_linux_test.go TestRemovalEmptiesTheSlotOfADeletedPolicer, TestRemovalThatCannotEmptyTheSlotFails -->
<!-- test: internal/plugins/traffic/vpp/removal_linux_test.go TestRemovalSparesAForeignPolicerAtAReusedIndex, TestRemovalPassesOverAPolicerDeletedMeanwhile -->

### The output policer runs once

An interface has one output policer slot, but each `PolicerOutput` bind adds the
policer node to the `ip4-output` and `ip6-output` arcs again. A packet then meets
the policer once for each bind and gets a fraction of the rate. After each bind
the backend takes the node off both arcs until VPP says it is gone, and puts it
back once.
<!-- source: internal/plugins/traffic/vpp/ops_linux.go -- policerOutput, clearOutputFeature -->
<!-- test: internal/plugins/traffic/vpp/scenarios_linux_test.go TestScenarioReappliesKeepOneOutputPass -->

### An interface that is made again

An interface that is deleted and made again keeps its name and can get another
index. VPP writes the output slot of an index on an unbind without checking that
the slot exists, so the backend remembers the index of each bind and unbinds only
there. VPP keeps the classify slot of a deleted interface, and only the table in
it can clear it. The backend therefore keeps that table until an interface has
the index again.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- boundOutputAt -->
<!-- test: internal/plugins/traffic/vpp/scenarios_linux_test.go TestScenarioInterfaceMadeAgain, TestScenarioFailedApplyAfterTheIndexChanged -->

This memory ends with the Ze process, and with an apply after which Ze no longer
knows what VPP holds (`forgetApplied`). When an interface is deleted and its
memory then ends, the next apply deletes the table and cannot clear the slot, because VPP
refuses a request for an index with no interface. A later interface that gets
the index can then be refused as already holding a table, until VPP restarts.

### After a VPP restart or adoption

A VPP that restarts while Ze runs holds no policer, and a form-1 adoption
(`vpp/adopted`) after a fenced connection loss must also settle any unknown
apply outcomes against the same process. The backend follows the interface
component (`iface.FollowDataplaneRestored`, which covers `vpp/connected`,
`vpp/reconnected`, and `vpp/adopted`) rather than subscribing directly before
interfaces are restored. It then calls `traffic.ReapplyBackend("vpp")`, which
gives the backend the running config again. The lock of that call is the one
the configure, apply and rollback handlers hold, so a commit in progress ends
first.
<!-- source: internal/plugins/traffic/vpp/restored_linux.go -- followRestoredInterfaces, followRestoredInterfacesOn -->
<!-- source: internal/component/iface/restored.go -- FollowDataplaneRestored -->
<!-- source: internal/component/traffic/reapply.go -- ReapplyBackend, engineState -->
<!-- test: internal/plugins/traffic/vpp/restored_linux_test.go TestTrafficVPPAdoptedReappliesConfig -->

Each Apply first asks whether the connected VPP is the process its remembered
indexes came from (`incarnation.Tracker`). For another process it forgets the
policer and classify indexes: there they name nothing, or a table of another
owner. When only the API connection was lost, the same process keeps them, and
they are the only handle on its anonymous classify tables. An answer that cannot
be had counts as another process.
<!-- source: internal/component/vpp/incarnation/incarnation.go -- Tracker -->
<!-- source: internal/plugins/traffic/vpp/restored_linux.go -- forgetRestartedProcess -->
<!-- test: internal/plugins/traffic/vpp/restored_linux_test.go TestApplyAfterAVPPRestartStartsFromNothing -->

A VPP that refuses its traffic control back is reported as
`doctor-traffic-reapply`, and the next apply that succeeds clears the finding.
<!-- test: internal/component/traffic/reapply_test.go TestReapplyBackendReportsAFailureUntilItIsRepaired -->

### Undoing a failed commit

The two backends leave different things behind when `Apply` fails, and
`OriginalStateRestorer` is what tells them apart:

| Backend | A failed `Apply` | Who puts the previous config back |
|---------|------------------|-----------------------------------|
| `kernel` | the interfaces before the failure run the new config; none does when an interface [cannot be served](#an-interface-that-cannot-be-served) | the component, in the transaction rollback: it releases the interfaces only the new config has (`RestoreOriginal`), then applies the previous config |
| `vpp` | undone by the backend, or `sdk.ErrRunningConfigLost` | the backend; on that error, the component in the transaction rollback |

A rollback after a successful `Apply` uses the same helper, because the kernel
`Apply` leaves an interface it is not given as it is. The previous config becomes
the active one before the attempt, so a VPP that reconnects after a failed rollback
does not get the refused config. An undo that applied it clears
`doctor-traffic-reapply`.

The component never undoes a failed apply on the spot. The interface component
applied before it, so a config name still selects the device of the refused commit:
with a `mac match` changed from one card to another, an undo there would shape the new card
with the previous config and release the old one. A device that the commit deleted would
not be back either. The transaction undoes the interface changes first, and only
then sends its rollback to the plugins, so the undo finds the earlier names and
devices. The apply error wraps `sdk.ErrRunningConfigLost`, which makes the SDK call
the rollback handler, but keeps the message of its cause (`undoOwedError`). An undo
that fails there fails the rollback, which restarts the plugin.
<!-- source: internal/component/traffic/leave.go -- undoOwedError -->
<!-- test: internal/component/traffic/rename_undo_test.go TestTrafficFailedCommitThatMovesAnEntryIsUndoneOnItsFirstDevice, TestTrafficRollbackOfAnEntryThatMovedShapesItsFirstDevice -->
<!-- test: internal/plugins/traffic/netlink/rename_linux_test.go TestHalfDoneMoveIsUndoneOnceTheNamesAreBack -->
<!-- test: internal/component/traffic/leave_undo_test.go TestReapplyBackendAfterAFailedRollbackAppliesTheEarlierConfig, TestTrafficUndoThatAppliesTheConfigClearsTheReapplyFinding -->
<!-- source: internal/component/traffic/leave.go -- putBack, releaseInterfaces -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- test: internal/component/traffic/leave_test.go TestTrafficFailedKernelApplyPutsThePreviousConfigBack, TestTrafficRollbackReleasesTheInterfacesTheCommitAdded, TestTrafficFailedApplyIsNotUndoneTwice -->

### An interface that cannot be served

Such an interface fails a commit as a whole. It fails no start of Ze, no undo and
no reapply after a VPP restart: only that interface stays without limits, and the
others get theirs ([Ze always starts](../core-design.md#design-decisions), the row
of 2026-11-26).

| The interface | The error of `Apply` | Backend | Finding | Its fix |
|---------------|----------------------|---------|---------|---------|
| does not exist, or its selector finds no device or several | `traffic.MissingInterfaceError` | both | `doctor-traffic-interface-missing` | the command that deletes the entry |
| has a root qdisc that Ze [could not put back](tc-original-qdisc-restore.md#roots-that-ze-refuses), or a filter of somebody else where Ze puts its upload limit | `traffic.RefusedInterfaceError` | `kernel` | `doctor-traffic-interface-refused` | the `tc qdisc` or `tc filter` command that makes it usable |

No other failure answers either error. `Apply` is strict, and `applyPresent` is what
goes on: it reads those errors, leaves the interfaces out and applies again. Any other
error fails the start, the undo or the reapply.

The kernel backend looks up every interface, and then checks and records every root and
every upload limit, before it changes the first one. The commit releases the interfaces it removes after `Apply`, for
the same reason: a commit that names such an interface changes nothing in the kernel.

| Step | `kernel` | `vpp` |
|------|----------|-------|
| 1 | one `Apply` of the whole config, again without the interfaces it named | the same, one missing interface at a time |
| 2, after another error | one `Apply` for each interface, so one that fails does not stop the others | nothing: an `Apply` of one interface would remove the others |
| 3 | releases the device a refused commit moved a left-out entry to | nothing: `Apply` removed it |

The whole config goes first because two entries can exchange their devices. One by
one, the first entry releases the device it leaves before the second one takes it,
and that device has no limits in between.

Each interface left out has an error line in the log and a warning on the report
bus, both under the code of its case and with its fix. `ze doctor` shows the warning.
It stays until an apply limits the interface or no longer has its entry, so an apply
that fails for another reason does not withdraw it.

Both messages send the operator to a commit and not to a restart of the plugin. A
restart closes the backend, so every L2TP and PPPoE session has no limit until the
shaper applied it again. `doctor-traffic-reapply` does name the restart: only the VPP backend raises it,
and that backend refuses the upload limit that each session has, so it holds no limits
of a session.
<!-- source: internal/component/traffic/leave.go -- MissingInterfaceError, applyPresent, applyLeavingOut, applyOneByOne, reportMissing -->
<!-- source: internal/component/traffic/refused.go -- RefusedInterfaceError, reportRefused, clearLeftOut, limitLater -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- subscriberQoS -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- Apply, findLinks, recordOriginals -->
<!-- test: internal/component/traffic/refused_test.go TestTrafficStartLeavesARefusedInterfaceOut, TestLeftOutFindingsNameNoRestart, TestLeftOutFindingOutlivesAnotherFailure, TestLeftOutInterfaceHasOneFinding, TestTrafficCommitWithAMissingInterfaceReleasesNothing -->
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyAll -->
<!-- test: internal/component/traffic/start_test.go TestTrafficStartLimitsTheInterfacesThatExist, TestTrafficFullStateBackendRunsWithoutAMissingInterface, TestTrafficUndoOfAnExchangeKeepsBothDevicesShaped -->
<!-- test: internal/component/traffic/missing_undo_test.go TestTrafficFailedCommitIsUndoneWithoutAMissingDevice, TestTrafficAcceptedCommitIsUndoneWithoutAMissingDevice, TestTrafficUndoReleasesTheNewDeviceOfAMissingOne, TestApplyPresentGivesAFullStateBackendWhatExists -->

### Leaving the backend

`Close` removes nothing from VPP. So a commit that deletes the block or chooses
another backend first applies an empty config to this one, which removes its
policers and tables, and then closes it.

| VPP's answer | The commit |
|--------------|------------|
| it removes them | goes on |
| it refuses | fails, and the previous config stays, as for a class VPP does not let go of |
| none: not connected, no reply in time, or a broken connection | goes on, and `doctor-traffic-left-behind` is reported |

A VPP that does not answer is usually one that is stopped, and holds no policer
then. If the process still runs, it can still limit traffic, and a restart of VPP
removes that. The report is an event and not a warning, because Ze no longer
watches that VPP and could not clear it. The backend marks such an error with
`traffic.DataplaneUnreachable`.

The commit waits 5 seconds for VPP (`emptyTimeout`), half of the apply budget of
the plugin. The rest is for the backend that takes its place. The bound is a
context deadline, which the VPP backend holds on its channel
([the deadline of the caller](fw-7b-backend-hardening.md#the-deadline-of-the-caller)).

The kernel backend needs no emptying, because its `Close` restores every
interface. When that fails for an interface, the commit goes on too, and
`doctor-traffic-left-behind` names the interface. Its fix is the one of the
`ShapedInterfaceError`, which removes
[what is left there](tc-original-qdisc-restore.md#a-device-that-cannot-be-restored-keeps-its-snapshot):
Ze's root, Ze's ingress policer, or both. A commit that is undone reports
nothing, because the kernel backend comes back with its snapshots.
<!-- source: internal/component/traffic/leave.go -- emptyTimeout, reportUnrestored, ShapedInterfaceError -->
<!-- test: internal/component/traffic/leave_undo_test.go TestEmptyBackendWaitsForItsOwnBound, TestTrafficLeavingTheKernelReportsWhatStaysShaped, TestTrafficKernelComesBackWhenItsReplacementIsUndone -->
<!-- source: internal/component/traffic/leave.go -- emptyBackend, reportLeftBehind, DataplaneUnreachable -->
<!-- source: internal/plugins/traffic/vpp/answer_linux.go -- unreached -->
<!-- test: internal/component/traffic/leave_test.go TestTrafficLeavingABackendEmptiesIt, TestTrafficLeavingAnUnreachableBackendSucceedsAndSaysSo, TestTrafficBackendThatRefusesToBeEmptiedFailsTheCommit, TestTrafficFailedLoadAfterEmptyingPutsTheConfigBack -->

The engine reports the same finding when it stops, or fails to start, and its `Close`
cannot give an interface back.
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- test: internal/component/traffic/leave_undo_test.go TestTrafficStopReportsWhatStaysShaped -->

For VPP, a stop of Ze is not such a commit: the policers stay, and the next Ze takes them
over ([a Ze restart](#a-ze-restart-against-a-running-vpp)).

### Rolling back a commit that changed the backend

Loading a backend closes the one before it, so a commit that changes the backend
records that as a journal step of its own. The rollback empties the new backend,
loads the previous one again and gives it the previous config. A new backend that
fails its load or its apply is undone there too, and until then it stays loaded. A
rollback that fails restarts the plugin.

A commit never loads a backend over itself. A new kernel instance would read the
stored snapshots before the `Close` of the old one restores and removes them.
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- test: internal/component/traffic/reapply_test.go TestTrafficRollbackOfABackendChangeRestoresTheBackend, TestTrafficRefusedBackendChangeKeepsTheRunningBackend -->
<!-- test: internal/component/traffic/rename_undo_test.go TestTrafficRefusedFirstCommitDoesNotLoadItsBackendTwice -->

### Session limits after a backend is loaded

`Close` of the kernel backend also removes the rate limit of every L2TP and PPPoE
session. So the engine runs the callbacks of `RegisterBackendObserver` once after a
loaded backend took its first config, and once after the engine stopped, or failed to
start, and closed its backend. A stop of Ze runs none, because it would report every
session. The engine runs them outside its locks. The subscriber shaper registers one,
applies the limit of every session again, and reports each limit that it cannot apply
as `doctor-l2tp-shaper-not-applied`. With no backend loaded, that is each session.
A limit counts as applied only for the backend that accepted it. So between the load
and the callback, no session has one, and the shaper confirms no RADIUS rate.

With a backend loaded, the shaper first clears its `doctor-l2tp-shaper-not-restored`
warnings. The `Close` before and `RestoreLeftovers` tried those interfaces again, and
the engine reports what is still left as `doctor-traffic-left-behind`.
<!-- source: internal/component/traffic/backend.go -- RegisterBackendObserver -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- applyOwnedRates, heldQoS -->
<!-- test: internal/component/traffic/backend_observer_test.go TestTrafficObserversRunOncePerLoadedBackend, TestTrafficObserversRunWhenTheEngineStops, TestTrafficObserversDoNotRunAtDaemonStop -->
<!-- test: internal/component/l2tp/plugins/shaper/owned_rates_test.go TestShaperAppliesLimitsAgainOnALoadedBackend, TestShaperReportsTheLimitsAFailedTrafficStartLost -->

## Traps

<!-- source: internal/plugins/traffic/vpp/binapi_imports.go -- blank-import anchor -->

- **A one-rate policer carries no excess rate or burst.** VPP refuses a 1R2C
  policer whose EIR or EB is not zero, so a TBF class sends both as zero. The
  verifier builds the same policer, so a rate above 4,294,967,295 kbit/s is
  refused at commit.
- **`PolicerAddDel` returns a new `PolicerIndex`, and `PolicerDel` takes that
  index, not the policer name.** The backend tracks `(name, index)` pairs.
- **`QosEgressMapUpdate` replaces the whole map.** Two DSCP filters on one
  interface, each pushing its own single-entry update, leave only the last one.
  Aggregate at the interface level and push once per interface. An isolated unit
  test does not see this.
- **`fmt.Sscanf` does not support `%[...]` character classes.** A composite
  string key parsed with `fmt.Sscanf(key, "%[^|]|%d", ...)` fails at runtime with
  `bad verb '%['`. Use a typed struct key.
- **Vendored GoVPP does not include every binapi package.** `policer`,
  `policer_types`, `qos` and `classify` were absent at v0.13.0. The fix is a
  blank-import anchor file (`binapi_imports.go`) and then `go mod vendor`. The
  anchor file is permanent, because a non-Linux build does not reference those
  packages through `backend_linux.go`.
