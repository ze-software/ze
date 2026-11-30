---
spec: requires-selector-needs-a-selector-leaf
topic: CLI
feature: cli-commands
---

## Before

A Ze build could start with a command that required a peer but gave the operator no way to name one. The first sign of the defect was a refusal when the operator tried to run the command.

## After

Ze checks every spelling of a built-in command that requires a peer. If one lacks a peer argument, startup identifies the affected command and tells the operator to contact their Ze maintainer for a corrected build.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
