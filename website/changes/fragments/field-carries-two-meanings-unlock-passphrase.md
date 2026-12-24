---
journal: field-carries-two-meanings 2026-12-24
topic: Appliance
found-by: review
---

## Before

`./bin/ze-host appliance unlock` was meant to hold the passphrase of encrypted appliances, so that an operator types it once. It handed out a value derived from the passphrase instead. While it ran, no encrypted appliance opened with the right passphrase, and `./bin/ze-host appliance export` sealed its archive with a value nobody can type. `passwd`, `replace-cert` and `key generate` could seal a password, a certificate key or a signing key in the same way. `unlock --stop` removed the socket, and the process kept its secret until it expired.

A command that found no passphrase said so without naming a way to give one.

## After

`unlock` hands over the passphrase itself, so encrypted appliances open and an exported archive opens with the passphrase the operator typed. When `unlock` runs and gives no usable answer, the command stops and uses no other source. `unlock --stop`, or a second `unlock`, ends the first one, which erases the passphrase.

`passwd`, `replace-cert` and `key generate` check the passphrase against the appliance before they write. `export` does the same when the passphrase comes from `unlock`, so a separate passphrase for an archive needs `unlock` stopped. The refusals for a missing and for a wrong passphrase name the command to run and the variable to set.

An archive exported while an older `unlock` ran does not open with the typed passphrase. Export it again. A secret that `passwd`, `replace-cert` or `key generate` wrote in that time has to be set again.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
