# Session and Signal Behavior Architecture

Parent: [Architecture Documentation](../README.md)

Runbooks and design notes for the BGP finite state machine, peer outer lifecycle, and signal handling.

| Document | Summary |
|----------|---------|
| [fsm.md](fsm.md) | BGP finite state machine overview, timer logic, and collision detection |
| [fsm-idle.md](fsm-idle.md) | BGP FSM Idle state: initial state with no socket, timers, or resources |
| [fsm-connect.md](fsm-connect.md) | BGP FSM Connect state: TCP dialing and DelayOpen handling |
| [fsm-active.md](fsm-active.md) | BGP FSM Active state: listening for incoming TCP connections |
| [fsm-open-sent.md](fsm-open-sent.md) | BGP FSM OpenSent state: waiting for and validating the peer OPEN |
| [fsm-open-confirm.md](fsm-open-confirm.md) | BGP FSM OpenConfirm state: waiting for the peer KEEPALIVE |
| [fsm-established.md](fsm-established.md) | BGP FSM Established state: message exchange and hold and keepalive timers |
| [peer-lifecycle.md](peer-lifecycle.md) | Outer per-peer run loop, backoff retries, and inbound connection races |
| [signals.md](signals.md) | Process signal handling behavior |
