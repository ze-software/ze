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
| Doc review | 2026-11-28: OpenTranscriptFile selects the session host's data directory. TranscriptWriter.Record redacts credentials and private keys and writes directly to the file. A write error does not fail the command. |
| Defect review | 2026-10-07: plan/journal/refactor-removes-feature.md row 2026-10-07 is open: a `ze cli -c` command the client serves itself (cmd.ServeLocal, internal/component/cli/client/main.go) writes no transcript; the level stays experimental until it is fixed |
| Extra criteria | supported: a functional test asserting transcript file content and credential redaction = test/ui/cli-transcript-redacts-credential.ci |

## Description

Transcript recording of `ze cli` and `ze config edit` sessions to `$XDG_DATA_HOME/ze/transcripts/`, written by the process that runs the session's model: the daemon for a session on a stored configuration, the client for `ze cli -c`. Preserves command input and output for post-disconnect recovery, with credential tokens in commands and PEM private keys in output redacted. Enabled via `environment { cli { transcript enabled } }` config or `ze.cli.transcript` env var. A transcript write error does not fail the command. <!-- source: internal/component/cli/transcript.go -- TranscriptWriter -->
