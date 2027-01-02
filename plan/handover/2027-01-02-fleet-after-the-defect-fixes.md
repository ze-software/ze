# Handover: fleet work after the defect fixes (2027-01-02)

**Spec:** `plan/post-release/features/spec-fleet-2-config-templates.md` (`in-progress`).
**Branch:** `main`
**Goal:** finish the open fleet specs, and show Thomas the fleet pages with a real router.

## Owner answers (2027-01-02)

Thomas answered **"yes to all"** to every question below on 2027-01-02:

| Question | Recommendation | Answer (2027-01-02) & Status |
|----------|----------------|------------------------------|
| May the next session continue `spec-fleet-2`? | Yes | **Yes** — claimed; Packages 3 & 12 committed (`efb54887e7`), Packages 16 & 17 committed (`a20dfa19c3`, `184621b9ab`) |
| Should a device also refuse a hub that WRITES the local administrator's login? It already refuses a removal | Yes: a bad value, such as a password that is no hash, leaves the device with no local administrator, as a removal did | **Yes** — Item 1 landed (`402fc77cb7`) |
| Shall the agent set up a second Ze on the Mac as the test router `edge-lon`? | Yes | **Yes** — Item 2 running locally (`./zem` + `edge-lon`, connected and current) |
| Publish the website? It waited for `commit monitored`, which is committed (`ad4957671d`) | His choice | **Yes** — `main` verified complete; Win 5 owns `../gh-pages` rebuild/publication |

## Done

- Handover Item 1 (refuse hub writes to `meta/auth/local/`): committed `402fc77cb7`.
- `spec-fleet-2-config-templates` Packages 3 & 12: committed `efb54887e7`.
- `spec-fleet-2-config-templates` Packages 16 & 17: committed `a20dfa19c3` (follow-up lint fix `184621b9ab`).
- Handover Item 2 (`./zem` + local `edge-lon`): both daemons running locally (`https://127.0.0.1:7443/fleet/`); `./zem show fleet devices` verified `edge-lon` `connected: true` and `current` at `2c025275d4ff11eb`.
- `spec-fleet-9`, `spec-fleet-ui-2`, `spec-fleet-ui-3` and `spec-fleet-ui-9` are closed.
- Six fresh reviews of that work found 31 defects. They are fixed, apart from item 3
  below and one that proved to be no defect. Commits: `0ccb849308`, `049a564dd5`,
  `73d0f54190`, `d5a56a4b54`, all on GitHub.
- The CI run that contains them (`510a1fe778`, run 53222437974) is red, with no
  failing fleet, managed or hub test in it. Its failures belong to other work.

## In progress

`plan/post-release/features/spec-fleet-2-config-templates.md` is claimed (`in-progress`)
for Package 4 onward. Local `./zem` and `edge-lon` daemons remain running for inspection.

## Remaining, owned by specs

Each spec holds its own state. Order:

1. `spec-fleet-2-config-templates`: in progress, about half of its groundwork is built.
2. `spec-fleet-5-staged-rollout`: ready. Most of it waits for fleet-2. Its packages 2 and 6 do not.
3. `spec-fleet-ui-6-config-rollout-audit-admin`: in progress. Its table marks what landed.
4. `spec-fleet-ui-4-device-tabs-and-console`: ready, and every spec it depends on is closed.
5. `spec-fleet-0-umbrella` and `spec-fleet-ui-0-umbrella`: close last.

The cap of 12 specs in progress is full. fleet-2 and fleet-ui-6 already count in it.

## Remaining, owned by no spec

### 1. The local login of a device (Done in `402fc77cb7`)

- Landed in `402fc77cb7` (`data_rpc_relayed.go`, `data_rpc.go`, `data_rpc_relayed_test.go`, `docs/architecture/fleet-config.md`, `docs/guide/fleet-config.md`).

### 2. The fleet pages with a real router (Running locally)

Thomas asked how to see the interface "now with a real router". He was told to run
`./zem` in the checkout and open [the fleet pages](https://127.0.0.1:7443/fleet/),
and was offered a local test router. Nothing was started.

- `./zem` is the real manager, with its store in `tmp/zem`. `./zem-demo` is the sample
  estate. Neither binary is built now, so the first start builds it.
- The starter configuration declares `edge-lon` and `edge-par`, with random secrets in
  the hub's configuration. Its fleet listener is `127.0.0.1` port 7791, so only a
  router on the same Mac can reach it. Another machine needs that `ip` changed.
- Steps to join: `docs/guide/fleet-config.md`, sections 1 to 4. The local router needs
  its own `ZE_CONFIG_DIR` and its own ports.
- Not verified: that the stored `tmp/zem` configuration (6 December) loads with
  today's code, and that a second Ze runs on macOS as a managed router.
- A router that joins takes its WHOLE configuration from the hub. Never use one that
  carries traffic, and never run a command on a production device: give Thomas the
  command.

### 3. The cost of the task list

`show fleet task` copies every task for an account that may see the whole fleet. The
answer is right, and only its cost grows. The fix is a redesign of the task store.
Leave it unless an operator would meet it.

### 4. Old fleet handovers

`47-fleet-6-and-7-after-managed-fixes.md` and
`63-fleet-release-specs-and-listener-certificate.md` say that no work remains.
In `2026-12-27-fleet-designs-and-divergence-permission.md`, the one open item (the
guide says that `show doctor` covers the whole hub) is in `docs/guide/fleet-config.md`.
Check first that the specs of the command tunnel hold the decisions of its table.
Then remove the three with `./le commit create ... remove <path> handover-retired "<reason>"`.

## Traps of this work

- Never use the `advisor` tool unless Thomas names it, and say so in every brief.
- Generate web templates only with
  `go run ./vendor/github.com/a-h/templ/cmd/templ generate -path internal`. Another
  path rewrites files of other sessions.
- The whole `internal/component/cli` test package takes more than 20 minutes in one
  run. Split it, or use the Linux server.
- `TestGatingStopLetsRunnerReapChildProcessGroup` fails on macOS only, for want of `setsid`.

## Then

The tests of the eight uncommitted files passed on 2027-01-02. If a file changed since,
run them again before the commit:

```
./le test unit pkg path ./internal/component/config/cli/ path ./internal/component/cli/ run 'TestDumpTemplateSource|TestInspectRouteTemplateSource|TestDiffTemplateSecretLine|TestRunningTemplateSource|TestShowConfigRunning|TestValidateNamesTheRefusedTemplate|TestTemplateCheckEntryPoints'
```
