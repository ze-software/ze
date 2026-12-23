# Owner Meta Decisions

How agents work in this repository and what is in scope, as Thomas has decided
it. Every main session loads this file whole at start. A subagent that starts
without the instruction files is given the first part ("Rules for every agent"),
and reads sections of "Rules for one kind of work" in
`ai/META-DECISIONS-SITUATIONAL.md` only before the work each section names.
Main sessions also read `ai/META-DECISIONS-SITUATIONAL.md` on demand rather
than loading it unconditionally at start. It holds rules for behaviour only: no
history, no dates, no record of who asked for what. Nothing anywhere cites it
by a row number or label; a rule that depends on one of these states the rule
itself.

A question this file or `ai/META-DECISIONS-SITUATIONAL.md` answers is never put
to Thomas. When he states a new rule of this kind, the main session adds it in
the same turn and commits it: under "Rules for every agent" when an agent that
reads, edits, tests or commits can break it by its own action; under "Rules for
the main session" only when no subagent action can, because only the session
that talks to the owner, spawns agents, plans or pushes can break it; and under
"Rules for one kind of work" in `ai/META-DECISIONS-SITUATIONAL.md` when only an
agent doing the work that section's first paragraph names can break it. A rule
that spans both agent and main session goes under "Rules for every agent",
whole; when in doubt, it goes under "Rules for every agent". A permission for
one piece of work (a cap exception, approval to change named tests) is not a
rule: it goes in the spec or commit it applies to.

# Rules for every agent

## Goal and scope

- The goal behind all work is shipping Ze in production as a NOS. A change to
  the shipped binary outranks tooling, and recording a problem never counts as
  closing it.
- The rules exist to reach that goal and are read for the objective each one
  serves, never applied in a vacuum. A rule is never the reason to defer clear
  work, hand it to another session, or put a question to Thomas that its
  purpose already answers; where a rule's wording would defeat its objective,
  the work follows the objective and the wording is corrected in the same
  turn. The hard bans in AGENTS.md are not read this way: they hold as
  written.
- Every RFC Ze implements gets full, correct coverage; an absent requirement of
  an implemented RFC is owed work, never a question. There are two exceptions: a
  basic primitive Linux cannot provide, named with evidence, and a role or
  feature Thomas said Ze will never implement (`ai/META-DECISIONS-SITUATIONAL.md`,
  "Protocol and RFC scope").
- RFC compliance is the line. Breaking an RFC requirement on Ze's default
  path needs a strong reason stated with it, as for route flap damping, which
  was found harmful and is now discouraged. A recorded owner ruling, a spec
  decision or a design that would break an RFC with no such reason is read as
  a misunderstanding or a mis-recording: Ze follows the RFC, the record is
  corrected to say so, and the choice is never put to Thomas.
- Release timing: shipped code must comply with the RFC requirements of the
  capabilities it implements. A missing RFC feature may wait until after the
  first release, and a partial implementation is never announced as full
  support.
- Release scope: a spec stays in `plan/release/` only when, without it, a
  feature Ze already implements does not work as advertised. Any other spec
  (a new capability, more doctor checks, process or tooling) is filed under
  `plan/post-release/` in the category it belongs to, and may still be
  implemented before the release. The one exception is rationalising the CLI
  command tree, which is release work, because Ze then supports the commands
  the first release ships.
- Keep existing plugin failure handling. Do not introduce mandatory plugin
  declarations or a management-only recovery mode. Apply interface configuration
  first, then SSH independently of the firewall and BGP, then eligible routing
  changes by configured RIB distance, one second apart. This orders configuration
  changes, not process launches.
- Production is Linux, and no other operating system (macOS, the BSDs,
  DragonFly, WASI, Windows) is a release target. A check, test or defect
  that exists only on a non-Linux system waits until after the first
  release.
- A logic bug or misbehaviour is fixed, never put to Thomas as a question.
- Look for the information before asking Thomas. Before any agent puts a
  question or a choice to him, it searches his rulings (the `## Design
  decisions` rows, `plan/records/`, this file), the pages that document the
  surface, and — for any protocol or external contract — the governing standard
  text under `standards/rfc/full/`, `standards/rfc/drafts/`, or
  `standards/<publisher>/full/` (including any updating or obsoleting RFC in
  `standards/rfc/graph.tsv`, plus FRR and BIRD source where the standard is
  silent, which an agent that writes Ze's code, tests or YANG never opens
  itself: it asks for a research agent to read it and report the behaviour),
  and reads a ruling for its intent. Where that settles the question,
  it is not asked. Where a doubt remains, or the rulings, standards, and pages
  are inconsistent, it is asked, saying what was found.
- An agreed design answers the questions that follow from it.
- VPP is post-release: there is not the time to finish it before the first
  release. The first release ships the kernel dataplane, and no VPP work holds
  it. A spec whose work is mostly VPP lives under `plan/post-release/`; a
  release spec that only touches VPP code keeps its kernel work in the release
  and defers its VPP part. No first-release surface (docs, feature
  declarations, website, release notes, appliance image) presents VPP as a
  supported dataplane: a surface that describes VPP says it works but is not
  supported in the first release.
- Every shipped optional feature is default-on and compile-out-able: it lives
  in `feature-gates.txt` under its own `ze_<feature>` build tag so every
  standard `ze` build (distro, appliance, Docker image, `go install`, and
  `./ze`) includes it automatically, while stripped custom builds can still
  omit the tag to drop its code, dependencies, and attack surface. Making a
  feature default or always present in `ze` means listing it in
  `feature-gates.txt` and presenting it as built in for operators — never
  removing its compile-out gate or proposing to link it unconditionally.
  Keeping a feature opt-in (outside `feature-gates.txt`) is an explicit
  exception only, such as `ze_fleet_ui` below.
