---
spec: fleet-ui-3-dashboards-and-charts
topic: Fleet
feature: fleet-management
pages: docs/features/fleet-management.md, docs/guide/fleet-interface.md, docs/guide/fleet-config.md, docs/guide/command-reference.md, docs/features/cli-commands.md, docs/architecture/api/commands.md
compare: none: docs/comparison.md and website/compare/nos.md say nothing about fleet dashboards, charts or sample history
checked: website/compare/nos/observability.md, website/labs/index.html, website/quality/quality.md, website/quality/qemu-interop-release.md, website/use-cases/fleet-management/index.md, website/quality/browser-editor.md
---

## Before

The dashboards of the fleet web interface had no charts on a real hub. Only the
demo, `zem-demo`, drew them, from made-up figures.

On every hub, a total over several devices could read far too low. When devices
sent their figures every 5 minutes, and not all in the same minute,
`show fleet sample series | reduce` could report about a fifth of the real
traffic. The answer still said that it covered every device.

A long history query also held up the hub: devices that sent samples had to wait
until it finished.

## After

In the fleet manager, `zem`, the dashboards of the estate, of a group and of a
device draw charts from the history that the hub keeps. You can look at the last
hour, day or week. A time with no samples is a gap in the line, never a zero.

Each chart over several devices says how many of them it covers, and marks the
times when some did not report. The charts stay in place when a device changes
state. When the hub is busy, a chart says so and asks again. When a refresh fails,
a chart keeps its lines and says so until the next answer. A chart whose
samples could not be loaded says why and has a **Retry this card** button.

**Administration -> History** shows how much space the history uses. It says
whether the figures are of the whole hub or only of the devices that your account
can read.

When a device that is offline or diverged last reported a problem, the
**Devices** card also shows how many devices in all last reported it, so that its
figures agree with `show fleet health`. A last
reading that is more than three sample intervals old shows its age.

In every `ze` that runs as a hub:

- `show fleet sample storage` has a new field, `whole-hub`, which says whether its
  totals are of the whole hub or of the devices that your account can read.
- `show fleet sample series | reduce` adds up devices that report at different
  times. Each row says how many devices reported for the whole period, for a part
  of it, and not at all. A total can still be lower than the real traffic when a
  device did not report.
- Three new filters choose the devices: `limit declared true`,
  `limit label-absent <key>` and `limit version <version>`.
- Two queries over several devices run at once, and one for each account. Others
  wait up to 5 seconds, or are told to ask again in 10 seconds.
- Devices no longer wait for a whole history query before the hub takes their
  samples.
- Every figure a device sends has a maximum, far above what a router can reach. The
  hub refuses a report with a figure above it, so one faulty or hostile device can
  no longer make the charts and totals of the whole fleet fail.

The web pages are in `zem`. The standard `ze` downloads, the appliance and the
Docker image do not carry them. The commands are in all of them.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
