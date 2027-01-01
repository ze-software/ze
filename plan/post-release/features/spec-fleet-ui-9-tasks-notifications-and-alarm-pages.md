# Spec: fleet-ui-9 -- Tasks, Notifications, Live Updates and the Alarm Pages

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | web, fleet, cli |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Thomas ruled on 2026-11-23 that the fleet features of the first release are reached through commands on every command surface, and that their web pages, the hub's task model and panel, notifications and live page updates come after the first release (`ai/META-DECISIONS.md`, "Goal and scope"). Split out of `spec-fleet-ui-5-alarm-list` (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`) and `spec-fleet-ui-8-alarm-causes` (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`, "Alarm causes"), which keep the alarm model and its commands; existing supported behavior and its obligations remain required. |
| RFC gaps | - |
| Depends | spec-fleet-ui-5-alarm-list (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`), spec-fleet-ui-8-alarm-causes (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`, "Alarm causes"), spec-fleet-ui-2-estate-tree-and-device-tables (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), spec-fleet-1-device-registry (closed 2026-11-25), spec-fleet-3-audit-trail (closed 2026-11-28), spec-fleet-4-inventory-health (closed 2026-11-26), spec-fleet-8-metric-history (closed 2026-11-27), spec-fleet-9-device-command-relay (closed 2026-12-31; documented in `docs/architecture/fleet-config.md`) (packages 15a and 15b only: Run diagnostic) |
| Phase | 9/9 of plan/post-release/features/spec-fleet-ui-0-umbrella.md |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

**Re-read after compaction:** this file, `plan/post-release/features/spec-fleet-ui-0-umbrella.md`,
`spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`),
`docs/architecture/fleet-alarms.md` (`spec-fleet-ui-5-alarm-list` and `spec-fleet-ui-8-alarm-causes`, closed 2026-11-27),
`docs/architecture/fleet-interface.md`.

## Task

Make what the hub is doing, and what is wrong in the estate, visible on the
fleet pages at all times. Nothing the hub does to a device is invisible, and
nothing that is wrong has to be discovered by opening devices one by one.

This spec was cut out of `fleet-ui-5` and `fleet-ui-8` on 2026-11-23, when
Thomas ruled that the fleet features of the first release are reached through
commands on every command surface, and that their web pages, the hub's task
model and panel, notifications and live page updates come after it
(`ai/META-DECISIONS.md`, "Goal and scope"). The split preserved the original
acceptance criteria; the table "Where each part came from" names its source.
The alarm model, its kinds, `show fleet alarm`, `show fleet alarm history`, the
alarm causes, their refusals, `hidden-behind` and the `hidden` filter are the
two release specs' and are in the code today. This spec shows them on the pages
and reads them from the hub: it computes no alarm and no hiding of its own.

It holds four things, each with the hub-side model it needs, the commands that
expose it on every command surface, and its pages:

1. **Tasks.** Every operation the hub performs on devices is a task an operator can watch, open and, where possible, cancel.
2. **Alarm pages.** The alarms `fleet-ui-5` derives, and the hiding `fleet-ui-8` computes, shown on the Alarms tabs, the Alarms card, the tree badges, the toasts and a row's side panel.
3. **Notifications.** Toasts about the operator's own actions and current view.
4. **Live updates.** Trees, tables, cards, the task panel and toasts change as the estate changes, without a reload.

### Where each part came from

| Part | Source spec | Source section or AC |
|------|-------------|----------------------|
| Tasks, its places and its rules | `fleet-ui-5` | "Tasks" |
| Alarm pages | `fleet-ui-5` | "Alarms", "Where alarms appear" and the side panel paragraph |
| Alarm causes on the pages | `fleet-ui-8` | The page rows of "Where a hidden alarm appears", the "What the operator is told" column of the move table, the count rule, the `has:cause` and Alarms card rows of "What this spec changes in `fleet-ui-5`" |
| Notifications | `fleet-ui-5` | "Notifications" |
| Live updates | `fleet-ui-5` | "Live updates" |
| The task commands ("Commands this spec adds" says how they are respelled) | `fleet-ui-5` | "Commands this spec adds" |
| AC-1, AC-2, AC-3, AC-5, AC-6, AC-7 | `fleet-ui-5` | The same identifiers |
| AC-4 | `fleet-ui-5` AC-4 | Its page part; the command part stays as `fleet-ui-5` AC-4 |
| AC-8 | `fleet-ui-5` AC-8 | Its `show fleet task` part |
| AC-9 | `fleet-ui-5` AC-8 | Its "same data as the pages" clause, for the alarms |
| AC-10, AC-11, AC-12, AC-13 | `fleet-ui-8` AC-1, AC-2, AC-3, AC-4 | Their page parts; the command parts stay in `fleet-ui-8` under the same identifiers |
| AC-14 | `fleet-ui-8` AC-9 | Whole |
| AC-15 | `fleet-ui-8` AC-10 | Its page part |
| AC-16 | `fleet-ui-8` AC-12 | Whole |
| AC-17 to AC-32 | This spec, added at the design repairs of 2026-12-27 | They state bounds, restarts, rights, versions, unknown values and devices with nothing to receive, which the first design left open. They narrow no earlier criterion |
| AC-33 | The devices table of `fleet-ui-0` and `fleet-ui-2`, which offer Run diagnostic on the ticked devices | No child built its form or its command. `fleet-9` gives the batch and the task kind |
| AC-34, AC-35, AC-36 | This spec, added on 2026-12-27 after its review | They say who may start a tool, who may read its answers, and what the task of a typed `label` keeps. AC-33 lost the typed command: a rule of Thomas lets no page but the console send one |
| AC-37 | This spec, added on 2026-12-27 after its review | The three sample entries of the prototype offer `show version` and `show health`. Without a declaration of each, a device that runs no BGP could not be asked for them |
| C-1 | `fleet-ui-8` O-4 | Whole |
| R-1 | `fleet-ui-8` R-2 | Whole |
| `test/web/fleet-alarm-cause.wb`, `TestAlarmCountsMatchTheirRows` | `fleet-ui-8` | "Wiring Test", "🧪 TDD Test Plan" |
| `test/web/fleet-task-progress.wb`, `test/web/fleet-live-device-state.wb` | `fleet-ui-0` | Phase 5's tests, now this phase's |

### Tasks

A task is one operator-started or hub-started operation on one or more devices.

| Field | Meaning |
|-------|---------|
| Identifier | Unique on the hub, shown in the monospace font, with a copy control. `task-` and a number that grows and is never reused, also after a restart ("Task numbers") |
| Kind | Configuration push, rollout batch, diagnostic run, divergence resolution, relayed command batch, software update |
| Actor | The hub user who started it, or the hub itself |
| Targets | The devices, and the estate or group node they were chosen from |
| State | Pending, Running, Waiting, Succeeded, Failed, Canceled, Partly failed |
| Progress | Devices finished over devices targeted. A device the task waits for is not finished, and is counted beside the figure: "3 of 5, 2 waiting" |
| Started, ended | Times; duration once ended |
| Per-device result | For each target: state, the device's answer or refusal, duration |

Where tasks appear:

| Place | What it shows |
|-------|---------------|
| Header Tasks button | The count of running tasks; a dot in the error colour when a task failed since the panel was last opened |
| Task panel (opened from the button, 30rem wide, over the content) | Four tabs with counts: Running, Succeeded, Failed, All. Each task is a row with kind, target summary, a progress bar and the actor; it expands to its per-device results. A Waiting task is under All, in the neutral colour: it is not running and it did not fail |
| Tasks tab of the estate, a group node and a device | The umbrella's table stack over the tasks that targeted that object: kind, targets, state word, progress, actor, started, duration; side panel with the per-device results |
| `/fleet/tasks/` | The same table over every task |
| Tree rows and object headers | A spinner while a task targets the object |
| Toasts | One when a task the operator started ends: its kind, its result, and a link to it |

"Every task" on a page or in a command means every task the hub holds and the
caller may see: all active ones, and the finished ones retention keeps.

| Rule | Detail |
|------|--------|
| Retention | Running tasks are always kept. Finished tasks are kept to a configured count, oldest dropped, and survive a hub restart. "Task bounds" gives the count, the one case in which a finished task leaves earlier, and the tasks that wait, which the count does not touch |
| Restart | A task running when the hub stops is recorded as Failed with the reason "hub restarted", never left Running |
| Cancel | Offered while Pending or Running, for kinds that can stop. Devices already done keep their result |
| Retry | Offered on a Failed or Partly failed task: starts a new task over the failed devices only |
| Output | Each per-device result is bounded and escaped; a result too large is cut with a note saying so |
| Who sees an answer | A kind may name a right for it. Both kinds of the relay do: a device's answer, a refusal in its own words included, is shown only to a viewer who holds the relay's read class on that device now. The hub asks this for each result row, from the account's local profiles, in `show fleet task` as on the pages. Without the class the row shows its state and one line: "The answer needs the right to run read commands on this device". For a kind whose registration does not say who may see its answers, the row shows its state and the line "This kind of task does not say who may read its answers". A viewer who may read the device in the registry has not thereby the right to read what its commands print |
| Relation to the audit trail | The audit trail of `fleet-3` is the permanent record of who did what. A task is the live view of an operation and links to its audit entries |

#### The states of a target

| State | When | Shown as |
|-------|------|----------|
| Pending | Nothing was sent to the device yet, and the hub will send it without any further event. So is a device whose notice waits in the hub's queue ("The queue of notices"), however long that takes: a device that was not asked is never Failed for giving no answer | "Not started". The task counts them beside its figure: "37 of 50, 9 queued" |
| Running | The hub asked the device and has no answer. For a configuration this begins when a worker takes the notice from the queue to send it | "Running" |
| Waiting | The device is not connected. The hub has nothing to do until it connects, and the device then takes the change by itself. A divergence decision taken while every operator's place is used waits in the same way. So does a device, connected or not, whose change waits for a rollout ("A device with nothing to receive") | "Waiting for the device: it takes this version when it connects"; for a connected device, "Waiting for the device's answer"; for a rollout, "Waiting for a rollout" |
| Succeeded | The device's own answer, for the version this target wants, says so | Its answer |
| Failed | The device refused, or the hub could not tell it, or the hub has no version for it because its template cannot be rendered, or no answer came in the kind's time, or the hub stopped before it asked the device | The refusal or the reason; for the last, "not sent: the hub restarted" |
| Outcome unknown | The hub stopped after it asked the device and before it recorded an answer | "Unknown: the hub restarted while this device was working" |
| Replaced | Another target of the same device took its place: for a newer version, in a rollout's batch, or because a target that waits moved to another push task | "Replaced by a newer version", "Taken over by the rollout" or "Moved", with a link to the task that holds the other target when there is one |
| Skipped | The operation left the device out on purpose, for example Force complete on a rollout; or the device is no longer declared on this hub; or the hub's configuration no longer gives it anything | The reason |
| Canceled | The task was canceled before anything was sent to the device | "Canceled before it started" |

The state of a task follows from its targets. The first row that holds decides:

| The targets of the task | The task |
|-------------------------|----------|
| All Pending | Pending |
| At least one Pending or Running | Running |
| It was active when the hub stopped | Failed with "hub restarted", whatever its targets had answered, because AC-3 says so. Its targets keep the results they had |
| An operator canceled it, and at least one target is Canceled | Canceled |
| At least one Failed or unknown, and at least one Succeeded | Partly failed |
| At least one Failed or unknown | Failed |
| At least one Waiting | Waiting |
| At least one Succeeded | Succeeded. The others were skipped or replaced, and the row says how many |
| All Skipped or Replaced | Canceled, with the reason of its targets |

A task is active while it is Pending or Running. A task that is not active and
still holds a Waiting target is a waiting task, also when another of its targets
failed and the task therefore says Failed. A waiting task uses no place of an
active task and no place of a finished one: "Task bounds" gives it places of its
own. A target waits without limit only while its device is away, or while its
change waits for a rollout.

A device has 120 seconds to answer. They run from the moment a worker takes the
notice from the queue to send it, never from the write. A device that was away
gets no notice, because it fetches by itself when it connects, so the 120
seconds of its Waiting target run from that moment. At the end of them the target ends Failed, "no
answer from the device". A Pending target has no such clock.

Waiting itself is not a failure, so a task that starts to wait lights no dot,
raises no toast, draws no spinner on a row or a header and offers no Retry. When
a target of a waiting task fails, the task says Failed or Partly failed from
then on, lights the dot at that moment and offers Retry for that target, while
the others go on waiting. The device's next answer closes its waiting target by
the rule of "Which version an answer is about", and the state of the task is
computed again. When no target waits any more, the task ends at that moment as
any other does: its end time is that one, and its actor gets the toast. A
restart leaves a waiting task as it is, because nothing was in progress, and the
hub finds its waiting targets again when it reads its records.

Unknown, Waiting, Replaced, Skipped and Canceled count as neither succeeded nor
failed in the figures. Retry includes an unknown target, because the operator
must be able to act on it. The retry of an operation that is not safe to run
twice is refused by the kind.

#### Which operations are tasks

A task kind is registered by the package that owns the operation. The
registration gives the kind's name, its display words, its answer time, the
function that names the right a retry needs on one device, the function that
names the right to see an answer of one device, and its start, cancel and retry
functions. Cancel and retry may be absent, and the page then offers no such
control. A registration that names no right to see an answer hides the answers.
A kind whose answers every reader of the device may see says so in its
registration, as `config-push` and `divergence-resolution` do. No list of kinds
exists elsewhere: `taskKindWordTable` is deleted, and every answer of the hub
carries the kind's words.

| Kind | Who registers it | State today |
|------|------------------|-------------|
| Configuration push (`config-push`) | This spec, in `internal/component/managed/hub/` | The operation exists: a write of a client's configuration on the hub tells the client (`observeClientConfigWrite`, `NotifyConfigChanged`, `pushConfigChanged`) |
| Divergence resolution (`divergence-resolution`) | This spec, in `internal/component/managed/cmd_divergence.go` | The operation exists: `request fleet divergence name <client> revert` and `update fleet divergence name <client> adopt` |
| Rollout batch | `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md`, package 4c, which registers the kind and writes its tasks over the rollouts of `plan/post-release/features/spec-fleet-5-staged-rollout.md` | Not built |
| Relayed command batch, diagnostic run | `spec-fleet-9-device-command-relay` (closed 2026-12-31): its relay exports a batch function (`ExecuteRelayGroupRead`), and this spec's supervisor owns the cancellation, the progress and the identifiers (`task_relay.go`) | Not built |
| Software update | No spec owns this operation | Not built, and this spec does not build it. The registration is open to it |

Every operation the hub performs on a device goes through the one entry point,
so "a task exists for any fleet action" (AC-1) holds for the two operations of
today and for each later one from its first day.

One kind of command makes no task: a command on one device that answers its
caller at once. The answer goes to the caller, and the audit entry is the
record, so a task would only repeat both. `run`, `operate` and `help` of
`spec-fleet-9-device-command-relay` (closed 2026-12-31; documented in `docs/architecture/fleet-config.md`) on one device
are the three. A `monitor` of one device streams to its caller for as long as
the caller listens, and makes no task either. Such a command says so where it is
registered, with the field
`AnswersCallerAtOnce` of `RPCRegistration`
(`internal/component/plugin/dispatch/handler.go`). The field changes nothing in
a dispatch. `fleet-9` adds it in its WP8, and package 4b here adds it when this
spec lands first. An action on several devices always makes a task, a read
included, because its answers come one by one.

A test checks this, and it learns which commands act on devices from the
registered commands themselves. It takes every one whose path holds the word
`fleet` and whose verb is neither `show` nor `monitor`, runs it on a test hub,
and wants a task or the field. Four commands act on no device and are named in
the test, each with its reason: `request fleet disable` and
`request fleet enable`, which act on this ze itself, and the `cancel` and
`retry` of a task, of which `retry` is checked by the new task it makes. So a
command that is added later fails the test until its author decides. It also
fails when a command that takes several devices declares the field.

##### The task of a typed `label` command

`request fleet command label <label> run "<line>"` of `fleet-9` is an action on
several devices, so it makes a task of the kind "relayed command batch".
`internal/component/managed/task_relay.go` makes it. The `label` command calls
one start function that this file installs. When none is installed, the command
runs its batch directly, so the relay does not depend on the task model. The
caller still gets the rows as they come, and a caller who leaves cancels the
task.

| Fact of the task | Rule |
|------------------|------|
| The line it keeps | Masked as accounting masks it (`config.DisplayCommand`), and at most 1,024 bytes in its JSON form. A longer line is cut, with the note that says so. Nothing is refused for its length |
| Who sees the line | A viewer who holds the relay's read class on at least one device of the task. Another one reads "The command needs the right to run read commands on these devices" |
| Retry | Offered only when the task keeps the line whole: neither cut nor changed by the mask. Else the page and the command say "The command is not kept whole: type it again", because a line with its secret masked is another line |
| Its other rules | Those of "Run diagnostic on the ticked devices" for Cancel, Retry, answers and audit |

##### A configuration push

A configuration push follows a commit that the hub already accepted, so it is
never refused and never waits for the task model. The order is fixed: a write
of a client's configuration first queues the push, exactly as today
(`NotifyConfigChanged`), before any lock of the task model is taken and before
any task record is written. Then the target is opened in memory, and the writer
goroutine stores it. The commit waits for neither the task store nor a device.

| Case | What happens |
|------|--------------|
| One client's configuration is written | One target in a push task ("Push tasks"). The target names its writer: the account that "Who wrote a configuration" gives, or the hub |
| The client is connected | The target is Pending and wants the version the hub holds. It is Running from the moment a worker sends the notice, and the device's answer ends it by the rule below |
| The client is not connected | The target is Waiting. The hub sent nothing, and the task claims no delivery |
| A second write of the version a target already wants | Nothing is added |
| The hub tells a device to look again and its configuration did not change: a new sampling interval, or a revert | No push target. A revert has its own task. The notice goes out as today |
| The hub holds nothing to give the device | "A device with nothing to receive" decides |
| The task record cannot be stored | The push was already queued, because the configuration is committed. The task exists in memory, is listed as any other, and says "not saved": it is lost when the hub stops. The log and `ze doctor` report the store |

##### Who wrote a configuration

A write reaches the hub by its key and names no account
(`observeClientConfigWrite`). So the managed server gets one commit entry point
for a device's configuration. It takes the device, the account of the writer,
the surface it came from and the write itself, which it runs. The writer decides
how it stores its files, and says which version it wrote.
`plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md`
commits a device's configuration through it from its editor, and its package 1c
adds the `config.commit` audit entry there. Package 3a of this spec builds it.

| Step | Rule |
|------|------|
| Before the write | The entry point sets a mark on the device's registry record, under the managed server's lock that `NotifyConfigChanged` takes, and never under the task model's. The mark has an identity of its own and holds the account |
| The write | It queues the push at once, as any write does. The write notice for the task model finds a mark, and is kept on the record with its version. A later notice takes the place of an earlier one, because the device gets the last version only. Only the making of the task waits, never the push nor the writer |
| After the write | The writer gives the version it wrote and clears its own mark and no other, by whatever way it returns. A kept notice for that version is the writer's, and its push target names the account |
| Two writers of one device at once | Each has its own mark. The first to return cannot clear the mark of the second. A kept notice that no writer claimed becomes a target written by the hub when the last mark goes |
| A write that set no mark | Its writer is the hub |

An adoption is the second user of the same mark ("A divergence decision"). There
is no other way to tie a write to an account.

A push task can hold targets of several writers. Its actor is the account when
all the targets the caller may read name the same one, "the hub" when none names
an account, and "several" otherwise. `limit actor <account>` selects a task with
at least one readable target of that writer. When the task ends, each of these
writers gets the toast. The task stays one the hub started: it counts among the
8 of the hub, never among the 24 of the operators, so a commit is never refused
because of a task bound.

##### The queue of notices

The hub sends the notices with 4 workers (`managedNotifyWorkers`), and a device
that does not take its notice costs its worker 10 seconds (`ManagedPushTimeout`).
Today a worker takes any connected device of the set of names to tell. A device
whose connection died without a word still counts as connected until a push to it
fails, so a few dead devices can hold back all the others. This spec changes the
choice of the next name, `takePending`, and nothing else in the queue:

| Rule | Detail |
|------|--------|
| Order | The names go in the order of their first unsent write |
| Who goes first | Three of the four workers take a device the hub heard from in the last 90 seconds before a silent one. A device sends a ping every 30 seconds, so a healthy one was always heard. The fourth worker always takes the oldest name, so a silent device is never put off for ever |
| Heard from | The moment of the last message read on the device's session, kept in memory in its registry record. The `LastSeen` of today is written at a disconnect only and cannot answer this |
| Size | A device's name is in the queue once, whatever the number of writes, so the queue holds at most 4,096 names |
| Longest wait | With 4,096 devices that all stall, the last is asked within 4,096 / 4 x 10 seconds: 2 hours, 50 minutes and 40 seconds. In no case is it more than 4,095 x 10 seconds, 11 hours, 22 minutes and 30 seconds: that needs devices heard from a moment ago to stall one after the other and to keep the other three workers busy all that time |
| A healthy device | When silent devices hold all four workers, it waits for the first of three to be free, at most 10 seconds. Before it go only devices that were heard from in the last 90 seconds and were written earlier. Devices that die together stop counting as heard after 90 seconds, so they hold a healthy one back for at most 100 seconds. As long as it waits, its target says "Not started" and it is in the count of queued devices |
| A stalled device | It costs a worker its 10 seconds once: the hub then closes the connection, and the device leaves the queue |
| A device that disconnects while it is in the queue | Its name leaves the queue, as today, and its target is Waiting at once |

What the operator sees meanwhile: the queued devices say "Not started", the task
gives their number beside its progress, and `show fleet task` answers the same
number as `queued`. Nothing says Failed about a device the hub did not ask.

##### A device with nothing to receive

Today every declared device has a configuration file on the hub, or none was
written yet. `plan/post-release/features/spec-fleet-2-config-templates.md` adds
templates, and with them a device that gets an explicit answer in place of a
version: the hub has nothing for it, and why. The device then stays connected and
keeps the configuration it runs. That answer, its reasons and the open session
are `fleet-2`'s. `plan/post-release/features/spec-fleet-5-staged-rollout.md`
adds one reason to them: the change waits for a rollout.

So the entry point of a push takes, for each device, either the version the hub
serves or the reason that it serves none. The model knows three kinds of reason
from its first day, and a test drives each of them. No hub gives one until
`fleet-2` lands; whichever of the two specs lands second passes `fleet-2`'s
reasons to the entry point, for each device that a template change reaches.

| The reason | The target |
|------------|------------|
| `template-not-rendered`: the template cannot be rendered for this device | No notice is sent. The target ends Failed at once, with the template, the reason and the fix that `fleet-2`'s problem names. The session stays open. A Retry tells the device again only when the hub then has a version for it, and is refused with the same reason until then |
| `awaiting-rollout`, which `fleet-5` adds: the change waits for a rollout | Waiting, "Waiting for a rollout", for a connected device too. The 120 seconds do not run. The target of the rollout's own batch takes its place, and this one ends Replaced with a link to it |
| `nothing-assigned`: the device has no configuration of its own and no template, and no fault is known | No target is opened, because nothing is to be delivered |

The same three rows hold for a target that is already open when its device
fetches and gets such an answer: the first ends it, the second makes it wait, and
the third ends it Skipped with the reason. A later version for the device
replaces a target that waits, by the rules of "Push tasks".

##### How a push can fail

`pushConfigChanged` leaves in six ways today. A reload can remove the device
meanwhile, and `fleet-2` adds the device with no version. Each has one effect on
the target:

| How the push ends | The connection | The target |
|-------------------|----------------|------------|
| The device took the notice | Open | Stays Running until the device answers for a version |
| The device disconnected between the queue and the send | Already closed | Waiting |
| The hub knows why it has no version for the device | Stays open: no notice is sent | "A device with nothing to receive" decides |
| The hub cannot build the notice, because it cannot read that device's configuration | Stays open: `pushConfigChanged` returns after `notifyDropped` | Failed, with the cause and "the device was not told: it takes this version at its next fetch" |
| The device did not take the notice in 10 seconds (`ManagedPushTimeout`) or answered an error, and the hub closed the connection | Closed by the hub | Failed, with the cause and "the device fetches this version when it reconnects" |
| The same, and the hub could not close the connection either | Unknown | Failed, with both causes |
| The hub is stopping | Closed with the server | The restart rule decides: outcome unknown |
| The device is no longer declared | Closed by the reload | Skipped, "removed from this hub" |

A Failed target stays Failed when the device later takes the version, because
the operator was told that the push failed. The device's own state, on its page
and in `show fleet devices`, says what it runs now, and the audit trail holds
the late answer.

##### Which version an answer is about

A version is a hash of the configuration text and has no order, so the hub
never asks which of two is newer. A target holds the one version it wants. An
answer is a `config-ack`, or the "current" that the hub gives to a fetch, which
says that the device runs the version it named. Each open target of the device
is judged on its own:

| The device's answer | The target |
|---------------------|------------|
| Names the wanted version: applied | Succeeded |
| Names the wanted version: the fetch was answered "current" | Succeeded, "the device already runs this version" |
| Names the wanted version: refused | Failed, with the device's reason |
| Names the wanted version: held | Failed, with the device's reason. For a revert the target stays Running, because the device may have held the version just before the decision reached it |
| Names another version, and the hub now holds that one | Replaced, never Succeeded: a newer write reached the device before this target was moved |
| Names another version, and the hub does not hold it | Stays as it is. The device answered for an older write and still has to take this one |
| Names no version (`refuseUncompared`) | Stays as it is. The device's words are kept, and become the reason when the time ends |
| None, because the hub answered the device's fetch with a reason in place of a version | "A device with nothing to receive" decides. It is never read as an answer for the wanted version |
| Names another version, and the hub's own version cannot be read to compare | Stays as it is |
| None, because the hub answered the device's fetch with an error: it could not read or build that device's configuration | Stays as it is. The hub's error is kept, and becomes the reason when the time ends. The device fetches again by itself |
| None, because the device's connection ended after the notice was sent (`errActiveChangedTwice` is one such case) | Waiting. It counts as one connection without an answer, for the next row but one |
| None in 120 seconds from the sending of the notice, or for a Waiting target from the moment the device connected, unless it waits for a rollout | Failed, "no answer from the device", or the words kept above |
| None in 5 connections in a row, each of which ended before its 120 seconds | Failed, "the device connected 5 times and left without an answer". The count is in the target's record. A newer version starts it again at 0. A stop of the hub and a wait for a rollout do not count |
| Any, after the target ended | Changes nothing in the task. It is in the audit trail |

Three facts of the device's side (`handleCurrentFetchResponse`) belong here. A
device that is not holding sends no acknowledgement after "current", so the
fetch's own answer must end the target. A device whose hold has just ended also
sends an acknowledgement for the version it runs; it names the same version and
finds the target ended. A device that still holds and whose chain does not
match stays holding and sends nothing, so the hub does not count a "current"
answer from a device it knows to be holding; such a target ends by its time.

A fast device can answer before the target exists, because the push goes first.
So the device's registry record keeps three facts of its last push, in memory and
under the lock that both functions below take today:

| Fact | Who notes it |
|------|--------------|
| The moment of the last write | `MarkManagedConfigChanged`, which only a write calls |
| Whether the device was connected at that write | `NotifyConfigChanged`, which the write calls next and which knows it. It keeps its form and returns nothing, so its other callers, the new sampling interval and the revert, need no change and open no push target |
| The moment a worker took the notice to send it | The worker. The 120 seconds are counted from it |

After the model opened the target, it reads the record once and judges an answer
the device gave since the write as if it came now. An answer from before the
write is never read for this target.

The case that asked for this rule: the hub writes version 1, and while the
device applies it, version 2. The device acknowledges version 1. The target
wants version 2 by then, so that answer does not end it. The device fetches
version 2 and refuses it, and the target ends Failed with that refusal.

##### Push tasks

An open push task takes further devices and newer versions. It closes 300
seconds after it started, so steady writes cannot keep it running for ever. It
closes only while fewer than 4 closed push tasks are active. Otherwise it stays
open until one of the 4 ends, and the push task that is open longest closes
first. That happens only when notices wait long in the queue. The newest waiting
push task goes on taking devices when 32 of them exist, because it is not
running.

| Case | What happens |
|------|--------------|
| A write for a connected device with no Pending or Running target in an open push task, fewer than 4 active push tasks are open | A new push task |
| The same, 4 are open | The device joins the newest open one as a further target. When that task holds an ended target of the device, the target opens again for the new version, and the audit trail keeps the earlier result |
| A newer version for a connected device whose target is Pending or Running in an open push task | The target takes the new version with its writer, and is Pending until its notice goes, and its 120 seconds start then. No second target is made. A device that is still in the queue keeps its place there; one that was told already gets a new place |
| A newer version for a connected device whose open target is in a closed push task, a retry or a divergence task, or is a Waiting target whose device has connected | That target ends Replaced, and the device gets a target in an open push task by the first two rows. A place the device has in the queue is kept |
| A write for a device that is not connected, or a change that waits for a rollout | The device's older Waiting target, if any, ends Replaced, in whatever task it is. The new one joins the newest waiting push task that started less than 300 seconds ago, or starts one. When 32 waiting push tasks exist, it joins the newest whatever its age. When that task holds an ended target of the device, the target opens again |
| An active push task settles with a waiting target while 32 waiting push tasks exist, also at a hub start, which settles it as Failed "hub restarted" | The waiting targets move to the newest waiting push task: there they wait, and here they end Replaced, "moved", with a link to that task |
| The device of a Waiting target connects | It fetches by itself, and its answer closes the target by the version rule. Until it answers, the target says "The device has connected and has not answered yet", for at most 120 seconds. When it disconnects before that, the target waits again, up to 5 times ("Which version an answer is about") |

