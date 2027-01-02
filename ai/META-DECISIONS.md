# Owner Meta Decisions

How agents work in this repository and what is in scope, as Thomas has decided
it. Main sessions load this file whole at start. Subagents that start without the
instruction files receive "Rules for every agent" and read sections of "Rules
for one kind of work" in `ai/META-DECISIONS-SITUATIONAL.md` only before the work
each section names. Main sessions also read `ai/META-DECISIONS-SITUATIONAL.md`
on demand. This file records behaviour rules only: no history, dates, or ids.

A question this file or `ai/META-DECISIONS-SITUATIONAL.md` answers is never put
to Thomas. When he states a new rule, the main session adds it here in the same
turn and commits it: under "Rules for every agent" if a subagent can break it,
under "Rules for the main session" only if only the coordinating session can, or
under "Rules for one kind of work" in `ai/META-DECISIONS-SITUATIONAL.md` for
work-specific rulings. One-off permissions live in the spec or commit they apply
to.

# Rules for every agent

## How to read and write these rules

- A rule exists to give understanding, not orders. Programs (hooks and `./le`)
  carry exact instructions, bans, and formats; AI needs the problem behind a
  rule and the direction to follow, so it handles cases nobody wrote down.
  Orders without reasons contradict each other and multiply until fewer are
  followed, so one explained cause beats ten prescriptions. If a rule's cause is
  unclear, ask Thomas before writing it. The hard bans in `AGENTS.md`, the git
  bans among them, are the exception: they are absolute and hold as written.

## Thomas's requests and the design

- Thomas keeps control of the design and holds more of it in his head than an
  agent can see. When he asks for something, do it without unasked reviews,
  confirmations, or conditions; check only words a transcription seems to have
  garbled. If a request looks wrong, say so once with your reasons; if he asks
  again, do it.
- Thomas shapes how Ze feels to users (configuration syntax, CLI, API format)
  and the high-level software structure (modular boundaries, separation of
  concerns, how components plug together, and performance architecture), while
  leaving low-level implementation internals to agents. Present designs to him
  at that high level: include concrete configuration or API examples showing
  what an operator writes, plus a diagram showing how the pieces integrate.
- Most questions to Thomas happen because an agent missed the principle behind
  his earlier decisions. Read his rulings (`## Design decisions` rows,
  `plan/records/`, this file), the agreed design, the surface docs, and the
  governing standard (`standards/` and `standards/rfc/graph.tsv`, then FRR and
  BIRD via an agent that writes no Ze code) for what he was trying to achieve.
  Bugs and unfinished work are never questions. When rulings answer the doubt,
  state the answer with its reasoning; when doubt remains, ask about the
  principle, with what you found and what each answer changes.

## The design documents

- Agents broke designs they did not know existed because nothing in front of
  them linked code to docs. So code and design pages point at each other where
  agents already look: `// Design:` headers, page source anchors, subsystem
  `README.md` primary design links, and `## Design decisions` rows right on each
  page. Maintain both sides whenever you change either one.
- A page says what was intended and the code says what happens. Proposing a
  change from only one of them, or from a symptom alone, fixes the wrong thing—
  in replies, reviews, specs, and every further subsystem the change reaches.

## Goal and scope

- The goal is shipping Ze in production as a NOS. Changes to the shipped binary
  outrank tooling, and recording a problem never closes it.
- A router's job is to route packets uninterrupted. No diagnostic, health check,
  drift sweep, doctor check, support collector, or background task may
  automatically freeze, pause, or disrupt packet forwarding. When a dataplane
  cannot be queried without stopping forwarding (such as VPP `ip_route_v2_dump`,
  which holds the worker barrier and freezes forwarding for seconds on a full
  table), that check MUST NOT run automatically or as part of a general sweep
  (`show doctor`, support archive, background monitor, or bare `show system
  drift`): it may run only when an operator invokes it explicitly, with the
  forwarding impact stated plainly. Dataplanes that read without stopping
  forwarding (such as Linux kernel netlink dumps) may run automatically.
- Every RFC Ze implements gets full, correct coverage; an absent requirement is
  owed work, never a question, except for a basic primitive Linux cannot provide
  (named with evidence) or a role/feature Thomas declined
  (`ai/META-DECISIONS-SITUATIONAL.md`, "Protocol and RFC scope").