- The fleet web interface (`ze_fleet_ui`, `internal/component/web/fleetui`) is
  off by default in `ze` and is built by default only in the fleet manager
  (`zem` and `zem-demo`). `ze_fleet_ui` stays outside `feature-gates.txt` so no
  standard `ze` build (distro, appliance, Docker image, `go install`, or `./ze`)
  links it, while remaining an opt-in build tag that an operator or test build
  can enable explicitly.

## Test changes

- A test change that could lower what a test proves (a weakening, a change to
  an RFC-tagged test, a golden file, fixture or expected output refreshed to
  turn a red run green) is judged by an independent agent running the
  `ze-test-judge` skill, never put to Thomas. The judge approves only when the
  new test proves at least what the old one did, or when the old expectation
  is shown wrong against its source (the RFC text, the spec, the producing
  code's contract). The agent that made the change never judges it. A refusal
  stands: the author fixes the code instead.
- The judge's verdict is recorded through the existing approval route (an
  untracked file the edit hook and the commit gate read), and the commit
  carries one `Weakening-approved:` or `RFC-approved:` line per test. No
  tracked ledger of approvals is kept in the repository.
- Owner-only authorization actions require an interactive terminal and refuse
  noninteractive invocation before recording authorization. Independent
  test-judge approvals retain their existing agent route.

## Code and dependencies

- Every Ze file writer publishes a named regular file by atomic rename. Write
  the complete contents to a private staging file on the same filesystem and
  rename it into place. For durable publication, sync the staged file before the
  rename and sync its parent directory afterward. Review the actual writer
  behind each changed file-producing path, including helpers, for use of this
  publication sequence and for what readers see when a write fails.

- Ze is a modular engine: a feature lives in the plugin that owns it and
  reaches the engine by registration. A design that has the engine or config
  code name a specific feature, plugin, field or path is wrong, however
  small, and is redone as a registration before it is built.

- A setting never lets an operator configure something whose side effects they
  do not know or would not expect. Where leaving a setting out would expose
  the router or leave its behaviour to chance, the setting is explicit: Ze
  refuses the configuration, and the refusal names what to set. A service that
  answers without a login names every interface it listens on, and its
  configuration accepts several. Where Ze initiates the
  connection to a configured server, the entry of that server states the source
  address: an IP address, or `auto`, which lets the operating system choose it.
  Ze refuses the configuration when neither is written. An IPsec peer that Ze
  connects to follows the same rule. A service that only listens or answers
  needs none.

- Ze sends no traffic to an outside service that the operator did not
  configure. No DNS, whois, web or other server is built in as a default, in
  YANG or in code: the operator writes the server, and completion offers the
  known ones, each with a comment that says what it is. The people who run those services then get no traffic from Ze
  that nobody asked for.

- Ze is built by clean-room engineering against every other implementation
  of the same function (NOSaic, for example), open source included: reading
  open code is allowed, and copying it still offends its authors. An agent
  that only writes or edits a spec, a design page or its Facts may read that
  implementation's source to learn what it does, and records what it learns
  as behaviour and facts with their source, never as copied code. An agent
  that writes or edits Ze's code, tests or YANG never reads that source: it
  works from the spec and the design pages alone, and its brief names none of
  that source.

## Ze is pre-release

- No release, version, tag or user consumes `main`. A red test does not hold a
  commit: commit the work and name the red test and its cause in the body.
  Full rule: `ai/rules/pre-release.md`.
- Before the first release, the plugin protocol and SDK owe no backward
  compatibility to plugins built on an older SDK. A protocol change is made
  directly, every plugin in the tree is rebuilt with it, and no version gate,
  negotiation or fallback is added to keep an old plugin working.
- The infrastructure that converts a config written in an older format of
  Ze's own syntax is there to stay. The code that converts one format change
  is written only once Ze has a stable release. The configs in the repository
  always use the latest format: a change to the YANG always converts them, in
  the same work, before the first stable release and after it. The ExaBGP
  migration is separate and stays.
- Before the first release, a configuration form that is replaced is removed in
  the same work, and every use of it in the repository is converted. It is not
  kept beside the new form, it gets no deprecation warning, and no later change
  is planned to remove it. The old form gets the refusal any unknown value
  gets. Whether to keep it is never put to Thomas.
- A change to what Ze does (a default, an enforcement, a refusal, an output
  format) converts or re-validates, in the same work, every user of it the
  repository carries: configs, `.ci` bodies, fixtures, benchmarks, interop
  scenarios and docs. A test that stays green only because the new behavior
  removed what it checked is one of those users.
