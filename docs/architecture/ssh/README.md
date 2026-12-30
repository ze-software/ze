# SSH Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for SSH authentication, credential masking, and SSH subsystem lifecycles.

| Document | Summary |
|----------|---------|
| [fixit-bcrypt-hash-credential.md](fixit-bcrypt-hash-credential.md) | Keeping stored bcrypt hashes local-only and masked in read-only views |
| [Remote fleet operations](../appliance/remote-operations.md) | Short-lived 45-second `RegisterSubsystem` RPC path (`ze-config-upload`) |
| [IPC Protocol (`ze-cli` v1)](../api/ipc_protocol.md#local-render-cli-subsystem-ze-cli-v1) | Long-lived `ze-cli` session subsystem framing and bounds |

## Subsystems: Short-Lived RPC vs Long-Lived Sessions

`Server` separates short-lived RPC subsystems from long-lived interactive session subsystems:

- `RegisterSubsystem` (`ze-config-upload`) wraps each channel in a 45-second `subsystemTimeout` (`subsystemTimeoutDefault`) and passes `plugin.CallerIdentity`.
- `RegisterSessionSubsystem` (`ze-cli`) omits the 45-second timeout, passes full `SessionSubsystemContext` (`CommitOrigin` with `SupportsConfirm: true`, `Authorizer`, `LocalAddr`, `RemoteAddr`, `NetworkInstance`), tracks active sessions in `Server.models` (`modelSessions`), and cancels session contexts and unblocks channel reads immediately when `Server.Stop` seals admission before network shutdown.
<!-- source: internal/component/ssh/subsystem.go -- RegisterSubsystem, RegisterSessionSubsystem, serveSubsystem, serveSessionSubsystem, subsystemChannelOwner -->
<!-- source: internal/component/ssh/model_lifetime.go -- newModelSessions, modelSessions.seal, modelSessions.wait -->
<!-- source: internal/component/ssh/ssh.go -- Server.Start, Server.Stop -->
