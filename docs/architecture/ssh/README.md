# SSH Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for SSH authentication, credential masking, and SSH subsystem lifecycles.

| Document | Summary |
|----------|---------|
| [fixit-bcrypt-hash-credential.md](fixit-bcrypt-hash-credential.md) | Keeping stored bcrypt hashes local-only and masked in read-only views |
| [Remote fleet operations](../appliance/remote-operations.md) | Short-lived 45-second `RegisterSubsystem` RPC path (`ze-config-upload`) |
| [IPC Protocol (`ze-cli` v1)](../api/ipc_protocol.md#local-render-cli-subsystem-ze-cli-v1) | Long-lived `ze-cli` session subsystem framing and bounds |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| An SSH receiver that does not know a global request answers it with a failure, and it answers global requests in the order they came. | standards/rfc/full/rfc4254.txt Section 4 | verified: read "If the recipient does not recognize or support the request, it simply responds with SSH_MSG_REQUEST_FAILURE" and "replies to SSH_MSG_GLOBAL_REQUESTS MUST be sent in the same order as the corresponding request messages" | 2027-01-01 |
| The name of an SSH global request follows the DNS extensibility naming convention of the SSH architecture document. | standards/rfc/full/rfc4254.txt Section 4 | verified: read "The value of 'request name' follows the DNS extensibility naming convention outlined in [SSH-ARCH]" | 2027-01-01 |

## Heartbeat requests of `commit monitored`

Two SSH global requests serve `commit monitored`, on the connection that carries the session.
`internal/component/cli/sshclient` holds the one definition of both, and the SSH
server component imports that package.

| Request | Sent by | Payload | Reply |
|---------|---------|---------|-------|
| `ze-client@ze-software.com` | The client, once after the login and before it opens the session | The operator's interval and loss limit, each with an octet that says whether it is set | A success. A router that does not know the request answers a failure, and the client goes on |
| `ze-heartbeat@ze-software.com` | The router, once in each interval | The interval and the loss limit in force, and the number of the apply under test | A success with that number, and whether the new login for it has worked |

- **Who announces.** `OpenCLISubsystem` (`ze cli` and `ze config edit`) and
  `RunInteractiveWithAI` (`ze ssh`). A one-shot command announces nothing.
- **Bounds.** Each payload has a fixed length, and each value is from 1 to 60. The
  decoders refuse everything else. An announcement with a value out of range
  answers a `HeartbeatRangeError`, so the router can tell it from a client that
  announced nothing.
- **Order.** One goroutine of the client answers every global request of the
  connection, because the replies must keep the order of the requests. It gives
  every other name a failure, as the SSH library does.
- **Apply number.** It is never 0, and it is new for each apply. The client logs in
  again when it reads a new one.

What the client does with a heartbeat is in [CLI Architecture](../cli/README.md#heartbeat-of-commit-monitored).
<!-- source: internal/component/cli/sshclient/heartbeat_wire.go -- ClientRequestName, HeartbeatRequestName, ParseOperatorHeartbeat, ParseHeartbeatMessage, ParseHeartbeatAnswer -->
<!-- source: internal/component/cli/sshclient/heartbeat_client.go -- HeartbeatResponder.serve, announceClient -->

### The router's end

The server keeps the first announcement of a connection with that connection, and
answers a failure to a later one. An announcement that answers heartbeats starts one
worker, which lives as long as the connection.

- **One heartbeat at a time.** An SSH reply carries no name, so two requests in
  flight could not be told apart. The worker sends the next heartbeat only when the
  one before it has its reply. Every session of the connection shares the worker.
- **A wait that is given up.** The SSH library cannot stop a wait, so the caller
  leaves and the worker stays. The late reply goes to that caller's own channel,
  which nobody reads. A heartbeat typed after it waits for its turn.
- **No answer.** A failure, or a reply that Ze cannot read, is an error. When the
  connection is gone, the error wraps `net.ErrClosed`.
- **A connection that closes between two heartbeats.** `Monitor.Closed` tells the
  window at once. Without it the change would stay until the next heartbeat, which
  an interval of 60 puts a minute away.

`SessionRequest.Monitored` (`ze ssh`) and `SessionSubsystemContext.Monitored`
(`ze-cli`) hand the connection to the hub as a `confirm.MonitoredSession`. The hub
gives it only to an editor of the configuration that the daemon runs.

`Admit` judges a monitored commit before anything is applied. It sends nothing, and
checks in this order:

| Check | Refused when |
|-------|--------------|
| Address | The client has a loopback address, or an address of this router in the network instance that accepted the session. Ze also refuses when it cannot tell, because such a session would prove nothing |
| Announcement | The client announced nothing, or a value out of range |
| Idle timeout | The loss time, which is the interval times the loss limit, is not shorter than the idle timeout of the connection. That timeout is fixed when the server starts, and 0 turns it off |
| Period | The seconds are not longer than the loss time |

**Whose values apply.** The pair of one side, whole: the one with the longer loss
time, and the router's when both are equal. A value that the operator left out
counts as its default within their pair. An operator who set neither has no pair.
The refusals name the side whose pair applies.

The server asks `Config.RouterHeartbeat` for the router's pair at each `Admit`. The
hub reads it from the configuration that runs at that moment, so a reload needs no
restart, and a commit that changes the pair is judged by the earlier one.
<!-- source: internal/component/ssh/heartbeat.go -- keepAnnouncement, heartbeatSender, monitoredHeartbeat.Exchange -->
<!-- source: internal/component/ssh/heartbeat_admit.go -- monitoredSession.Admit, agreeHeartbeat, refuseOwnAddress, refuseLossTime, refusePeriod -->
<!-- source: internal/component/config/infra/ssh_heartbeat.go -- ExtractSSHHeartbeat -->
<!-- source: cmd/ze/hub/ssh_heartbeat.go -- routerHeartbeat -->

## Subsystems: Short-Lived RPC vs Long-Lived Sessions

`Server` separates short-lived RPC subsystems from long-lived interactive session subsystems:

- `RegisterSubsystem` (`ze-config-upload`) wraps each channel in a 45-second `subsystemTimeout` (`subsystemTimeoutDefault`) and passes `plugin.CallerIdentity`.
- `RegisterSessionSubsystem` (`ze-cli`) omits the 45-second timeout, passes full `SessionSubsystemContext` (`CommitOrigin` with `SupportsConfirm: true`, `Authorizer`, `LocalAddr`, `LocalPort`, `RemoteAddr`, `NetworkInstance`, `Monitored`), tracks active sessions in `Server.models` (`modelSessions`), and cancels session contexts and unblocks channel reads immediately when `Server.Stop` seals admission before network shutdown.
<!-- source: internal/component/ssh/subsystem.go -- RegisterSubsystem, RegisterSessionSubsystem, serveSubsystem, serveSessionSubsystem, subsystemChannelOwner -->
<!-- source: internal/component/ssh/model_lifetime.go -- newModelSessions, modelSessions.seal, modelSessions.wait -->
<!-- source: internal/component/ssh/ssh.go -- Server.Start, Server.Stop -->
