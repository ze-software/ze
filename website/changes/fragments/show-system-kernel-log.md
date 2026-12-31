---
change: show-system-kernel-log
topic: CLI
---

## Before

The kernel log had a command of its own, `show system kernel-log`, beside `show system kernel`.

## After

The kernel log is `show system kernel log`, a child of `show system kernel`. For example, `show system kernel log | limit level warning` gives the warnings and errors. `show system kernel` still answers by itself, and the log's output and filters did not change. The messages that point you to the kernel log name the new command.

The daemon reads the log. When no daemon answers, the command says so and names `ze start`.

**Who must act:** if a script runs `show system kernel-log`, change the hyphen to a space. The old form is refused.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
