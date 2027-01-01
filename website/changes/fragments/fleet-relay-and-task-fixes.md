---
change: fleet-relay-and-task-fixes
topic: Fleet
found-by: review
---

## Before

A hub could stop because of one monitored device: a device that sent many lines and then disconnected, or an API client that stopped reading, could crash the process. A hostile device could fill the memory of the hub with empty rows, and a command on a label held every answer until the last device ended.

Canceling a fleet task stopped the work on devices the account could not see, and the task then never ended. The command line of a task, and the reasons a device gave, were shown to accounts with no right to run commands on that device. A command on a label could not be seen or canceled while it ran. A configuration push ended a running diagnostic as replaced. An answer that was cut off was recorded as a success.

## After

The hub stays up, and limits what one device and one command can make it hold. A cancel stops the devices you may see, and the others finish. `show fleet task` says that a command line, an answer or a reason is withheld when your account may not run read commands on the device. A command on a label is a fleet task from its start, so `show fleet task` lists it and `request fleet task id <id> cancel` stops it. The hub refuses it when 24 operator tasks are already active. A configuration push leaves diagnostics alone. A retried push delivers the configuration the hub holds now. An answer that was cut off is shown and recorded as an error.

## Corrects

none

## Exposure

Only a hub that manages other devices was exposed. The crash needed a managed device or an account allowed to run a monitor on one. The memory problems needed a managed device, or an account with the right to run read commands on a large group.

## Upstream

none

## Asked by

none