The bounds follow from the two rules on closing, whatever the queue does:

| What | Bound | Why |
|------|-------|-----|
| Active push tasks | 8 | At most 4 are open, and a fifth closed one cannot come to be |
| Their target records | 32,768 | 8 tasks hold each device once: 8 x 4,096 |
| How long a push task is active when notices go at once | 420 seconds | It closes at 300. Its last target got its version before that and ends at most 120 seconds after its notice. A place among the 4 closed tasks is always free at 300 seconds: every closed task that is still active was open 120 seconds earlier, together with the one that closes now, and at most 4 were |
| The same, when the longest wait in the queue is Q seconds | 300 + 2 x (Q + 120) seconds | A closed task takes no new version, so its last target ends within Q + 120 seconds. An open task waits at most that long for a place, and then ends within the same time again. With 4,096 stalled devices this is 5 hours, 50 minutes and 20 seconds |

For example, 4,096 connected devices are written at the same moment and all
stall. The first three writes start push tasks 1 to 3, and the fourth starts
task 4, which the others join. `edge-01`, the last in the queue, gets a second
write after 200 seconds and a tenth after an hour:

| The write | What happens |
|-----------|--------------|
| The first | `edge-01` has a Pending target in push task 4, "Not started" |
| The second, while task 4 is open | The same target takes the new version, and `edge-01` keeps its place in the queue |
| The tenth, when task 4 has closed | The target in task 4 ends Replaced, and `edge-01` gets a Pending one in an open push task, with the same place in the queue. `edge-01` has one open target and one place in the queue, and is asked once, for the version the hub holds then |
| Writes for other devices meanwhile | They start or join one of the 4 open push tasks. No ninth push task comes to be, and no commit waits |

##### A divergence decision

`request fleet divergence name <client> revert` and
`update fleet divergence name <client> adopt` run first, exactly as today. The
task model never refuses, delays or changes an answer of theirs.

| Case | What happens |
|------|--------------|
| The command refuses the decision | It started nothing, and no task is made. When a write of the configuration happened all the same, that write has its push task |
| The decision is taken | One task with one target. Its actor is the person who decided, never the hub |
| What the target wants | A revert wants the version the hub serves, an adoption the version the hub stored from the device. Both end by the version rule, so an adoption succeeds when the device says that its hub and it agree |
| The adoption writes the client's configuration, which queues a push as any write does | The push is queued at once, as for any write. Before it writes, the command sets its own mark on the device's registry record, as each writer does ("Who wrote a configuration"), and clears it when it returns, by any way. A kept notice for the version it adopted belongs to the decision's task, so one adoption makes one task and not two. A kept notice for another version is another person's write, and gets its push task |
| Two operators adopt the same device at once | Each has its own mark. The one whose adoption is taken gets the decision task. The refused one clears its own mark only, so it neither claims the other's notice nor lets a second task be made for it |
| The adoption answers an error after the hub stored the copy | The outcome of the command is not known, so no decision task is made. The kept notice then makes a push task written by the hub, which says what the device did |
| All 24 places of operators' tasks are taken | The decision is taken all the same. Its task is recorded as Waiting, which uses one of the 64 places of waiting tasks and none of the 24. The device's answer closes it, or 120 seconds without one, which run from the sending of its notice when the device is connected and else from the moment it connects. When 64 others wait, the one that began to wait first is dropped ("Task bounds"). A decision is never refused because of a task bound |
| The device is not connected | Waiting, as for a push |

Neither kind of today can stop once it has started, so neither offers Cancel.

##### Run diagnostic on the ticked devices

The devices table offers Run diagnostic on a selection, and the side panel of a
device offers it on that device. The operator picks one registered tool from a
menu. The hub runs the tool's read-only command on each device, as one task of
the kind "diagnostic run". No page of this spec takes a typed command: only the
console does (`docs/architecture/web-interface.md`, "Related-tool execution").

The start is one registered command, which a terminal has too:

`request fleet tool id <tool> run <device> [<device> ...]`

For example, `request fleet tool id bgp-errors run edge-01 edge-02` asks both
devices for `show errors` and answers the task's identifier. The page runs this
same command through the dispatcher as its viewer, as it runs Cancel and Retry.
So the hub's policy, a TACACS+ server, accounting and the audit of a refused
start all judge it on the one existing path.

**Which tools.** A tool is a `ze:related` declaration of the configuration
schema (`internal/component/config/related.go`), the registration `fleet-ui-4`
takes its peer tools from. This spec adds no list of tools. A tool is offered
here when its class is `inspect` or `diagnose` and its command has no
placeholder, because a selection of devices names no peer, no interface and no
destination. Three qualify today, and package 15a declares two more:

| Identifier | Label | Command on the device | Declared on |
|------------|-------|-----------------------|-------------|
| `system-version` | Version | `show version` | `system`, new |
| `system-health` | Health | `show health` | `system`, new |
| `bgp-health` | BGP Health | `show bgp \| status` | `bgp`, today |
| `bgp-warnings` | BGP Warnings | `show warnings` | `bgp`, today |
| `bgp-errors` | BGP Errors | `show errors` | `bgp`, today |

The two new ones are one `ze:related` statement each on the `system` container
of `internal/component/config/system/yang/ze-system-conf.yang`, which every
build has. So a hub built without BGP has tools too, and a device that runs no
BGP can be asked for its version and its health. Both have the class `inspect`
and `placement=global`, as the three of BGP do. No page of the web interface
draws a tool of that placement (`splitRelatedByPlacement` in
`internal/component/web/workbench_enrich.go` takes `row` and `table` only), so
no other page changes. `POST /tools/related/run` accepts the two identifiers
with the path `system`, and runs them as the account that posts them, which
could type the same commands.

Every tool in the table of `fleet-ui-4` itself needs a peer, an interface or a
destination, so none of them is here. A module that declares a further
tool without a placeholder adds it to this menu with no other edit. If no tool
is declared, no control is drawn, and the command says that no tool exists.
Two declarations of one identifier with different commands make that identifier
unusable here: it is left out, and a test over the built schema fails.

**What the command checks**, in this order and before anything is sent. The
dispatcher has then already judged and accounted the command itself.

| # | Question | When the answer is no |
|---|----------|-----------------------|
| 1 | Does the tool exist, and is it one of those above? | Refused, with the tools that exist |
| 2 | Are there 1 to 200 devices? A name given twice counts once | Refused with the number given and what to do: narrow the selection, or run `request fleet command label <label> run "<line>"` in a terminal |
| 3 | Is each device declared here, and may the caller see it? | Refused with the name. An unknown device and a hidden one get the same words |
| 4 | Does the caller hold the relay's read class on the device (`AuthorizeFleetRelayClass`)? | That device is not asked, and its row says Failed with this reason. When no device is left, the start is refused |
| 5 | For each device left, does the authorizer of the request allow `request fleet command device <device> run "<command>"`, the line a person would type? It is the dispatcher's own question (`IsAuthorized`), so it reaches the hub's rules and a TACACS+ server | The whole start is refused, with the first device it was refused for |
| 6 | Does the task model take the task ("Task bounds")? | Refused with the bound |

Then the task is stored, and the batch function of `fleet-9` sends the command.
It asks for the read class again for each device. The tool's class only decides
which tools the menu offers; it is never read as a right, and each device
enforces that the command reads.

**Why 200 devices.** A TACACS+ request has one byte for its number of arguments
(RFC 8907), so it carries 255. `service` and `cmd` take two of them, and the
fixed words of this command five, which leaves 248 devices. A longer line would
be refused by that server whatever its rules say. The second limit is time: a
command has 60 seconds (`DefaultHandlerTimeout`), and question 5 is asked once
for each device, so 200 devices leave 300 ms for each. When the 60 seconds pass
first, the start is refused and nothing is sent. A server that does not answer
does not use them up: with strict fallback the first question refuses, and
without it the server is marked down and the local rights decide, as for any
command. The questions write no accounting record, because nobody typed them.

| Step | Rule |
|------|------|
| The controls | One entry, Run diagnostic, in the More menu of the table, in place of the three sample entries of today. One in the Actions menu that a row and the side panel share (`devicesMenu`), in place of its link to the Tasks tab: it opens the same dialog with that one device |
| The form | The confirm dialog of `fleet-ui-2` package 8b, with a choice of the tools by their labels. It has no text field. It shows the command of each tool, the count of devices, and that the command changes nothing on them |
| The targets | The ticked devices, or every device the filter matches, as for each other action of the table. A device that left the table, or that the account may not see, is skipped and named as today. So is a device whose name holds white space: the command takes one word for each device, and `request fleet command device "<name>" run "<line>"` reaches that one. More than 200 are refused as question 2 says, and none is left out in silence |
| The start | The page posts the identifier of the tool and the selection, and nothing else is read from the form. `ActivityPart` runs the command above through the viewer's dispatcher |
| The answer | A toast names the task and links to it, and the rows are unticked. A refusal is a toast with the reason, and the rows stay ticked |
| The task | It stores the tool's identifier, whole. The command it shows and sends is read from the registration each time. Each row is one device: its answer, or its refusal, such as offline, relay not granted, or a command the device does not accept as read-only. One device that refuses does not stop the others. "Who sees an answer" says who reads the rows |
| Limits | Those of the relay, with nothing added or taken away: its limits of operations and of bytes, and its time limit. "Task bounds" cuts what the task keeps |
| Operate | Never. No form and no command of this spec reaches it, and the batch runs the read class only |
| Cancel | Offered: this is the first kind that can stop. It ends the context of the batch |
| Retry | It asks questions 1 to 6 again, for the devices being retried and with the authorizer of that request. A tool that no longer exists is refused: "The tool <id> no longer exists on this hub, so this task cannot be retried" |

**Audit of a start.** The command declares the observer that `fleet-9` gives a
command, so a refusal before the handler and one inside it are recorded alike:

| What happened | `command.relay` entries |
|---------------|-------------------------|
| The start, or a retry, was refused | One for the whole start, with the tool in its metadata and no device. Only a caller no profile limits reads it, as for any entry with no device |
| The start went through | One for each device that was asked, at most 200 |
| A device of a started task to which nothing was sent, because it is offline or question 4 refused it | One for each, under the bound below. The row of the task says so in any case |

The entries of the first and the last row share the bound `fleet-9` sets on
refused attempts: 24 for one account in an hour, and then one entry that counts
the rest. So one start writes at most 200 entries for devices that were asked,
and no account can fill the audit with refusals.

##### Controls an account may not use

A page draws Cancel, Retry and Run diagnostic only for an account that may use
them. It asks the question the server asks before it acts, from the account's
local profiles only: a page that is drawn asks no remote server.

| Control | Drawn when |
|---------|------------|
| Cancel | The kind can stop, the task is active, and the account may run `request fleet task id <id> cancel` |
| Retry | The task has a target that can be retried, the account may run `request fleet task id <id> retry`, and it holds the right the kind names on at least one such device |
| Run diagnostic | At least one tool exists, the account may run `request fleet tool id <tool> run` for it, and there is at least one device of the table for which the account holds the read class and may run the tool's command through the relay. The menu lists the tools for which this holds |

A control that is not drawn is still refused by the server when it is posted.
When a TACACS+ server refuses what the local profiles allow, the control is
drawn and the post is refused with the reason.

#### Task bounds

| What | Bound | At the bound |
|------|-------|--------------|
| Active tasks an operator started | 24 | A further start is refused with an operator error that names the bound and `show fleet task`. A divergence decision is not refused: its task is recorded as Waiting ("A divergence decision") |
| Active tasks the hub started, which are configuration pushes | 8: at most 4 open to new devices and at most 4 closed | A push task that is due to close stays open until one of the 4 closed ones ends. The device joins the newest open push task ("Push tasks") |
| Waiting push tasks | 32 | A new waiting target joins the newest of them ("Push tasks"). None is dropped: a push task that waits is kept as long as one of the devices it waits for is declared on this hub. `max-finished` does not count it, and a lowered value does not remove it |
| Waiting tasks an operator started: divergence decisions and retries | 64 | The task that began to wait first is dropped. An answer that then comes is in the audit trail only |
| Finished tasks kept | 1 to 384, 200 by default (`bus hub tasks max-finished`) | The task that ended first is dropped |
| All tasks | 24 + 8 + 32 + 64 + 384 = 512, which is `TasksMax` | Every listing holds them all, so no page needs a "more tasks" control |
| Targets of one task | 4,096, which is `ManagedClientsMax` | An operator's start over it is refused. A push task holds each device once, and the ended target of a device the configuration no longer declares gives up its place, so a push always finds one |
| Devices of one tool start, and of its retry | 200 | Refused with the number, and what to do instead ("Run diagnostic on the ticked devices") |
| Target records of the operators' active tasks | 32,768 | A start that would pass it is refused |
| Target records of the hub's push tasks | 32,768, which is 8 tasks of 4,096 | Never passed. The share is the pushes' own, so operators' tasks cannot use it up |
| Target records of the waiting push tasks | 8,192. At most 4,096 of them wait, because a device never has two waiting targets in the push tasks | The ended target that ended first leaves. A waiting one never does. The task keeps a count per state of the targets that left, so its state and its figures still include them: a failure that left the list never turns the task into Succeeded. The page says how many results are no longer listed |
| Target records of all finished tasks, and of the waiting tasks operators started | 65,536 | The finished task that ended first is dropped before its count is due, and only when none is left the waiting one that began first. The list answers `truncated`, and the page says "Older tasks were dropped early to stay within the store's limit" |
| Answer of one target | 16,384 bytes (`TaskAnswerBytesMax`) | Cut, with the note that says so |
| Answers of one task | 4 MiB, then 1 KiB for each further answer | Each further answer is cut to 1 KiB, with the same note |
| Answers of the waiting push tasks | 16 MiB | The answer of the ended target that ended first is removed, with a note that says so. The state of the target stays |
| Answers of all finished tasks, and of the waiting tasks operators started | 64 MiB | As for their target records |

A task enters the class of its new state in the same step that changes its state,
under the model's lock, so no class is ever over its bound. A divergence decision
counts as an operator's task. A retry counts as an
operator's start whatever its kind, so each task counts in one class only.
A task that a retry points at is dropped like any other. The retry then shows
the identifier of the original with "no longer kept" and no link.

#### Task numbers

An audit entry keeps a task's identifier longer than the hub keeps the task, so
a number that came back would make an old audit link open another task.

| Case | What happens |
|------|--------------|
| Reservation | One key under `meta/fleet/task/` holds a high-water mark. The hub reserves 256 numbers at a time by storing the new mark, and gives out only numbers at or below a stored mark. A task needs no write of its own for its number |
| The next block | The task writer reserves it when 64 numbers remain, so no start waits for it |
| Hub start | Numbering goes on above the stored mark. The unused rest of the last block is lost, which leaves a gap and no harm |
| No mark, and no task record | A new hub: numbering starts at 1 |
| No mark but task records exist, or the mark cannot be read | The number is not known, so none is guessed. The hub uses the identifiers of the next row, and `ze doctor` reports the store |
| The store refuses a reservation and no reserved number is left | The task gets an identifier of another form, `task-x` with 128 random bits. It can never equal a number, nor such an identifier of an earlier start. The hub tries the reservation again at each write of the task writer |

A task with a random identifier follows the storing rules of "Durability" like
any other: a push task that the store refused runs in memory and says "not
saved". A link to a task the hub no longer holds says "This task is no longer
kept", and never opens another one.

#### Durability

The task model keeps its records in the daemon's store under
`meta/fleet/task/`, through the storage handle the managed server already
borrows for its alarms, history and audit. Each key has a largest value, which
its registration states:

| Key under `meta/fleet/task/` | Holds | Largest value |
|------------------------------|-------|---------------|
| `mark` | The high-water mark of the task numbers | 64 bytes |
| `header/{task}` | The fields of the task. Each text in it is cut at 255 bytes, with the note that says so. Two differ: the identifier of a tool, at most 64 bytes, is always whole, and the line of a typed `label` is cut at 1,024 bytes | 8 KiB |
| `targets/{task}/{page}` | 64 target records: device, writer, state, versions, times, the count of connections, a reason cut at 1 KiB. A record takes at most 4 KiB | 256 KiB |
| `answer/{task}/{target}` | One answer: 16,384 bytes, up to six times that in JSON when each byte is escaped, and its fields | 100 KiB |

In a header and in a target record the limit of a text counts its JSON form,
escapes included, so a reason made of characters that JSON escapes stays within
the 4 KiB of its record. A record over its largest value is a defect that
`TestTaskStoreFailures` finds with the longest device name and account the hub
accepts, and with texts in which every byte is escaped. A name longer than 255
bytes in that form is stored cut, with the SHA-256 of the whole name, by which
the hub finds the device again.

| Step | Rule |
|------|------|
| Start of an operator's task | The header and the targets are stored before anything is sent. When the store refuses, nothing is sent and the caller gets the error |
| Start of a push task, and of a divergence decision's task | The work goes first, and the record follows it. When the store refuses, the task is in memory and says "not saved" |
| A result | Stored before the progress that counts it is shown. One writer goroutine groups the results that arrive within 250 ms into one write |
| A result the store refuses | The operation continues, because the device has already acted. The target shows its result with "not saved", and `ze doctor` reports it |
| Hub start | Active tasks are read, marked Failed "hub restarted", and stored, before the first command or page can read a task. Nothing is sent again and no toast is raised for them. When the store refuses that write, the tasks are Failed in memory, `ze doctor` reports it, and the hub starts |
| A record that cannot be read | It is left out, counted, and reported by `ze doctor`. The list answers `degraded` with the reason, and never shows the remaining tasks as the whole truth. The pages say "The task list may be incomplete" with the warning mark wherever a count or a row of it shows: the header's Tasks button, the panel's four tab counts, the Tasks tabs and `/fleet/tasks/`, also when the count is 0. Package 12 builds this and proves it with the task cases of `TestDegradedListSaysSoAtEveryCount` |
| Drop of a task | Its header goes first and its targets after it. Targets without a header are removed at the next start |

#### Retry is safe to press twice

A target can be retried when it failed or is unknown and no later task holds it
open. "Holds it open" is derived from the tasks themselves:

| The newest retry of that target | The target can be retried |
|---------------------------------|---------------------------|
| Does not exist | Yes |
| Is active, or waits for the device | No |
| Ended with a result for that target | No: the newer task is where to look, and to retry when it failed too |
| Was canceled before the target started | Yes |

A retry with no such target is refused with the identifier of the task that
covers them. So a second click, or a second operator, never runs an operation
twice, and no token has to travel between the page and the hub. The check and
the creation of the new task happen under one lock. When retention has dropped
the newest retry and still keeps the original, the original can be retried
again: the kind's own check, below, then decides from what is true now.

#### What a retry may do, and who may ask for it

The rights are read at the moment of the retry, for each device, with the
authorizer of that request. Having started the original task gives no right.
The caller needs the right to run `request fleet task id <id> retry`, may read
the device, and holds the right in the second column:

| The failed operation | The right, for that device | What the retry does |
|----------------------|----------------------------|---------------------|
| Configuration push | To change the device's configuration on this hub: `config set` on the stored configuration `client-<name>.conf`, the right an edit of it needs | Tells the device again to fetch the version the hub holds now. A device that is not connected gives a Waiting target. It writes no configuration |
| Revert of a divergence | To run `request fleet divergence name <name> revert` with the versions of the failed decision | When the held copy and the hub's version are the two the decision named, the decision is taken again for the same pair. When the held copy is gone and the hub still serves that version, the device is told again to fetch. Otherwise it is refused |
| Adoption of a divergence | To run `update fleet divergence name <name> adopt` with the version of the failed decision | When the held copy is still that version, it is adopted again. When the hub already serves that version and holds no copy, the device is told again to fetch. Otherwise it is refused |
| Diagnostic run | The relay's read class, and to run `request fleet command device <name> run "<command of the tool>"`, asked of the request's authorizer, a remote server included | Runs the command of the tool, as registered now, on at most 200 devices. It is refused when the tool no longer exists |
| Relayed command batch | The same, with the line the task keeps | Runs that line on at most 200 devices. It is refused when the line was not kept whole, or for more devices, with `request fleet command label <label> run "<line>"` as the way |

A refusal by the request's authorizer on one device refuses the whole retry of
the last two rows, as it refuses a start.

So an operator who may revert and not adopt can retry a revert and cannot retry
an adoption. "Otherwise" means that the device or the hub has changed since the
decision. A person decided on a text that is no longer there, so the hub never
adopts the new text in its place: it writes nothing, says what changed, and
names `show fleet divergence | limit name <name>`, which shows the present
difference. The page opens the device's divergence view.

A retry over several devices leaves out those the caller may not retry and
those the kind refuses. It names each one that the caller may read, with the
reason. When none is left, the retry is refused and no task is made.

### Alarm pages

The alarms are `fleet-ui-5`'s (`docs/architecture/fleet-alarms.md`,
"Alarm kinds" and "Operator commands"; `spec-fleet-ui-5-alarm-list`, closed 2026-11-27): derived on the hub, answered by `show fleet alarm` and
`show fleet alarm history`, one device with `| limit name <name>`. The pages read them from the hub.

Where alarms appear:

| Place | What it shows |
|-------|---------------|
| Alarms tab of the estate, a group node and a device | The umbrella's table stack: severity word with icon, device, alarm, detail, since, duration. Default order: severity, then oldest first. Filter fields: `severity`, `kind`, `device`, and the device fields of `fleet-ui-2` |
| Alarms card on dashboards | The most severe, with a link to the tab (`fleet-ui-3`) |
| Tree | A badge on a device row with its open alarm count; a group row's count turns to the warning colour |
| Toasts | One when a critical alarm opens on a device in the operator's current view |

A row's side panel shows the alarm's history on that device over the last week
and links to the device tab where the condition can be examined.

What the hub's answers carry beyond rows, and what a page does with it:

| Answer field | Page |
|--------------|------|
| `has-more`, `cursor` | The pages read on to the last page of the same snapshot before they count, sort or filter. `AlarmsMax` (1,024) is the size of one page, not of the estate |
| The snapshot is gone while a page reads on (the hub keeps 64 snapshots, each for 5 minutes) | The read starts again once, from the first page. When that fails too, the fragment shows the error state. Rows already read are never shown as the whole list |
| `degraded`, `degraded-reason` | Wherever a count or a row of that list shows, the place says that it may be incomplete. The table and the card carry the line "The alarm list may be incomplete" with the reason. A tree badge, a group row's count, the tab's count, the header of an object and the "hidden behind their cause" line carry the warning mark with the same words, also when the count is 0 and no badge would be drawn |
| History `hidden-unknown` | "Not known whether it was hidden". Never "not hidden" |
| History `retained-since`, `truncated` | The side panel says from when the history is kept, and that older rows were left out |
| An alarm with no device (an alarm of the hub itself, today only `history-full`) | A row on the estate's Alarms tab only, with "This hub" in the device column and no device link. `show fleet alarm` answers it only to a caller who may read the whole hub, and the pages, the counts, the stream and the toasts follow that one rule ("Alarms of the hub itself") |
| A refused or failed command | The error state of the fragment. Never an empty table, never a count of 0 |

### Alarm causes on the pages

Which alarm is hidden behind which cause is `fleet-ui-8`'s
(`docs/architecture/fleet-alarms.md`, "Alarm causes"; `spec-fleet-ui-8-alarm-causes`, closed 2026-11-27):
the hub answers it as `hidden-behind` in `show fleet alarm`, and the pages read
that fact.

Where a hidden alarm appears on the pages:

| Place | A hidden alarm |
|-------|----------------|
| Alarms tab | No row of its own. The row of the shown alarm at the top of its chain says how many alarms are hidden behind it, and that row's side panel lists them: kind, summary, since. The line above the table gives both figures, for example "9 open, 3 hidden behind their cause" |
| Alarms tab with the filter term `has:cause` | The hidden alarms as rows, with the cause each is hidden behind. This is the table every count of hidden alarms links to |
| Tree badge, the device's open alarm count, a group row's colour, the Alarms card | Not counted. The Alarms card adds one line with the count of hidden alarms, linked to `has:cause` |
| The device side panel's open alarms | Listed under its cause |
| Toasts | None while hidden |
| Alarm history in the side panel | Its row, marked as hidden for the time a cause was open, as `show fleet alarm history` answers it |
| Live events | An alarm that becomes hidden or shown makes the same fragments stale as one that opens or clears |

What the operator is told on the pages at each move of `fleet-ui-8`'s move
table:

| From | Event | To | What the operator is told |
|------|-------|----|---------------------------|
| Not open | The condition becomes true, no cause open on the device | Shown | The alarm-opened event; a toast when critical |
| Not open | The condition becomes true, a cause is open on the device | Hidden | The event that marks the lists stale; no toast |
| Shown | A cause opens on the device | Hidden | The event that marks the lists stale; no toast, and no cleared event, because nothing cleared |
| Hidden | The cause clears, the condition is still true, the kind does not settle | Shown | As an opening: the event, and a toast when critical (choice C-1). `Since` stays the time the condition became true |
| Hidden | The cause clears and the kind settles | Not open | Close the old occurrence and refresh history and counts. If fresh samples later qualify, display a new occurrence with its own identity |
| Hidden | The condition stops being true | Not open | The history row only |
| Shown | The condition stops being true | Not open | The alarm-cleared event |