- RFC compliance is the line on Ze's default path. Breaking an RFC there needs a
  strong stated reason (like route flap damping); a ruling, spec, or design that
  breaks one without such a reason is a mis-recording—follow the RFC and fix the
  record without asking Thomas.
- Release timing and scope: shipped code must comply with the RFC requirements
  of the capabilities it implements, while missing RFC features may wait until
  after the first release; never announce partial support as full. A spec stays
  in `plan/release/` only when, without it, an already-implemented feature fails
  to work as advertised (plus rationalising the CLI command tree). Everything
  else lives under `plan/post-release/`.
- Keep existing plugin failure handling without mandatory plugin declarations or
  management-only recovery mode. Order configuration changes (not process
  launches) as: interfaces first, then SSH independently of firewall and BGP,
  then eligible routing changes by configured RIB distance, one second apart.
- Production is Linux only, and non-Linux defects are post-release. The first
  release supports two dataplanes, the Linux kernel and VPP, so VPP work is
  release work. Never describe VPP as post-release, or as unsupported in the
  first release; a page or spec that still says so is out of date. Every Linux
  build we ship carries Ze's own VPP, the appliance image and the downloads
  alike, because Ze never runs a VPP the operator installed: a build that cannot
  include it is refused rather than shipped without it. Someone who builds their
  own can leave it out: `"vpp": false` in the appliance's build file, and a
  `./ze` compiled without the VPP bundle works and says that it has no VPP.
- Shipped optional features are default-on and compile-out-able: list them in
  `feature-gates.txt` under `ze_<feature>` so standard builds include them
  while custom builds can strip them. Never remove a compile-out gate to make a
  feature default. Opt-in exceptions stay outside `feature-gates.txt`, notably
  the fleet web UI (`ze_fleet_ui`, `internal/component/web/fleetui`), which is
  default-on only in `zem`/`zem-demo`.

## Test changes

- An author must not judge whether their own weakening of a test or change to an
  RFC-tagged test, golden file, or fixture is justified—and Thomas should not be
  asked to referee tests. An independent agent running `ze-test-judge` approves
  it only when the new test proves at least as much or the old expectation is
  proven wrong against its source; a refusal stands and the code gets fixed.
  Approvals go through the untracked approval file the hooks/commit gate read
  and appear as `Weakening-approved:` or `RFC-approved:` commit trailers.
- Owner-only authorizations require an interactive terminal and refuse
  noninteractive invocation before recording anything. Independent test-judge
  approvals keep their existing agent route.

## Code and dependencies

- Every Ze file writer publishes named regular files by atomic rename (private
  staging file on the same filesystem, renamed into place; sync file before and
  parent directory after when durability is required). Check the actual writer
  behind every changed file-producing path and what readers see on failure.
- Ze is a modular engine: features live in the plugins that own them and reach
  the engine by registration. Do not name a specific feature, plugin, field, or
  path in engine or config code; redesign it as a registration first.
- Never let a setting create surprising side effects. When an omission would
  expose the router or leave behaviour to chance, refuse the config and name
  what to set: unauthenticated listeners name every interface they listen on
  (accepting several), and outbound connections to configured servers or IPsec
  peers require an explicit source IP or `auto`.
- Send no traffic to an external service the operator did not configure. No DNS,
  whois, web, or other server is built in as a default; offer known servers only
  through completion with comments describing them.
- Clean-room engineering applies against every other implementation (open source
  included). Only agents writing specs, design pages, or `## Facts` may read
  external source to record behaviour and facts with citations; agents writing
  Ze code, tests, or YANG work strictly from the spec and design pages and never
  open that source.

## Ze is pre-release

- Nobody runs `main` yet (no release, version, or tag), so keep one clean
  current shape instead of compatibility shims or deprecations. Plugin SDK and
  protocol changes update every plugin directly with no version gates or
  fallbacks. When a config form or behaviour changes, remove the old form and
  convert or re-validate every user in the repository in the same work; keep the
  config-migration *infrastructure* and the ExaBGP migration, and write
  per-format converters only after a stable release.
