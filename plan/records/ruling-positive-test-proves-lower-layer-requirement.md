# Ruling: a positive test proves a requirement the kernel or a library meets

- **Date:** 2026-12-21
- **Owner:** Thomas Mangin
- **Context:** 233 mandatory RFC requirements that Linux, Go's standard library or a vendored library meets for Ze were published as an OS testing gap. A row counted only when a recorded break of Ze's own code turned its test red. For most of these rows no line of Ze's decides the behavior, so no test could close them.

## The question

He was asked whether, for requirements met by Linux or a library, a Go test covering both the correct and the opposite case is enough proof, and whether that replaces the earlier rule that a requirement the kernel meets from the packet alone is published "never as proven".

## Decision

His words, as transcribed. First, on the proposal to break the kernel or the library instead of Ze:

> "if we can write a test in Go checking the behaviour, we can be sure that Ze does what the RFC says"

Then, on the question above:

> "Yes, if we can prove the positive on the kernel or go, we will accept that we can not check the negative and mark it as valid"

## What the main session read from them

These points are readings, not his words.

- A positive test that observes the behavior is enough, and the row then counts as done in every published figure.
- No recorded break is asked for, of Ze, of the library or of the kernel.
- The negative test is still written where it can be checked. Its absence does not hold the row back.
- "Go" covers Go's standard library and the Go libraries Ze ships, because the rows treat them the same way.
- Requirements Ze's own code performs keep the recorded break and both polarities.
- A test that expects silence also shows that the path was alive, because an interface that is down would otherwise pass it. That is part of proving the positive.