A count and the rows behind its link cannot differ
(`docs/architecture/fleet-interface.md`, "A source answers facts, the package
derives"): every count of shown alarms is taken on the default table, and every
count of hidden alarms on the `has:cause` table. Count across all authorized pages of the same filtered snapshot. A bounded page displays its own rows and a continuation, and its header shows the matching total. The default and hidden totals cover disjoint rows.

What this changes in the alarm pages above, each carried by its own AC:

| Statement | Change | AC |
|-----------|--------|----|
| AC-4, "The alarm opens, appears in every place listed, and clears from all of them" | Narrowed for a hidden alarm: it appears only where "Where a hidden alarm appears on the pages" says, because its cause is the row to act on | AC-15 |
| Alarms tab filter fields `severity`, `kind`, `device` | Gains the term `has:cause` | AC-16 |
| Alarms card on dashboards | Gains the line counting hidden alarms, linked to `has:cause` | AC-14 |

### Notifications

| Rule | Detail |
|------|--------|
| Levels | Informational, Success, Warning, Error, each with its icon, its word and its colour variable |
| Content | One line saying what happened, an optional second line, an optional link |
| Placement | Bottom right, stacked, newest lowest; at most four shown, the rest counted |
| Lifetime | Informational and Success leave after six seconds. Warning and Error stay until dismissed |
| Source | Only events about the operator's own actions or the operator's current view. A toast is never the only record of anything: every toast links to a task, an alarm or a page |

How a toast reaches the page. The stream carries no text: it names the region
`notifications`, and the page then fetches the `notifications` fragment under
its own request.

| Step | Rule |
|------|------|
| Record | The hub keeps the last 256 transitions in memory, each with a number that grows by one: a critical alarm became shown (it opened, or its cause cleared), and a task ended. A task's transition holds the account that started it, or for a push task the accounts that wrote its targets, and an alarm's its device, or the hub-scope mark. The numbers never leave the hub |
| Cursor | The page holds a sealed value and cannot read it. It holds the number of the last transition the page was answered for, encrypted and authenticated with a key made at random when the collector is created, with a fresh nonce each time and always the same length. Two cursors for the same number differ, so comparing them tells neither how many transitions passed nor that one passed. The first load starts the collector when it does not run, and starts at the newest number, so opening a page never replays old toasts |
| Fragment | Answers one toast per later transition the viewer may have: a critical alarm on a readable device inside the page's own scope, still open or not, a critical alarm of the hub itself on the estate page of a viewer who may read the whole hub, or a task the viewer started or, for a push task, wrote a readable target of. It answers the new cursor with them. The right to `show fleet alarm` or `show fleet task` is asked for the request's account when it has a toast of that kind to give |
| Repeats | A toast's element carries a random identifier made with its transition, the same for every viewer who may have it, so a fragment fetched twice adds no second toast. It has no order and gives away no count |
| Missed transitions | One informational toast: "Some notifications may have been missed", with links to the Alarms tab and the Tasks page, and no number. It shows when the cursor does not open with this collector's key, which is the case after a restart, or when a transition the viewer could have had was dropped since the cursor. For that the collector keeps the number of the last dropped transition per device, per account and for the hub scope: at most 4,096 devices and 1,024 accounts. Past either bound the oldest mark goes, and every cursor older than it counts as missed. A drop of a hidden device's transitions alone never shows the toast, so the toast says nothing about hidden devices, except past that bound, where it says only that the hub was busy |
| Identity | The viewer of the fragment's own request decides. A cursor holds no account and grants nothing: one taken from another page answers only what the viewer of the request may have. A request without an account is refused |

The dot on the Tasks button compares two times: the moment the newest failed
task the viewer may see became Failed or Partly failed, which the header carries, and the time the panel was
last opened, which `fleet.js` keeps per hub, account and browser. Another
operator who opens the panel clears nothing, and a hub restart changes nothing.
A browser that never opened the panel shows the dot when any kept task failed.

### Live updates

| Rule | Detail |
|------|--------|
| Stream | One event stream per open page, at `/fleet/events`, scoped to the view: the estate, a group node or a device |
| Events | Device state changed; alarm opened or cleared; task created, progressed or ended; registry changed (device added, removed, relabelled) |
| Effect | Each event names the fragments it makes stale. htmx refetches those fragments, so the browser holds no model of the estate |
| Authorization | A stream carries only what the operator's profile may see |
| Not the broadcast broker | The existing broker reaches every client. Fleet data uses a per-connection stream, as the L2TP quality feed does |
| Bounds | A stream that is not read is closed. Bursts are coalesced: many changes in one second become one event per fragment |
| Loss of the stream | The umbrella's stale banner appears with the time of the last event, and the page reconnects with backoff. On reconnect every live fragment is refetched once |
| Limit | A configured maximum of open fleet streams, and 16 of them for one account, so one operator's forgotten tabs cannot take the live updates of the others. Beyond either the page works without live updates and says so |

#### From the hub to the stream

The hub has no change notification today: the registry, the alarm store and the
task model answer queries only. This spec adds one collector to the managed
server.

| Rule | Detail |
|------|--------|
| What marks a change | A session opens or closes, a health or inventory report changes a device's state, a configuration acknowledgement, a registry reload, a write to the alarm store, a task's progress. Each call adds a kind and the device's name to a set and returns. It never waits and never calls a reader |
| Size | At most 4,096 names per kind, since a set holds each registered or removed name once. Past the bound the kind is marked "every device" |
| Pace | One goroutine of the managed server turns the set into at most one event per kind in a second, and holds the names in a list. A thousand devices that reconnect together make one event, so a burst cannot fill the 64 event buffer of a stream |
| Shown and hidden | The alarm store tells the collector, under its own lock, which critical alarms of the one device it just changed became shown. It compares the device's shown set before and after the write with the same function the command uses. A cause acts within one device, so no other device is read. Nothing is stored |
| Alarms of the hub itself | A write of an alarm with no device marks its kind with the hub-scope mark in place of a device's name, and the event and the transition carry it |
| When it runs | It starts with the first page that asks for a cursor or subscribes, and stops with the managed server. Until then every mark and every transition is dropped where it is made. A default ze has no such page, so it runs nothing and keeps nothing |
| Hub without a managed server, or one that stops on a reload | The subscription is refused, or its channel is closed. The page then shows the stale banner and reconnects with backoff |

#### Who a stream answers

A stream lives long, so the account's rights are read again and again, never
once at the start. Each second it asks the hub's own memory only. A remote
server is asked seldom, and by one mechanism that every long stream can use.

##### A right that stands for a long time

An account's right to run a command can be the answer of a TACACS+ server. The
command dispatcher asks that server for each command it runs, and writes an
accounting record at its start and another at its end (`beginAccounting`). A
stream that ran `show fleet devices` each second would cost, for each open page,
one authorization request and two accounting records per second, for commands
nobody typed.

So this spec adds `StandingRight` to `internal/component/aaa`. The code that
opens a stream makes one with the authorizer, the account, its remote address
and the command, and asks it as often as it likes:

| When the stream asks | What the standing right does |
|----------------------|------------------------------|
| The stream opens | It asks the authorizer in full, a remote server included |
| The accepted logins or the authentication settings changed since the last answer | The same. The `aaa` package counts these changes: a new set of local users or login sets, and a new chain of authenticators and authorizers installed by the hub |
| The last answer is 5 minutes old | The same |
| Otherwise | It gives the last answer, from memory |
| The answer is a refusal, or an error | Final for this stream: the right is not asked for again. An error is never read as permission. A stream ends when the right it cannot do without is refused |

It calls the authorizer and never the dispatcher, so it writes no accounting
record. The command that a person runs, and each page and fragment, is
authorized and accounted as today. With no authorizer installed the answer is
the one a command gets today. While a server is asked the stream sends nothing,
for at most the time the server's own settings give it. So a right taken away on
a remote server ends a stream at most 5 minutes later, plus that time.

The mechanism is always on and knows nothing of the fleet. Any other stream that
outlives its first check may hold one for the command it runs.

##### The checks of the event stream

| Moment | Check |
|--------|-------|
| Subscription | The request must hold a viewer with an account. The page's scope must be readable, as for the page itself. The stream takes two standing rights: `show fleet devices`, without which it does not open, and `show fleet alarm`, without which it gives no frame about an alarm |
| Each second | From memory only: whether the login is still valid, by the rows below; the two standing rights; and two change numbers, of the accepted logins and of the device registry |
| Before each frame | The stream compares the event's devices with the names the viewer may read now and the names readable at the last frame. An event is dropped when all its devices are in neither set |
| The names the viewer may read | The names of the registry, which the hub holds in memory, judged one by one with `FleetDeviceScope`. That judgment reads the account's local profiles and asks no server (`AuthorizeLocalScope`). It is made at the subscription and again only when one of the two change numbers differs. No command runs for it and no store is read |
| Which rights | Those a new request of the same session would have, except that a remote server's answer can be 5 minutes old. A changed or removed local account ends its session (`httpsession.Store.Validate`), which ends the stream |
| A relabel, a removal or a revoked right | The old set makes the row leave the page, and the new set decides what comes back |
| A device the viewer cannot read changed | No frame at all. Today `eventScope.stale` marks the tree stale for a change of any device, and every region for any task; both leak that something happened, and both are corrected |
| A task event | It names the task's targets and is filtered in the same way |
| "Every device" | The content regions are named stale. This happens at a reload that changes more than 4,096 names, and says nothing about one device |
| An alarm of the hub itself changed | The regions are named only to a viewer who may read the whole hub, by "Alarms of the hub itself". Any other viewer gets no frame |
| The readable set, the right to the whole hub, or the standing right to `show fleet devices` cannot be read, or that right is refused | The stream ends, and the page shows the stale banner. The failure is never read as "nothing changed" |
| The standing right to `show fleet alarm` is refused | The stream goes on and carries no alarm any more. The regions are named stale once, so the alarm fragments are asked for again and say that they are refused |
| Sign-out, or the session ends | Each second the stream asks whether its session is still valid, and ends when it is not |
| A login sent as a Basic Auth header | It makes no session, but its result holds the facts a session is judged by: the account's generation, the local backend or the login set that granted it. The stream asks the same question about them each second, with the same function (`sessionAllowed`), so it ends on the reload that removes or changes the account. It cannot see a sign-out, because such a login has none |
| A login nobody can be asked about: `--insecure-web`, and a Basic Auth login that RADIUS or TACACS+ granted with no login set | The stream ends after 15 minutes, and the browser's next request authenticates again. Until then a login taken away on that server is not seen by the stream. A right taken away on a TACACS+ server is seen within 5 minutes, by the standing right. Each fragment is still judged by its own request |
| One account opens a 17th stream, or the hub's maximum is reached | 503 with the feed's operator error, as today. The page works without live updates and says so. Admission counts both under one lock |
| Every fragment | It is an ordinary request with its own viewer. The stream grants nothing |

A stream therefore ends for one of these reasons and no other: the browser
leaves, a write takes more than 10 seconds, its buffer is full, the managed
server stops, its login is no longer valid, the viewer's rights cannot be read
or no longer allow the page, or the 15 minutes pass. The page does the same after each: the stale banner,
then a new stream with backoff, or the login page when the request asks for it.

#### Alarms of the hub itself

`show fleet alarm` answers an alarm of the hub itself in two cases: the web or
command caller is not limited by any profile, or the caller may run
`show fleet alarm` and is allowed on every declared device and on two probe
names that no device has. A caller with no known rights gets none
(`allowsHubScopeLocked` in `managed_alarms.go`). The probes matter: a caller
limited to `edge-01` on a hub whose only device is `edge-01` may read every
device and still not the hub.

That function is the one rule. The alarm rows and counts of the pages come from
the command and follow it already. The stream and the notification fragment ask
the same function for their viewer. Nothing compares a viewer's devices with
the estate's to decide it.

### Commands this spec adds

Every operator command must run on every surface, so the task list is a
command first and a page second.

| Command | Answers |
|---------|---------|
| `show fleet task` | The task list, newest first, narrowed with the `limit` keys `id`, `state`, `kind`, `actor` and `device`. Each row says how many results it has, and a selected task answers them |
| `show fleet task \| limit id <id>` | The same list with that one task, and with its `results`: one row per device with state, answer, duration, audit identifiers and, for a configuration push, its writer. `id` is the default selector, so `show fleet task task-17` is the same line. A page holds at most 128 result rows with `has-more` and `cursor`, and `limit cursor <cursor>` beside the `id` reads on, as on `show fleet alarm`. A cursor with no `id` is refused, because the list is always whole. `limit device` selects tasks and nothing else; the generic operations narrow the results, as in `\| get results \| where device == edge-01` |
| `request fleet task id <id> cancel` | Stops outstanding work for a cancellable task and keeps completed targets' results |
| `request fleet task id <id> retry` | Starts a linked task over the original failed targets after checking, for each device, the rights and the preconditions of "What a retry may do, and who may ask for it". Its answer names the new task and each device it left out |
| `request fleet tool id <tool> run <device> [<device> ...]` | Runs the read-only command of one registered tool on 1 to 200 devices, as one task ("Run diagnostic on the ticked devices"). Its answer names the task. The devices are one free-text value that takes the rest of the line, one word for each device. Completion offers the tools and the devices the caller may see |

The first design spelled these `show fleet task id <id>`, `clear fleet task id
<id>` and `request fleet task retry id <id>`. The rulings on
`docs/architecture/api/commands.md` and the root namespace grammar decide the
spelling: a read narrows after the pipe (2026-08-21) and makes no subcommand of
a nested table (2026-12-07), and an action names its object before its verb, as
`request fleet divergence name <client> revert` does. The four operations and
their answers are unchanged. The tool command follows the same grammar and was
added on 2026-12-27.

| Rule of the answers | Detail |
|---------------------|--------|
| Shape | The command registers its answer shape and its columns, and declares the type of each `limit` key. A row without a selected `id` has no `results` field, so an unread result is never an empty list |
| Counts | Each row carries the number of its targets per state, and `queued`, the targets whose notice waits in the hub's queue. The list carries the total, the running count and the count per state, over the tasks the caller may see and the filter selects |
| `truncated`, `degraded` | Said in the answer, with the reason ("Task bounds", "Durability") |
| What a caller may see | A task is answered when the caller may read at least one of its devices. The targets, the target count, the progress, the state, the times and the audit identifiers then cover the readable devices only. When some are left out, `partial` is true and the page says "Shows the devices you may see". The node the targets were chosen from is named only when every target is readable. The answers of the relay's kinds, and the line of a typed `label`, need the relay's read class besides ("Who sees an answer") |
| An unknown task, or one the caller may not see | The same refusal, with no difference |
| Cancel and retry | They need the right to run that command, and act on the readable targets only. Retry needs, for each device, the right its kind names as well. A task that has no readable target gives the unknown-task refusal |
| No managed server runs | A refusal that says so, as the divergence commands give today. Never an empty list |
| Audit | Cancel and retry are recorded in the fleet audit with the caller and the surface, as one entry for each device they act on. `show fleet audit` answers an entry with no device only to a caller no profile limits, so one entry for the whole task would hide from a restricted operator what was done to a device of theirs. The tool command and the retry of a relay's kind are recorded as "Audit of a start" says |

A task and its audit entries are linked by a `task` key in the entry's
metadata, which is bounded and private to the hub. The entries that a push, an
acknowledgement, a revert, an adoption, a cancel and a retry record carry it.
`show fleet audit` gains `| limit task <id>`, and the task's results read the
identifiers through that query under the caller's scope. An audit entry the
retention already dropped is simply not linked, and the page says "No audit
entry is kept for this device". In the other direction, an entry whose task is
gone shows its identifier with "This task is no longer kept" ("Task numbers").

### Configuration this spec adds

| Setting | Where | Range and default | Why there |
|---------|-------|-------------------|-----------|
| `bus hub tasks max-finished` | `ze-plugin-conf.yang`, beside `alarms`, `history` and `audit` | 1 to 384, 200 | The task model and its commands run in every ze that is a hub, with or without the pages |
| `bus hub live-streams` | `ze-fleet-ui-conf.yang` in the gated fleet interface package, by `augment`; `fleet-ui-2` package 6a creates the module | 0 to 64, 64 | It has a meaning for the fleet interface only, so a binary without the interface must not know it (rulings of 2026-10-12 and 2026-12-07) |

Zero streams is a legal value: the pages work without live updates and say so.
The 16 streams of one account are fixed and are no setting; a lower
`live-streams` is reached first.
Both settings follow a commit without a restart. A lower stream maximum closes
no open stream; it refuses new ones until enough have ended. A lower task count
drops the oldest finished tasks at that commit, and no task that waits.

### Dependencies and readiness

| Dependency | State |
|------------|-------|
| The alarm model, `show fleet alarm` and `show fleet alarm history` | Built: `internal/component/managed/cmd_alarms.go`, `internal/component/managed/hub/managed_alarms.go` |
| The hidden-behind fact and the `hidden` filter | Built: `applyAlarmCauses`, `AlarmOccurrence.HiddenBehind`, the `limit` key `hidden` |
| Device registry and its change notifications | The registry is built (`ManagedServer`, `show fleet devices`). It sends no change notification; the collector of "From the hub to the stream" is this spec's |
| The actions that create tasks | "Which operations are tasks" |
| A state store key family for task snapshots | To be registered here, in `pkg/zefs/keys.go` |
| The explicit answer for a device the hub has no configuration for, with its reason and the open session | `fleet-2` owns it and it is not built. This spec does not wait for it: "A device with nothing to receive" says what the model does with a reason, and who joins the two |
| The reason "waiting for a rollout" | `fleet-5`, on top of `fleet-2`'s answer. This spec does not wait for it |
| Per-part sources, the viewer, the absent states, `Fact` and `Shown`, the registry walk, the `fleet-hub` browser fixture, the opt-in configuration module | `fleet-ui-2`, below |

What `fleet-ui-2` supplies, by the package numbers of its "Implementation
Steps". The last column names the packages of this spec that wait for it:

| From `fleet-ui-2` | Its package | Waits for it |
|-------------------|-------------|--------------|
| The part interfaces, the slots and `MustRegisterActivityPart`, `MustRegisterEventPart`, `MustRegisterSettingsPart` | 1a, 1b, 1c | 6a |
| `ReadSnapshot` over the parts | 1d | 6a |
| `Fact`, `Shown`, and the shared helpers that take a `Shown` | 2i | 6a |
| The not-available component and the registry walk, `TestEveryAbsentPartRendersNotAvailable` | 2j | 6a |
| The absent states: activity, with the alarm and task counts of a device as `Fact`s; settings, events | 2b; 2a, 2c | 6a; 6b |
| The parts that filters, flags and sorts name; the figures and the Needs attention card over absent parts, with which the open list of the walk is gone | 2e; 2m | 6a |
| The viewer in the request's context, with its account, its authorizer and its dispatcher | 1e | 7 |
| The estate part, so `zem` serves `/fleet/`, and the readable devices of a viewer | 3 | 7 |
| The `fleet-hub` browser server kind and `test/web/fleet-estate-live.wb` | 4 | 7 |
| The sign-out route | 9b | this spec's 9b |
| The opt-in module `ze-fleet-ui-conf` and the accepted tree in the route dependencies | 5c, 6a | 10 |
| The CI action that builds and runs both browser suites | 10 | 14 |
| The shared browser check of narrow pages and of the keyboard, `TestFleetPagesNarrowAndKeyboard` | 10a | 14, 15b |
| The fields of the confirm dialog, of which Run diagnostic uses a choice from a list; the devices table with Push config done and "Remove from the estate" gone | 8b; 8c | 15b |

Packages 15a and 15b alone also wait for `fleet-9`: its WP12d, which holds the
batch function. The rest of this spec does not.

The parts this spec registers, and how a page says that one is absent:

| Part | Methods | Absent |
|------|---------|--------|
| `ActivityPart` | `Alarms`, `AlarmHistory`, `Tasks`, `Task`, and the task actions | Each place shows "Not available on this hub yet." in `fleet-not-available-activity` (`fleet-ui-2`'s table of absent parts); a filter or a sort that needs it is refused by name. No badge, spinner or number is drawn |
| `EventPart` | `Subscribe` | No text, by `fleet-ui-2`'s rule: the page works without live updates |
| `SettingsPart` | `Settings` | `fleet-not-available-settings` on the Administration page |

A part answers only for the viewer of the request. A call without a viewer, or
with an empty account, is refused; it is never answered as an unrestricted one.

Every page, tab, card, panel and fragment this spec adds is an entry of one of
`fleet-ui-2`'s four registries, so the registry walk reaches it: whole, with
each part absent, and with each part failing.

| What this spec adds or changes | Registry | What the walk must see |
|--------------------------------|----------|------------------------|
| The device's Alarms page and its side panel | Page and tab | The not-available element of the activity part, or the part's error, in the table, the panel and the tab's count |
| The hidden line, the row's "hidden behind it" count, the history marks, the "may be incomplete" notes | None of their own: they are places of the Alarms pages, of the Alarms card and of the tree | The same, because each count is a `Fact` of the activity part and is drawn through a `Shown` |
| The Alarms card with its hidden line | Dashboard card, registered today | The same |
| The results of a task, which load when its row opens | Fragment, with the task as its item | The same. The answers of the task pages name the item, so the walk asks for it |
| The panel's four tab counts and the header's running count | Fragment, registered today | The short form in each |
| The notification fragment | Fragment | With no cursor it answers a first cursor and no toast, so it holds no place that could be missing. Without the activity part it answers the same. When the part fails it answers the error |
| The Settings page over the three thresholds | Page | The state of the settings part |

A count is a `Fact` everywhere: given 0 is a count over the hub's list, and an
absent, failed or refused list gives no number. The dot on the Tasks button is an
absent mark like the alarm badge and the spinner, so it gets a row in the walk's
table of exemptions with that reason. The walk fails for a column or a count that
is 0 or a dash in every answer of the whole run, so the sample gains hidden
alarms and a task that waits. An incomplete list is a case of
`TestDegradedListSaysSoAtEveryCount`, not of the walk.

What this spec changes in what `fleet-ui-2` leaves, after its packages have
landed:

| Item | Change |
|------|--------|
| `ActivityPart.Alarms` | It takes a cursor and answers one page: at most `AlarmsMax` rows, the total, the counts, the next cursor, `degraded` and its reason. One package function reads all pages. The old form cannot say that rows are missing |
| `ActivityPart.AlarmHistory` | It answers the rows with `retained-since`, `truncated` and `degraded` |
| `ActivityPart.Tasks`, `Task` | `Tasks` answers the list with its counts, `truncated` and `degraded`. `Task` takes a cursor for its results |
| `ActivityPart`, new | `CancelTask` and `RetryTask`. The pages call the two commands through them. `RunDiagnostic` takes the identifier of a tool and a list of devices, runs `request fleet tool id <tool> run` as the viewer, and answers the task it started. It takes no command text. Each has a question beside it: may this viewer use it? For `RunDiagnostic` the answer is the list of the tools he may use, each with its identifier, label and command, and the menu draws that list |
| `Alarm` | Gains the identifier, kind and summary of the alarm it is hidden behind |
| `AlarmEvent` | Gains a three-value mark: hidden, not hidden, not known |
| `Task`, `TaskDetail`, `TaskResult` | Gain the kind's words, whether it can be canceled and retried, `partial`, the retry link, the count of waiting targets and the count of results no longer listed |
| `TaskState` in `state.go`, with its words, its keys and its table of active states, and `TaskStatus` in `component_view.go` | Gains Waiting, Unknown, Replaced and Skipped, none of them active, each with its word, key and tone. "Ended" is written for a task that ended, never for one that waits |
| `DeviceView`, `TreeDevice` | The open alarm count is a `Fact` over the shown alarms, and the mark for an incomplete list goes beside it to the badge, the group row and the object header |
| `Event` | Names a list of devices in place of one |
| `Settings` | Holds the three resource thresholds of `bus hub alarms` (CPU, memory, storage) in place of one `ResourceAlarmPercent`. A value the hub did not answer is "not reported", never 0 |
| `test/web/fleet-estate-live.wb` | `fleet-ui-2` AC-11 asserts `fleet-not-available-activity` in the Alarms card of a real build. That is true until this spec registers the activity part, and then the card shows the real alarm state. The package that registers the part edits that assertion, with a verdict of the test judge |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the web surface, the command registry, the managed hub, the state store
  → Constraint: a command is declared once and reaches every interface; the task commands are registered with their owner, never added in an adapter
  → Constraint: always-on code imports no gated package. The task model and its commands are always on; the pages, their parts and the stream setting are behind `ze_fleet_ui`
  → Constraint: runtime state goes through the daemon's one store under a registered key
- [ ] `docs/architecture/web-interface.md` - "Component Structure"
  → Constraint: markup is `.templ`, with no inline script or style
- [ ] `plan/post-release/features/spec-fleet-ui-0-umbrella.md` - the shell, the table stack, the side panel, the states, the URL scheme
  → Constraint: every page reads through the command dispatcher; the browser holds no model of the estate
- [ ] `docs/architecture/fleet-alarms.md` (`spec-fleet-ui-5-alarm-list`, closed 2026-11-27) - the alarm model and its commands
  → Decision: alarms are derived from what the hub holds, never stored events; no acknowledgement
- [ ] `docs/architecture/fleet-alarms.md`, "Alarm causes" (`spec-fleet-ui-8-alarm-causes`, closed 2026-11-27) - which alarm is hidden behind which cause
  → Constraint: the hiding is computed on the hub and answered as `hidden-behind`; the pages compute none
- [ ] `docs/architecture/fleet-interface.md` - "The data source seam", "Live events", "The live event stream", "Activity"
  → Constraint: "A source answers facts only"; every count is derived in the package from the rows its link opens
  → Constraint: the event stream carries no data of the estate; each event names the stale regions
- [ ] `spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`) - "The fleet interface parts after the split", its table of absent parts and its "Implementation Steps"
  → Constraint: a part answers under the request's viewer and refuses a request without one
  → Decision: the changes this spec makes to the parts are the table at the end of "Dependencies and readiness"
- [ ] `docs/architecture/cli/root-namespace-grammar.md` - the rules for `show` and `request` paths
  → Constraint: a read narrows with `| limit`; an action is noun, selector kind, selector value, action
- [ ] `docs/architecture/core-design.md`, "Component Boundaries" - which package may import which
  → Constraint: `managed/hub` never imports `plugin/server`; `web/fleetui` imports `web` only, so the tagged hub file joins the pages to the managed server
- [ ] `docs/architecture/fleet-config.md`, "Fleet audit trail", and `docs/guide/audit.md` (`spec-fleet-3-audit-trail`, closed 2026-11-28) - the permanent record a task links to

**Key insights:**
- The prototype (`fleet-ui-1`) already draws every page, panel, toast and the event stream over the sample source; this spec answers them for real.
- The task kind words of the page are a literal table today (`taskKindWordTable`); the kinds are an open set registered by the actions that create tasks.
- The hub computes hiding at each query and stores none, and it publishes no change at all. Both the live events and the critical toasts need the collector of "From the hub to the stream".
- The hub performs two operations on devices today, a configuration push and a divergence decision. They are the first two task kinds, so the task model is proven on a real hub before `fleet-5` or `fleet-9` lands.

## Current Behavior (MANDATORY)

**Source files read (2026-12-26 and 2026-12-27):**
- [ ] `internal/component/web/fleetui/source_activity.go` - `ActivitySource` (`Alarms`, `AlarmHistory`, `Tasks`, `Task`), `Alarm`, `AlarmEvent`, `Task`, `TaskDetail`, `TaskResult`; bounds `AlarmsMax` (1024), `AlarmHistoryMax` (512), `TasksMax` (512), `TaskAnswerBytesMax` (16384). Each method's comment says "Answered by: fleet-ui-5"
- [ ] `internal/component/web/fleetui/source_events.go` - `EventSource`, `EventKind` (device changed, alarm opened, alarm cleared, task created, task progressed, task ended, registry changed), `Event` (kind, time, one device, subject), `Feed` (`Subscribe`, `Publish`, `Close`), `Subscription` (`Events`, `Close`, `Lagged`); `EventBufferSize` and `EventSubscriptionsMax` are 64. `Publish` ends a subscription whose buffer is full, so 65 devices that reconnect in one second could end every stream
- [ ] `internal/component/web/fleetui/handler_events.go` - `eventStream.ServeHTTP` and `run`: per-page stream on the request's goroutine, a write once per second, a heartbeat, a 10 second write timeout. `eventScope.stale` names the tree stale for a change of any device and every region for any task event, with no check of the account
- [ ] `internal/component/web/fleetui/handler_tasks.go` - `tasksContent`, `activityTaskRow` (one `Task` read per listed row), `taskSidePanel`, `taskSideView` (Cancel while active, Retry over the failed devices), `taskActionAnswer`, whose toasts say the prototype changed nothing; `taskKindWordTable`, a literal map of six task kinds to their words, and `TaskKindWords`, which shows an unlisted kind by its own name
- [ ] `internal/component/web/fleetui/shell_view.go` - `headerTasksView` sets the failed dot when any kept task failed, not since the panel was opened
- [ ] `internal/component/web/fleetui/shell_states.go` - `taskPanelTab`, and a panel of at most 20 rows
- [ ] `internal/component/web/fleetui/handler_alarms.go` - `mustRegisterAlarmTab`, `alarmTab`, `registerAlarmFields` (`severity`, `kind`, `device`, `state`), `scopedAlarms`, `alarmsContent`, which draws every row when a filter is refused, `alarmSidePanel`, `alarmHistoryCard` (the week of history, `alarmHistorySpan`), `alarmExamineLink`
- [ ] `internal/component/web/fleetui/register_activity_pages.go` - the Alarms tab exists for the estate and a group only; `registerAlarmTabs` has no entry for the kind `config-resync-failed`
- [ ] `internal/component/web/fleetui/derive.go` - `DeriveDevices` counts every open alarm of a device, hidden or not
- [ ] `internal/component/web/fleetui/summary.go` - `Figures`, `TopAlarms`
- [ ] `internal/component/web/fleetui/component_toast.templ` - `ToastLevel` with its word, key, tone and lifetime (`toastShortSeconds`, six seconds; warning and error stay), `ToastView`, `ToastArea`; the script shows at most four and counts the rest
- [ ] `internal/component/web/fleetui/assets/fleet.js` - `openStream`, `streamFailed` and `refreshRegion`, the reader of the stream
- [ ] `internal/component/web/fleetui/source_config.go` - `Settings`: `OfflineAlarmDelay`, `ResourceAlarmPercent`, `ResourceAlarmDelay`, `FinishedTasksKept`, `EventStreamsMax`; read by `adminSettingsContent` and by the sample's `settings`
- [ ] `internal/component/web/fleetui/sample/activity.go` - `alarmRows`, `alarmsAt`, `alarmHistoryAt`: twelve open alarms, the week's cleared ones, and the script's offline and resource alarms; `finishedTasksKept`
- [ ] `internal/component/managed/hub/managed_alarms.go` - `show fleet alarm` answers a page of at most 1,024 rows with `id`, `kind`, `severity`, `scope`, `device`, `subject`, `summary`, `detail`, `since` and `hidden-behind`, and with the total, the counts, a cursor, `degraded` and its reason. The history answers at most 512 events with `hidden`, `hidden-behind`, `hidden-unknown`, `retained-since`, `truncated`. `applyAlarmCauses` runs at each query
- [ ] `internal/component/managed/hub/managed_serve.go` - `ManagedServer`: `observeClientConfigWrite` learns a write by its key only, with no account; it calls `MarkManagedConfigChanged` and then `NotifyConfigChanged`, which queues connected clients only, each name once; 4 workers (`managedNotifyWorkers`) take any name of the set (`takePending`), and a device that does not take its notice holds a worker for `ManagedPushTimeout`, 10 seconds, after which the hub closes its connection; `handleConfigAck` receives the device's result; the workers end with the server's context
- [ ] `internal/component/managed/client.go` - the device's side: `handleCurrentFetchResponse` sends no acknowledgement after "current" unless a hold ended, `refuseUncompared` acknowledges with no version, `errActiveChangedTwice` ends a session with no answer. This spec changes nothing in it
- [ ] `internal/component/managed/hub/managed_registry.go` - `recordFetch` and `recordAck` keep the last version a device fetched and answered for. `LastSeen` is written at a disconnect only, so the hub does not know when it last heard from a connected device
- [ ] `internal/component/managed/hub/managed_registry_versions.go` - `MarkManagedConfigChanged`, and the versions `show fleet devices` answers: that command lists the store's keys and asks the store about each device, so it does not answer from memory
- [ ] `internal/component/plugin/dispatch/command.go` - `beginAccounting` sends an accounting start and an accounting stop for every command the dispatcher runs, whoever asked for it
- [ ] `internal/component/tacacs/authorizer.go` - one authorization request to the TACACS+ server for each command. `AuthorizeLocalScope`, which `FleetDeviceScope` uses, asks no server
- [ ] `internal/component/aaa/login_profiles.go` and `cmd/ze/hub/aaa_lifecycle.go` - `SetAcceptedLocalUsers`, `SetAcceptedLoginSets` and `installAAABundle`: the only places where the accepted logins or the chain of authorizers change
- [ ] `internal/component/managed/hub/managed_apply.go` - the reload path; it calls `NotifyConfigChanged` for a device whose sampling interval changed and whose configuration did not
- [ ] `internal/component/web/fleetui/state.go` - `TaskState` has six states, their words and keys, and `Active`, which the header count, the spinners and the task flag read
- [ ] `internal/component/web/fleetui/component_view.go` and `internal/component/web/fleetui/component_task.templ` - `TaskStatus` gives a state its tone; `TaskRowView`, `TaskResultView`
- [ ] `internal/component/web/fleetui/tree.go`, `internal/component/web/fleetui/handler_tree.go`, `internal/component/web/fleetui/handler_shell.go` and `internal/component/web/fleetui/register_devices.go` - the readers of a device's open alarm count and active task count: the badge, the spinners, the object header, the alarm and task flags, the Alarms sort
- [ ] `internal/component/managed/hub/audit.go` - `FleetAuditEntry` with bounded metadata; no entry names a task, and no `limit` key selects one. One writer goroutine, pages, then a manifest, with doctor codes
- [ ] `internal/component/managed/cmd_divergence.go` - `InstallDivergenceTarget` hands the commands the serving hub's functions; `cmd/ze/hub/main.go` installs it, and withdraws it before the server stops
- [ ] `internal/component/config/loader_extract.go` - `ExtractHubConfig` and the audit's extraction; with `HubAuditConfig`, `PrepareManagedListenersWithHistoryAlarmsAndAudit` and the hub's reload it is the path of a hub setting from YANG to a live reload
- [ ] `internal/component/web/auth.go` - `SessionStore`; no handler can ask whether the session of a running request is still valid
- [ ] `internal/component/web/sse.go` - `EventBroker`: `Subscribe`, `Broadcast`, `SendTo`, `SendNotice`; reaches every client, or every client of one user

**Behavior to preserve:**
- Every page, panel, toast and stream rule `docs/architecture/fleet-interface.md` describes for the prototype, except the Device tabs and Activity rows this spec departs from
- A committed client configuration is told to its device as fast as today, whatever the task model does
- The answers and permissions of the alarm, audit and divergence commands
- The alarm tab registry of the page, keyed by kind name
- A default ze, whose configuration schema and pages gain nothing of the fleet interface

**Behavior to change:**
- The pages, panels, toasts and stream answer from the hub's task model and from `fleet-ui-5`'s and `fleet-ui-8`'s alarm commands instead of the sample source
- A hidden alarm appears on the pages only where "Where a hidden alarm appears on the pages" says
- A stream names a region stale only for a device its viewer may read
- An Alarms table whose filter is refused shows the error and no rows

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `ActivitySource`, `Alarm`, `AlarmEvent` | `internal/component/web/fleetui/source_activity.go`; `ActivityPart` in `spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`) | `Alarms` answers the open alarms, at most `AlarmsMax`. `Alarm` holds one device and no cause. Answered only by the sample source | Extends: answered for real, the alarms from the alarm commands and the tasks from this spec's commands. The changed methods and fields are listed in "Dependencies and readiness" |
| `EventSource`, `Feed`, `Subscription` | `internal/component/web/fleetui/source_events.go`; `docs/architecture/fleet-interface.md`, "Live events" | Typed events into one feed per source, bounded buffers and subscriptions, no goroutine | Extends: the real part publishes the collector's events into the feed. Admission reads the configured maximum under the lock that inserts the subscriber |
| The fleet event stream | `internal/component/web/fleetui/handler_events.go`; `docs/architecture/fleet-interface.md`, "The live event stream" | Per-page stream, scoped to the view, coalesced once a second, bounded by `EventSubscriptionsMax` | Extends: the checks of "Who a stream answers" come before a region is named |
| Event broker | `internal/component/web/sse.go`, `EventBroker` | Broadcasts configuration and log events to every client | Does not apply to per-view data: a broadcast would send one view's devices to every client (umbrella, "Existing Mechanisms") |
| Per-connection live feed | `internal/component/web/handler_l2tp.go`, the samples stream | Streams one subject's data to one connection on a ticker | Extends, as the umbrella records: the fleet stream is per connection and scoped to the view |
| Toast component | `internal/component/web/fleetui/component_toast.templ`, `ToastLevel`, `ToastView`, `ToastOOB` | Four levels with word, tone and lifetime; the prototype's toasts | Extends: real toasts use it, and a toast may carry an element identifier so that a second copy is not added |
| The prototype task and alarm pages | `internal/component/web/fleetui/handler_tasks.go`, `handler_alarms.go` | Draw the task panel, the Tasks and Alarms tabs, the task list and the side panels over the sample source | Extends: the same handlers over the real parts. A row's results load when the row is opened, in place of one read per listed row |
| The task kind words | `internal/component/web/fleetui/handler_tasks.go`, `taskKindWordTable`, `TaskKindWords` | A literal map of six kinds to their words; an unlisted kind is shown by its name | Replaces: the words come from the kind's registration in the hub's answer, and the literal list is deleted (`ai/rules/principles.md`, a central enumeration) |
| The alarm tab registry | `internal/component/web/fleetui/handler_alarms.go` `mustRegisterAlarmTab`, filled by `register_activity_pages.go` `registerAlarmTabs` | Maps a kind's name to the device tab where it is examined | Extends: gains the entry for `config-resync-failed`; a kind with no entry links the device's dashboard |
| The sample alarms | `internal/component/web/fleetui/sample/activity.go` `alarmRows`, `alarmsAt` | Twelve open alarms and a script in which a device goes offline and comes back | Extends: the sample answers the hidden-behind fact for its rows, so the prototype shows the hidden form and a browser test can step through it (moved from `fleet-ui-8`) |
| Hub alarm store | `internal/component/managed/hub/managed_alarms.go` `ManagedAlarmStore`, `applyAlarmCauses` | Derives and stores occurrences, computes hiding per query | Extends: after a write it reports the critical occurrences of that device that became shown. The queries are unchanged |
| Hub audit store | `internal/component/managed/hub/audit.go` `ManagedAuditStore`, `FleetAuditQuery` | One writer, immutable pages, then a manifest; queries within the caller's devices | Extends: entries carry `task` in their metadata, and the query gains it. The task store copies the write pattern, not the data |
| Device scope of a caller | `internal/component/managed/hub` `FleetDeviceScope` | Answers which devices an account may read, for the registry, alarm, history and audit commands | Extends: the task commands use it for targets, counts and actions |
| Local judgment of a device's right | `internal/component/aaa` `LocalScopeAuthorizer`, `AuthorizeLocalScope` | Judges an account's local profiles for one device and asks no server | Extends: the stream's readable names are made with it, from the registry's names in memory |
| Authorization and accounting of a command | `internal/component/plugin/dispatch/command.go`, `beginAccounting`; `docs/architecture/aaa-tacacs.md` | Each dispatched command asks the authorizer and writes two accounting records | Does not apply to a check nobody typed: `StandingRight` asks the same authorizer directly, at most every 5 minutes. No mechanism of today keeps such an answer |
| The queue of notices to devices | `internal/component/managed/hub/managed_serve.go` `takePending`, `pushPending` | 4 workers take any connected name of a set | Extends: the order of the next name, and nothing else ("The queue of notices") |
| Serving hub's functions for commands | `internal/component/managed/cmd_divergence.go` `InstallDivergenceTarget`; `cmd/ze/hub/main.go` | Hands the commands the running hub, and withdraws it before the hub stops | Extends: the task commands get their target in the same way and at the same place |
| Runtime state store | The storage handle `ManagedServer` borrows; keys in `pkg/zefs/keys.go` (`docs/architecture/zefs-format.md`, "Key Registry") | The daemon's one store. The hub's alarms, history and audit use this handle; `statestore` serves code that holds none | Extends: a `meta/fleet/task/` key family through the handle the managed server holds |
| The audit trail | `docs/architecture/fleet-config.md`, "Fleet audit trail", and `docs/guide/audit.md` (`spec-fleet-3-audit-trail`, closed 2026-11-28); `TaskDetail.AuditIDs`, `AuditEntry.TaskID` | The hub's audit is built. The page types have fields for the link both ways, and no hub entry fills them | Extends: "Commands this spec adds" says how the two are linked |
| Dashboard counts and device rows | `DeriveDevices`, `Figures`, `TopAlarms`, `alarmsCardView` and `devicesAlarmRows` in the fleet UI | Derive device and estate displays from source facts | Extends: the same authorized rows, without the hidden ones, feed the card, the badge and its link |
| Task panel and stream settings | `taskPanelTab`, `Settings` and `Feed.Subscribe` in the fleet UI | The panel selects active and completed tasks. The feed checks a fixed subscription limit | Extends: the panel reads the durable tasks, and the feed the configured limit. A full stream pool still permits ordinary page reads |
| `Fact`, `Shown`, the not-available component, the registry walk | `spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), "One value that knows its origin" and "The registry walk"; not built today | Let no page draw an absent or failed part as 0, as a dash or as good news, and prove it over every registered page, tab, card and fragment | Extends: every new count and cell is a `Fact` drawn through a `Shown`, and every new page and fragment is registered, so the walk judges it ("Dependencies and readiness") |
| Panic guard | `internal/core/taskguard` | Reports a goroutine that panics | Does not apply: the name is close and the subject is not. The task model's files are named `managed_tasks` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | The door every change reads | "A command is declared once and reaches every interface." | agrees | The task commands are registered once, with the managed hub, and reach every surface (AC-8). The pages call them through the dispatcher |
| `ai/doors/system.md` | One schema, one command registry, every interface | The door every change reads | "Adding a command to one interface by hand is the defect." | agrees | The Cancel and Retry controls run the two registered commands. Run diagnostic runs a registered command too, `request fleet tool id <tool> run`, which every surface has. No web route holds an operation that a terminal lacks |
| `ai/doors/system.md` | The core knows nothing, and everything registers | The door every change reads | "Always-on code MUST NOT import a gated package." | agrees | `cmd/ze/hub/register_fleet_ui_activity.go` carries the build constraint and is the only importer of the parts. The task model imports no web package |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | The `// Design:` page of `source_activity.go` | "A source answers facts only" | agrees | The hub answers alarms, tasks and `hidden-behind`; every count is derived in the package from the table its link opens (AC-14) |
| `docs/architecture/fleet-interface.md` | Live events | The `// Design:` page of `source_events.go` | "An event names what changed and carries no data, so a page fetches again what the event made stale." | agrees | An event names a kind and devices, and stays inside the hub process. The browser receives region names only, and fetches authorized fragments (AC-5 and AC-6) |
| `docs/architecture/fleet-interface.md` | The live event stream | The Scope row of its table | "Each live event is filtered against the viewer's readable devices and hub-scope authorization (`streamGuard.filterEvent`), so hidden devices mark nothing stale outside a group whose members cannot be resolved." | agrees | A change of a device the viewer may not read names no region, the tree included, and a task event names regions only when the viewer may read one of its devices (AC-6) |
| `docs/architecture/fleet-interface.md` | The live event stream | Its opening | "Each event is named `stale` and lists" | agrees | The list carries the fifth region, `notifications`, which the page needs for its toasts; the event still carries region names only |
| `docs/architecture/fleet-interface.md` | The live event stream | The Ending row of its table | "The stream ends when the browser leaves, when a write does not complete in ten seconds, when the caller's session or `login-service` authorization no longer holds (`streamGuard.loginValid`), when local authorization no longer allows the page (`streamGuard.tick`), after fifteen minutes (`streamMaxAge`), and when the feed ends the subscription." | agrees | Session/login revocation, local refusal (AC-31), and the 15-minute ceiling (AC-21) all end the stream promptly |
| `docs/architecture/fleet-interface.md` | The live event stream | The Bounds row of its table | "The feed serves at most `LiveStreamsMax` streams (configured via `bus hub live-streams`, 0..64, default 64) and at most 16 per account (`EventAccountSubscriptionsMax`); one more answers 503 with the feed's operator error, and the page works without live updates" | agrees | `bus hub live-streams` sets the hub limit (0..64, default 64) and one account holds at most 16 streams (AC-28) |
| `docs/architecture/fleet-interface.md` | Live events | The Limit row of its table | "`bus hub live-streams` sets the hub's subscription cap (0..64, `EventSubscriptionsMax` = 64 by default; 0 turns streams off) and at most `EventAccountSubscriptionsMax` (16) streams per account. One more is refused with `ErrStreamsFull`, and the page works without live updates" | agrees | The feed enforces the configured maximum and per-account limit; excess is refused with `ErrStreamsFull` |
| `docs/architecture/fleet-interface.md` | Device tabs | Device navigation | "A device has the tabs Dashboard, Console, System, Interfaces, Routing, Config, Logs, Alarms and Tasks." | agrees | The device Alarms tab Thomas chose on 2026-11-25 lists that device's open alarms directly |
| `docs/architecture/fleet-interface.md` | Activity | Device alarm page | "The Alarms tab of the estate, a group node, and a device lists the authorized open alarms," | agrees | Estate, group, and device all share the ordered, permission-scoped Alarms table with `has:cause` |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet alarm visibility | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline. A measured alarm uses its existing threshold duration after reconnect. Causes match within one device. Thomas selected “Use all three defaults”." | agrees | The hub derives visibility from same-device causes. The collector compares one device's alarms for the same reason. The pages change none of the three |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet alarm visibility | "Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new alarm only if fresh samples qualify.”" | agrees | The pages show what the commands answer: the occurrence before the disconnect is closed at reconnect, and fresh samples may open another |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet alarm visibility | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device. Thomas selected “Show the critical toast”." | agrees | Becoming shown is a recorded transition like an opening, and the notification fragment answers it to a viewer who may read the device |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | A rollout target that Force complete left out is Skipped. It counts as neither succeeded nor failed, and Retry leaves it out |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | The device tab is the estate table with the device fixed. Its rows, order and permissions come from the same read |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract, 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The parts, the notification fragment and the stream maximum are behind `ze_fleet_ui`. A default ze gains the task model, its commands and one hub setting, which work without a page |
| `docs/architecture/web-interface.md` | Component Structure | Anchored to the fleet pages | "Every page, fragment and editor is a templ component." | agrees | The task results, the notifications and the alarm notes are templ components |
| `docs/architecture/web-interface.md` | Related-tool execution | The rule for a tool started from a page | "Raw command text is never trusted from the form." | agrees | The form of Run diagnostic posts the identifier of a registered tool and the selection. The hub reads the command from the tool's registration (AC-33) |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking glass file changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | The session cookie and its contract stay. A handler may only ask whether its session is still valid |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | The stream and the new fragments sit behind the web server's one authentication |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | The parts follow the same rule: each command runs as the request's account, and a part without an account refuses |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The web UI always requires a login, while a looking glass may be served open" | agrees | No fleet route answers without authentication, and a stream ends with its session (AC-21) |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication mode is added. The page's cursor is called a cursor, because it authorizes nothing |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | The looking glass is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | That API is unchanged |
| `docs/architecture/fleet-alarms.md` | Alarm kinds | Anchored to `ze-managed-cmd.yang` | "An alarm is a derived condition true right now; nothing is acknowledged or silenced." | agrees | A page offers no acknowledgement. A toast that is dismissed changes no alarm |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”." | agrees | The hub opens that alarm, and the pages show it with its own time. No timer runs on a page |
| `docs/architecture/fleet-config.md` | RPCs | Anchored to `internal/component/managed/yang/ze-managed-cmd.yang` | "All RPCs are scoped to that name implicitly." | agrees | A target's result is the acknowledgement of that device's own authenticated session. The managed protocol gains no message |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline, through the post-release fleet web surface." | agrees | Such a commit succeeds, and its push task is Waiting: "Waiting for the device: it takes this version when it connects". A saved version is shown neither as delivered nor as a failure |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | `bus hub tasks` is applied by the same reload path and opens or closes no listener and no session |
| `docs/architecture/api/commands.md` | Transport Request Metadata | Anchored to `internal/component/managed/yang/ze-managed-cmd.yang` | "Caller identity is injected only by trusted transport wiring." | agrees | The task commands take the caller and the surface from the dispatcher. No argument, cursor or fragment names an account |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | `show fleet task` is the whole path. One task, one state or one device is a `limit` after it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it" | agrees | `limit id` narrows the list to one row, and a selected row carries the results the list only counts. The answer is a list of task rows in both cases. No pipe starts, cancels or retries a task |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched, and the task store reserves nothing of its space |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | A list with one task row that holds a nested list is the case this ruling describes: the shared renderer draws the task's own fields as a block and its results full-width below. JSON keeps the list |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into `show bgp`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`" | agrees | The shell interface commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | The results of a task are nested in its row and are read when one task is selected. No `result` or `detail` subcommand exists |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | Every narrowing is a `limit` key, and the generic operations work on the rows |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The shared renderer draws the answers |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Every operational answer uses lists of rows carrying identity fields" | agrees | Tasks are rows with `id`, results are rows with `device`. Neither is a map |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer row changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "One word typed after the command is the value of that selector" | agrees | `show fleet task` declares `id` as its one default selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | The command registers no view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | The dispatcher refuses any further word; no handler reads one |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "The type belongs to the command's key" | agrees | Each key of `show fleet task` and the new `task` key of `show fleet audit` declares its type, so a state that does not exist is refused, never answered with no rows |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | No address family key is involved |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | The spellings of the first design were never built. Nothing recognises them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "whose name is the name of one of that command's child commands" | agrees | The command has no view and no child |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | A task's identifier is made by the hub, and the command has no child it could meet |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No RIB command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | The task model applies the keys before it builds the answer and its counts |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP peer answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No BGP state cell changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | No BGP history row changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The keys are plain words in lower case with hyphens, such as `target-count` and `retry-of`. The page's words for a kind are a value, never a heading |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "When you have a list of peers you index them by peer name" | agrees | A task has no name, so its key is `id`, and a device in a result is `device`, as in the alarm rows |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | No BGP peer key changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No BGP peer key changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | No BGP peer key changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | That is the BGP announcement commit, which is no fleet operation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | The implied display is unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | The task model and the collector are parts of the managed server and send nothing on the bus |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No participant or destination is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No participant is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus message is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | `bus hub tasks` is a hub setting and no filter |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus role is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | The defaults of both settings are in their schema, where the existing displays read them |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No API listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The task commands reach those surfaces with the caller the transport authenticated |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route is distributed |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | No route is originated |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | The graph is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | A push task begins after a commit. It changes nothing in how one is made |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The fleet feed delivers to pages, not to plugins. It joins changes and loses no device's name, and a page that cannot keep up reads everything again |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The task model starts with the managed server, at its place of today |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | No routing protocol's start changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "Nothing goes to a TACACS+ server for a command that no operator gave: neither an authorization request nor an accounting record." | agrees | Background stream ticks evaluate cached local/TACACS+ rights (`StandingRight`) without writing accounting records; explicit `request fleet tool` and `request fleet task retry` runs evaluate `Dispatcher.IsAuthorized` and record accounting once per operator request (AC-31, AC-34) |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "A valid pushed file runs once and is removed, so a later commit on the device stays." | agrees | Appliance boot-time pushed-inbox files are independent of hub-initiated `config-push` tasks (`CommitDeviceConfig`) and are untouched |
| `docs/architecture/appliance/device-config.md` | Design decisions | second decision of 2026-12-31 | "Ze runs with a fault only when it has nothing better to run." | agrees | Pushed boot-inbox validation and startup omission are untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming" | agrees | SSH does not wait for the task records |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | No routing protocol's start changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | The task count is applied in the managed server's existing step |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | BGP's order is unchanged |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "is handled as Nokia SR OS handles it, with nothing to configure" | agrees | The session check of a stream asks the local session store and no server. The standing right asks the authorizer of the hub, at most every 5 minutes, and the authorizer goes on treating a server that is down as it does for any command |
| `docs/architecture/aaa-tacacs.md` | Accounting hangs off one dispatch point | Anchored to `internal/component/plugin/dispatch/command.go` | "Every dispatched command, from SSH exec, the interactive TUI, the local CLI and" | agrees | The standing right dispatches no command: it asks whether an account may run one. Every command that a person, a page or a fragment runs is dispatched and accounted as today, the start of Run diagnostic included. Before it sends, that start also asks whether its caller may run the tool's command on each device. That is the same kind of question: it reaches the authorizer and a remote server, and writes no accounting record. Package 9a adds the standing right to this page, and package 15a this question |
| `docs/architecture/aaa-tacacs.md` | Accounting hangs off one dispatch point | Anchored to `cmd/ze/hub/aaa_lifecycle.go` | "Every management surface reads the installed bundle on each call." | agrees | The standing right asks the authorizer that is installed at that moment, and asks again as soon as another chain is installed |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | The task commands reach MCP with the caller it authenticated. The count of login changes opens no way in |
| `ai/patterns/registration.md` | The Model | The `// Design:` page of `cmd/ze/hub/aaa_lifecycle.go` | "The core never imports a specific plugin." | agrees | The standing right works on the authorizer interface of `aaa` and names no backend. A task kind, a value kind, a key and a page part are each registered by their owner |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Nothing here resolves a name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Nothing here resolves a name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | No DNS setting is added |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | Tab offers the task states and the registered kinds from the registries their checks read. `id`, `actor` and `cursor` offer nothing |
| `docs/architecture/config/syntax.md` | Overview | Anchored to `internal/component/plugin/yang/ze-plugin-conf.yang` | "The parser is YANG-driven: each config node's type (leaf, leaf-list, container, list) determines how it is parsed." | agrees | Both settings are YANG leaves with a range, so commit refuses a value outside it |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The printer is unchanged, and both settings follow it |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | No list is added |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The hint display is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry" | agrees | No list is added |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | The editor is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | No BGP setting changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "an address belongs to the peer or to the group, never to both" | agrees | No BGP setting changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route" | agrees | No route setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "hash of the yang we pre-compiled" | agrees | Both leaves are ordinary schema sources, so a changed file makes the cache stale as the ruling asks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is committed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | No key binding of the CLI or editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "MUST NOT exist in a binary that does not carry X" | agrees | The stream maximum has meaning for the fleet interface only, so its module in the gated package defines it by `augment` (AC-22). The task count has meaning for the always-on task model, so the hub's own module defines it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "offers adoption when it opens" | agrees | Editor sessions are unchanged. The adoption of a device's divergence is another subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)" | agrees | Editor sessions are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Editor sessions are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered" | agrees | Editor sessions are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | No editor verb is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "are checked by the service itself, on the connection or datagram it receives" | agrees | No listener or source list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | WireGuard is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Neither setting holds an address |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No rule is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No rule is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No rule is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`" | agrees | Policy groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "is refused even beside usable literals or groups" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No source list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | No source list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | Neither setting changes access. Zero streams leaves every page readable |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning at startup" | agrees | Neither setting is under `policy` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "has at most one membership source among" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "modifier for the complement of membership" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | Address groups are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "factor it into a reusable grouping or typedef" | agrees | Each setting is defined once, and no type is copied |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for the fixed MSS in firewall and policy routing rules" | agrees | Neither setting names an MSS or a key |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets" | agrees | The hub contacts no server. A device opens its session to the hub |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "it is required where Ze initiates the connection" | agrees | The hub answers on sessions the devices opened |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | No outside service is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No server is offered |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No outbound source is configured |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "root protection row above stands with the earlier-configuration start path" | agrees | Neither setting is under `policy` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | ExaBGP support is unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | ExaBGP support is unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | ExaBGP support is unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | ExaBGP support is unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request" | agrees | ExaBGP support is unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Both settings are judged by the built-in schema, so validation without a daemon needs no program for them |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | No routing plugin is touched |
| `docs/architecture/doctor-and-health-checks.md` | Every finding names the command that fixes it | The `// Design:` page of `hub/doctor_codes.go` | "A doctor diagnostic carries `fix`: the command or config statement the" | agrees | Both task store findings carry `ze show data check` as their fix, as the audit store's findings do |
| `ai/rules/repo-maintenance.md` | Directives | The `// Design:` page of `managed/register.go` | "Update canonical discovery sources in the same change" | agrees | Each work package updates the design headers, the source anchors and the pages its files name, and the task store has its doctor checks |
| `docs/architecture/plugin/feature-gates.md` | Dependent gates and dependent files | Anchored to `cmd/ze/fleet_sample_absent_test.go` | "carries the compound constraint by hand: `//go:build ze_web && ze_fleet_ui`." | agrees | The new tagged hub file carries both tags, and leaves out a build with the sample. The packages it links stay untagged, as that section asks |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate of `ze_bgp`" | agrees | No ExaBGP or BGP package is touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | The task model and its commands are part of the managed hub and add no gate. The pages stay in the fleet interface, which Thomas ruled opt-in on 2026-12-07: "Do not build the fleet interface in ze by default" |
| `docs/architecture/zefs-format.md` | Key Registry | The `// Design:` page of `pkg/zefs/keys.go` | "All known key patterns are registered in `pkg/zefs/keys.go` via `MustRegister()`" | agrees | The task header, target page and answer keys are registered there, private, each with a largest value and a list prefix, as the alarm keys are |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | Address groups are unchanged |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | The task records follow the same rule: bounded values under registered keys, and no file of their own |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | No container check changes |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "proposes a larger cap first" | agrees | No container fix line changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | No looking glass listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | The pages and the stream are served by the web listener as it is |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A web server whose certificate name does not resolve is not started" | agrees | The task model and its commands work without the web server |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "serves a listener on a non-loopback address over TLS only" | agrees | No looking glass listener changes |
| `docs/architecture/storage-backends.md` | Durable publication | Anchored to `pkg/zefs/keys.go` | "Sync failures are returned to the caller." | agrees | A store that refuses a new operator task stops it before anything is sent. A refused result is shown as "not saved" and reported |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "uses the active saved filter records in an existing backup" | agrees | Task records are no filter records, and a restore needs none of them |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "stage the selected configuration with its filter inputs" | agrees | A task record takes no part in the staging of a restore |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is untouched. A restored task record starts nothing on any router: an active one becomes Failed at the next start |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane feature is configured |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | The ranges are in YANG, so commit, reload and `ze config validate` give one verdict |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall code changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP policy changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP policy changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No BGP engine step changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No BGP policy changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in" | agrees | No BGP policy changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route is originated or forwarded |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Neither setting can stop a start, and unreadable task records leave the hub running with `degraded` and a doctor finding |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch is possible here |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | The managed hub is an additional service, and its tasks never hold the boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | The boot failure path is unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Configuration apply order is independent of process startup" | agrees | The task count is applied with the hub's other settings, in their place |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor code changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "choose their peers under the lock, release it, and then write" | agrees | No reactor code changes. The collector follows the same thought: a mark under a lock never waits for a reader |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | No BGP peer code changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | Neither setting touches a neighbour |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Both settings are single numbers |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS code changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `show fleet task` is a read, so `read-only` may run it. Cancel and retry change something, so it may not |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | No BGP session rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | No policy route is involved |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | A configuration with `live-streams` that a build without the interface reads holds an unknown key, and takes the earlier configuration path as any refused text does |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld" | agrees | No BGP route advertisement policy is involved |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Fleet UI task pages do not touch dataplane drift sweep YANG configuration |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "AF_MPLS" | agrees | Fleet UI task pages do not touch FIB MPLS verification |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Doctor task checks use fleet subsystem names and do not touch dataplane drift checks |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "a package imports a component or a plugin only to use its service" | agrees | New task and notification packages only import components whose services they call |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "TakeDiscardAudit" | agrees | Config-editor discard auditing is separate from fleet tasks and does not touch `TakeDiscardAudit` |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "`discard session <id>` writes an audit row" | agrees | Session discard audit rows are in the config editor and separate from fleet task records |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps the full text" | agrees | Session editor shared drafts are unrelated to fleet task management |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | Pending session editor changes do not use fleet task numbers |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | Session editor confirmation prompts are unrelated to fleet UI task pages |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows as two pending changes" | agrees | Session editor rename tracking is unrelated to fleet tasks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | Multi-operator session draft delete handling is unrelated to fleet tasks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "`discard saved all` clears a shared draft that Ze cannot read" | agrees | Session draft discard commands are unrelated to fleet task storage |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "`discard force <path>` confirms a discard that Ze stopped" | agrees | Session draft discard confirmation is unrelated to fleet tasks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | Session editor resume conflicts are unrelated to fleet tasks |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A fleet action started by an operator or by the hub, which creates a task
- `show fleet task`, `request fleet task id <id> cancel`, `request fleet task id <id> retry` or `request fleet tool id <tool> run <device> ...` on any command surface
- A browser request to a fleet page that shows tasks or alarms, and the page's `/fleet/events` stream
- A change on the hub: a device's state, an alarm opening, clearing, hiding or showing, a task's progress, the registry