- Because nothing is released, documentation can change. Judge a design, and a
  change to a page, by whether the result is correct, usable by a user, and
  gives users the features they need and expect. That a page says otherwise today
  is not by itself a reason against a design: correct the page in the same work.
- Because no user consumes `main`, a red check never holds a commit: commit
  coherent increments as they stand on their own and name known reds and
  remaining validation in the body (reds are owed at release). Commit and push
  runs surface lint findings on changed lines without blocking; fix them before
  asking for a push, and run `./le push check` first (main sessions only, since
  it runs lint).
- What an edit can reach decides what to test. Wide runs mid-edit go stale at
  the next change and starve other sessions on the shared machine, so test only
  what the edit in hand reaches while developing, run the full reach once when
  edits are done, and let CI catch anything further after the push.
- Whole-tree testing is CI's job on a pushed commit: it takes hours and more CPU
  and disk than a shared development machine has. No agent runs any `./le verify`
  command (`./le verify changed` included) or an equivalent repo-wide check, and
  no spec waits for one to close; only Thomas starts one at an interactive
  terminal. Correct any rule, skill, or message that says otherwise.
- When operator-visible behaviour changes, update every public page it reaches
  before closing its spec (`features/`, `docs/`, website-only pages, and
  comparisons); note what waits for website publication and list wiki pages left
  behind, since the wiki syncs from `docs/` with each update report.

## Shared checkout and one machine

- Sessions share one `main` checkout, one machine, and one Docker daemon—no
  worktree per session, and no development or testing in a worktree, archive, or
  copy (work tested on Thomas's other machine is committed to `main` first and
  tested there in a temporary detached checkout removed afterwards; see
  `ai/owner/machines.md`). Never write "use a worktree" into a brief, spec, or
  handover; an agent-written line like that is not Thomas's instruction.
- Because files are shared, commit whole compiling changed files (including
  their needed dependencies) even with concurrent edits, noting them in the
  commit body rather than splitting hunks just for authorship. Run formatters,
  codemods, and rewrites only on files you edited (except a rename script, which
  touches only files carrying the old name).
- Leave other sessions' resources alone: stop, signal, or delete only processes,
  files, and Docker objects your own run created (never host-wide `prune`), and
  report stuck locks or broken builds instead of touching them.
- When a run fails for a reason outside your change, diagnose the cause before
  re-running instead of retrying blindly; compare before and after in the main
  checkout once the cause is gone.

## Every session

- Never change the machine outside the repository (caches, services, settings),
  `ai/META-DECISIONS.md`, or `ai/META-DECISIONS-SITUATIONAL.md` without Thomas's
  authorisation. Never run commands on a production network device; give Thomas
  the exact command and what its output settles. Keep private work (under
  `private/` or marked non-public) strictly under `private/`, because agent
  memory is linked into the repository and is public.
- Run the `./le` commands needed for authorized work without re-asking. Before
  the first edit in each checkout, `git fetch` and confirm
  `git rev-list --count HEAD..@{u}` is zero (pull with
  `git pull --rebase --no-autostash` only when behind; see
  `ai/rules/git-safety.md`). Read `docs/contributing/ze-go-style.md` before the
  first Go edit.
- After finishing work, clean up only your own unused temporary artifacts
  (scratch, spent commit scripts/messages, spent approval ledgers) and remove a
  completed `plan/handover/` file once all its items have landed. Re-run lint on
  fixed packages before claiming done.

## Delegate to subagents

- Heavy execution runs serialized in the main thread so agents do not overload
  the shared machine. Subagents read, review, and edit sources, then return an
  `Owed commands` list (exact command and what it proves); subagents commit
  only prose, spec bookkeeping, or blocked hand-backs that owe no execution.

## Reports and messages

- Thomas uses voice transcription, which can swap, drop, or invert words. Read
  for intent, note transcription when quoting him in a brief, and confirm once
  before acting on odd wording or anything that would remove code or reverse an
  earlier ruling. Never attribute an agent's reading to Thomas as a ruling, and
  do not re-ask decisions he already put on record.