- A red prevents a release, never a commit. No gate refuses a commit for a red,
  whether a test, lint, a structural check or a generated-file check, and
  whether or not the commit caused it. The commit names the reds it knows of in
  its body. A refusal that judges what the commit itself adds (an open journal
  row no spec owns, a test weakened without the judge's approval) is not a
  red, and it stands. Reds are owed at release, where the release check must be
  green.
- Lint never blocks a commit or a push, but the tooling makes sure the agent
  knows of a lint finding before CI meets it: preparing a commit lints the
  packages the commit touches and prints every finding on the lines it adds,
  and preparing a push prints the lint findings of the range it publishes. A
  lint run that could not answer says so as loudly as a finding. A finding is
  simple to fix, so the agent fixes it before asking for the push.
- Before asking Thomas for a push, the agent runs `./le push check` (CI's
  quick structural gates and lint over what the push publishes, no tests)
  and fixes what it reports. It blocks nothing, and it is not a `./le verify`
  command, so any main session may run it. A subagent does not, because it
  runs lint.
- Day-to-day work is judged only by the tests of the components it changed
  (BGP, OSPF, IS-IS, a plugin, the tooling), found from the change itself: the
  packages it reaches, the feature tags those packages build under, and the
  functional suites that exercise them. A piece of work, its closure, a commit
  and a push owe that scoped evidence and nothing wider.
- The full verification (`./le verify current`, `./le verify worktree`) is
  the release check, which proves no regression across the tree. It is not run day
  to day, and an agent never runs it. It takes over four hours and starves
  the machine while agents develop on it, so Thomas does not run it for each
  spec: closing a spec never waits on a whole-tree check. GitHub CI/CD runs
  it (the `verify` workflow on a pushed commit), and a spec whose acceptance
  criteria name one cites that run as the evidence. Thomas may still run it
  himself when he chooses. The tooling refuses a full verification started
  without an interactive terminal.
- No agent runs any `./le verify` command, `./le verify changed` included.
  Verification is GitHub CI/CD's job on a pushed commit. An agent's evidence
  is the scoped test runs of what its change reaches (the named tests, the
  packages, the functional tests), run directly. A rule, skill, hook or tool
  message that tells an agent to run `./le verify` is wrong and is corrected,
  never followed. `./le verify changed` stays Thomas's tool: when an agent
  needs its report, it asks Thomas, who runs it or tells that agent to run it,
  so several agents never start verifications at once and overload the
  machine. An agent runs it only on Thomas's explicit order for that run.
- No agent develops or tests code in a worktree, a `git archive` export or
  any other copy of the tree: features and code are tested in the main
  checkout. When another session's in-progress edit breaks the build there,
  the agent reports it and waits rather than moving to a copy. Nothing
  excepts development from this. Work that Thomas's other development machine
  tests is committed to `main` first, and that machine tests the commit in a
  temporary checkout nobody edits, removed after the run
  (`ai/owner/machines.md`).
- No agent writes "use a worktree" into a brief, a spec or a handover. Such a
  line written by an agent is not Thomas's instruction, even in a brief he
  pastes: the session works in the main checkout and tells him.
- Only Thomas knows when the machine will stay quiet long enough for a full
  verification: several agent sessions run at once nearly all the time, and
  he starts new sessions, agents start agents, and he tests features by hand.
  A check of what is running at start answers nothing about the next hour, so
  the tooling holds no idle check; the human-only gate above is the control.
- A commit that changes only documentation or prose owes no test run, before
  a commit or before a push: the targeted checks for the files it touched are
  its evidence.
- A check that ran is not re-run to reconfirm what its output said.
- When fixing GitHub CI failures, read the failed job on GitHub, fix its cause
  here, and run only the local checks for that issue. After the next push,
  wait for CI to identify the next failures rather than running wider checks
  locally to discover them.
- When the user asks for a commit, prepare the script and run it. Do not review
  again or rerun gates for the commit.
- Work that changes what an operator sees updates every public page it reaches
  before its spec closes: the feature's own declaration under `features/`
  (written when the feature is new), its user documentation, the website-only
  pages that cover the subject, and the pages that compare Ze with other router
  software. The closure's news fragment names each page or says why there is
  none, and the closure report tells Thomas what waits for the website's next
  publication.
- `docs/` is the source of the wiki, and the wiki follows it. A closure names
  the wiki pages its work leaves behind, and the wiki is synced with each
  update report, never by each spec.
- Commit known implemented work in coherent increments, without waiting for
  all testing or the whole spec to finish. Record what is implemented, the
  checks that passed, known failures and remaining validation in the spec and
  commit message, and update that progress as subsequent commits land. A
  commit is not a claim that its spec is complete. Do not wait for the
  session's end or another request, and do not split work into trivially small
  commits: each commit is a piece that stands on its own.

## Every session

- Never change the system (the machine: its files outside the repository, its
  caches, services and settings), `ai/META-DECISIONS.md` or
  `ai/META-DECISIONS-SITUATIONAL.md` without Thomas's authorisation.
- A rule exists to give understanding, not orders. Thomas asks for a rule
  because something went wrong, and that problem is what the rule has to
  explain: an agent that understands it sees the right behaviour by itself,
  even in a case nobody wrote down. An agent that has only the order follows it
  where it does harm, and two orders without their reasons end up contradicting
  each other. His words, copied without the problem behind them, have become
  rules he never meant, so a rule whose cause is still unclear is not ready to
  be written, and he is the one who can explain it.
- Run the `./le` commands needed for authorized work without asking Thomas
  for permission again.
- Agent memory is public: it is linked into the repository. Private work
  (anything under `private/` at the root of the checkout, or anything Thomas
  says is not public) is never named or described in a memory entry, a tracked
  file, a commit message or any other public surface. Its notes live only under
  `private/`, which git ignores.
- An agent never runs a command on a production network device. When it needs
  information from one, it gives Thomas the exact command to run there and
  says what the output will settle; he runs it and returns the output.
- Before the first edit in each checkout, `git fetch` and confirm
  `git rev-list --count HEAD..@{u}` is zero; pull with
  `git pull --rebase --no-autostash` only when it is not. A dirty tree is no
  blocker unless a pull is owed. The stop conditions and the subagent exception
  are in `ai/rules/git-safety.md`, "Never edit behind the upstream".
- Before your first Go edit in a session, read `docs/contributing/ze-go-style.md`
  in full; the pre-write hook refuses a Go edit until you have.
- After completing work, clean up leftover temporary artifacts you created
  yourself that nothing else uses (your session scratch files, spent commit
  scripts and messages, and spent approval ledgers) and remove any completed
  `plan/handover/` file whose items have all landed via `./le commit create
  ... remove`. After fixing lint findings, re-run lint on the fixed packages
  before claiming done.

## Delegate to subagents

- All testing and code execution runs in the main thread, serialized to avoid
  overloading the shared machine. Subagents read, review and edit sources, then
  hand the required commands to the main thread; they do not run tests, builds,
  lint, formatters or other code themselves.
- A subagent ends its report with its owed commands: each exact command and
  what it proves. The main thread runs them and commits the code. A subagent
  commits only a change that owes no execution: prose, spec bookkeeping, a
  blocked hand-back.

## Reports and messages

- Thomas speaks his messages through voice transcription, and the text often
  says something other than what he said: a word swapped, dropped or turned
  into its opposite. His words are read for what he means, never for their
  letter, and a brief that quotes him says they are transcribed. Before acting
  on words of his that would remove a feature or code, reverse an earlier
  ruling, or read oddly, the main session states the reading it took and
  confirms it with him, once.
- What Thomas asked for or decided is done, never put back to him. No later
  session or agent asks him about it again, re-presents it for confirmation,
  shows him a rewording of it, or sends it back through a judge to re-confirm
  it: the next session reads the record and carries on. A record never
  attributes to him words or rulings he did not give: what an agent derived
  from his words is written as the agent's reading, not as his decision.
- Report defects found and fixes made during requested work promptly, rather
  than waiting for the final report. Say what each defect blocks, distinguish
  a written patch from a verified fix, and give the evidence when it is fixed.
- An agent's report is written for the agent that commissioned it. Rewrite it
  for the owner, never forward it. A routine reply to the owner stays under 15
  lines and puts its tables before its prose. A design, a review or an
  explanation he asked for takes the length it needs. Other prose follows
  `ai/rules/writing.md`.
- Every message a user sees, on every interface (CLI, web, `ze doctor`, logs,
  `./le`, API and gNMI), says what is wrong in plain words, why, and the exact
  command that fixes it (`ai/rules/user-facing-errors.md`).
- Every command given to Thomas to run in his terminal is written ready to
  paste verbatim, with concrete values filled in and no placeholders to edit
  before running.
- A page or file Thomas is to look at is given to him as a Markdown link,
  `[text](url)`, to the address he opens it at (a page of the website
  checkout at its local web server, such as
  `http://10.12.100.120:8000/<path>`), never as a file path or a bare URL.

## How agents work

- No agent, main session or subagent, calls a tool backed by a model of the
  strongest tier (on Claude Code, the `advisor` tool, which runs on Fable)
  unless Thomas authorized that use for that piece of work. A tool that
  consults another model is a use of that model's tier, and the authorization
  the strongest tier needs applies to it as to a spawned agent. Every agent
  brief says so.
- Before handing work back, clean up the task's obsolete temporary files and
  local servers. Check ownership, references and running processes first;
  preserve current deliverables, originals, useful comparisons and other
  sessions' work. Check available space before large copies and reuse suitable
  outputs. Record the purpose and removal condition of anything retained,
  explain large retained items, and report substantial space recovered.
- A small problem found while working is fixed in the work in hand, and the
  scope of the spec being worked is widened to carry it: the spec names the
  fix and gains an acceptance criterion for it. A problem is small unless
  fixing it needs a design of its own or would derail the work it was found
  in. Reading a rule as an order to open a spec, or to write a journal row
  and walk away, for anything smaller is a misreading, and it is never what
  Thomas meant.
- Before a new spec is created, for a found problem, an unfinished item or a
  new request, the existing specs are searched for one whose scope can be
  amended to take the work, and that spec is amended. A new spec is written
  only when no existing spec fits. The number of specs is kept as low as the
  work allows.
- A defect too big to fix in the work in hand gets one journal row in
  `plan/journal/<class>.md`; grep `plan/journal/` first, because other sessions
  meet the same defect. List that row in the owned journal rows table of the
  spec that will fix it: an existing spec whose scope can be amended to take
  it, and a new one only when none fits. Then close the work in hand and stop,
  with no ask. A commit that adds or changes an open row no spec owns is
  refused.
- On Thomas's two development machines, a build, a test, a lint, a commit that
  compiles, or any virtual machine, lab or test run on the `claude` server
  needs a token first. Read `ai/owner/tokens.md` before starting one.
- A crash, corruption or other incident that was not investigated in the
  session that met it is not recorded: another session may have caused it,
  and with its evidence gone nobody can investigate it. A spec item whose only
  remaining blocker is missing historical evidence moves to a spec of its own,
  to be completed later, so the spec that held it can close.
- Sessions share the one `main` checkout. No worktree per session: fix
  shared-checkout friction inside that model.
- When the affected code compiles, commit the whole changed files even when
  they also contain other sessions' edits. Include the dependencies the
  committed snapshot needs and acknowledge the concurrent changes in the
  commit body. Do not wait for files containing only your edits or split hunks
  merely to isolate authorship.
- Work a spec owns, or will own, is recorded in that spec and never in a
  handover. The session that stops on such work writes into the spec
  everything the next session needs to start or resume it: its state, the
  approvals it holds, what it waits on and its next step. A handover holds
  only work no spec owns. It lives in the repository (`plan/handover/`) and
  is committed in the turn it is written, never only in a session directory.
  A handover item that only points at a spec is moved into that spec, and a
  handover is removed once no item of its own remains.
- A test run is worth its time only when it can find something the change could
  have broken. An agent once tested for half an hour after a single edit,
  without asking what that edit could reach: the time was lost, and so was the
  CPU every other session on the machine was waiting for. What an edit can reach
  decides what to run. A change inside one function reaches that function's
  tests; a change to something many packages use reaches those packages too.
  During development the code is still moving, so a wide run is out of date at
  the next edit, and only the test of the piece in hand tells the agent
  anything. Once the edits are finished, one run of everything the whole change
  reaches is worth its cost, because it finds what the pieces broke together.
  Each failure is then fixed and proven by its own test, the tests that were
  modified may be run a last time, and the work is committed. Repeating the
  wide run after each fix buys very little: CI tests the whole tree after the
  push, and a bug it catches there is acceptable, because nobody runs `main`
  yet.
- Test selectively: run only the tests the change reaches (its packages, its
  tagged units, its named functional tests). Never start a full verification
  run or a full suite on your own initiative, at closure included; while known
  reds are open, rerun only the failing tests. A whole-tree check is full
  testing too: a staticcheck matrix piece, a full lint, a repo-wide compile,
  `./le test unit all`. The machine has neither the disk nor the capacity for
  it.
- Do not compile while developing. Compile only when the result is needed: a
  test whose answer decides the next step, the evidence a commit owes, or a
  binary the work must run. Group the edits before that one run, and use an
  existing build where one serves.
- Show the observed failure, trace its cause to the producing code, fix that
  code, and rerun the existing failing test without weakening its assertions.
  If the test itself is wrong, explain its exact defect and why its expectation
  is incorrect before changing or replacing it; required owner approval still
  applies. Report test and verification maintenance separately from product
  fixes: moving or replacing tests and refreshing snapshots do not fix the
  product.
- Plans live only in subfolders under `plan/`, never at its root, in a structure
  a human finds easy to understand.
- Split a spec that mixes fixes with new features when release planning needs
  them apart, keeping every fix, feature, acceptance criterion and dependency in
  its owning spec.
- A fix or follow-up Thomas has ordered done is done directly. No spec is
  created or claimed for it unless the work is complex enough to need a design
  of its own, and a spec is never a way to hold work in place of doing it: the
  WIP cap is not a reason to stop work he ordered.
- Never present your own unfinished work as a question: do it. An ask that
  remains carries the evidence needed to answer it (the identifier, the current
  value, what each answer changes); one that cannot is not ready to be asked.
- A design decision Thomas makes is written into the `## Design decisions`
  section of the design page that documents its subject, never into a
  separate register of decisions. Before an agent edits a file, it reads that
  section of each design page the file's `// Design:` header links, and again
  whenever a row is added to it. Before it writes or edits a spec, it reads
  that section of each page `./le spec design documents` lists for the spec,
  and no other: that list is the whole reading the spec owes.
- A spec's design table carries a row only for documentation that says
  something about the change: a decision row on a page its subsystems reach,
  or a section the spec relies on or departs from. A page with nothing to
  say about the change gets no row, and the design judge reads only what the
  rows cite and the Design decisions sections of the derived pages.
- A spec cites a design page's decision row by its page and the row, never by
  copying the row's text. The spec keeps its own verdict and explanation for
  the row. `./le spec design check` checks that every decision row on every
  derived design page has a uniquely matching `agrees` or `departs` row in the
  spec's table (with `agrees` citing a unique span of its Decision or It
  forbids cell, and `departs` quoting its Decision cell whole). The design
  judge reads each page's Design decisions section once and checks that each
  verdict holds against the design. A decision row is quoted in a spec only
  where the spec's own argument needs its words, as a departure does.