### Transformation Path
1. Every fleet action creates its task through one entry point of the hub's task model, with its registered kind, its actor and its targets.
2. The model checks its bounds, stores the header and the targets, and only then calls the kind's start function. A configuration push and a divergence decision are the exceptions that "Which operations are tasks" states: there the work goes first, before any lock or write of the task model.
3. The kind reports each target's result. For a configuration, the model judges the device's answer against the version each open target wants. The writer stores the result, and then the model shows the progress and marks the change in the collector.
4. The last result ends the task. The model stores the end, records the transition, and applies retention.
5. Cancel sets the task's canceled mark and cancels the context of the kind's work. Targets that were not sent end Canceled. Targets that were sent keep the rest of the kind's answer time to finish, and then end Failed with "no answer from the device". So a canceled task always ends.
6. The collector turns the marked changes into at most one event per kind and second, and the tagged hub file gives them to the fleet feed as fleet events.
7. Each stream filters them for its viewer and its scope, and names the stale regions.
8. The page fetches those regions. Each fragment reads the commands through the dispatcher under its own request's viewer, and the package derives every count, badge and card line from the answers.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub task model ↔ Command surfaces | The task commands and the tool command through the command dispatcher | No |
| Fleet pages ↔ Hub, actions | Cancel, Retry and Run diagnostic run their registered command through the viewer's dispatcher. The browser posts identifiers and a selection, never a command | No |
| Tool command ↔ Authorizer of the request | `IsAuthorized` for the relay line of each device, before anything is sent. It can ask a TACACS+ server | No |
| Tool command ↔ Device | The batch function of `fleet-9`, read class only | No |
| Fleet pages ↔ Hub, data | `ActivityPart` and `SettingsPart` through the dispatcher | No |
| Fleet pages ↔ Hub, changes | `EventPart`, and the transitions the notification fragment reads, through functions the tagged hub file hands to the parts. They are in the hub process and are no command, because they carry no answer an operator could use | No |
| Browser ↔ Hub web server | The per-page server-sent stream and htmx fragment requests | No |

