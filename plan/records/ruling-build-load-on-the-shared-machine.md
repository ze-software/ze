# Ruling: less compiling on the shared development machine

- **Date:** 2026-12-21
- **Owner:** Thomas Mangin
- **Context:** The Linux development server reached a load of 130 on 32 cores. Thomas asked for fewer full compilations and named `gopls` and `golangci-lint` as causes. Measured that day: one `gopls check` of one file cost 72 to 231 CPU seconds and 1.4 to 4 GB, and Claude sessions ran it about 470 times in 24 hours; the Go build cache had been emptied within the hour; its 20G budget was below what sessions write inside the 90-minute floor; a Go command typed after `./le job run` had no thread cap; and 174 commits in 24 hours touched the inputs of `le`, each able to start a build of it.

## Decision

Thomas proposed `gofmt` in place of `gopls check`, then, as voice-transcribed:

> "Okay, change the system to make it better. I trust you to find the right balance on what to do."

## What the main session chose under it

These are the main session's choices, not Thomas's words.

1. No agent runs `gopls check` as a routine step. The post-edit hook refuses a file `gofmt` cannot parse, and the main thread's scoped test reports type errors.
2. The Bash hook refuses `go clean -cache`.
3. The Go build cache budget is 40G. The 90-minute floor stands.
4. A capped Go run carries `-p` at half its thread cap, and a Go command typed after `./le job run` gets the cap too.
5. `./le` starts no build of HEAD while the newest build is less than 15 minutes old. While HEAD does not build, each new commit is still tried at once, so a repair never waits.

The race detector and the lint builds are unchanged, because reducing either would lower what a check proves and nobody measured the saving.