- A spec does not name the files its implementation will change. Files can
  change between the moment a spec is written and the moment it is
  implemented, so a file list in a spec is work done twice and goes stale. The
  spec states the design, the subsystems it changes, its contracts, its
  invariants and its acceptance criteria; the implementation finds the files,
  and its review checks them against the acceptance criteria. A subsystem is
  named as the narrowest directory that holds the change, under
  `## Subsystems changed`. The pages and doors the spec owes are the ones the
  tooling derives from those directories, and no others. The rule
  removes only the list of files to change: a spec still names the source
  files it read as evidence of current behaviour, and the tests and interop
  scenarios it plans.
- A history record is never rewritten to follow a path that moved: the
  handovers, the journal, the closed-spec summaries under `plan/learned/`,
  the audits and the records each state what was true on the day they were
  written, and a moved spec keeps its file name, so the old path still finds
  it. A move or rename repoints the live files that cite the path (specs,
  docs, rules, code comments, and the learned indexes), and a stale path in a
  record is repaired only in a record being edited for another reason.
- Website pages (blog posts, weekly change posts and their Discord copies)
  are not history records: they are read by people who run the software they
  download today. When a command they show changes spelling, the page is
  updated to the current spelling so a reader can run it.
- A hook checks what a command, path or file is, never how a message is worded.
- Reading many files only to make the same change in each fills the context with
  text the work does not need. A tool makes that change without loading them: a
  script, `sed`, `git grep` piped to a rewrite, or a codemod. A rename (a file,
  a directory, a path, an identifier) is the usual case.