### Goroutines and waits

| Goroutine | Owner | Ends |
|-----------|-------|------|
| The task writer | `ManagedServer`, in its wait group | With the server, after a last write bounded by the stop time the alarm and audit stores use |
| One supervisor per active task, at most 32 | `ManagedServer` | At the task's end, or with the server's context |
| The change collector | `ManagedServer`, from the first subscription | With the server's context |
| A stream | The request's own goroutine | For one of the reasons listed under "Who a stream answers", and no other |

A kind may use a pool of its own inside its start function; its registration
states the width, and the model passes it a context that ends at cancel and at
stop. Every active wait on a device has the kind's answer time, which for a
configuration starts when its notice is sent. A Pending target in the queue is
bounded by the queue ("The queue of notices"). A Waiting target
has no goroutine of its own: the device's next answer finds it through an index
by device, which the hub builds again from the records at its start. The task
writer looks every 10 seconds at the waiting targets of connected devices and
ends those whose 120 seconds have passed. It leaves out the targets that wait
for a rollout.

Locks: `NotifyConfigChanged` takes and releases the managed server's lock before
the task model takes its own, and the task model never calls the managed server,
the store or the collector's reader while it holds its lock.

### Changed-Wire Census

**Search evidence:** Searched the fleetui handlers, sources, sample and browser assets for `TaskDetail`, `AlarmEvent`, `Subscribe`, `regionSet.frame` and `openStream`, the managed command registration for the existing fleet commands, the hub audit for a task field, and the hub configuration extraction for `audit` and `alarms`. The `eventStream.run` writer and the stale listener in `assets/fleet.js` are the working producer and reader.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| Task list, results, cancellation and retry | Writer | The managed component's task command file, the only producer | New | Typed answers, scoped to the caller |
| Task list, results, cancellation and retry | Reader | CLI, SSH, REST, MCP, gRPC and the web command line through the registry; the activity part, which maps them to `Task`, `TaskDetail` and `TaskResult` | `source_activity.go` | New. Sample callers move with the changed part methods |
| The start of a tool | Writer and reader | Any command surface, and the page's action through the activity part; `internal/component/managed/cmd_tool.go` reads it | New command | The page posted one of three sample keys that did nothing. It now posts the identifier of a tool |
| Open and historical alarms | Writer | `cmd_alarms.go` | `AlarmListPage`, the history page | Unchanged |
| Open and historical alarms | Reader | Every command surface today; the activity part is new | `managed_alarms.go` | The part follows the cursor of one snapshot and carries every field of "What the hub's answers carry beyond rows" |
| Fleet audit entries | Writer | The hub's audit appends, with a `task` metadata key | `audit.go` `FleetAuditEntry` | The stored form has a metadata map today, so entries without the key stay readable |
| Fleet audit entries | Reader | `show fleet audit`, which prints metadata; the task results | `cmd_audit.go` | Gains the `limit` key `task` |
| Stored task records | Writer and reader | The task model | New key family | A version number in each header. A version the hub does not know is reported as unreadable, never dropped |
| `/fleet/events` | Writer | `handler_events.go`'s `eventStream.run` writes `regionSet.frame` as a stale SSE event with comma-separated region names | Existing | Gains the region `notifications` |
| `/fleet/events` | Reader | `assets/fleet.js`'s `openStream` listens for stale, filters against its region list and refetches | Existing | Tree, content, tasks and header stay. The page and the script come from one binary, so both know the new region. The SSE carries no device, task or notification content |

### Integration Points
- `ActivityPart`, `EventPart` and `SettingsPart` - answered by the real parts over the hub
- The alarm commands of `fleet-ui-5` and the `hidden-behind` fact of `fleet-ui-8` - read, never recomputed
- The rollout batch of `fleet-ui-6` over `fleet-5`, and the actions of `fleet-7` and `fleet-9` - each registers its task kind
- The managed server's borrowed store - task records
- The `ze:related` declarations of the configuration schema - read for the tools of Run diagnostic, never copied
- The batch function, the class question, the observer and the audit bound of `fleet-9` - called as they are

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| Dispatcher and web boundary | Designed | The activity and settings parts go through the shared commands, and so do the three actions, Run diagnostic included. No page starts work on the hub past the dispatcher. The sample retains the same rendering and test seam |
| Component imports and state | Designed | `managed/hub` gains no import. `managed` reads the tools from the configuration package it imports today, and no always-on package imports the opt-in pages. The parts' package imports `web/fleetui` and `web`, as the estate part of `fleet-ui-2` does. `cmd/ze/hub`, which imports both sides, joins them in one tagged file |
| Duplicate state and payloads | Designed | Visibility and history remain owned by the alarm store; the collector keeps names and the last 256 transitions, no alarm. Per-page streams carry region names |
| Outbound registration | Designed | The task commands, the tool command, three parts, the notification and task result fragments, the device Alarms page, and two task kinds, with the two of the relay when `fleet-9` landed first. Each later action registers its own kind |
| Inbound registration | Designed | `taskKindWordTable` is replaced by registered words. The three sample diagnostics are replaced by the registered tools, so no list of tools stands in the pages or in `managed`. The kind filter's values come from the answers. The stream's region reader and writer change together |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `show fleet alarm` answers every field the alarm pages show: kind, severity, device, summary, detail, since, and `hidden-behind` | The prototype's `Alarm` (`source_activity.go`) and `fleet-ui-8` AC-11 | A page column has no source and the real source must ask a second command | Read on 2026-12-26: `AlarmOccurrence` in `internal/component/managed/hub/managed_alarms.go` carries all of them, and `cmd_alarms.go` answers it unchanged | confirmed |
| A-2 | The hub learns the result of a configuration push for each device, and for which version | `handleConfigAck` in `managed_serve.go` | A push task could end with the answer for another version | Read on 2026-12-27: the acknowledgement names its version and whether it was applied, held or refused, and is checked against the active session. Two answers name no version (`refuseUncompared`) or are never sent (`errActiveChangedTwice`), and the version rule has a row for each | confirmed |
| A-3 | A cause hides an alarm of the same device only, so one device's alarms are enough to compute what became shown | `docs/architecture/fleet-interface.md`, "Causes match within one device"; `applyAlarmCauses` | The collector would have to read the estate at each alarm write | Read on 2026-12-26; `TestShownTransitionsMatchTheQuery` compares the two at every step of the move table | confirmed |
| A-4 | A hub of 4,096 devices and 64 streams answers the checks of each stream once a second without harm while events arrive | The checks of a second are comparisons in memory. The readable names are made again only when the logins or the registry change: 64 x 4,096 local judgments at most, over names in memory. An earlier form of this row said that `show fleet devices` answers from memory. That is false: it lists the store's keys and asks the store about each device, so no stream runs it | The pages would slow the hub | `TestEventStreamAsksNoServerEachSecond` (`internal/component/web/fleetui/handler_events_test.go`) proves zero per-tick `Authorize` or `ReadableDevices` rebuilds across 600 one-second ticks (`streamGuard`); `TestStreamMaximum` proves the 64-stream / 16-per-account ceiling | confirmed |
| A-5 | A healthy device is heard from at least every 90 seconds | `internal/component/managed/client.go`: the device sends a ping every 30 seconds and gives up after 3 without an answer | A healthy device could be served after stalled ones, and would still be served by the fourth worker | Read on 2026-12-27 | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A count and the rows behind its link differ | A card figure unlike its table | Counts derived from the tables their links open (AC-14) |
| R-2 | The task model delays or loses a configuration push | `fleet-config-change-live.ci` slower or red | The push is queued before any lock or write of the task model ("A configuration push"); the existing managed suite must stay green unchanged |
| R-5 | A target says Succeeded for a version the device does not run | `TestConfigPushVersionRule` | An answer ends a target only by the version it names; every other answer leaves it running or ends it as Replaced |
| R-6 | The task model changes what a divergence command answers | The existing divergence tests | The decision runs first and unchanged, and its task is made from its answer |
| R-3 | The readable names cost too much when they are made again | A-4's measurement above 5 percent of one core | The names are kept per account instead of per stream, under the same two change numbers |
| R-7 | The new order of the queue delays a push that is fast today | `fleet-config-change-live.ci` slower or red | With no silent device in the queue the order is that of the writes, and all four workers serve it (`TestNoticeQueueOrder`) |
| R-4 | A change on the hub that marks nothing, so a page stays old | A test that changes state and sees no frame | One table test drives every mark of "What marks a change", and the page refetches everything on each reconnect |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Actions could lose progress or run twice, counts could omit off-page alarms, a push could be delayed, and a stream could reveal a device outside its viewer's scope. Test at the owner, dispatcher and two-principal browser boundaries. |
| How is it reverted? | Removing the tagged hub file returns the affected places to "Not available on this hub yet.". The task commands and the alarm commands stay. Task records are versioned, and an older binary leaves unknown keys alone. |
| Who else touches this path? | `fleet-ui-5` and `fleet-ui-8` (the alarms the pages read), `fleet-ui-3` (the Alarms card that carries the hidden line), `fleet-ui-2` and `fleet-ui-4` (the Tasks tab and the actions that create tasks; `fleet-ui-2` also owns the parts, moved there from `fleet-1`), `fleet-ui-6` (its editor commits through the entry point of package 3a, it registers the rollout batch kind, resolution creates tasks, and its Administration page reads the settings), `fleet-5` (its rollouts are what that kind runs), `fleet-9` (it registers task kinds), any long stream that takes a `StandingRight`, `internal/le/site/fleetdemo` (it serves the sample) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| An action over several devices started from a page | → | The hub's task model, the task panel and the live events | `test/web/fleet-task-progress.wb` |
| `show fleet task` on a hub running a task over a managed client | → | The hub's task model and its command | `test/managed/fleet-task-show.ci` |
| A device changes state while a page is open | → | The real source's feed and the page's stream | `test/web/fleet-live-device-state.wb` |
| A browser on the Alarms tab while a device's alarm opens and clears | → | The alarm pages over `show fleet alarm` | `test/web/fleet-alarm-pages.wb` |
| A browser on the Alarms tab while a sample device goes offline | → | The page lists the hidden alarm under its cause | `test/web/fleet-alarm-cause.wb` |
| A client's configuration is written on a real hub while the task panel is open | → | The `config-push` kind, the activity part, the panel | `test/web/fleet-task-live.wb` |
| A commit of `bus hub tasks max-finished` on a running hub | → | Extraction, reload and retention | `test/managed/fleet-task-show.ci` |
| Run diagnostic on ticked devices, posted to `POST /fleet/action/` on a real hub | → | The activity part, `request fleet tool id <tool> run` through the dispatcher, the `diagnostic-run` kind, the relay's batch, the task page | `test/web/fleet-run-diagnostic.wb` |
| `request fleet tool id <tool> run <device> ...` on any command surface | → | The tool command, its checks and the task it starts | `TestFleetToolRun`, and `TestFleetTaskCommandsOnEverySurface`, which gains the command |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Any fleet action on devices | A task exists for it from the moment it starts, visible in the panel, in the Tasks tab of each target and in `show fleet task`. An action on several devices always makes one, a read included | A command on one device that answers its caller at once, and declares so where it is registered, makes no task: the answer goes to the caller and the audit entry is the record. `run`, `operate` and `help` of `fleet-9` on one device are the three. A `monitor` of one device streams to its caller and makes none either. A read of what the hub itself holds makes none, because it does nothing on a device |
| AC-2 | A task over several devices where one fails | The task ends Partly failed, each device shows its own result, and Retry targets only the failed device | None |
| AC-3 | The hub restarts during a task | After restart the task shows Failed with the reason "hub restarted" | Devices that had finished keep their result |
| AC-4 | A condition in `fleet-ui-5`'s alarm table becomes true, then false | The alarm opens, appears in every place "Alarm pages" lists, and clears from all of them | Its history row remains, because the history is the record that it happened |
| AC-5 | A device changes state while a page is open | The tree row, the table row and the cards that count it change without a reload, at the next one-second coalescing tick after the authorized event, plus the time to fetch the fragment | Pages the operator is not viewing do not update, because they have no stream |
| AC-6 | An operator who may not see a device | With an allowed and a forbidden device changed in the same fixture, the operator receives the allowed device’s invalidation. The event for the forbidden device is excluded. | None |
| AC-7 | The stream is lost | The stale banner shows with the time, the page reconnects, and the live fragments refresh once | None |
| AC-8 | `show fleet task` on any command surface: the CLI, MCP, REST, gRPC, SSH and the web command surface | The same data as the pages, as data answering every pipe | None |
| AC-9 | The alarm pages and `show fleet alarm` on the same hub | The pages show the same open alarms `show fleet alarm` answers on every command surface | None |
| AC-10 | A device with a component down goes offline | On the pages the device has one shown alarm, Device offline. Component down has no row of its own, is not in the tree badge or the Alarms card count, and is listed in the offline row's side panel | The `has:cause` table lists it, because that table is the hidden alarms |
| AC-11 | The device of AC-10 comes back and its report still names the component down | Component down has its row again, with the `Since` of the moment the component went down, and a toast is raised as for an opening (choice C-1) | None |
| AC-12 | A component alarm opens and its condition stops while the device is offline | The default table continues to show its offline cause and its side panel records the hidden component occurrence. Its opening and clearing generate neither a top-level row nor a toast. | Its history row shows in the side panel, marked hidden, because the history is the record that it happened |
| AC-13 | Resource high is shown, then its device goes offline | The row leaves the default table with no alarm-cleared event, and is listed under Device offline with its own `Since` | None |
| AC-14 | Any count of alarms on a page, shown or hidden | Following its link lists exactly that many authorized rows across all pages of the same snapshot | None |
| AC-15 | A condition in `fleet-ui-5`'s alarm table becomes true while a cause is open on its device, then false | The alarm appears on the pages only where "Where a hidden alarm appears on the pages" says, and clears from all of them. This narrows AC-4 for a hidden alarm | Its history row remains, marked hidden, because the history is the record that it happened |
| AC-16 | The Alarms tab with the filter term `has:cause` | The hidden alarms are listed as rows, each with the alarm it is hidden behind | None |
| AC-17 | A degraded alarm store, a history row whose hiding is not known, a truncated history, an unreadable task record, a refused command | Each says so where the rows would be, and wherever a count of that list shows: the tab, the card, the tree badge, a group row and the object header. None is drawn as an empty table, a zero, "not hidden" or a complete list | None |
| AC-18 | A 25th operator task while 24 are active; a 25th divergence decision; a fifth configuration push to a connected device while four push tasks are open; a store that refuses the record | The operator's start is refused with the bound named, or with the store's error, and nothing is sent. The divergence command answers as it does today, and its task is Waiting. The fifth push joins the newest open push task. A push is queued in each case, and its task says "not saved" when the store refused it | A task that was not saved is gone after a restart, because the store refused it. The log and `ze doctor` report the store |
| AC-19 | Two retries of one failed task, sent at the same moment | One new task, and one refusal that names it. No device receives the operation twice | None |
| AC-20 | While a page is open the hub restarts, or a transition its viewer could have had is dropped because more than 256 passed | The page shows one toast that some notifications may have been missed, with its links. No old toast is shown again | When only transitions of devices the viewer cannot read were dropped, no toast shows, because nothing was missed |
| AC-21 | With a stream open, an operator signs out; an account that logged in by session, or by a Basic Auth header against a local account, is removed or changed at a reload; an operator loses the right to a device | The stream ends in at most two seconds, or carries nothing more about that device after the frame that removes it | A login nobody can be asked about (`--insecure-web`, or a Basic Auth login that RADIUS or TACACS+ granted with no login set): its stream ends after 15 minutes, because no source tells the hub earlier. A right taken away on a TACACS+ server: the stream sees it at most 5 minutes later, plus the time the server's settings give an answer, because the hub asks a remote server no more often than that |
| AC-22 | A default ze, built without `ze_fleet_ui` | It answers the task commands. It has no `bus hub live-streams` leaf, no fleet route, no collector goroutine and no kept transition | None |
| AC-23 | Version 2 of a device's configuration is written while the device applies version 1. The device acknowledges version 1 and then refuses version 2 | The target does not end at the first answer and ends Failed with the refusal of version 2. An answer that names another version never makes a target Succeeded | None |
| AC-24 | A configuration is written for a device that is not connected | Its task shows Waiting with "it takes this version when it connects", and lights no error dot. When the device connects, its answer for that version ends the task as Succeeded, or as Failed with the device's reason | A push task that waits is never dropped while one of its devices is declared on the hub; for a device that is removed, the target ends Skipped. The waiting task of a retry or of a divergence decision can be dropped when more than 64 of them wait, or past the record bounds ("Task bounds"): the device still takes the version, and its answer is then in the audit trail only |
| AC-25 | A caller retries a failed push, revert or adoption, with and without the right of that operation on that device, and after the device or the hub changed since an adoption | With the right, a new task runs the operation. Without it, the answer names the device as left out, and nothing is done to it. After a change the adoption is refused with the command that shows the present difference, and nothing is written | None |
| AC-26 | A task is made after the hub restarted at any moment, or while its store refuses the number reservation | The task has an identifier that no earlier task of this hub had. The task link of an audit entry opens the entry's own task, or shows "This task is no longer kept" | Numbers have gaps after a restart, because a block is reserved before it is used |
| AC-27 | An alarm of the hub itself opens or clears, with one viewer who may read the whole hub and one who may read every declared device and not the hub | The first gets the frame, the row, the count and, when critical, the toast. The second gets none of them, as `show fleet alarm` answers them | None |
| AC-28 | One account opens a 17th stream while the hub's maximum is not reached | It is answered 503 and its page works without live updates. Another account still gets a stream | None |
| AC-29 | A push reaches the entry point for a connected device with no version and a reason: `template-not-rendered`, `awaiting-rollout` or `nothing-assigned` | The device's session stays open and it is sent no notice. For `template-not-rendered` the target ends Failed at once with the template, the reason and the fix. For `awaiting-rollout` it is Waiting, "Waiting for a rollout", also after 120 seconds. For `nothing-assigned` no target is opened, and an open one ends Skipped with the reason | None |
| AC-30 | A configuration is written for more connected devices than the hub has workers, none of them heard from in the last 90 seconds, and for one healthy device. Then the healthy device and a silent one get a second and a tenth write | The first of three workers to be free takes the healthy device, ahead of the silent ones still in the queue, and it ends Succeeded. A device still in the queue shows "Not started", the task gives the number of them, and none is Failed before it was asked. The 120 seconds of each run from its own notice. Each device has one open target, for the last version, and at most 8 push tasks are active | A silent device ends Failed 10 seconds after the hub began to tell it, because it did not take the notice |
| AC-31 | An event stream of an account that a TACACS+ server authorizes stays open for ten minutes, in which no accepted login and no authentication setting changes, and the right to `show fleet devices` is then taken away on that server | The server is asked at the opening, and at most once every 5 minutes for each of the stream's two commands. No accounting record is written for these checks. The stream ends at the first check after the change | None |
| AC-32 | A device's configuration is committed through the commit entry point with an account, while another writer writes the same device with none | The push target of the first names the account, and that person gets the toast. The target of the second names the hub | When the second write replaces the version of the first before the device was told, the one target names the writer of the version it now wants, because that is the version the device gets |
| AC-33 | An operator ticks several devices, or every match, chooses Run diagnostic, and picks one registered read-only tool. One device is offline, and one refuses the relay. The same start is typed as `request fleet tool id <tool> run <device> ...` | One task of the kind "diagnostic run" starts. Its rows show each device's answer or refusal, under the rights, limits and refusals of the relay. A tool whose command changes state is refused by each device and runs on none. Cancel stops the devices not done yet, and Retry runs the tool on the failed ones. An account without the right does not see the control, and the server refuses its post. A posted command text is not read | None |
| AC-34 | The start or the retry of AC-33 by an account that a hub rule, or a TACACS+ server, refuses the relay line for one of the devices; by an account without the read class on some of them; with 201 devices; with a tool that does not exist, or no longer | The first is refused whole, names the device, starts no task and sends nothing. The second leaves those devices unasked, each with a Failed row, and is refused when none is left. The last two are refused with the number, or with the name of the tool. The command itself is judged and accounted by the dispatcher before any of this. Each refused start or retry leaves one audit entry with the tool and no device, up to 24 for one account in an hour, and then one entry that counts the rest | A right taken away after the questions and before the sending is caught by the class check of the batch only, as for a typed `label` |
| AC-35 | A task of one of the relay's two kinds is read, by command or on a page, by an account that may see its devices and holds the read class on some of them or on none | The answers show for the devices where the account holds the class at that moment. Each other row shows its state and the one line that names the missing right, and no word of the device. The line of a typed `label` shows only to an account with the class on one of its devices | None |
| AC-36 | `request fleet command label <label> run "<line>"` is typed with a line of 100 bytes, with one longer than 1,024 bytes, and with one that holds a secret | Each runs as `fleet-9` says and makes one task. The first task keeps its line whole and offers Retry. The second keeps it cut, the third masked, each with a note, and neither offers Retry | None |
| AC-37 | Run diagnostic on a hub built without BGP, and on a device whose configuration has no BGP | The menu offers Version and Health, and the device answers `show version` and `show health`. No other page of the web interface draws a control for the two tools | None |