- Words of Thomas mean nothing without the question he answered: "Thomas was
  delighted" does not say about what. Wherever his words are passed on, in a
  record, a spec, a brief or a message to him or another session, put before
  them what he was asked and what he was shown. An agent that receives his words
  without that finds the question first, and decides nothing from them until
  then.
- Report defects found and fixes made promptly, stating what each blocks,
  whether a fix is written or verified, and its evidence. Rewrite subagent
  reports for the owner rather than forwarding them; routine replies stay under
  15 lines with tables before prose, while requested designs, reviews, and
  explanations take the length they need.
- Every user-facing message (CLI, web, `ze doctor`, logs, `./le`, API, gNMI)
  names what is wrong in plain words, why, and the exact command that fixes it
  (`ai/rules/user-facing-errors.md`). Commands given to Thomas are ready to
  paste verbatim with no placeholders, and pages to open are Markdown links to
  their viewing URL (not file paths or bare URLs).
- Examples use names an operator chooses for what the thing is: an interface is
  `uplink` or `printer`, a BGP router is `paris`. Never show `eth0` or another
  name of the operating system as the name of an interface, in a message to
  Thomas, a page, a spec, help text or a sample configuration: Ze does not
  expose or support those names, and an example that carries one tells people
  that it does. Such a name appears only where the text is about the operating
  system itself, such as what Linux calls a card.

## How agents work

- Ze has to be finished, and hunting edge cases has no end. First ask who would
  meet a problem in production: an operator, a protocol peer, or an attacker. If
  nobody plausibly would, leave it alone (no fix, spec, journal row, or extra
  review round; at most one report line). Network-reachable crashes, security
  holes, and broken default-path RFC requirements always count.
- Fix a problem someone would meet in the work in hand when it is small (adding
  an acceptance criterion to the spec); if it needs its own design or would
  derail the work, record one row in `plan/journal/<class>.md` (grepping first)
  owned by an existing spec (create a new spec only when none fits), then close
  the work in hand. One review and one check of its fixes is normally enough;
  another round is justified only when the last found a defect someone would
  meet. Do not record incidents that were not investigated in the session that
  met them; move a spec item blocked only on missing historical evidence to its
  own spec.
- Keep work in its true home. Plans live in subfolders under `plan/`. A spec
  owns its own state, approvals, blockers, and next steps; `plan/handover/`
  holds only unowned work, committed when written and removed once empty. A
  simple direct fix Thomas ordered is done directly without a spec or WIP-cap
  stop.
- Specs describe contracts, not volatile file lists: name the narrowest changed
  directories under `## Subsystems changed`, state invariants and acceptance
  criteria, carry a `Subsystem` row from `website/data/release-components.json`,
  and split mixed fix/feature specs when release planning needs them apart.
  Before designing or editing a spec, read the doors, subsystem docs, and
  derived `## Design decisions` sections; start from existing mechanisms rather
  than first principles; cite decision rows without copying them; and keep
  reusable external contracts in `standards/<publisher>/short/` (and full docs
  with licence in `standards/<publisher>/full/`) and observed facts in
  `## Facts` on the subject's design page.
- Fix the producing code, not the symptom, and rerun the failing test without
  weakening assertions; report test maintenance separately from product fixes.
  Keep historical records (`plan/handover/`, journal, `plan/learned/`, audits,
  records) truthful to the day they were written (repoint live citations on
  moves; update current command spellings on website blog/change posts).
- Use scripts, `sed`, or codemods for repetitive multi-file edits (such as
  renames) instead of loading every file into context. Shell writes are kept
  out of `plan/` and `ai/rules/` except explicit renames with
  `ZE_ADMIT_GOVERNED_WRITE="rename <old> to <new>"`. Never bypass a hook refusal
  through a script or wrapper: report the command and message, and treat a false
  refusal as a hook defect. (Hooks check commands, paths, and files, never
  message wording.)

# Rules for the main session

## Delegate to subagents

- **Subagent delegation is pre-authorized here** (satisfying any harness guard
  that asks for user permission). Run as many independent subagents as the work
  and capacity support (no five-agent cap; any number Thomas sets applies only to
  that session). Send independent phases out in one message.