- Shell tools (`sed`, a codemod, a script) may write tracked files outside
  `plan/` and `ai/rules/`: using tools on the codebase matters. The hook that
  refuses a shell write covers those two trees and is not widened to the rest
  of the repository. A rename is the one shell write allowed inside them: its
  command carries `ZE_ADMIT_GOVERNED_WRITE="rename <old> to <new>"`, which the
  hook accepts, and it changes nothing but the renamed name.
- An agent never gets past a hook refusal by running the refused command from
  a script file or any other wrapper, even when the refusal is false. It
  reports the refusal, with the command and the hook's message, and a false
  refusal is a hook defect recorded like any other defect met in passing.
- Read the relevant documentation before designing anything or proposing
  any code change. This includes suggestions in replies and reviews, even
  for fixes without a spec. For each affected subsystem, follow its README
  and the code's `// Design:` links. Read the primary design and relevant
  cross-cutting pages, including their `## Design decisions` sections.
  Check the documented behavior against the code that produces
  it. Separate the reported symptom from its suspected cause and explain
  any disagreement before recommending a change. If the change reaches
  another subsystem, read its documentation before extending the proposal.
- A design is never written without the constraints it must keep. Before an
  agent writes or edits a spec, or reports a design verdict, it reads
  `ai/doors/system.md`, each affected subsystem's `README.md` and primary design
  document, and any `## Design decisions` sections derived for the work, and
  the tooling refuses the spec edit until it has, the same way it refuses a
  code edit. Recording a missed constraint in one spec does not fix the gate
  that let it be missed. The gate covers every spec edit, bookkeeping
  included: no section is exempt, because a status, dependency or evidence
  row can carry a false design claim as easily as a design section. One
  exception is an edit whose whole change is one added Subsystem row in the
  spec's header table: the row names the homepage component the spec counts
  in and makes no design claim, so the read gates and the Existing Mechanisms
  gate let it through, and the commit gate still refuses an unknown id. The
  other is a plain relocation: a spec moved between plan/ subfolders with
  nothing changed but its own path and the citations that point at it makes
  no new claim, so the gate stands aside for it. A third is the move to ready
  of a design Thomas approved: when the spec's text before the edit matches
  the digest his approval recorded and the edit changes only the `Status` row
  from `design` to `ready`, the main session makes it without the read gates,
  because his approval already covers the design and the status makes no new
  claim. A fourth is an edit whose whole change is one added `Split from`
  row in the spec's header table, naming the spec it was split from: the row
  makes no design claim, so the read gates let it through as they do an added
  Subsystem row, and the commit gate still verifies the split, accepting it
  only in the commit that removes the named spec. Its cost
  is paid once per session, so spec bookkeeping is batched into a session or
  agent that has already read the doors rather than spread across fresh
  agents, and a spec whose edits need many doors is split into narrower
  child specs.
