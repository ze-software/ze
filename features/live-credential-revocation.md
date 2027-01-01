# Live Credential Revocation

## Meta

| Field | Value |
|-------|-------|
| Name | Live Credential Revocation |
| Kind | daemon |
| Subsystem | mgmt-security |
| Scope | complete |
| Level | experimental |
| Components | internal/component/aaa, internal/component/web/auth.go |
| Real-path tests | test/ui/api-user-removed-by-reload.ci, test/ui/web-user-removed-by-reload.ci, cmd/ze/hub/ssh_pubkey_live_test.go::TestInfraSetupSSHPublicKeyFollowsRunningConfig, cmd/ze/hub/main_reload_aaa_test.go::TestDoReloadRebuildsAAABundleFromReloadedConfig |
| Docs | docs/guide/authentication.md, docs/guide/config-reload.md |
| Doc review | 2026-12-31: `GrantedByLocalBackend`, the session store and the revocation text of the two guides were compared. This page now names the looking glass and gNMI, and says which open streams end with the account. |
| Defect review | 2026-10-07: no journal row or immediate spec names internal/component/aaa or web/auth.go |
| Extra criteria | supported: SSH password revocation at reload = test/ui/ssh-user-removed-by-reload.ci |

## Description

After a reload removes a local account, its web and looking-glass password and cookie, SSH password and public key, REST/gRPC username-and-password bearer credentials, and gNMI username and password stop authenticating. The revoker is identified rather than assumed. An authentication result names the backend that produced it, and only a result the local backend granted is revoked by the local list; an empty source is not local, because reading silence as local would attach the local list's revocation to a session some other backend granted. A session a RADIUS or TACACS+ backend granted is therefore not revoked by an edit to the local users. Open gNMI `STREAM` subscriptions and looking-glass event streams of that account end too, while an open SSH session or general web event stream survives by design, except a fleet event stream, which ends when its login is removed. <!-- source: internal/component/aaa/types.go -- AuthResult.Source, GrantedByLocalBackend --> <!-- source: internal/component/web/auth.go -- cookie re-check against the running user list --> <!-- source: internal/component/gnmi/auth.go -- Server.streamCallerAllowed --> <!-- source: internal/component/web/fleetui/handler_events.go -- streamGuard.loginValid -->
