# TACACS+ AAA

## Meta

| Field | Value |
|-------|-------|
| Name | TACACS+ AAA |
| Page | docs/guide/tacacs.md |
| Kind | protocol |
| Subsystem | mgmt-security |
| Scope | partial |
| Scope gaps | PAP is the only authentication type |
| Level | experimental |
| Components | internal/component/tacacs |
| Real-path tests | test/plugin/tacacs-auth.ci, test/plugin/tacacs-acct.ci, test/plugin/tacacs-author.ci, test/plugin/tacacs-fallback.ci, test/plugin/tacacs-local-only.ci, test/plugin/tacacs-readonly.ci, test/plugin/tacacs-refusal-invalid-text.ci, test/plugin/tacacs-server-down.ci, test/plugin/tacacs-show.ci, test/plugin/tacacs-singleconnect.ci |
| RFCs | rfc8907 |
| Docs | docs/guide/tacacs.md |
| Doc review | 2026-12-27: Checked invalid-text refusal and unapplicable-grant handling in tacacs/reply.go, tacacs/client.go, tacacs/server_down.go, tacacs/authenticator.go, and tacacs/authorizer.go against docs/architecture/aaa-tacacs.md and docs/guide/tacacs.md. |
| Defect review | 2026-10-07: audit found no open immediate spec against internal/component/tacacs; journal rows naming a Component, not each re-verified here: helper-bypassed-by-an-open-coded-copy.md:28, reference-checked-claim-unchecked.md:42, silent-fall-through.md:23 |
| Extra criteria | supported: interop against tac_plus = test/interop-tacacs; supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

RFC 8907 TACACS+ client for SSH and web login, and `auth-mode user` login on gNMI and the looking glass: PAP authentication, ordered server failover with per-server timeout, a server that does not answer marked down, skipped and checked at once, then every 30 seconds until it answers (`show aaa servers`) <!-- source: internal/component/tacacs/server_down.go -- TacacsClient.noteExchange, TacacsClient.checkServer -->, MD5 pseudo-pad body obfuscation (which is not encryption), priv-lvl-to-profile mapping, optional command accounting (START/STOP records for entered commands, including denied and unknown commands), and explicit-reject vs unreachable distinction so wrong-password TACACS+ replies do NOT silently fall through to local bcrypt. Runs as a pluggable `aaa.Authenticator` so local bcrypt remains the fallback when every TACACS+ server is unreachable (default). Configurable `strict-fallback` mode denies authorization when TACACS+ infrastructure is unavailable instead of falling back to local RBAC. Each `tacacs-profile` also accepts an optional `login-service` leafref to restrict remote TACACS+ sessions by registered login door locally with no change to TACACS+ wire packets. <!-- source: internal/component/tacacs/client.go -- TacacsClient, server failover --> <!-- source: internal/component/tacacs/authenticator.go -- tacacsAuthenticator, handlePass --> <!-- source: internal/component/tacacs/config.go -- ExtractedConfig.PrivLvlLoginSet -->
