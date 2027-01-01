# Ruling: a commit that fails leaves everything as it was

- **Date:** 2027-01-01
- **Owner:** Thomas Mangin
- **Context:** A commit or reload starts a plugin that was not running before the running plugins check the new configuration. A plugin that applies whole sections, such as the firewall, programs the kernel at that start. When a running plugin then refuses the commit, rules of the refused configuration have filtered traffic, and some can stay. The main session read this in the code; no run has shown it yet. It proposed that such a plugin start on the running configuration and get the new one only through the check and apply steps, as the interfaces and policy routing do.

## Decision

Asked whether to write the spec for that proposal, he answered (typed):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

Told that the spec would carry it, he added (typed):

> "That should be a design decision, not only a spc decision."

## What this requires

This section is the main session's reading, not his words.

1. After a commit or a reload that fails, the kernel, VPP and every plugin hold what they held before it.
2. Nothing that a commit starts or changes reaches the kernel, VPP or the network before every check of the whole commit has passed.
3. A check changes nothing, so it can run more than once. Where one pass cannot see everything, another pass is added, and the apply does not start early.
4. A failure after the checks, during the apply, is undone to the same state.

## What he did not decide

Whether the plugins that are safe today to check once are safe to check twice, and the order in which newly started plugins apply, are for the spec to establish.
