# CLI Session Transcript

## Meta

| Field | Value |
|-------|-------|
| Name | CLI Session Transcript |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/cli/transcript.go |
| Real-path tests | test/ui/cli-transcript-redacts-credential.ci |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-12-31: Every caller of `SetTranscript` and `openOneShotTranscript` was read: the local sessions over the `ze-cli` subsystem have none, and the transcript paragraph of the configuration guide still says the daemon records them. |
| Defect review | 2026-10-07: plan/journal/refactor-removes-feature.md row 2026-10-07 is open: a `ze cli -c` command the client serves itself (cmd.ServeLocal, internal/component/cli/client/main.go) writes no transcript; the level stays experimental until it is fixed |
| Extra criteria | supported: a functional test asserting transcript file content and credential redaction = test/ui/cli-transcript-redacts-credential.ci |

## Description

Transcript recording to `$XDG_DATA_HOME/ze/transcripts/`: the daemon writes it for a terminal session over `ze ssh` or plain SSH, and the client for `ze cli -c` and for `ze config edit` on a loose file. An interactive `ze cli`, and `ze config edit` on a stored configuration, run their model in the client and record no transcript. Preserves command input and output for post-disconnect recovery, with credential tokens in commands and PEM private keys in output redacted. Enabled via `environment { cli { transcript enabled } }` config or `ze.cli.transcript` env var. A transcript write error does not fail the command. <!-- source: internal/component/cli/transcript.go -- TranscriptWriter -->