- AC-1, "from the moment it starts": a configuration push leaves just before its task is recorded, by decision, so that no task record can delay a committed configuration ("A configuration push"). An answer that arrives in between is still judged for the task.
- AC-3 speaks of a task that is running. A task that waits is not running: it survives a restart unchanged, and a later answer of its device closes it.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Watches an operation across many devices finish or fail | Action, task, task panel, live events | `test/web/fleet-task-progress.wb` |
| 2 | Lists what the hub is doing from any command surface | `show fleet task` through the dispatcher | `test/managed/fleet-task-show.ci` |
| 3 | Sees a device change state without a reload | Hub change, feed, the page's stream, fragment refetch | `test/web/fleet-live-device-state.wb` |
| 4 | Sees the estate's open alarms on the Alarms tab, and sees one clear | `show fleet alarm`, the Alarms tab, the stream | `test/web/fleet-alarm-pages.wb` |
| 5 | Sees one offline alarm instead of the stale alarms of the device behind it, and sees them return when the device does | `show fleet alarm` with `hidden-behind`, the Alarms tab, the side panel | `test/web/fleet-alarm-cause.wb` |
| 6 | Commits a device's configuration and sees whether the device took it | Write, push, acknowledgement, the `config-push` task, the panel | `test/web/fleet-task-live.wb` |
| 7 | Runs one read-only tool on ticked devices and reads each answer | Selection, menu of tools, the tool command, `diagnostic-run` task, relay, device, task page | `test/web/fleet-run-diagnostic.wb` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestTaskCreatedForEveryAction` | `internal/component/managed/tasks_actions_test.go` | AC-1: every registered command that acts on a device, and the configuration push, creates a task through the one entry point. The commands are read from the registry, as "Which operations are tasks" says, and the exemption from the registration, `AnswersCallerAtOnce`: a command with neither a task nor the field fails the test, and so does a command over several devices that carries the field. A command invented by the test, with neither, is caught | |
| `TestFleetToolRun` | `internal/component/managed/cmd_tool_test.go` | AC-33, AC-34: each row of "What the command checks", in its order, with an authorizer that refuses the line for one device and one that stands for a remote server; 1, 200 and 201 devices, a name twice, a hidden and an unknown one; the 60 seconds passing; the longest line of 200 devices against the 255 arguments of a TACACS+ request; one audit entry for a refused start, and the 25th in an hour; one entry for a retry of a relay task that the dispatcher refuses, and none for one of another kind, of an unknown task or without an identifier; a caller who leaves between two questions, after which no question is asked; a retry after the right, or the tool, is gone. A refused start sends nothing and makes no task | |
| `TestDeviceWideTools` | `internal/component/managed/cmd_tool_test.go` | The tools are the `ze:related` declarations of the built schema with the class `inspect` or `diagnose` and no placeholder: the two of `system`, the three of BGP, one more that the test's schema declares, none of class `refresh` or `danger`, and no identifier with two commands among the tools that qualify (`peer-flush` and `peer-teardown` have two and do not qualify). Two qualifying declarations of one identifier with different commands leave it out. A schema without the BGP module gives the two of `system` (AC-37) | |
| `TestYANGSchemaRelatedTools_System` | `internal/component/config/related_yang_test.go` | AC-37: the `system` container holds `system-version` and `system-health`, with the commands `show version` and `show health`, the class `inspect`, the placement `global` and no placeholder. It is red until package 15a adds the two statements | |
| `TestWorkbenchDrawsNoGlobalTool` | `internal/component/web/workbench_enrich_test.go` | AC-37: a list whose node declares a tool of the placement `global` beside one of `row` and one of `table` draws the last two only. The golden files of the web pages stay as they are | |
| `TestRelayAnswersNeedTheReadClass` | `internal/component/managed/task_relay_test.go` | AC-35: one task read by an account with the class on every device, on one and on none; a class taken away after the task ended; the line of a typed `label` | |
| `TestLabelTaskKeepsItsLine` | `internal/component/managed/task_relay_test.go` | AC-36: 1,024 and 1,025 bytes, a line that JSON escapes, a masked secret; when Retry is offered; the `label` command with no start function installed | |
| `TestRunDiagnosticStartsOneTask` | `internal/component/web/fleetui/diagnostic_test.go` | AC-33: ticked rows, every match and the side panel's one device start one task with the devices and the tool, through the dispatcher; a posted text field is not read; an unknown tool, a skipped device, each name that `QuoteCommandWord` would quote (white space, a quote and `\|` among them), 201 devices, a full task list and a viewer without the read class each get their answer; no form or post reaches the operate class | |
| `TestTaskControlsHiddenWithoutRight` | `internal/component/web/fleetui/activity_test.go` | AC-9 of the umbrella: Cancel, Retry and Run diagnostic are drawn for an account that may use them and left out for one that may not, whose post is refused all the same. Run diagnostic is also left out when no tool exists. Drawing a page asks no remote server | |
| `TestRelayTaskKinds` | `internal/component/managed/task_relay_test.go` | AC-33: the test `fleet-9` specifies for the two kinds, written here when `fleet-9` landed first | |
| `TestTaskPartlyFailedRetriesFailedOnly` | `internal/component/managed/hub/managed_tasks_test.go` | AC-2, over a test kind with three devices | |
| `TestTaskRunningAtRestartRecordedFailed` | `internal/component/managed/hub/managed_tasks_test.go` | AC-3: finished targets keep their result, a sent one is unknown, nothing is sent again | |
| `TestTaskBoundsRefuseOrJoin` | `internal/component/managed/hub/managed_tasks_test.go` | AC-18: each row of "Task bounds" at and past its bound | |
| `TestTaskStateFollowsItsTargets` | `internal/component/managed/hub/managed_tasks_test.go` | Each row of the table that gives a task its state, each pair of target states together, and a Waiting target that is answered after the task settled | |
| `TestTaskRetryTwiceStartsOne` | `internal/component/managed/hub/managed_tasks_test.go` | AC-19, and each row of "Retry is safe to press twice" | |
| `TestTaskCancelAlwaysEnds` | `internal/component/managed/hub/managed_tasks_test.go` | A device that never answers cannot keep a canceled task active | |
| `TestTaskStoreFailures` | `internal/component/managed/hub/managed_tasks_store_test.go` | Each row of "Durability", an unreadable and an unknown-version record, and the largest encoded value against each key's bound | |
| `TestConfigPushVersionRule` | `internal/component/managed/hub/managed_tasks_push_test.go` | AC-23: each row of "Which version an answer is about" but those of a target that waits, which `TestConfigPushWaitsForTheDevice` drives, and of a reason in place of a version, which `TestConfigPushWithNoVersion` drives. Version 2 written while version 1 is applied and then refused; the text written back to an earlier version; an answer that arrives before the target is opened, and one from before the write; an answer with no version; a fetch the hub answers with an error | |
| `TestQueuedDeviceIsNeverFailed` | `internal/component/managed/hub/managed_tasks_push_test.go` | AC-30: 60 silent devices and a healthy one against 4 workers, so the last is asked after 140 seconds of the test clock. The queued ones are Pending and counted for as long as they wait, also past 120 seconds; the 120 seconds run from each notice; the healthy one is told as soon as one of three workers is free; a second and a tenth write | |
| `TestNoticeQueueOrder` | `internal/component/managed/hub/managed_notify_queue_test.go` | AC-30 (the order): each row of "The queue of notices": three workers take a device heard from before a silent one, the fourth the oldest name, the order of the writes when no device is silent, a name once, a device that disconnects | |
| `TestPushWriterIsTheActor` | `internal/component/managed/hub/managed_tasks_push_test.go` | AC-32: each row of "Who wrote a configuration", the task's actor over the readable targets, and `limit actor` | |
| `TestCommitEntryPointRefusesEmptyAccount` | `internal/component/managed/hub/managed_tasks_push_test.go` | AC-32: a commit with an empty account is refused. The write did not run, no mark is left, and no push is queued | |
| `TestConfigPushFailureRows` | `internal/component/managed/hub/managed_tasks_push_test.go` | Each row of "How a push can fail" but the disconnect before the send (`TestConfigPushWaitsForTheDevice`) and the device with no version (`TestConfigPushWithNoVersion`), the notice that cannot be built with its connection left open included. A newer version written while the push is under way, for each way the push ends with the device still connected: the target stays Pending and is asked for the newer version. A new sampling interval and a revert open no push target | |
| `TestConfigPushWaitsForTheDevice` | `internal/component/managed/hub/managed_tasks_wait_test.go` | AC-24: Waiting, also after a disconnect between the queue and the send, and after a push that fails and closes the connection when a newer version was written meanwhile; replaced by a newer write; closed by the device's answer after a hub restart; Failed when the device is connected for 120 seconds without an answer, or when its 5th connection in a row ends without one, no failed count before that; a newer version starts the 5 again | |
| `TestPushTaskClosesToNewDevices` | `internal/component/managed/hub/managed_tasks_wait_test.go` | Each row of "Push tasks": the 300 seconds, the fifth push, a task that is due to close while 4 closed ones are active, and at most 8 active under a write every second for 20 minutes of the test clock, once with notices that go at once and once with 4,096 stalled devices in the queue | |
| `TestWaitingPushTasksAreKept` | `internal/component/managed/hub/managed_tasks_wait_test.go` | AC-24: 32 waiting push tasks and one more target, an active one that settles then, 4,096 devices that all wait, `max-finished` lowered to 1, a removed device, and the ended targets that leave past 8,192 without changing the state of their task | |
| `TestConfigPushWithNoVersion` | `internal/component/managed/hub/managed_tasks_wait_test.go` | AC-29: each row of "A device with nothing to receive", for a new target and for an open one, with a reason the test supplies | |
| `TestPushIsQueuedBeforeTheTask` | `internal/component/managed/hub/managed_tasks_push_test.go` | The push leaves and the write returns while the task model's lock is held and while the task store blocks or refuses | |
| `TestTaskNumbersAreNeverReused` | `internal/component/managed/hub/managed_tasks_store_test.go` | AC-26: each row of "Task numbers", a stop at every write of the mark included | |
| `TestDivergenceDecisionTask` | `internal/component/managed/cmd_divergence_test.go` | One adoption makes one task with the person as actor; two adoptions of one device at once, in both orders of return, make one decision task; each row of "A divergence decision"; the 25th decision; unchanged answers | |
| `TestRetryRights` | `internal/component/managed/cmd_tasks_test.go` | AC-25: each row of "What a retry may do", with a caller who may revert and not adopt, rights removed after the first task, and a device changed since | |
| `TestTaskAnswersCoverReadableDevicesOnly` | `internal/component/managed/cmd_tasks_test.go` | Targets, counts, state, audit identifiers and the group's name for a restricted caller; the unknown-task refusal; a test kind registered without a right to see answers, whose answers nobody sees, and one that says every reader of the device may see them; the two real kinds: a viewer without the relay's read class sees the answers of `config-push` (from package 3c on) and of `divergence-resolution` (from package 4a on) | |
| `TestFleetAuditLimitTask` | `internal/component/managed/cmd_audit_test.go` | The link in both directions, within the caller's devices | |
| `TestEveryChangeMarksItsDevice` | `internal/component/managed/hub/managed_changes_test.go` | R-4: each row of "What marks a change", the "every device" bound, and one event for 4,096 devices in a second | |
| `TestShownTransitionsMatchTheQuery` | `internal/component/managed/hub/managed_changes_test.go` | A-3, and each row of the move table | |
| `TestCheckManagedTaskWrite`, `TestCheckManagedTaskCorrupt` | `internal/component/plugin/doctor/check_managed_runtime_test.go` | The two task store findings, each with its fix, as `TestCheckManagedAuditWrite` and `TestCheckManagedAuditCorrupt` do for the audit | |
| `TestHubTasksConfig` | `internal/component/config/hub_tasks_config_test.go` | `bus hub tasks max-finished`: the default, 1, 384, and the refusals of 0 and 385, as `TestExtractHubConfigAudit` does | |
| `TestFleetTaskCommandsOnEverySurface` | `cmd/ze/hub/fleet_registry_surface_test.go` | AC-8: the CLI, SSH, MCP, REST, gRPC and the web command surface list and serve `show fleet task` with one answer, as `TestFleetRegistryCommandsOnEverySurface` does for the registry commands | |
| `TestEventStreamCarriesOnlyVisibleDevices` | `internal/component/web/fleetui/handler_events_test.go` | AC-6: no frame at all for a forbidden device or task, the tree region included | |
| `TestEventStreamFollowsRightsAndSession` | `internal/component/web/fleetui/handler_events_test.go` | AC-21 with each kind of login, a relabel, a removal, a readable set that cannot be read, and each ending "Who a stream answers" lists | |
| `TestStandingRightAsksAtMostEveryFiveMinutes` | `internal/component/aaa/standing_right_test.go` | AC-31 (the right): each row of "A right that stands for a long time", over an authorizer that counts its requests and an accountant that must receive nothing. A server that is down: strict fallback refuses, and without it the local rights answer, once yes and once no | |
| `TestStandingRightSeesTheStoredIdentity` | `cmd/ze/hub/aaa_lifecycle_standing_right_test.go` | AC-21, AC-31: a right that is asked between the setters and the store of the new identity gets the old answer, and its next check asks again and gets the new one. For a publish, a stage and the restore of a rollback, and for a new chain of authorizers that is installed and rolled back. The lifecycle gives the test a point between the setters and the store | |
| `TestEventStreamAsksNoServerEachSecond` | `internal/component/web/fleetui/handler_events_test.go` | AC-31 (the stream): ten minutes of the test clock with an event every second, the requests and accounting records counted; no command dispatched by the stream; the readable names made again only at a change; each of the two rights refused | |
| `TestHubAlarmsReachOnlyHubReaders` | `internal/component/web/fleetui/handler_events_test.go` | AC-27: frame, toast, row and count against the answer of `show fleet alarm`, for a viewer of every declared device who may not read the hub | |
| `TestHiddenAlarmLeavesOnlyHistory` | `internal/component/web/fleetui/activity_live_test.go` | AC-12: a component alarm that opens and stops while its device is offline gives no row and no toast, and one history row marked hidden | |
| `TestEveryAbsentPartRendersNotAvailable` | `internal/component/web/fleetui/absent_walk_test.go` | `fleet-ui-2`'s registry walk, over every page, tab, card, panel and fragment of this spec, each part absent and failing | |
| `TestLiveStreamsSettingRange` | `internal/component/web/fleetui/yang/live_streams_test.go` | `bus hub live-streams`: 0 and 64 accepted, 65 refused, 64 by default | |
| `TestStreamMaximum` | `internal/component/web/fleetui/handler_events_test.go` | 0, the maximum, one more, a lowered maximum with streams open, and the 17th stream of one account beside the first of another (AC-28) | |
| `TestRequestLoginStillValid` | `internal/component/web/auth_test.go` | The question a stream asks: a session, a Basic Auth login of a local account before and after its removal, and a login nobody can be asked about | |
| `TestNotificationsFollowTheCursor` | `internal/component/web/fleetui/activity_live_test.go` | AC-20, no second copy, first load, another account's task, a push task with targets of two writers (AC-32), a device outside the page's scope, an empty account | |
| `TestCursorTellsTheBrowserNothing` | `internal/component/managed/hub/managed_changes_test.go` | Two cursors for one number differ and have one length, a changed cursor and one of another collector are refused, toast identifiers have no order, and drops of a hidden device alone show no toast | |
| `TestPartsRefuseARequestWithoutAViewer` | `internal/component/web/fleetui/activity/source_test.go` | The three parts | |
| `TestActivityPartSaysWhatIsMissing` | `internal/component/web/fleetui/activity/source_test.go` | AC-17, a snapshot lost between pages, and a list of more than 1,024 alarms | |
| `TestFleetAlarmsListP95At2000Devices` | `cmd/ze/hub/fleet_ui_perf_test.go` (`fleetperf` tag), beside `TestFleetPagesP95At2000Devices` of `fleet-ui-2` | AC-6 of the umbrella: the Alarms list of the estate over 2,000 devices with more than 1,024 open alarms, unfiltered and filtered. 95 of 100 warm requests answer within 1 second. Every page of one snapshot is read, and one page of rows is drawn. It records the bytes, the slowest request and the host | |
| `TestAlarmCountsMatchTheirRows` | `internal/component/web/fleetui/links_test.go` | AC-14, AC-15: the tree badge, the card count and the hidden count against the tables their links open | |
| `TestDegradedListSaysSoAtEveryCount` | `internal/component/web/fleetui/activity_live_test.go` | AC-17, for the tasks: the header, the panel's tabs, the Tasks tabs and `/fleet/tasks/`; for the alarms: the tab, the card, the tree badge, a group row and the object header. Each with a count and with none | |
| `TestDefaultBuildHasNoFleetStreamSetting` | `cmd/ze/fleet_sample_absent_test.go` | AC-22 | |
| `TestFleetPageMetrics` | `internal/component/web/fleetui/metrics_test.go` | "Two metrics": the gauge rises when a stream opens and falls once for each way a stream ends; a refused stream never raises it; a page that fails to render is counted once and a page that shows an error state is not; with no metrics registry nothing is counted and nothing fails | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Per-device result | 0 to `TaskAnswerBytesMax` (16384) bytes | 16384 bytes shown whole | N/A | 16385 bytes cut, with the note saying so |
| Toasts shown at once | 0 to 4 | Four shown | N/A | A fifth is counted, not shown |
| Open fleet streams | 0 to the configured maximum | The maximum | N/A | One more: the page works without live updates and says so |
| `bus hub live-streams` | 0 to 64 | 64 | N/A | 65 refused at commit |
| Open fleet streams of one account | 0 to 16 | 16 | N/A | The 17th is answered 503 |
| Age of a push task that takes a device | 0 to 300 seconds | Just under 300 | N/A | At 300, with fewer than 4 closed push tasks active, the device goes to another task |
| Time for a device's answer, from the sending of its notice | 0 to 120 seconds | Just under 120 | N/A | At 120 the target is Failed |
| Connections of a waiting device that end without an answer | 0 to 5 | The 4th leaves it Waiting | N/A | At the end of the 5th the target is Failed |
| Age of a server's answer that a stream uses | 0 to 300 seconds | Just under 300 | N/A | At 300 the server is asked again |
| Active push tasks that are closed | 0 to 4 | 4 | N/A | A fifth stays open until one of the four ends |
| Reserved task numbers | 1 to 256 in a block | 256 | N/A | 257 needs the next stored mark |
| `bus hub tasks max-finished` | 1 to 384 | 384 | 0 refused at commit | 385 refused at commit |
| Waiting push tasks | 0 to 32 | 32 | N/A | A 33rd is not made: the target joins the newest |
| Waiting tasks operators started | 0 to 64 | 64 | N/A | At 65 the one that began to wait first is dropped |
| Target records of the waiting push tasks | 0 to 8,192 | 8,192 | N/A | At 8,193 the ended target that ended first leaves |
| Result rows of one page | 1 to 128 | 128 | N/A | 129 results answer 128 rows and a cursor |
| Devices of one tool start | 1 to 200 | 200 | 0 refused | 201 refused, with the number |
| Line a `label` task keeps | 1 to 1,024 bytes in JSON form | 1,024 kept whole | N/A | 1,025 cut, with a note and no Retry |
| Refused starts of one account in an hour | 0 to 24 entries | 24 | N/A | The 25th is counted in one further entry |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-task-progress` | `test/web/fleet-task-progress.wb` | Browser test over the sample source, stepped: a task over several devices, one of which fails, its progress and result visible as they happen, Retry over the failed device | |
| `fleet-task-show` | `test/managed/fleet-task-show.ci` | A real hub running a task over a real managed client answers it in `show fleet task` and in `show fleet task` with `limit id`, lists its audit entry, and keeps it as Failed "hub restarted" when the hub restarts before the client answers. A commit of `max-finished 1` leaves one finished task | |
| `fleet-task-live` | `test/web/fleet-task-live.wb` | A real hub: a configuration written for `edge-01` appears in the open task panel and ends Succeeded without a reload | |
| `fleet-live-device-state` | `test/web/fleet-live-device-state.wb` | A real hub. AC-5: the managed client leaves, and the tree row, the table row and the card that counts it change without a reload | |
| `fleet-stream-lost` | `test/web/fleet-stream-lost.wb` | Browser test over the sample source, stepped. AC-7: one step closes the open streams and refuses new ones, and the stale banner shows with its time. The next step admits streams again and has changed a device meanwhile. The page reconnects by itself, the banner goes, the table shows the change, and the root's `data-fleet-refreshed` is 1: the regions were fetched again once | |
| `fleet-alarm-pages` | `test/web/fleet-alarm-pages.wb` | A real hub. AC-4, AC-9: an alarm opens on the Alarms tab of the estate and of the device, on the tree badge and on the card, and clears from them | |
| `fleet-alarm-cause` | `test/web/fleet-alarm-cause.wb` | Browser test over the sample source, stepped. AC-10, AC-11, AC-13, AC-16 as the operator sees them: the row leaves, the offline row carries the count, the side panel lists it, `has:cause` lists it, and it returns when the device does | |
| `fleet-run-diagnostic` | `test/web/fleet-run-diagnostic.wb` | A real hub with a managed client that grants the relay and configures no BGP. AC-33 and AC-37: the operator ticks `edge-01`, picks "Version", follows the toast to the task and reads the device's answer. The dialog has no text field. AC-34: a second account, for which a hub rule refuses the relay of `show errors` on `edge-01`, picks "BGP Errors" by a post of its own, reads the refusal, and `show fleet task` holds no second task | |
| `TestFleetPagesNarrowAndKeyboard` | `internal/component/web/testing/fleet_pages_integration_test.go`, which `fleet-ui-2` creates | AC-7 and AC-8 of the umbrella, on the Alarms tabs, the Tasks tabs, `/fleet/tasks/`, the task panel and the form of Run diagnostic | |

## Files to Modify

Always-on hub:
- `internal/component/managed/yang/ze-managed-cmd.yang`: declare the task read, the two actions, the tool command and the audit's task key.
- `internal/component/managed/cmd_divergence.go`: register the divergence kind, set and clear the decision's own mark, make the decision's task from its answer, and take a decision again for a retry.
- `internal/component/managed/hub/managed_registry.go`: in a device's record the moment of the last write, whether it was connected then, the moment its notice was sent, the moment it was last heard from and the writers' marks; the change number of the registry; and the device's answers given to the task model with their version.
- `internal/component/managed/hub/managed_registry_versions.go`: `MarkManagedConfigChanged` notes the moment of the write, and a reader answers the registry's names from memory.
- `internal/component/managed/cmd_audit.go` and `internal/component/managed/hub/audit.go`: the task metadata and its query.
- `internal/component/managed/hub/managed_serve.go`: own the task model and the collector, mark changes, start push tasks, give the acknowledgement to the running task, take the next name of the queue in the order of "The queue of notices", and hold the commit entry point that takes the writer's account.
- `internal/component/managed/hub/managed_alarms.go`: report the critical alarms of a device, or of the hub, that became shown, and answer the hub-scope rule of `allowsHubScopeLocked` to the stream and the notification fragment.
- `internal/component/managed/hub/managed_apply.go`: at a reload apply the task count, end the targets of the devices it removes as Skipped, and mark the registry change in the collector.
- `internal/component/aaa/login_profiles.go` and `cmd/ze/hub/aaa_lifecycle.go`: count each change of the accepted logins and of the installed chain of authorizers, for the standing right. The count moves after the new identity or chain is in place, never in the two setters ("When the count of login changes moves").
- `internal/component/plugin/yang/ze-plugin-conf.yang`: the finished task count.
- `internal/component/plugin/types.go` and `internal/component/config/loader_extract.go`: the setting's type, default, validation and extraction.
- `internal/component/managed/register.go`: call the registration of the task commands and of the tool command.
- `internal/component/managed/register_value_kinds.go`: the value kinds of the task identifier, state and kind, each checked and completed from one registry.
- `internal/component/managed/hub/managed_doctor.go`: the task store's health in the record the runtime checks read.
- `internal/component/plugin/doctor/check_managed_runtime_test.go`: the two new checks.
- `internal/component/managed/hub/doctor_codes.go`, `internal/component/plugin/doctor/check_managed_runtime.go` and `internal/component/plugin/doctor/register_external.go`: the two task store codes, their checks and the checks' registration.
- `internal/component/managed/hub/audit_wiring_test.go`: it calls the reload's prepare function, which gains the task setting.
- `cmd/ze/hub/main.go`, `cmd/ze/hub/managed_server.go` and `cmd/ze/hub/main_reload.go`: hand the setting to the managed server, and install and withdraw the task commands' target.
- `pkg/zefs/keys.go`: the task key family.

Web, always on:
- `internal/component/web/auth.go`: let a handler ask whether the login of its request is still valid, for a session and for a Basic Auth header.
- `internal/component/aaa/httpsession/store.go`: answer that question for the facts of a login that made no session, with the check sessions use.

Fleet interface, behind the opt-in tag:
- `internal/component/web/fleetui/source_activity.go`, `internal/component/web/fleetui/source_events.go` and `internal/component/web/fleetui/source_config.go`: the changes listed at the end of "Dependencies and readiness", and the configured stream maximum.
- `internal/component/web/fleetui/register_activity_pages.go` and `internal/component/web/fleetui/register_tabs.go`: the device's Alarms page and tab, the task result and notification fragments, the missing alarm tab entry.
- `internal/component/web/fleetui/handler_events.go` and `internal/component/web/fleetui/assets/fleet.js`: the checks of "Who a stream answers", the notifications region, the panel's last opening.
- `internal/component/web/fleetui/register.go`, `internal/component/web/fleetui/handler_events.go` and `internal/component/web/fleetui/handler_shell.go`: the registration and the two counting points of "Two metrics".
- `internal/component/web/fleetui/component_toast.templ`: a toast's element identifier.
- `internal/component/web/fleetui/handler_alarms.go` and `internal/component/web/fleetui/page_activity.templ`: the hidden rows, the cause filter, history marks, totals, and the notes of AC-17.
- `internal/component/web/fleetui/handler_tasks.go`, `internal/component/web/fleetui/shell_states.go`, `internal/component/web/fleetui/shell_view.go` and `internal/component/web/fleetui/shell.templ`: real actions, registered kind words, results on demand, panel and header.
- `internal/component/web/fleetui/derive.go`, `internal/component/web/fleetui/summary.go`, `internal/component/web/fleetui/pages.go`, `internal/component/web/fleetui/handler_devices.go` and `internal/component/web/fleetui/handler_dashboard_cards.go`: shown and hidden figures over the whole authorized list.
- `internal/component/web/fleetui/handler_admin.go`: the settings page over the changed settings.
- `internal/component/web/fleetui/state.go`, `internal/component/web/fleetui/component_view.go`, `internal/component/web/fleetui/component_task.templ` and `internal/component/web/fleetui/component_gallery.go`: the four new task states with their words, keys and tones, a task row that waits, and the gallery that draws every state.
- `internal/component/web/fleetui/tree.go`, `internal/component/web/fleetui/handler_tree.go`, `internal/component/web/fleetui/handler_shell.go`, `internal/component/web/fleetui/register_devices.go` and `internal/component/web/fleetui/handler_dashboard.go`: the readers of a device's alarm and task counts and of the scope's alarms, over the shown alarms, with the mark of an incomplete list.
- `internal/component/web/fleetui/sample/activity.go`, `internal/component/web/fleetui/sample/source.go`, `internal/component/web/fleetui/sample/config.go`, `internal/component/web/fleetui/sample/rollout.go` and `internal/component/web/fleetui/sample/register/register.go`: sample facts, paging and settings, a hidden alarm, a task that waits, and the audit result of each new task state. Sample actions remain demonstrative.
- `internal/component/web/fleetui/sample/script.go`: each scripted event names its devices in the list, and two steps after the ones of today close the streams and admit them again.
- `internal/component/web/fleetui/presentation_test.go`, `internal/component/web/fleetui/manage_test.go`, `internal/component/web/fleetui/fixture_source_test.go`, `internal/component/web/fleetui/fixture_test.go`, `internal/component/web/fleetui/activity_test.go`, `internal/component/web/fleetui/state_test.go`, `internal/component/web/fleetui/summary_test.go`, `internal/component/web/fleetui/tree_test.go`, `internal/component/web/fleetui/visual_test.go`, `internal/component/web/fleetui/handler_shell_test.go`, `internal/component/web/fleetui/handler_events_test.go`, `internal/component/web/fleetui/source_events_test.go`, `internal/component/web/fleetui/sample/kinds_test.go`, `internal/component/web/fleetui/sample/source_test.go`, `internal/component/web/fleetui/sample/estate_test.go`, `internal/component/web/fleetui/sample/script_test.go` and `internal/component/web/fleetui/sample/register/register_test.go`: they read the changed types, the changed methods or the deleted word table. Each keeps what it asserts.
- `internal/component/web/fleetui/component_gallery_test.go`, `internal/component/web/fleetui/golden_components_test.go`, `internal/component/web/fleetui/golden_shell_test.go`, `internal/component/web/fleetui/golden_dashboard_test.go` and `internal/component/web/fleetui/dashboard_test.go`: the new states, the hidden line and the notes in the drawn components, with their golden files.
- `internal/component/web/fleetui/links_test.go`: the alarm counts against their tables.
- `internal/component/web/fleetui/handler_devices_action.go`, `internal/component/web/fleetui/handler_devices.go` and `internal/component/web/fleetui/page_devices.templ`: Run diagnostic in place of the three sample entries, its choice of a tool in the confirm dialog, and its start. In `handler_devices.go`, `devicesMenu` is the entry point of a row and of the side panel: its Run diagnostic item opens the dialog for that device.
- `internal/component/web/fleetui/sample/activity.go`: the sample's activity part answers `RunDiagnostic` with a sample task over the picked tool, so the review build shows the whole path.

Always-on, for the tools of Run diagnostic:
- `internal/component/config/system/yang/ze-system-conf.yang`: the two `ze:related` statements on `system`, with a revision.
- `internal/component/config/related_yang_test.go` and `internal/component/web/workbench_enrich_test.go`: the cases "Unit Tests" names.

Always-on, when this spec lands before WP8 of `fleet-9`:
- `internal/component/plugin/dispatch/handler.go`: the field `AnswersCallerAtOnce` of a registration.

Tests of the always-on code that gain a case:
- `internal/component/managed/cmd_divergence_test.go`, `internal/component/managed/cmd_audit_test.go`, `internal/component/web/auth_test.go`, `cmd/ze/hub/fleet_registry_surface_test.go` and `cmd/ze/fleet_sample_absent_test.go`: the cases "Unit Tests" names.

Read against the references of the changed types and left as they are:
`internal/le/site/fleetdemo/render.go` builds one toast with named fields, and
`internal/component/managed/limit_keys.go` declares its key sets generically. The
other tests that build a `DivergenceTarget` stay too: the target's new members
are optional, as `RecordAudit` is, and without them no task is made.

Pages:
- `docs/architecture/fleet-interface.md`: device tabs, Activity, the stream's regions and checks, the notification fragment.
- `docs/architecture/fleet-alarms.md`: the shown transitions the store reports.
- `docs/architecture/fleet-config.md`: the task model, its store, the queue of notices, the commit entry point and the audit link.
- `docs/architecture/aaa-tacacs.md`: the standing right, when it asks a server, and that it writes no accounting record; and the question the tool command asks for each device.
- `docs/architecture/web-interface.md`, "Related-tool execution": the fleet pages read the same declarations for Run diagnostic, and no page of the web interface draws a tool of the placement `global`.
- `docs/guide/authorization.md`: the rights of the tool command and of a retry, who sees the answers of a relay task, and an example of a rule for each.
- `docs/architecture/doctor-and-health-checks.md`: the two task store checks in its table of managed runtime checks.
- `docs/architecture/api/commands.md`, `docs/guide/command-reference.md` and `docs/guide/audit.md`: the task commands, and the task link of an audit entry.
- `docs/features/fleet-management.md` and `docs/guide/fleet-config.md`: tasks for the operator, and the two settings.
- `docs/plugin-development/metrics.md` and `docs/guide/monitoring.md`: the two metrics of "Two metrics", the first in its inventory, the second for the operator, both saying that only a build with the fleet interface has them.

## Files to Create

Five files that `fleet-ui-2` creates and this spec then changes are listed here,
because none exists today:
- `cmd/ze/hub/fleet_ui_perf_test.go`: package 13a adds the time of the Alarms list.
- `docs/guide/fleet-interface.md`: this spec adds the sections on live updates, notifications, tasks and the alarm pages. The package that builds the pages writes their section.
- `internal/component/web/fleetui/absent_walk_test.go`: this spec adds the exemption row of the dot. The walk finds the new pages by itself.
- `internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang`: this spec adds the stream maximum to it.
- `test/web/fleet-estate-live.wb`: this spec changes the Alarms card assertion, with a verdict of the test judge.

For Run diagnostic, packages 15a and 15b:
- `internal/component/managed/cmd_tool.go` and `internal/component/managed/cmd_tool_test.go`: the tool command, its checks, and the reading of the tools.
- `internal/component/web/fleetui/diagnostic_test.go`: the form and the start of the task.
- `test/web/fleet-run-diagnostic.wb`: the same on a real hub.
- `internal/component/managed/task_relay.go` and `internal/component/managed/task_relay_test.go`: the two task kinds over the batch of `fleet-9`, when `fleet-9` landed first. When this spec landed first, `fleet-9` WP12d writes both, before package 15a starts, and 15a adds what this spec says of the two kinds: who sees an answer, the kept line, and the checks of a retry.