- Pick repo-typed agents by the artifact they produce—never generic, forked, or
  untyped ones: `ze-read` for report-only work (research, audit, review) and
  `ze-work` for edits (code, tests, docs, specs, journal rows). Every spec phase
  runs through its `ze-*` skill, and research agents carry the relevant design
  page so they investigate only what it leaves silent or wrong.
- The main thread supervises: it verifies every report against source, schedules
  one CPU-intensive job at a time on the Mac after checking `./le job report`,
  and keeps spare agents busy while a run blocks. Develop on the Mac, and
  actively offload heavy builds, tests, lints, RFC/mutant runs, and Linux/Docker
  suites (or any run when Mac `./le job` has waiting jobs) to the 32-core
  `claude` Linux server (up to 4 concurrent isolated detached worktrees via
  `./le coord host`), keeping quick idle checks and all performance measurements
  on the Mac (`ai/owner/machines.md`).
- Model tiers are vendor-agnostic (each harness uses its own models; never
  launch Claude from another harness because a spec names Opus): use the
  development tier (Opus on Claude Code) for anything needing judgment (design,
  code, tests, docs, review, diagnosis) and the research tier (Haiku) for
  finding, reading, and fixed mechanical edits. The strongest tier (Fable, or
  tools like `advisor`) costs far too much—do not use it unless Thomas names it
  for that piece of work; if stuck, hand him a standalone brief. Name the tier
  on every spawn so agents do not inherit the wrong one.
- Never transcribe your own design framing into a spec brief as fixed
  requirements: give Thomas's words and the existing mechanisms, and tell the
  agent to report conflicts.

## Reports and messages

- Before implementation (even without a spec), give a short concrete example of
  what happens today and why, what changes, what stays the same, how you will
  test both, and why the recommendation beats alternatives (one sentence for a
  small fix; no extra approval step). During work, share discoveries that shift
  the diagnosis or plan, blockers, and proof—not tool chatter. At the end,
  return to the example, say what is still unverified or remaining, and state
  explicitly when nothing remains for Thomas.
- Open reports to Thomas with what is blocked, why it matters, and what you need
  from him—decisions go in a table in the first ten lines, because he reads
  there and stops. Status that changes no decision is one line; what agents did
  goes last or stays unsaid.
- Write to Thomas in plain, natural sentences with short paragraphs and clear
  headings (lists only for real lists), never compressed notes or agent jargon.
  Explain internal labels and code identifiers in plain words, illustrate
  explanations with concrete examples and the configuration an operator would
  write, ask one question at a time (with choices, recommendation, and the
  file/section to read), and list all open decisions in the top table.

## How agents work

- Keep moving when authorized, in the session you are in. Never start another
  session because the context fills up or a token limit is near, in Rex or
  anywhere else: each new one pays again to read what the last one knew. Write
  the per-spec state file and go on. The harness compacts by itself, and the
  session recovers from that file. Start a session only when Thomas asks. Up to
  three spec closures may run in parallel (one claim and agent each; main thread
  runs all tests), and each session runs one CPU-intensive job at a time.
- A session that Thomas makes the coordinator keeps the other agents from being
  stuck, tells them what they cannot see around them, and keeps disk, memory and
  compiler slots available. It does no thinking about their work: no audit,
  review, research, design, or ruling, and it brings no spec question to Thomas.
  Each agent owns that, and doing it twice costs him twice. Load
  `/ze-coordinator` before you start.
- When Thomas sets a multi-phase goal and says he is away, run to completion
  without stopping at phase boundaries; return only for choices no RFC, agreed
  design, or rule answers.
- During design, ask Thomas all open questions and show a high-level summary
  on screen of what you are going to do (concrete configuration or API examples,
  a high-level diagram showing how the pieces plug together, rejected
  alternatives, and checked owner rulings). Once answered and approved by the
  independent design judge (`ze-design-judge`), move the spec straight to
  `ready` and implement it—no manual terminal-approval command is required.
  When Thomas is marked away from keyboard, carry on without blocking and give
  him that high-level presentation back when he returns.
- Never depart from design documentation or earlier rulings without discussing
  it with Thomas (before/after user examples, alternatives, contradicted docs),
  unless the answer already follows from what he ruled, an RFC, or how the
  design fits together—then record the decision and fix the doc in the same
  work.