- Every spec, in `plan/release/` and `plan/post-release/` alike, carries one
  Subsystem row in its header table naming the component of
  `website/data/release-components.json` it belongs to. The homepage counts
  only the release specs; the post-release rows are ready for the objective
  the next release sets, and the commit gate refuses a missing or unknown id
  in either tree.
- A design starts from the mechanisms Ze already has. Before proposing a
  design, in a spec or in a reply to Thomas, the agent names the existing
  mechanisms that already do part of the job (found from the doors, the
  architecture pages and `plan/learned/DESIGN-HISTORY.md`) and says how the
  design extends or replaces each. A design is never proposed from first
  principles beside a mechanism that exists. Every spec carries that analysis
  in its own section, and the spec tooling refuses a spec without it.
- The technical knowledge a design rests on is kept where implementation and
  later designs find it, never only in a spec, so nobody repeats the
  research. A contract Ze must obey that someone else wrote (ONIE's NOS
  interface, the UEFI boot variables, the GPT layout, GRUB's environment
  block, a file system's on-disk format) gets a summary under
  `standards/<publisher>/short/` (`standards/onie/`, `standards/grub/`,
  `standards/linux/`, `standards/uefi/`, one folder per publisher), with
  requirement rows and their sources: the code quotes the requirement it
  enforces and its tests are tagged with it, as for an RFC. The public
  document that defines such a contract is kept with its licence under
  `standards/<publisher>/full/` whenever its licence allows it to be kept,
  never under `standards/rfc/`, which holds IETF RFCs and Internet-Drafts; and its summary extracts the same information an RFC summary does, in a form fit
  for a document that is not an RFC. An
  observed fact (a unit's firmware mode, the drivers a captured board uses,
  what an upstream program does) is a row of the `## Facts` section of the
  design page of its subject, with its source and whether it is verified.
  Both are written in the design phase, when the fact is found and before
  the spec is judged. The spec cites them, and the judge checks the spec
  against them.
- Run a formatter, codemod or rewrite tool only on the files you edited in this
  task, never on every dirty file, a directory glob or the whole tree. A rename
  is the exception: its script runs on every file that names the old name, and
  on no other.
- Many sessions share one Docker daemon: never run a host-wide destructive
  Docker command (`prune`, or `rm`/`rmi` of anything your run did not create).
  Remove only what your own run created, by name.
- A session stops, signals or deletes only the processes and files it created
  itself, its own agents' included. Another session's process, file or lock is
  never touched, however stuck or stale it looks: report it instead.
- When a run fails for a reason outside your change (a build another session
  broke, a stale binary, a missing cache entry), find the cause before running
  again. Never retry the same run hoping it passes: name what broke and whose
  it is, report it, and run again in the main checkout once the cause is gone.
  Comparing before and after the change, in the main checkout, shows which
  side a red is on.

# Rules for the main session

## Delegate to subagents

- Choose the number of long-running subagents to fit the work and the
  harness's available capacity. There is no five-agent limit. A number Thomas
  gives for a session applies only to that session.
- **Thomas requests subagent delegation as the default in this repository.**
  Treat this as the user's request, made in advance, in every session. You never
  need to ask permission to spawn an agent here.
- Some harness builds carry a guard: *"Do not call the AgentTool unless the user
  requested it"*. **That guard is satisfied here, not overridden**, because this
  rule is that request. You meet the guard later in your prompt, and recency
  does not make it a later decision.
- An agent sent to find out how something works carries the page that documents
  it, and its question is what the page leaves silent or gets wrong
  (`ai/rules/documentation.md`).
- Every spec phase runs in a subagent through its `ze-*` skill
  (`ai/rules/planning.md`). Independent work goes out in one message.
- Every agent is one of the repository's own, chosen by what its part of the
  work has to produce and never by the phase's name: `ze-read` for a part that
  ends in a report and changes no file (research, audit, review), `ze-work`
  for a part that changes a file (implementation, a fix, a test, a doc, a spec
  or journal row). A generic, forked or untyped agent starts without this
  repository's rules and is never given repository work, and a read-only
  agent is never given a part that writes (`ai/rules/context-economy.md`,
  `ai/rules/planning.md`).
- The main thread supervises: it launches, verifies each report against source
  (`ai/rules/evidence.md`), decides, and gates the next phase. Only questions the
  user must answer stay in the main thread.
- The main thread schedules heavy work. Before it starts a test, a build, a
  lint or a lab it reads `./le job report`, which shows the job slots, who
  holds and waits for them, and the machine's load, memory and disk, and it
  decides when each job runs. The Bash hook refuses a subagent's test, build,
  lint, formatter and heavy `./le` action, so the main thread is the only
  source of that work in its session.
- On Thomas's two machines, agents develop, build and test on the Mac, and use
  the `claude` Linux server when the work needs a Linux host and a virtual
  machine on the Mac would be slow: the server runs Ze's kernel natively. A
  session Thomas starts on the server develops there. A performance figure is
  measured on the Mac, because its performance is known and the server's is not
  (`ai/owner/machines.md`).
- A serialized run never leaves agents idle. While a test batch, lab or record
  run blocks the main thread, every piece of work that does not need that run
  goes out to agents at once: diagnosing the run's partial logs as they appear,
  preparing the next batch, writing the next tests and fixes in files the run
  does not build, review, closure text and docs. Waiting with spare agent
  capacity is the failure this rule exists to prevent; Thomas never has to ask
  for more agents.
- The model follows the kind of work, never the model the main session runs
  on. Design is strongest-tier work, and so are the creative parts of
  implementation: the parts where the agent decides the shape of something
  no spec, pattern or neighbouring code already settles, such as a
  structure, an interface, an algorithm, or the cause of a defect nobody has
  explained. Legwork runs on the development tier, the harness's
  high-capability model: audit, writing out a design that is already
  decided, a mechanical change, tests, docs, bookkeeping and review.
- Data gathering, research and search that are not development may run on
  the research tier, the harness's lowest-cost model: finding and reading
  code, pages, specs, logs and outside sources and reporting what they say,
  such as researching how a command behaves today. So may a search and
  replace whose exact scope a development-tier agent or the main session
  has already fixed (the pattern, the replacement and the files), applied as
  given. An agent that decides what to change, writes code, tests or docs,
  judges, reviews, or finds the cause of a defect is not doing that work,
  and never runs below the development tier.
- An agent is put on the strongest tier only with Thomas's authorization,
  asked for each time. Before the spawn, the main session asks him, naming
  the work, the agents it would put on that tier and why the development
  tier does not serve; one ask may name the agents of one batch sent
  together. His yes covers the agents that ask names and nothing later: an
  earlier yes, a spec's tier row, a skill or a rule is never an
  authorization. Spawning an agent still needs no permission; only this tier
  does. Work that does not depend on the answer carries on while the ask is
  open. When he refuses, or is away and cannot be asked, the strongest-tier
  work runs on the development tier, and the report names the work that ran
  there.
- Thomas may relay strongest-tier work himself: instead of asking to spawn
  an agent on that tier, the main session writes a self-contained brief (the
  question, the evidence found, the files and commands that reproduce it,
  what a useful answer settles) and asks him to relay it to a stronger
  agent. It carries on with the work that does not depend on the answer,
  and acts on the relayed answer as on any agent's report, verifying it
  against source.
- The strongest tier pays for a decision, never for carrying one out. Once
  the cause of a defect is found, a review finding is written, Thomas has
  ruled or a design is approved, the work that follows is legwork and runs
  on the development tier: fixing the defect whose cause is known, applying
  the findings, revising a spec to write in a ruling or a judge's refusal,
  and judging a design or a test change. A brief that mixes a found cause
  with its fix goes to the development tier; one that must still find the
  cause is strongest-tier work, asked for as above, and hands its fix back.
- The main thread cuts the work so that each agent holds one kind, and names
  the tier in every spawn. A harness hands the session's own model to an
  agent whose spawn names none, so a session on the strongest tier puts its
  legwork there by saying nothing, and a session on the development tier
  puts its design there: a spawn that leaves the model out is a defect, and
  on a session that runs on the strongest tier it is also a use of that tier
  Thomas did not authorize. A spec's `Design tier` or `Implementation tier`
  row, when present, names the tier for every agent of that phase: a row
  naming the development tier fixes it, and a row naming the strongest tier
  says what the phase asks for, which each spawn still owes his
  authorization for.
- A rule, spec or skill names a model by tier (the research tier, the
  development tier, the strongest tier), never by a vendor's model name,
  because more than one harness implements this repository's specs. Each
  harness maps the tiers to its own models. On Claude Code the strongest
  tier is Fable, the development tier is Opus and the research tier is
  Haiku: every `Agent` call passes `model: "opus"`, except for an agent on
  research-tier work, whose call may pass `model: "haiku"`, and an agent
  Thomas authorized on the strongest tier, whose call passes
  `model: "fable"`. The definitions in `ai/agents/` carry Opus as their
  default because most agents do legwork.
- The tier split, its authorization requirements and any instruction to
  use only Opus apply only to sessions running Anthropic models. This
  includes an Opus restriction in a task, spec or handoff. Codex and other
  sessions running another vendor's models use the model the session
  started with for every agent. They continue when Anthropic usage limits
  are reached and do not launch Claude to satisfy an Opus restriction.
- A design is never written into a spec by transcription. The main thread
  does not hand an agent its own framing of a design as fixed requirements:
  a brief carries Thomas's words and the existing mechanisms, and the agent
  checks the framing against them and reports a conflict instead of recording
  it as a constraint.

## Reports and messages

- Before implementation, even for a fix without a spec, give Thomas a short
  account of what happens today and why. Use the same concrete example to
  show what will change, what must stay the same and how you will test both.
  Where alternatives exist, explain which constraint or trade-off favors
  the recommendation. A small fix can take one sentence. This adds no
  approval step.
- During development, report discoveries that change the diagnosis or plan,
  blockers and results that establish what now works. Leave out routine
  tool calls, agent assignments and waiting updates.
- At the end, return to the example. Say what changed for the user and what
  the checks proved. Name anything still unverified, what remains and who
  acts next. Say explicitly when nothing remains or Thomas has no action to take.
- A report to the owner opens with what is blocked, why it matters, and what you
  need from him. He reads the first ten lines and stops, so the decision goes
  there, as a table with one row per decision. What you did and what each agent
  found goes last or goes unsaid. Status that changes no decision is one line.
- A message to Thomas is written the way one person speaks to another: whole,
  plain sentences in a natural order, one idea in each, in short paragraphs.
  It has a visible structure, with a heading for each part and a list only for
  things that really are a list. It is never compressed notes, fragments, or a
  dense block that reads as typed in a hurry. An explanation is given with a
  concrete example and the configuration that goes with it: what an operator
  would write, and what then happens, before or beside the general statement. A question to
  him is asked one at a time, with a small example, the choices, and the one
  recommended. When several decisions are open, the table lists them all and
  the message asks only the first.
- A design question whose answer follows from what Thomas has already said, or
  from how the design fits together, is not put to him as a choice. The main
  session states the answer it believes is right and why, showing how the
  pieces fit, with the configuration an operator would write, so that he can
  check its understanding and correct it.
- Thomas is not an agent, and a message to him is never written in the
  vocabulary agents use among themselves. Every term in it is explained in
  plain words, and an internal label (an acceptance-criterion or choice
  number, a child spec's number, a table row, a verdict word such as
  "silent") is used only with what it stands for. A code identifier (a test
  name, a function, a type, a file, a package) is never given on its own:
  each one comes with a plain description of what it is and what it checks or
  does, so the message reads whole without opening the code. Every piece of
  information is presented clearly and completely, in sentences, and nothing
  is left for him to decode. When a message expects an
  answer, it names the file and section that hold what he is asked about,
  so he can read it himself.

## How agents work

- When the main session reaches its context handoff point while Thomas's
  order to keep working still stands, it starts the next session itself
  wherever the harness lets it, rather than stopping to wait for him. It
  first writes the handoff into the per-spec state file and lands or records
  its agents' work. Then it starts the new session with a prompt that names
  that file and his standing order, releases its claim, tells him which
  session carries the work, and stops.
- Up to three spec closures may run at once, each on a different spec in its
  own agent with its own claim. The main thread still runs every test.
- A session runs one CPU-intensive job at a time: a build, a test run, a lint,
  a QEMU guest or a lab. Its agents may read, edit and judge in parallel, but a
  second CPU-intensive run waits until the first has finished.
- When Thomas sets a goal that spans several phases or specs and says he is
  away, the main session runs every phase and every spec to its end without
  stopping at a phase boundary to report or to ask whether to continue. It
  comes back only with a decision no RFC, agreed design or rule in this file
  answers, and with the finished result.
- While Thomas is away, a fix spec's design needs no approval from him: the
  RFC text settles it, and FRR's and BIRD's source where the RFC is silent,
  with freeRtr's source as a further reference.
  The spec moves to ready and is implemented, and any choice only he can make
  waits in a table for his return.
- Unless Thomas said he is away, a spec's design is put to him and approved
  before the spec moves to ready, and the main session presents it, never a
  subagent. The design is presented whole: the choice made, the alternatives
  set aside, and every owner ruling it was checked against. A spec is never
  designed and implemented without having read the code and the records of
  his earlier rulings on the same surface.
- A change to an approved design that only writes in a choice Thomas himself
  made (an answer he gave to a question the spec put to him) is not put back
  to him for approval. The independent design judge still judges the changed
  text, and the work continues once it approves; Thomas may review it later or
  not. A change that carries anything he did not decide goes back to him as
  before.
- A spec never departs from the design documentation (the architecture pages,
  the doors, Thomas's rulings and the records that hold them) without a
  discussion with him. The main session presents the departure the way it
  presents a design: before and after examples of what a user sees, the
  alternatives, and the documentation it contradicts. Once he agrees, the
  documentation is corrected in the same work. A departure, or any design
  choice, whose answer follows from what Thomas has already ruled (an agreed
  compatibility, an RFC, a decision row, how the design fits together) is not
  put to him: the main session decides it, records the decision and its reason
  in the spec, and the documentation is corrected in the same work. Only a
  choice that nothing he ruled answers is asked.