This spec creates:
- `internal/component/managed/hub/managed_tasks.go`, `internal/component/managed/hub/managed_tasks_store.go`, `internal/component/managed/hub/managed_tasks_push.go` and `internal/component/managed/hub/managed_tasks_wait.go`, with their tests: kinds, tasks, bounds, restart, retention, cancel, retry, the store, the push kind, and the targets that wait.
- `internal/component/managed/hub/managed_notify_queue_test.go`: the order of the queue.
- `internal/component/aaa/standing_right.go` and `internal/component/aaa/standing_right_test.go`: the right of an account that a long stream holds, for any caller.
- `cmd/ze/hub/aaa_lifecycle_standing_right_test.go`: the order of the stored identity and the count of login changes.
- `internal/component/config/hub_tasks_config_test.go` and `internal/component/web/fleetui/yang/live_streams_test.go`: the ranges of the two settings.
- `internal/component/managed/hub/managed_changes.go` and its test: the collector and the kept transitions.
- `internal/component/managed/cmd_tasks.go` and its test: the command registrations over the serving hub's task model.
- `internal/component/managed/tasks_actions_test.go`: AC-1 over the registered commands.
- `internal/component/web/fleetui/activity/register.go`, `internal/component/web/fleetui/activity/source.go` and `internal/component/web/fleetui/activity/source_test.go`: the activity, event and settings parts. They take the change functions as arguments.
- `cmd/ze/hub/register_fleet_ui_activity.go`: under the web and fleet interface tags and without the sample tag, link the parts and turn the managed server's changes into fleet events.
- `internal/component/web/fleetui/handler_live_notifications.go`: the notification fragment.
- `internal/component/web/fleetui/metrics.go` and `internal/component/web/fleetui/metrics_test.go`: the two metrics of "Two metrics".
- `internal/component/web/fleetui/activity_live_test.go`: notifications, page totals and order beyond 1,024 authorized alarms, and mixed permissions.
- `test/web/fleet-task-progress.wb`, `test/web/fleet-task-live.wb`, `test/web/fleet-live-device-state.wb`, `test/web/fleet-stream-lost.wb`, `test/web/fleet-alarm-pages.wb`, `test/web/fleet-alarm-cause.wb`
- `test/managed/fleet-task-show.ci`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The task commands, the audit key, the finished task count, and in the opt-in module the open stream maximum |
| YANG validation constraints | Yes | Ranges for the two settings; a pattern for the task identifier, checked before the state lookup. The tool identifier is one word of 1 to 64 bytes, the bound of a `ze:related` identifier. |
| YANG custom validators | No | The settings are scalar ranges. State, permission and retry eligibility are checked by the serving command. |
| CLI commands/flags | Yes | `show fleet task`, `request fleet task id <id> cancel`, `request fleet task id <id> retry`, `request fleet tool id <tool> run <device> [<device> ...]` |
| CLI grammar (keyword before value) | Yes | `id <id>` before the action, for a task and for a tool; `limit <key> <value>` on the read. The devices are one `ze:rest-of-line` leaf, because a command argument has no repeated form |
| Editor autocomplete | Yes | Generate schema-driven help and completion for the task actions and typed ID. The tool identifier completes from the registered tools, and the devices from those the caller may see |
| Functional test for new RPC/API | Yes | `test/managed/fleet-task-show.ci`; the tool command on a real hub in `test/web/fleet-run-diagnostic.wb` |
| Pipe completeness | Yes | Exercise registered typed answers through the generic JSON and table pipes. |
| Env var registration | No | Both settings are modeled configuration. |
| Doctor check for runtime dependencies | Yes | `check_managed_runtime.go` reads the task store's health, as it reads the audit store's. |
| Doctor code per problem class | Yes | `doctor-managed-task-write-failed` and `doctor-managed-task-corrupt`, beside the audit's codes. |
| Prometheus counters/metrics | Yes | The fleet event streams open now, and the fleet pages that failed to render: "Two metrics", package 9c. Progress and refusals are answered by the task commands and by the answer to a stream request |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP wire surface |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | docs/features/fleet-management.md |
| 2 | Config syntax changed? | Yes | docs/guide/fleet-config.md |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, the task commands, the tool command and `show fleet audit`; `docs/guide/audit.md`, the task link; `docs/guide/authorization.md`, the rights of the tool command and of the answers |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | No | No standalone plugin is introduced. |
| 6 | Has a user guide page? | Yes | `docs/guide/fleet-interface.md`, which `fleet-ui-2` creates, gains four sections: live updates (9b), notifications (11), tasks (12) and alarm pages (13). `docs/guide/fleet-config.md` gains the two settings |
| 7 | Wire format changed? | Yes | docs/architecture/fleet-interface.md documents the added stale region and typed page answers. |
| 8 | Plugin SDK/protocol changed? | No | The generic plugin SDK and managed device wire protocol are unchanged. |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC behavior |
| 10 | Test infrastructure changed? | No | Use the existing managed and browser harnesses, and the `fleet-hub` kind of `fleet-ui-2`. |
| 11 | Affects daemon comparison? | No | The fleet UI introduces no routing protocol or daemon comparison. |
| 12 | Internal architecture changed? | Yes | `docs/architecture/fleet-interface.md`, `docs/architecture/fleet-config.md`, `docs/architecture/aaa-tacacs.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md`: the two metrics of package 9c in its inventory |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The managed command registrations and the fleet page, part and event inventories. |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Update fleet-interface.md, fleet-alarms.md and fleet-config.md source anchors for the modified symbols. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | docs/guide/fleet-config.md and docs/guide/command-reference.md. |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/fleet-management.md`, `features/live-credential-revocation.md` (and `features/login-service-authorization.md`) | `fleet-management.md` updated for `show fleet task`, cancel/retry, `bus hub tasks max-finished`, `task.cancel`/`task.retry`, `fleet-task-show.ci`; `live-credential-revocation.md` updated in closure to note fleet event streams end when login is removed | WP 4c, closure |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md`, `docs/guide/audit.md`, `docs/guide/authorization.md`, `docs/guide/monitoring.md` | Live tasks/cancel/retry/`diagnostic-run`/`request fleet tool`, SSE stream caps, notifications, device Alarms tab & `has:cause`, audit `limit task`, and `ze_web_fleet_*` metrics; closure removed remaining "sends nothing yet" statements | WPs 4b..15b, closure |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rn -i -E "fleet\|alarm\|task" website/use-cases/ website/faq/` hits only `website/use-cases/fleet-management/index.md`, which covers enrollment, divergence, and template/rollout scope without naming tasks, SSE streams, or Alarms tabs | No website guide/FAQ statement made wrong | checked |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -rn -i -E "fleet\|alarm\|task" docs/comparison.md website/compare/` finds zero fleet UI/task/alarm comparison rows (`website/compare/nos.md` uses "task" in general prose only) | No comparison table mentions fleet tasks, alarms, or SSE | checked |
| Wiki (`Fleet-Management.md`, `Command-Reference.md`, `Fleet-Interface.md`, `Fleet-Config.md`) | External wiki pages matching the updated `docs/` pages (sandbox blocks reading external wiki checkout) | Follows updated `docs/` pages above | wiki sync |

## Design presentation

### What changes

The hub records work before it sends it to devices. The task panel and task commands use the same record to show progress, cancel outstanding work and retry failed targets. The two operations of today, a configuration push and a divergence decision, become the first tasks. The alarm pages read the hub's visibility decision. A viewer receives changes only for actions or devices their current permissions allow.

A default ze gains the task commands and one hub setting. Everything about pages stays in the opt-in fleet interface.

### Before and after

Today Retry in the prototype reports that no task was started. With the real hub, if two devices succeeded and one failed, Retry returns a new task ID targeting just the failed device. The original task keeps all three outcomes. If the hub restarts partway through an operation, completed results survive and the interrupted task explains why it stopped.

Today an operator who commits a configuration for `edge-01` learns the result from `show fleet devices`. After this work, `show fleet task` lists the push as running, and then as succeeded, or as failed with the reason the device gave. When `edge-01` is not connected, the task is Waiting and says "it takes this version when it connects". It ends when `edge-01` connects and answers.

An operator commits twice in a minute. `edge-01` applies the first version and refuses the second. The task does not say Succeeded because of the first answer: it ends Failed with the reason for the second.

An adoption for `edge-01` failed yesterday, and `edge-01` was edited again since. Retry adopts nothing. It says that the device now holds another version and names `show fleet divergence | limit name edge-01`.

Today Run diagnostic on ticked devices answers that the prototype changed nothing. After this work an operator ticks `edge-01`, `edge-02` and `edge-03`, picks "BGP Errors" from the menu of tools and confirms. One task starts. It shows what `show errors` answered on the first two and, for `edge-03`, that it is offline. Retry asks `edge-03` alone. The page sends the name of the tool and never a command. The same start in a terminal is `request fleet tool id bgp-errors run edge-01 edge-02 edge-03`, and at most 200 devices fit in one start. The menu holds the tools that modules register for a whole device: Version, Health, BGP Health, BGP Warnings and BGP Errors. So a device that runs no BGP can be asked too. Another command, such as `show interface`, runs on several devices from a terminal, with `request fleet command label`.

A hub rule that forbids an operator `request fleet command device core-01 run "show errors"` also forbids the tool on `core-01`: the start is refused, names `core-01`, and nothing is sent. A colleague who may see `edge-01` in the list but may not run commands on it sees that the task succeeded there, and not what the device answered.

An operator who runs one command on one device from a terminal or the console still gets the answer at once, and no task is made for it.

An operator who may not cancel, retry or run a diagnostic no longer sees the control.

On the device Alarms tab an authorized viewer can follow the offline alarm to the component failure it hides; an operator without access to that device receives no event about it.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| The pages compute which alarm is hidden | The commands and the pages would disagree; `fleet-ui-8` computes it on the hub and the pages read `hidden-behind` |
| Fleet data over the broadcast broker | A broadcast would send one view's devices to every client (umbrella, "Existing Mechanisms") |
| A token from the page that makes a retry unique | The state of the tasks already says whether a device is being retried, and it also stops a second operator |
| The pages ask the hub for changes on a timer | Each open page would run the alarm, task and device commands every second on a hub where nothing changed |
| The stream maximum beside the other hub settings | A default ze would then accept a setting for an interface it does not contain |
| Any acknowledgement ends the push of its device | A device that applied version 1 and then refused version 2 would show version 2 as delivered |
| A push to a device that is not connected is Failed | Each planned change for an offline device would light the error dot, and operators would learn to ignore it |
| A retry of an adoption adopts what the device holds now | Nobody would have read that text before the hub serves it |
| A page's cursor is a plain number | Two reads would tell a restricted operator how much happens on devices they may not see |
| The form of Run diagnostic takes a typed command | A rule of Thomas: no command text comes from the browser, and only the console types |
| The page starts the task directly, with a list of up to 4,096 devices | The hub's rules on the command, a TACACS+ server, accounting and the audit of a refused start would all be passed by. Above 200 devices, `request fleet command label` is the way |
| A question to the TACACS+ server while the page is drawn | Each page would ask it once for each device and tool, for a control that may never be used |

### Documents departed from

The Device tabs and Activity sections of `docs/architecture/fleet-interface.md` currently put an Alarms tab on the estate and group pages; device pages offer the dashboard and detail tabs. This design adds an Alarms tab on each device page. Its rows and counts come from the same filtered answer as the estate and group views. On 2026-11-25 Thomas chose “Add the device Alarms tab”. This records the navigation choice; the whole spec still requires independent review.

The same page's "The live event stream" and the Limit row of "Live events" describe the prototype, whose sample estate has no rights. The page is corrected when package 9b builds the checks, and package 11 adds the region. No row under the page's "Design decisions" says otherwise, and the row of 2026-11-25 on the critical toast forbids "Sending that toast outside the authorized view", which asks for the same thing.

| The page today | After this work | For example |
|----------------|-----------------|-------------|
| A change of any device names the tree, and a task event names every region | A change names a region only when the viewer may read the device, and a task only when the viewer may read one of its targets | An operator limited to `edge-01` has a page open when `core-02` goes offline. Today the browser is told that the tree is stale. After this work it is told nothing |
| A stale event names regions among `tree`, `content`, `tasks` and `header` | `notifications` is a fifth region | A critical alarm opens on `edge-01`: the page fetches its toasts |
| The stream ends when the browser leaves, a write is too slow, or the feed ends it | It also ends when the login is no longer valid, when the viewer's rights cannot be read, and after 15 minutes for a login nobody can be asked about | An account is removed at a commit: its open page shows the stale banner within two seconds, and then the login page |
| One feed serves 64 streams | It serves the configured maximum, at most 64, and 16 for one account | An operator opens a 17th tab: it works without live updates, and a colleague's page is still live |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Does an alarm that becomes shown after its cause clears raise a toast when critical? (was `fleet-ui-8` O-4) | (a) recommended, Yes: an operator who saw only "device offline" is told what is still wrong when the device is back; (b) No: a recovery that leaves five alarms raises no toast, and the list is the only place that says so | (a), 2026-11-25. Thomas selected “Show the critical toast”. |

## Implementation Steps

One agent carries one work package, in at most about 60 tool calls. It writes
the tests first and updates the pages its subject makes wrong. The After column
gives the order, and the tree compiles after every package. An agent that
reaches its call limit hands the same package on; it drops no criterion. The
main thread runs the tests: the scoped Go tests of each package a work package
edited, `./le test managed` after packages 1d and 3a to 5, and
`./le test functional web` after packages 6, 7 and 9 to 14.

Packages 1a to 5, 8 and 9a touch no fleet page and wait for nothing in
`fleet-ui-2`. They put the wiring first: package 3c ends with a real operation
on a real hub, seen through a real command. Between 3a and 3b a write for a
device that is not connected opens no target, as today, a target whose device
disconnects ends Failed with that reason, and a push task takes devices for as
long as it is active; 3b adds the waiting and the 300 seconds.
Package 9b gives the page's root the attribute `data-fleet-refreshed`, in which
`fleet.js` counts the refetches after a lost stream, and the sample's script the
two steps of `fleet-stream-lost`.
Packages 1d, 3a, 3b, 9a and 9b also follow "Five sentences of the design, read
exactly", after the table. Packages 15a and 15b follow "Further sentences
of the design, read exactly".

| # | Work package | ACs | Tests | After |
|---|--------------|-----|-------|-------|
| 1a | The task model in memory: kinds, targets with Waiting and Replaced, the table that gives a task its state, bounds, retention by the default count | AC-18 (the bounds) | `TestTaskBoundsRefuseOrJoin`, `TestTaskStateFollowsItsTargets` | - |
| 1b | The model's store: the key family, the writer, restart, unreadable records, the doctor codes and their checks | AC-3, AC-18 (the refused store) | `TestTaskRunningAtRestartRecordedFailed`, `TestTaskStoreFailures`, `TestCheckManagedTaskWrite`, `TestCheckManagedTaskCorrupt` | 1a |
| 1c | The task numbers: the high-water mark, its blocks, the random identifiers | AC-26 | `TestTaskNumbersAreNeverReused` | 1b |
| 2 | Cancel and retry in the model, over a test kind that names its right per device | AC-2, AC-19 | `TestTaskPartlyFailedRetriesFailedOnly`, `TestTaskRetryTwiceStartsOne`, `TestTaskCancelAlwaysEnds` | 1c |
| 1d | The queue of notices: the order of the next name, the moment a device was last heard from, the facts of the last push in its registry record. No task yet | AC-30 (the order) | `TestNoticeQueueOrder`, the existing managed suite unchanged | - |
| 3a | The `config-push` kind in the managed server, for connected devices: the commit entry point with the writer's account and the writers' marks, the 120 seconds from the notice, the version rule, the failure rows, a new push task for each write until 4 are open and the join after that. Its registration says that every reader of the device may see its answers. `fleet-ui-6` commits through the entry point | AC-1 (push), AC-18 (the push), AC-23, AC-30, AC-32 (the writer) | `TestPushIsQueuedBeforeTheTask`, `TestQueuedDeviceIsNeverFailed`, `TestPushWriterIsTheActor`, `TestCommitEntryPointRefusesEmptyAccount`, `TestConfigPushVersionRule`, `TestConfigPushFailureRows` with a newer write during the push, the existing managed suite unchanged | 1c, 1d |
| 3b | The targets that wait: a device that is not connected, the 120 seconds after it connects, the 5 connections without an answer, the push tasks' 300 seconds, the places and records of the waiting push tasks, the reasons for no version | AC-24, AC-29 | `TestConfigPushWaitsForTheDevice` with a newer write during a push that fails, `TestPushTaskClosesToNewDevices`, `TestWaitingPushTasksAreKept`, `TestConfigPushWithNoVersion`, the existing managed suite unchanged | 3a |
| 3c | `show fleet task`, its value kinds, and the commands' target in `cmd/ze/hub`. The answers of a kind that names no right to see them are hidden | AC-8 | `TestTaskAnswersCoverReadableDevicesOnly`, `TestFleetTaskCommandsOnEverySurface`, `fleet-task-show` without its audit and setting steps | 3b |
| 4a | The `divergence-resolution` kind: one task per decision, the decision's own mark with the entry point of 3a, two decisions at once, the 25th decision. Its registration says that every reader of the device may see its answers | AC-1 (divergence), AC-18 (the decision) | `TestDivergenceDecisionTask`, its case in `TestTaskAnswersCoverReadableDevicesOnly`, the existing divergence tests unchanged | 2, 3c |
| 4b | The two actions, and the rights and preconditions of a retry of each kind. The field `AnswersCallerAtOnce` of a registration, when `fleet-9` has not added it yet | AC-1 complete, AC-25 | `TestTaskCreatedForEveryAction`, `TestRetryRights` | 4a |
| 4c | The audit link in both directions, its `limit` key, one entry per device | AC-26 (the link) | `TestFleetAuditLimitTask`, the audit step of `fleet-task-show` | 4b |
| 5 | `bus hub tasks max-finished`: schema, extraction, start and reload | The Retention rule of "Tasks" | `TestHubTasksConfig`, the setting step of `fleet-task-show` | 3c |
| 6a | The changed alarm and task methods and types, the sample's answers to them with the hidden-behind fact, and every reader compiled over them. The comment on `AlarmsMax` in `source_activity.go`, which says today that it bounds the open alarms of one estate, then says that it is the size of one page | AC-17 (the types) | The `fleetui`, sample and `fleetdemo` tests, the registry walk included; the sample browser suite unchanged | `fleet-ui-2` 1a to 1d, 2i, 2j, 2b, 2e, 2m |
| 6b | The same for `Event` and its list of devices, the script, the feed's configured maximum, and `Settings` | AC-17 (the settings) | The same tests | 6a, `fleet-ui-2` 2a, 2c |
| 7 | The activity part over the commands, and its tagged hub file. The assertion of `fleet-estate-live.wb` | AC-9, AC-17 (the reads) | `TestActivityPartSaysWhatIsMissing`, `TestPartsRefuseARequestWithoutAViewer` for this part, `fleet-estate-live` | 4c, 6b, `fleet-ui-2` 1e, 3, 4 |
| 8 | The collector in the managed server: marks, the hub-scope mark, pace, shown transitions, the kept 256, the sealed cursor and the marks of what was dropped | AC-22 (nothing runs without a subscriber) | `TestEveryChangeMarksItsDevice`, `TestShownTransitionsMatchTheQuery`, `TestCursorTellsTheBrowserNothing` | 4c |
| 9a | The question whether a login is still valid, for a session and for a Basic Auth header; the standing right, the count of login changes, and their page | AC-21 (the question), AC-31 (the right) | `TestRequestLoginStillValid`, `TestStandingRightAsksAtMostEveryFiveMinutes`, `TestStandingRightSeesTheStoredIdentity`, the existing session tests unchanged | - |
| 9b | The event part, the stream's checks of rights, hub scope and login, the names read from memory, the page's text, and the measurement of A-4 | AC-5, AC-6, AC-7, AC-21, AC-27 (the frame), AC-31 | `TestEventStreamCarriesOnlyVisibleDevices`, `TestEventStreamFollowsRightsAndSession`, `TestEventStreamAsksNoServerEachSecond`, the frame cases of `TestHubAlarmsReachOnlyHubReaders`, `TestPartsRefuseARequestWithoutAViewer` for this part, `fleet-live-device-state`, `fleet-stream-lost` | 7, 8, 9a, `fleet-ui-2` 9b |
| 9c | The two metrics of "Two metrics", with their rows in the metrics pages | The metrics row of the umbrella's Integration Checklist | `TestFleetPageMetrics` | 9b |
| 10 | `bus hub live-streams` in the opt-in module, the 16 streams of one account, the settings part and its page | AC-22, AC-28 | `TestStreamMaximum`, `TestLiveStreamsSettingRange`, `TestDefaultBuildHasNoFleetStreamSetting`, `TestPartsRefuseARequestWithoutAViewer` for this part, the registry walk | 5, 9b, `fleet-ui-2` 5c, 6a |
| 11 | The notification fragment, the region in the stream and in `fleet.js`, the toasts | AC-11 (the toast), AC-20, AC-27 (the toast), AC-32 (the toast) | `TestNotificationsFollowTheCursor`, the toast rows of `TestHubAlarmsReachOnlyHubReaders`, the registry walk | 9b |
| 12 | The task pages: panel, tabs, results on demand, real Cancel and Retry, Waiting, the dot, the spinners; the word table deleted | AC-1, AC-2 and AC-24 on the pages, AC-17 (the tasks) | `fleet-task-progress`, `fleet-task-live`, the task cases of `TestDegradedListSaysSoAtEveryCount`, the Cancel and Retry cases of `TestTaskControlsHiddenWithoutRight`, the registry walk | 7, 9b, 11 |
| 13 | The alarm list on the pages: the whole snapshot, shown and hidden figures, `has:cause`, the device tab, the notes of AC-17 beside each count | AC-4, AC-14, AC-15, AC-16, AC-17, AC-27 (the rows and counts) | `TestAlarmCountsMatchTheirRows`, the row and count cases of `TestHubAlarmsReachOnlyHubReaders`, the alarm cases of `TestDegradedListSaysSoAtEveryCount`, `fleet-alarm-pages`, the registry walk | 7, 9b |
| 13a | The time of the Alarms list on 2,000 devices. The measurement of `fleet-ui-2` runs again, because `ReadSnapshot` reads the open alarms for every page and they are real only now. A miss is reported with its numbers and gets a work package of its own; AC-6 of the umbrella stays open until the measurement passes | AC-6 of the umbrella (the Alarms list, and the pages of `fleet-ui-2` again) | `TestFleetAlarmsListP95At2000Devices`, `TestFleetPagesP95At2000Devices` | 13, `fleet-ui-2` 11 |
| 14 | The side panels: hidden alarms under their cause, history with its marks; the stepped cause test, and the whole browser suite of both builds | AC-10, AC-11, AC-12, AC-13 | `TestHiddenAlarmLeavesOnlyHistory`, `fleet-alarm-cause`, both browser suites, the registry walk, the alarm and task pages in `TestFleetPagesNarrowAndKeyboard` | 11, 12, 13, `fleet-ui-2` 10 and 10a |
| 15a | The declarations of `system-version` and `system-health`. The tool command: the tools from the registered declarations, the checks in their order, the audit of a start, the retry of the two kinds, who sees an answer, the task of a typed `label`. The two task kinds when `fleet-9` landed first. The command, authorization and accounting pages | AC-33 and AC-34 (the command), AC-35, AC-36, AC-37 | `TestFleetToolRun`, `TestDeviceWideTools`, `TestYANGSchemaRelatedTools_System`, `TestWorkbenchDrawsNoGlobalTool`, `TestRelayTaskKinds`, `TestRelayAnswersNeedTheReadClass`, `TestLabelTaskKeepsItsLine`, the tool command in `TestTaskCreatedForEveryAction` and `TestFleetTaskCommandsOnEverySurface` | 4c, `fleet-9` WP12d |
| 15b | "Run diagnostic on the ticked devices", the pages: the entry in the More menu and in the menu of a row and of the side panel, the choice of a tool, the start through the activity part and the sample's, and its text in the tasks section of `docs/guide/fleet-interface.md` | AC-33, AC-34 and AC-35 on the pages | `TestRunDiagnosticStartsOneTask`, the Run diagnostic case of `TestTaskControlsHiddenWithoutRight`, `fleet-run-diagnostic`, its form in `TestFleetPagesNarrowAndKeyboard`, the registry walk | 15a, 12, 14, `fleet-ui-2` 8b and 8c |

### Two metrics

The umbrella asks for two figures an operator can watch from outside the pages.
Package 9c adds them, in a build with the fleet interface only.

| Metric | Type | Labels | What it says |
|--------|------|--------|--------------|
| `ze_web_fleet_streams_open` | Gauge | none | How many fleet event streams the hub serves now |
| `ze_web_fleet_render_failures_total` | Counter | none | How many fleet answers failed to render, so the browser got an error in place of a page or a fragment |

- The names follow `docs/plugin-development/metrics.md`: `web` is the component, and `fleet` keeps them apart from the other web metrics. No label names an account or a device.
- A stream is counted after its subscription is accepted, and leaves the count when its handler returns. That covers every way a stream ends: the browser leaves, a write fails, the feed ends it, or a check of "Who a stream answers" ends it. A refused stream is never counted.
- A stream lowers the same gauge it raised. One that opened before the metrics registry was ready is not counted, so the gauge never goes below zero.
- A render failure is counted in `renderAnswer`, the one place that writes every fleet page and fragment. A page that shows an unavailable part or a refusal did render, so it is not a failure here.
- `internal/component/web/fleetui/metrics.go` registers both as `internal/component/web/metrics.go` registers the web metrics: a callback given to the plugin registry from the package's `init()`. With no metrics registry, counting does nothing.
- For this, `fleetui` imports the plugin registry and the core metrics package, which `web` already imports. It still imports no managed server package.

### Five sentences of the design, read exactly

The third review of the design found five places where "Task" says too little or
too much. An agent that builds one of them follows this section. It narrows no
acceptance criterion.

| The sentence in "Task" | What to build |
|------------------------|---------------|
| "The `aaa` package counts these changes" ("A right that stands for a long time") | "When the count of login changes moves", below |
| "An error is never read as permission" (the same table) | The authorizer answers yes or no, and no error reaches the standing right. When a TACACS+ server cannot be reached, a strict configuration answers no. Without strict fallback the account's local rights answer, which can be yes, as for any command of that moment. The standing right keeps that answer like any other, for at most 5 minutes |
| The failure rows of "How a push can fail", and "A newer version for a connected device" ("Push tasks") | "A push that fails after a newer write", below |
| "It takes the device, the account of the writer" ("Who wrote a configuration") | The commit entry point refuses an empty account before it sets a mark or runs the write. Nothing is stored and no push is queued. A writer that has no account does not use the entry point, and its write is the hub's |
| "still counts as connected until a push to it fails" ("The queue of notices") | "How a dead session ends", below |

#### When the count of login changes moves

In `cmd/ze/hub/aaa_lifecycle.go`, `publishAcceptedLocalIdentity`,
`stageManagementLocalIdentity` and `restoreManagementLocalIdentity` call
`SetAcceptedLocalUsers` and `SetAcceptedLoginSets` first, and store the new
identity after them. The authorizer reads the stored identity. If the setters
moved the count, a stream that asks between the two would get the old answer,
keep it with the new count, and use it for up to five minutes.

| Who | Rule |
|-----|------|
| The two setters | They do not move the count |
| The three functions above | They move it once, after the new identity is stored. `aaa` gives them a function for it |
| `installAAABundle` | It moves the count after the new bundle is in place, also when a rollback puts the earlier one back. The same bundle again moves nothing |
| `closeAAABundle` | It moves the count at its end |
| A standing right | It reads the count before it asks the authorizer, and keeps that number with the answer. A change during the question makes the next check ask again |
| The names the viewer may read (package 9b) | The same order, for the count of login changes and for the change number of the registry |

For example, a commit removes a right of `alice`. Her stream asks after the
setters and before the store, and gets the old yes with count 7. The identity is
stored and the count becomes 8, so the check one second later asks again and gets
the refusal. A rollback follows the same order. A stream that got a refusal from
a configuration that was then rolled back has ended, and its page opens a new one.

#### A push that fails after a newer write

A worker is sending the notice for version 1 to `edge-01` when version 2 is
written. The write makes the target Pending again and puts the name back in the
queue. Then the push of version 1 fails. The newer version wins: the end of an
old push never decides a target that was written again after its worker took the
notice. The hub tells the two apart by the moment of the last write and the
moment the worker took the notice, because versions have no order.

| How the old push ends | The target, which wants version 2 |
|-----------------------|-----------------------------------|
| The device took the notice | Pending until its own notice goes. An answer that names version 2 ends it by the version rule |
| The hub could not build the notice, or could not close the connection | Pending while the device is connected. Its own notice goes next |
| The device did not take the notice or answered an error, and the hub closed the connection | Waiting. The name leaves the queue, and `edge-01` fetches version 2 when it connects |
| The device disconnected | Waiting |

So "Failed" in "How a push can fail", and the 10 seconds of AC-30, hold for a
device that was not written again while its push was under way. Until package 3b
adds Waiting, the last two rows end Failed because the device disconnected, as
for any other target.

#### How a dead session ends

The hub closes no session for silence. `serve` in `managed_serve.go` has no read
timeout, and the 90 seconds without a ping answer are counted by the device,
which ends its own side only. What ends a session on the hub is below. The times
are those of Go and Linux defaults, which Ze does not set.

| The device | The hub's side of the session ends |
|------------|------------------------------------|
| Its path is dead, and the hub has nothing unacknowledged to it | By TCP keepalive, about 150 seconds after the last packet: 15 seconds, then 9 probes 15 seconds apart |
| It restarted, and its system answers again | At the next probe, which its system answers with a reset |
| Its path is dead, and data of the hub is unacknowledged | Keepalive does not act. When the kernel stops sending the data again, about 15 minutes, or earlier when a push fails after 10 seconds |
| Its system answers and its process hangs | When a push to it fails. Keepalive never ends this one |

A session that ends in any of these ways is a disconnect: the name leaves the
queue and the target is Waiting. So a dead device costs a worker 10 seconds only
when its turn comes before that end. The waits that "The queue of notices" gives
stay true as upper bounds. The rule of the 90 seconds is still needed, because a
device that died can be silent for some time before its session ends, and one
that hangs is silent without end.

### Further sentences of the design, read exactly

The fourth review found more such places. Packages 15a and 15b follow this
section.

| The sentence in "Task" | What to build |
|------------------------|---------------|
| "The command declares the observer that `fleet-9` gives a command" ("Audit of a start") | Two commands declare it: the tool command, and `request fleet task id <id> retry`. So when the dispatcher refuses the retry of a relay task before its handler runs, the refusal leaves its one entry too. The retry of a task of another kind writes no `command.relay` entry. The observer reads the kind from the task. When the identifier is missing or names no task the hub keeps, no kind can be read, and it writes nothing. The general accounting of commands records the line as it does any other |
| "Two declarations of one identifier with different commands make that identifier unusable here" ("Which tools") | The rule and its test look only at the tools that qualify: the class `inspect` or `diagnose`, and no placeholder. `peer-flush` and `peer-teardown` of `ze-bgp-conf.yang` each have two commands today. Their classes, `refresh` and `danger`, are never offered here, so they break nothing |
| "So is a device whose name holds white space" ("The targets") | One rule decides, and no list of characters: the page skips and names each device whose name `configtext.QuoteCommandWord` (`internal/core/configtext/token.go`) would write in quotes. White space, a quote and `\|` are three of the cases |
| "The answers of the relay's kinds, and the line of a typed `label`, need the relay's read class besides" ("What a caller may see") | The rule for a kind that names no right holds in `show fleet task` as on the pages: its answers are hidden ("Which operations are tasks", "Who sees an answer") |
| The table of what `fleet-ui-2` supplies ("Dependencies and readiness") | It has one row more: package 11 of `fleet-ui-2`, the measurement on 2,000 devices with its file `cmd/ze/hub/fleet_ui_perf_test.go`. Package 13a waits for it |
| "a command has 60 seconds" ("Why 200 devices") | "A start that takes long", below |
| "Those of the relay, with nothing added or taken away" ("Limits") | "Large answers of many devices", below |

#### A start that takes long

The handler looks at its context between two questions to the authorizer. When
the 60 seconds have passed or the caller has left, it asks no further question,
sends nothing to a device and makes no task.

Some callers have less time than that. The hub's MCP server must finish writing
its answer within 30 seconds (`WriteTimeout` in `cmd/ze/hub/service_mcp.go`),
and nothing on the path of a tool call extends it. The REST server has the same
limit. A start whose questions take longer than 30 seconds goes on, and its task
runs, but the caller gets no answer. `show fleet task` shows the task. The web
server sets no such limit, so the pages are not affected. This spec changes none
of these limits.

#### Large answers of many devices

One start is one group of the relay. The whole group has 4 MiB for its answers
and five minutes, and at most eight devices are asked at once. With 200 devices
that is about 20 KiB for each on average. The operator sees this:

| What happens | What the row of the device shows |
|--------------|----------------------------------|
| The answers of the group reach 4 MiB while the device answers | Failed, with the part that arrived and the relay's reason, which names the 4 MiB. `fleet-9` keeps the complete rows and ends such a command with a fault, so it did not succeed |
| The 4 MiB were used up before the device's answer came | Failed, with the same reason and no answer |
| The five minutes pass before the device was asked or before it answered | Failed, with that reason |
| One answer is longer than 16,384 bytes | Its own state, which this cut does not change, and the answer cut to that size by the task, with its note ("Task bounds") |

Retry asks the failed devices again, as a new and smaller group. For more of
each answer, the operator picks fewer devices, or runs
`request fleet command device <name> run "<line>"` on one.


### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The pages show what `show fleet alarm` and `show fleet task` answer, and compute no alarm and no hiding |
| Rule: registration | No list of task kinds or alarm kinds exists in the page package beyond what their registrations answer |
| Unknown values | No missing, refused, degraded or unknown answer is drawn as zero, empty, or good news |
| Build | A default ze links no fleet page and knows no fleet page setting |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Durable model and commands | Restart with an active task, retry twice and verify a single linked child. Compare permitted results on all command surfaces and in the web panel. |
| Alarm navigation and counts | Compare estate, group and device tabs with the full paged command answer, including hidden rows. |
| Scoped updates and notifications | Exercise differently authorized viewers, group relabel, revoked access, coalescing, stream loss and cap exhaustion with a real feed. |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Each per-device result is bounded and escaped. A device's answer is text from another machine and is never markup. Identifiers and cursors are checked before a lookup |
| Authorization | A stream carries only what the operator's profile may see (AC-6). A hidden alarm on a device the operator may not see reaches neither a count nor a side panel (moved from `fleet-ui-8`) |
| Identity | No part, fragment or stream answers a request without an account. No cursor grants a right |
| Existence | A frame, a count or a refusal does not show that a forbidden device or task exists. A cursor and a toast identifier tell the browser no count and no order (`TestCursorTellsTheBrowserNothing`). One thing is accepted: task numbers grow by one, so an account that may see tasks 17 and 25 can estimate that up to 7 others were made between them. It learns no device, kind, actor or result, and a random identifier for each task would be hard to read out and type |
| Rights of a retry | Read at the retry, for each device, with the request's own authorizer. The right to run `request fleet task id <id> retry` alone changes no device (AC-25) |
| Run diagnostic and the task of a typed `label` | The tool command is judged by the request's full authorizer, a remote server included, and accounted, before a device is asked. So is the relay line of each device (AC-34). The read class is checked for each device at the start and at a retry. A refused start leaves one audit entry. Answers and typed lines show only with the read class, asked at the reading (AC-35). No form posts a command, and none reaches `operate` |
| Alarms of the hub itself | One rule, `allowsHubScopeLocked`, for the command, the pages, the stream and the toasts (AC-27) |
| Long streams | Every kind of login has a stated end (AC-21), and one account cannot use up the streams (AC-28). A right taken away on a remote server ends a stream within 5 minutes plus that server's answer time (AC-31). When that server is down, strict fallback refuses, and without it the account's local rights decide, as for any command. The count of login changes moves after the new identity is stored |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Tasks are the hub's own model (from `fleet-ui-5`) | Each action reports its own progress | Every fleet action creates a task through one entry point, so a new action cannot be invisible |
| Events name fragments (from `fleet-ui-5`) | Events carry the estate's data | The server decides what is stale. The browser stays a renderer |
| One stream per page (from `fleet-ui-5`) | One stream per operator, or the broadcast broker | A page's stream is scoped to what the page shows, which is also what the operator may see |
| A push is sent even when its task cannot be recorded | Refuse the push | The configuration is already committed, so holding it back would leave the device behind the hub |
| Every bound is chosen so that all tasks fit in one listing | Page the task list | 512 rows are read at once today, and a page that shows a part of the running tasks would hide work |
| An answer ends a target only by the version it names | Any acknowledgement ends the push | A device can apply one version and refuse the next, and the hub must not report the first answer for the second |
| A device that is not connected makes a target wait, and no failure | Failed at once | The configuration is saved, and the device takes it by itself. Nobody has to act |
| A retry needs the right of the operation that failed, for each device, at that moment | The right to retry is enough | Retry would otherwise be a way to revert or adopt without the right to |
| Task numbers are reserved in blocks | One write for each number, or numbers read from the kept tasks | The first costs a write per task, and the second gives a dropped task's number to another |
| A login without a session is asked about where a source can answer | Every such stream ends by time only | A removed local account would keep its stream for up to 15 minutes |
| A device's 120 seconds run from the sending of its notice | From the write | With more silent devices than workers, healthy devices would be called Failed before the hub asked them |
| The queue serves a device heard from before a silent one, and one worker always takes the oldest | More workers, or a shorter push timeout | More workers move the same limit, and a shorter timeout fails a slow device. The hub already receives the pings that tell the two apart |
| A stream asks a remote server at most every 5 minutes | Every second, or never again after the opening | The first costs a request and two accounting records per second and page for commands nobody typed. The second leaves a right that was taken away in use for as long as the page is open |
| Run diagnostic runs a registered command that names a tool and at most 200 devices | The page hands the registered kind a typed line and a list of any length | The command passes the one path that judges, accounts and audits. 200 names fit in a TACACS+ request and in the 60 seconds of a command, and a terminal has the batch by label for more |
| The tools are the `ze:related` declarations that need no value | A table of diagnostics in this spec, or in the pages | A second list would not follow a module that adds a tool |
| A device's answer needs the relay's read class when it is read | The right to see the device is enough | Reading a task would otherwise give what the account may not ask the device itself |
| A command that answers its caller at once makes no task, and says so where it is registered | A task for each such command, or a list of names inside the test | A task would repeat the answer and the audit entry, and fill the 24 places. A list in the test would not follow a new command |
| The writer's account comes with the commit | The hub guesses it from the last login or the audit | A guess can name the wrong person |
| The commit entry point refuses an empty account (`TestCommitEntryPointRefusesEmptyAccount`) | Treat it as a write of the hub | A caller that lost its account would have a person's commit recorded as the hub's |

## Known Limitations
- Run diagnostic offers five tools, and two on a hub built without BGP, until a module declares another tool without a placeholder.
- A device whose name a command line has to quote (`QuoteCommandWord`), such as one with white space, is not reached by Run diagnostic, only by the relay's own command.
- A caller of the MCP server or of the REST interface gets no answer when the start of a tool takes longer than 30 seconds. The task runs all the same ("A start that takes long").
- 200 devices share the 4 MiB and the 5 minutes of one relay group, about 20 KiB for each device ("Large answers of many devices").
- A software update of a device is a task kind with no owner yet: no spec builds that operation.
- A login taken away on a RADIUS or TACACS+ server is not seen by a stream of a Basic Auth login for up to 15 minutes, when that server sent no login set (AC-21). Each fragment is still judged by its own request.
- A right taken away on a TACACS+ server is not seen by a stream for up to 5 minutes, plus the time the server takes to answer (AC-31). While that server is down and fallback is not strict, the account's local rights decide, as for any command.
- A session cookie that RADIUS or TACACS+ granted with no login set stays valid until the session ends, after at most 24 hours, as on every web page today.
- Each fragment a page fetches after an event is an ordinary request, so its commands are authorized and accounted as any page read is today. Only the checks of the stream itself write no accounting record.
- A hub whose 4,096 devices all stall tells the last of them after 2 hours, 50 minutes and 40 seconds ("The queue of notices"). The task says so by its count of queued devices. Only devices whose system still answers, or to which the hub has unacknowledged data, can stall that long: TCP keepalive ends the other dead sessions after about 150 seconds ("How a dead session ends").
- Task numbers let a restricted account estimate how many tasks it may not see ("Security Review Checklist", "Existence").
- The rollout kind appears when `fleet-ui-6` package 4c lands over `fleet-5`, the relayed command and diagnostic kinds when `fleet-9` lands, and Run diagnostic with packages 15a and 15b after that. Until then a real hub has no task that can be canceled, and Cancel is proven over a test kind and the sample.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- Durable hub task model (`internal/component/managed/hub/managed_tasks.go` `ManagedTaskStore`, `DeriveTaskState`, `RetryTask`, `CancelTaskForDevices`, `internal/component/managed/hub/managed_tasks_store.go`), 256-number block high-water reservation under `meta/fleet/task/` with `task-x<128-bit>` fallback, and doctor runtime checks (`internal/component/plugin/doctor/check_managed_runtime.go`).
- Configuration push tasks, writer-attribution commit entry point (`CommitDeviceConfig`), four-worker notice queue (`internal/component/managed/hub/managed_serve.go` `takePendingForWorkerWithTime`, `pushPending`), 300s open / 120s notice / 5-silent-connection waiting rules (`managed_tasks_push.go`, `managed_tasks_wait.go`), and divergence resolution tasks (`managed_tasks_divergence.go`, `internal/component/managed/cmd_divergence.go`).
- Task CLI/API commands (`show fleet task`, `request fleet task id <id> cancel|retry`, `request fleet tool id <tool> run <devices>`), global read-only `ze:related` inspect tools (`system-version`, `system-health`, BGP diagnostic tools), bidirectional `show fleet audit | limit task <id>` links, and `AnswersCallerAtOnce` census test (`internal/component/managed/cmd_tasks.go`, `cmd_tasks_actions.go`, `cmd_tool.go`, `cmd_audit.go`, `tasks_actions_test.go`).
- Long-stream authorization cache (`internal/component/aaa/standing_right.go` `StandingRight`, `cmd/ze/hub/aaa_lifecycle.go`), HTTP login validity re-check (`internal/component/web/auth.go` `RequestLoginValidity`, `internal/component/aaa/httpsession/store.go`), per-viewer SSE stream filtering and caps (`internal/component/web/fleetui/handler_events.go` `streamGuard`, `cmd/ze/hub/fleet_ui_events.go`, `ze-fleet-ui-conf.yang` `live-streams`), `ze_web_fleet_streams_open` / `ze_web_fleet_render_failures_total` (`metrics.go`), and 256-transition sealed-cursor notification collector (`managed_changes.go`, `handler_live_notifications.go`).
- Live hub `ActivityPart` & `SettingsPart` (`internal/component/web/fleetui/activity/source.go`, `settings/source.go`), on-demand task result drawer/panel actions, device **Alarms** tab, `has:cause` filtering, hub-scope `This hub` alarms, degraded alarm/task banners at every count, **Run diagnostic** picker, and sample updates (`internal/component/web/fleetui/` and `internal/component/web/fleetui/sample/`).

### Bugs Found/Fixed
- `internal/component/web/fleetui/handler_tasks.go` `taskSideView`: dropped erroneous `&& task.State == TaskStateRunning` (covered `Pending` tasks with `CanCancel == false`) and `&& task.Partial` (was showing **Retry** on non-partial tasks with `CanRetry == false`, such as masked/truncated relayed commands or lacking per-device rights); updated stale `"prototype"` comments in `handler_tasks.go` and `handler_alarms.go`. Covered by `TestTaskControlsHiddenWithoutRight` and `TestTaskSideControlsFollowCanCancelAndCanRetry` (`internal/component/web/fleetui/activity_test.go`).
- `internal/component/managed/cmd_tasks.go` `taskKindMetadata` & `taskCanRetry`: counted `Unknown` retryable targets (`counts.Failed + counts.Unknown`), verified registered tool existence for `diagnostic-run`, and checked caller local profile rights (`aaa.AuthorizeLocalScope` via `authorizeLocalForTaskShow`, never remote TACACS+) on at least one retryable visible target per task kind. Covered by `TestTaskShowCanRetryChecksUnknownAndPerDeviceLocalRights` (`internal/component/managed/cmd_tasks_test.go`).
- `internal/component/web/fleetui/activity/source.go` `runDiagnosticFor`: aligned fallback `Task.Kind` (`"diagnostic-run"`, `"Diagnostic run"`) with `managedhub.TaskKindDiagnosticRun`.

### Documentation Updates
- Updated during implementation: `docs/architecture/api/commands.md`, `docs/architecture/aaa-tacacs.md`, `docs/architecture/fleet-config.md`, `docs/architecture/fleet-alarms.md`, `docs/architecture/fleet-interface.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md`, `docs/guide/audit.md`, `docs/guide/authorization.md`, `docs/guide/monitoring.md`, `docs/features/fleet-management.md`, `features/fleet-management.md`, `features/login-service-authorization.md`.
- Updated in closure:
  - `docs/architecture/fleet-interface.md` (`### Live events` Limit row, `### The live event stream` Scope/Bounds/Ending rows and source anchors, `### Device tabs` adding `Alarms`).
  - `docs/architecture/fleet-config.md` (added `### Fleet tasks and change notices` with source anchors for `ManagedTaskStore`, `CommitDeviceConfig`, `takePendingForWorkerWithTime`/`pushPending`, `ManagedChangeCollector`, `cmd_tasks.go`, `cmd_tasks_actions.go`, `cmd_tool.go`).
  - `docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md` (removed stale `"sends nothing yet"` text; documented `diagnostic-run`, `request fleet tool id <tool> run`, and unmasked/untruncated `relayed-command` retry).
  - `features/live-credential-revocation.md` (noted fleet event stream exception via `streamGuard.loginValid`).
  - Created `website/changes/fragments/fleet-ui-9-tasks-notifications-and-alarm-pages.md`.
- `./le --name win5-agy doc check links`: OK; `./le --name win5-agy doc check templ-output`: OK; `./le --name win5-agy doc check all` and `./le --name win5-agy doc pages list spec fleet-ui-9-tasks-notifications-and-alarm-pages` blocked on external sibling directory access in sandbox (listed in Owed commands).
- Public pages (`### Public Pages`): `features/fleet-management.md`, `features/live-credential-revocation.md`, and `docs/` pages updated; `website/use-cases/fleet-management/index.md`, `website/compare/nos.md`, `docs/comparison.md`, and `docs/guide/status.md` checked (no broken claims).
- Wiki pages left for next wiki sync: `Fleet-Management.md`, `Command-Reference.md`, `Fleet-Interface.md`, `Fleet-Config.md`.

### Deviations from Plan
- `docs/plugin-development/metrics.md` documents the plugin SDK `MetricsRegistry` contract rather than hub Prometheus gauges; hub metrics `ze_web_fleet_streams_open` and `ze_web_fleet_render_failures_total` were placed in `docs/guide/monitoring.md` and `docs/architecture/fleet-interface.md` (`metrics.go`).
- `A-4` scaling evidence rests on `TestEventStreamAsksNoServerEachSecond` (proving zero server calls and zero `ReadableDevices` rebuilds per 1-second tick across 600 ticks) and `TestFleetAlarmsListP95At2000Devices` (2,000-device P95) rather than a standalone 64-stream / 4,096-device microbenchmark.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `handler_tasks.go` kept prototype comments, gated `!task.CanRetry` on `&& task.Partial`, and checked `!task.CanCancel` only under `TaskStateRunning`; `cmd_tasks.go` computed `can-retry` without checking `Unknown` targets, tool existence, or per-device local rights | `Pending` push/divergence tasks have `CanCancel == false`, masked/truncated label commands on non-partial tasks have `CanRetry == false`, and `Controls an account may not use` requires checking local profile rights on at least one retryable target | Run 1 `/ze-review` + `/ze-review-spec` pass | Fixed `handler_tasks.go`, `cmd_tasks.go`, and `activity/source.go`; added regression tests in `cmd_tasks_test.go` and `activity_test.go` |
| doc | Four user docs and `docs/architecture/fleet-interface.md` / `features/live-credential-revocation.md` retained pre-WP-15b / pre-WP-9b notes | Relayed/diagnostic retries execute live, device tabs include `Alarms`, and fleet event streams terminate on login revocation | Run 1 closure doc audit | Updated all seven docs and added `### Fleet tasks and change notices` in `docs/architecture/fleet-config.md` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Durable hub task model, high-water numbering, queue of notices, commit entry point | Done | `internal/component/managed/hub/managed_tasks.go` (`ManagedTaskStore`), `managed_tasks_store.go`, `managed_tasks_push.go` (`CommitDeviceConfig`), `managed_serve.go` (`takePendingForWorkerWithTime`, `pushPending`) | Survives restart, distinguishes active/waiting/finished classes |
| CLI/API task & diagnostic commands and `AnswersCallerAtOnce` census | Done | `internal/component/managed/cmd_tasks.go`, `cmd_tasks_actions.go`, `cmd_tool.go`, `tasks_actions_test.go` | Local per-device retry rights fixed in Run 1 (`cmd_tasks.go`) |
| Live SSE filtering, revocation, `StandingRight`, 16/account, `bus hub live-streams`, metrics | Done | `internal/component/aaa/standing_right.go`, `web/auth.go`, `fleetui/handler_events.go` (`streamGuard`), `metrics.go` | 5m TACACS+ check cadence, zero accounting on ticks |
| Sealed-cursor 256-transition notifications & `notifications` fragment | Done | `internal/component/managed/hub/managed_changes.go` (`ManagedChangeCollector`), `fleetui/handler_live_notifications.go` | Constant-length authenticated cursor |
| Estate/Group/Device Alarms tabs, `has:cause`, hub alarms, degraded banners, live Tasks UI & Run diagnostic | Done | `fleetui/handler_alarms.go`, `handler_tasks.go`, `handler_devices_action.go`, `activity/source.go`, `shell_view.go` | `handler_tasks.go` & `activity/source.go` Run 1 fixes applied |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1..AC-3 | Done | `TestTaskCreatedForEveryAction`, `TestTaskPartlyFailedRetriesFailedOnly`, `TestTaskRunningAtRestartRecordedFailed`, `test/managed/fleet-task-show.ci`, `test/web/fleet-task-progress.wb` | Census test + restart recovery |
| AC-4..AC-9 | Done | `TestEventStreamScopesTheContent`, `TestEventStreamCarriesOnlyVisibleDevices`, `TestFleetTaskCommandsOnEverySurface`, `test/web/fleet-alarm-pages.wb`, `test/web/fleet-stream-lost.wb`, `test/web/fleet-live-device-state.wb` | Per-viewer scoping + all 6 command surfaces |
| AC-10..AC-17 | Done | `TestHiddenAlarmLeavesOnlyHistory`, `TestAlarmCountsMatchTheirRows`, `TestDegradedListSaysSoAtEveryCount`, `TestActivityPartSaysWhatIsMissing`, `test/web/fleet-alarm-cause.wb` | Cause hiding, `has:cause`, degraded marks at count 0 |
| AC-18..AC-25 | Done | `TestTaskBoundsRefuseOrJoin`, `TestTaskRetryTwiceStartsOne`, `TestNotificationsFollowTheCursor`, `TestEventStreamFollowsRightsAndSession`, `TestDefaultBuildHasNoFleetStreamSetting`, `TestConfigPushVersionRule`, `TestConfigPushWaitsForTheDevice`, `TestRetryRights` | Waiting push tasks, double-retry refusal, default-ze build gate |
| AC-26..AC-32 | Done | `TestTaskNumbersAreNeverReused`, `TestHubAlarmsReachOnlyHubReaders`, `TestStreamMaximum`, `TestConfigPushWithNoVersion`, `TestQueuedDeviceIsNeverFailed`, `TestStandingRightAsksAtMostEveryFiveMinutes`, `TestEventStreamAsksNoServerEachSecond`, `TestPushWriterIsTheActor` | High-water numbers, FIFO queue, `CommitDeviceConfig` attribution |
| AC-33..AC-37 | Done | `TestFleetToolRun`, `TestDeviceWideTools`, `TestYANGSchemaRelatedTools_System`, `TestWorkbenchDrawsNoGlobalTool`, `TestRelayAnswersNeedTheReadClass`, `TestLabelTaskKeepsItsLine`, `TestRunDiagnosticStartsOneTask`, `TestTaskControlsHiddenWithoutRight`, `TestTaskSideControlsFollowCanCancelAndCanRetry`, `TestTaskShowCanRetryChecksUnknownAndPerDeviceLocalRights`, `test/web/fleet-run-diagnostic.wb` | Ordered 6 checks, masked/cut `label`, UI button gating |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All listed Unit Tests | Done | `internal/component/managed/`, `managed/hub/`, `aaa/`, `config/`, `plugin/doctor/`, `web/`, `web/fleetui/`, `cmd/ze/hub/` | Plus Run 1 regression tests in `cmd_tasks_test.go` and `activity_test.go` |
| Boundary Tests (numeric bounds) | Done | `hub_tasks_config_test.go`, `live_streams_test.go`, `managed_tasks_test.go`, `managed_tasks_wait_test.go`, `handler_events_test.go`, `cmd_tool_test.go` | 0..64, 1..384, 16/account, 200 tool cap, 1,024 label JSON bytes, 16,384 answer bytes |
| Functional & Browser Tests | Done | `test/managed/fleet-task-show.ci`, `test/web/fleet-{task-progress,task-live,live-device-state,stream-lost,alarm-pages,alarm-cause,run-diagnostic}.wb`, `TestFleetPagesNarrowAndKeyboard` | All `.ci` / `.wb` suites present on disk |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All Files to Create & Modify | Done | Present across commits `fd2ee7e07e`..`1e3ed3e3ed` plus Run 1 closure fixes and `website/changes/fragments/fleet-ui-9-tasks-notifications-and-alarm-pages.md` |

### Audit Summary
- **Total items:** 5 requirement groups, 37 ACs, 3 test groups, all planned files
- **Done:** All implemented and wired
- **Partial:** 0
- **Skipped:** 0
- **Changed:** A-4 evidence uses 600-tick stream guard test + 2,000-device P95; hub metrics documented in `docs/guide/monitoring.md` and `docs/architecture/fleet-interface.md`

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Every hub action on devices creates a tracked task, bounded and persisted across restarts | Unit + functional | `TestTaskCreatedForEveryAction`, `TestTaskRunningAtRestartRecordedFailed`, `test/managed/fleet-task-show.ci` (`ManagedTaskStore`, `CommitDeviceConfig`) |
| Live SSE updates & notifications strictly scoped per viewer, bounded per account/hub, and terminated on logout/revocation | Unit + browser | `TestEventStreamCarriesOnlyVisibleDevices`, `TestEventStreamFollowsRightsAndSession`, `TestNotificationsFollowTheCursor`, `test/web/fleet-live-device-state.wb`, `test/web/fleet-stream-lost.wb` |
| Estate, group, and device Alarms tabs agree with `show fleet alarm` including `hidden-behind` and `has:cause` | Unit + browser | `TestAlarmCountsMatchTheirRows`, `TestDegradedListSaysSoAtEveryCount`, `TestFleetAlarmsListP95At2000Devices`, `test/web/fleet-alarm-pages.wb`, `test/web/fleet-alarm-cause.wb` |
| Safe Run diagnostic execution over registered read-only tools and retriable relay batches | Unit + browser | `TestFleetToolRun`, `TestTaskShowCanRetryChecksUnknownAndPerDeviceLocalRights`, `TestTaskSideControlsFollowCanCancelAndCanRetry`, `test/web/fleet-run-diagnostic.wb` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Rollout batch tasks | Rollout controller and batch execution belong to staged rollouts | `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | pending main-thread `./le --name win5-agy spec review record` (`hunks.Apply` writes `.git/objects/`, which is read-only inside subagent sandbox) |
| `./le spec review check` | pending main-thread check right after record |
| Rounds | 2 |
| Reviewer lenses used | logic+wiring, controls/RBAC edge cases, Ze Go style 7-question pass, doc/spec alignment (Design Judge `47b7c13b`: `APPROVE`, digest `933ea479b72e`; Round 1: `ze-work`; Round 2: `ze-read` `07c7ee81`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | `taskSideView` checked `!task.CanCancel` only under `TaskStateRunning` (missing `Pending`) and gated `!task.CanRetry` on `&& task.Partial` (allowing Retry on non-partial tasks with `CanRetry=false`), plus stale prototype comments | `internal/component/web/fleetui/handler_tasks.go` (`taskSideView`), `handler_alarms.go` | Unconditionally enforced `!task.CanCancel` / `!task.CanRetry` for live tasks; updated comments; added `TestTaskSideControlsFollowCanCancelAndCanRetry` |
| code-2 | ISSUE | `taskCanRetry` ignored `TaskTargetUnknown` targets, omitted tool existence check for `diagnostic-run`, and omitted per-device local profile rights checks across retryable targets (`Controls an account may not use`) | `internal/component/managed/cmd_tasks.go` (`taskKindMetadata`, `taskCanRetry`) | Passed `cmdCtx`, `scope`, and `visible`; checked `counts.Failed + counts.Unknown`, tool lookup, and `aaa.AuthorizeLocalScope` per kind; added `TestTaskShowCanRetryChecksUnknownAndPerDeviceLocalRights` |
| code-3 | NOTE | `runDiagnosticFor` fallback task used `"diagnostic"` / `"Run diagnostic"` instead of `"diagnostic-run"` / `"Diagnostic run"` | `internal/component/web/fleetui/activity/source.go` (`runDiagnosticFor`) | Aligned fallback `Kind` and `KindWords` with `managedhub.TaskKindDiagnosticRun` |
| doc-1 | ISSUE | `docs/architecture/fleet-interface.md`, `docs/architecture/fleet-config.md`, `docs/features/fleet-management.md`, `docs/guide/{fleet-interface,fleet-config,command-reference}.md`, and `features/live-credential-revocation.md` carried stale pre-WP-15b / pre-WP-9b text or lacked task store architecture | Listed architecture, feature, and guide docs | Updated all 7 docs, reconciled `## Design documents`, added `### Public Pages` and `website/changes/fragments/fleet-ui-9-tasks-notifications-and-alarm-pages.md` |

### Run 2 (ze-read, 07c7ee81)

- **Verdict:** `CLEAN` (`0 BLOCKER`, `0 ISSUE`)
- **Resolved findings:** `code-1`, `code-2`, `code-3`, `doc-1` all independently verified resolved (`07c7ee81-1eff-45df-b7da-69b3165daae4`)
- **Style pass (`docs/contributing/ze-go-style.md` 7 questions):** `CLEAN` across all 6 changed Go files (`cmd_tasks.go`, `cmd_tasks_test.go`, `activity/source.go`, `activity_test.go`, `handler_alarms.go`, `handler_tasks.go`), following parent `taskScopeFleetWord` `goconst` cleanup
- **Non-blocking NOTEs:** `cmd_tasks_test.go` regex strictness nit and `docs/guide/command-reference.md` Discovery table nit (no code changes made after Round 2)

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/managed/fleet-task-show.ci` and `test/web/fleet-*.wb` (7 suites) | Yes | Verified via `ls` |
| Added Go, YANG, and fragment files (`managed_tasks*.go`, `cmd_tasks*.go`, `cmd_tool.go`, `standing_right.go`, `activity/source.go`, `metrics.go`, `handler_live_notifications.go`, `website/changes/fragments/fleet-ui-9-tasks-notifications-and-alarm-pages.md`) | Yes | Verified via `git log --diff-filter=A` and `ls` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-37 | Implementation, lint, and `-race` unit checks pass across `managed`, `managed/hub`, and `fleetui` (live + sample) | `./le --name win5-agy go lint run scope "internal/component/managed/... internal/component/web/fleetui/..."` (`0 issues`, 3 passes); `./le --name win5-agy test unit pkg path ./internal/component/managed` (`PASS`, `85.4s`); `./le --name win5-agy test unit pkg path ./internal/component/managed/hub` (`PASS`, `60.0s`); `go test -race -tags "ze_web ze_fleet_ui" ./internal/component/web/fleetui/...` (`PASS`, 8/8 pkgs); `go test -race -tags "ze_web ze_fleet_ui ze_fleet_ui_sample" ./internal/component/web/fleetui/...` (`PASS`, 8/8 pkgs) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| All 9 Wiring Test rows | `test/managed/fleet-task-show.ci`, `test/web/fleet-{task-progress,task-live,live-device-state,stream-lost,alarm-pages,alarm-cause,run-diagnostic}.wb` | `./le --name win5-agy test functional managed` (`PASS`, `67/67` pass, 2 Linux-only skips `[3, 15]`); `./le --name win5-agy test functional fleet-web` (`PASS`, `7 children passed`, `cmd/ze/hub 4.424s`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `AlarmOccurrence` and `cmd_alarms.go` carry all fields including `hidden-behind` |
| A-2 | confirmed | `managed_serve.go` `handleConfigAck` tracks applied/held/rejected/uncompared against wanted version |
| A-3 | confirmed | `TestShownTransitionsMatchTheQuery` checks per-device hiding against `applyAlarmCauses` |
| A-4 | confirmed | `TestEventStreamAsksNoServerEachSecond` (`streamGuard`) proves zero per-tick server calls or `ReadableDevices` rebuilds |
| A-5 | confirmed | `internal/component/managed/client.go` 30s heartbeat / 3 misses (90s) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture, guides, features, and fragment match implemented task/relay/stream/alarm code | `./le --name win5-agy doc check all` (all main-repo checks pass: 604 commands, 3265 digest anchors; only sibling `../wiki` and `../gh-pages` 579-item catalog drift out of scope); `doc check links` (`every path reference resolves` after all 7 citer edits); `./le --name win5-agy doc pages list spec fleet-ui-9-tasks-notifications-and-alarm-pages` (5 wiki pages: `authorization.md`, `fleet.md`, `health-checks.md`, `monitoring.md`, `telemetry.md`) | Verified |
