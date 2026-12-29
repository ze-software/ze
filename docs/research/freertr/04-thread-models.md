# Concurrency Models Compared

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr and Ze both manage many concurrent sessions and protocol events. freeRtr uses Java threads with shared objects, locks inside its tables, and wake-up notifiers. Ze uses goroutines with bounded channels, mutexes and context cancellation. This report looks at BGP, where the difference is clearest. Neither project's peer limit was measured here.

## freeRtr: Thread-Per-Protocol with Main Event Loop

### The Main Loop: cfgInit.mainLoop()

freeRtr has a single maintenance loop that runs every second:

```java
// src/org/freertr/cfg/cfgInit.java, shortened
for (;;) {
    try {
        rnd += 1;
        bits.sleep(1000);
        ifcThread.checkIfaces();
        ipFwdTab.checkVrfs();
        timerHistory.update(cntr, true, true);     // and memory and CPU histories
        if ((rnd % 60) != 0) {
            continue;
        }
        logger.checkCpuHog();
        ifcThread.alertIfaces();
        ipFwdTab.alertVrfs();
        clntDns.purgeLocalCache(false);
        stateSave();
    } catch (Exception e) {
        logger.exception(e);
    }
}
```

This is housekeeping, not a protocol loop.

It is also a **watchdog**. `ifcThread.checkIfaces` looks for interface threads that have stalled. If it finds one it calls `cfgInit.stopRouter(false, 7, ... "stalled!")`, unless `noStallCheck` is set. freeRtr prefers a restart to a router that silently stopped forwarding.

### Two Threads Per Neighbour, One Per Process

A BGP neighbour uses two threads:

| Thread | Class | Work |
|--------|-------|------|
| Receive | `rtrBgpSpeak.run` | OPEN exchange, then read and parse messages into `learnt[]` |
| Send and supervise | `rtrBgpNeigh.run` | Keepalives, hold-timer check, connection set-up, `doAdvert()` |
| Compute, one per BGP process | `rtrBgp.run` | Waits on `compute`, then `routerCreateComputed()` |

Each `ipFwd` (one per VRF and family) adds a thread that rebuilds its table.

```java
// src/org/freertr/rtr/rtrBgpSpeak.java
public class rtrBgpSpeak implements rtrBfdClnt, Runnable {
    protected pipeSide pipe;              // TCP connection
    protected final rtrBgp parent;        // BGP process reference
    protected final rtrBgpNeigh neigh;    // neighbor configuration
    protected boolean ready2adv;          // ready to advertise
    public final tabRoute<addrIP>[] learnt;   // learned prefixes
    public final tabRoute<addrIP>[] advert;   // advertised prefixes

    public void run() {
        try {
            doWork();
        } catch (Exception e) {
            logger.traceback(e);
        }
        closeNow();
    }
```

`doWork()` holds the receive side of the session in one linear method (shortened; the real one also handles BFD strict mode, a resumed session after redundancy switchover, and compressed messages):

```java
private void doWork() {
    // Phase 1: Connection setup
    pipe.setTime(neigh.holdTimer);
    pipe.setReady();
    pipe.wait4ready(neigh.holdTimer);

    // Phase 2: OPEN exchange
    sendOpen();
    sendKeepAlive();
    int typ = packRecv(pckRx);
    if (typ != rtrBgpUtil.msgOpen) { sendNotify(1, 3); return; }
    if (parseOpen(pckRx)) { closeNow(); return; }

    // Phase 3: Session up
    ready2adv = true;
    neigh.sessNum++;
    logger.warn("neighbor " + neigh.peerAddr + " up");
    parent.needFull.add(1);
    parent.compute.wakeup();

    // Phase 4: Message loop (runs until session ends)
    for (;;) {
        int typ = packRecv(pckRx);
        if (typ < 0) { sendNotify(1, 1); break; }

        lastRx = bits.getTime();
        if (typ == rtrBgpUtil.msgKeepLiv) continue;
        if (typ == rtrBgpUtil.msgNotify) { /* log, break */ }
        if (typ == rtrBgpUtil.msgRefrsh) { /* handle refresh */ }
        if (typ == rtrBgpUtil.msgUpdate) {
            if (parseUpdate(pckRx, pckRh)) {
                sendNotify(3, 1);
                break;
            }
            continue;
        }
        if (typ == rtrBgpUtil.msgCapability) { /* handle dynamic caps */ }
    }
}
```

### How advertising works

```java
// src/org/freertr/rtr/rtrBgpNeigh.java, doAdvert(), shortened
int doing = lower.compRound.get();
if (doing == conn.adversion.get()) {
    return;                                  // nothing new was computed
}
if (conn.txFree() < (bufferSize / 2)) {
    conn.needFull.add(1);                    // peer is slow: skip this round
    conn.buffFull++;
    return;
}
if (conn.needFull.get() != 0) {
    b = advertFull();
} else {
    b = advertIncr();
}
```

This is a compact answer to a slow peer. Nothing is queued per UPDATE. If less than half the transmit buffer is free, the round is skipped and the next one compares the full wanted table with `advert[]`. Intermediate changes are never sent, and pending work cannot grow without bound. The price is a full comparison, and extra latency because everything goes through the compute thread.

### Thread characteristics

- **Platform threads by default, virtual threads on request.** All of these start through `logger.startThread`. With `cfgAll.virtThrds`, set by the `v` letter of the router's start mode, it calls `Thread.ofVirtual().start(r)`. The cost argument against Java threads therefore holds for the default mode only.
- UPDATE parsing happens in the receiving thread.
- `parent.compute.wakeup()` triggers computation. The receiver holds the wake-up back while a quarter or more of its buffer is still unread, which batches bursts.
- Data flows through shared objects, not queues.

### Synchronisation in freeRtr

Locking is inside the containers. `tabGen` guards every operation with its own lock, and `tabRoute` and `tabConnect` store their entries in a `tabGen`. Neither has `synchronized` methods of its own, so a multi-step change is not atomic. `routerCreateComputed` is `synchronized`, so one BGP process never computes twice at once.

## Ze: Goroutine + Channel Model with Reactor

### Reactor as orchestrator

`Reactor` (`internal/component/bgp/reactor/reactor.go`) owns peers, listeners, the recent-UPDATE cache, the forward pool and event dispatch, for the default instance and every named one. It is not a select loop. `StartWithContext` starts listeners, then plugins, waits for plugin startup, and only then starts the peers.

RIB, best path, route server and policy filters are plugins, not part of the reactor.

### Goroutines per peer

| Goroutine | Start | Work |
|-----------|-------|------|
| `Peer.run` | `peer.go` | Connect, run a session, back off, repeat. The session's read loop runs here |
| Session cancel watcher | `session.go` | Closes the socket on shutdown or error, which unblocks the read |
| `readvertiseWorker`, `filterRecheckWorker` | `peer.go` | Policy changes and routes owed to the peer |
| Forward worker | `forward_pool.go`, `newWorker` | Writes to this destination. Created on demand, ends when idle |
| BFD client | `peer_bfd.go` | Only with BFD |

Timers use `clock.AfterFunc` (`internal/component/bgp/fsm/timer.go`), not one goroutine each.

### Forwarding to many peers

```go
// internal/component/bgp/reactor/forward_pool.go, shortened
type fwdItem struct {
	rawBodies [][]byte          // zero-copy or split wire bytes
	updates   []*message.Update // re-encode path
	peer      *Peer
	session   *Session          // destination captured before the build
	// ... generations, ownership, release callback
}
```

Each destination has a worker with a bounded channel, 64 items by default (`ze.fwd.chan.size`). The worker drains a batch, takes the session's write path once, writes and flushes once.

When the channel is full, items go to an overflow queue backed by a shared, budgeted buffer pool. Congestion acts at two thresholds: at 80 percent pool use Ze refuses buffers to the sources that cause it, and at 95 percent it may tear down the worst destination after a 5-second grace (`forward_pool_congestion.go`). A current route is buffered or the session ends; it is never dropped silently (`docs/architecture/forward-congestion-pool.md`).

### The route-server fast path

A slow peer can hold up the source in one case, for a bounded time. In route-server mode `tryDirectWriteNoFlush` (`forward_rs_direct.go`) writes to the destination **on the source peer's read goroutine**, to avoid a channel send and a context switch. If the destination is busy (the lock attempt fails), the item falls back to the worker. If its buffer overflows, the socket write happens on the source's goroutine, bounded by the write budget (30 seconds by default, `ze.fwd.write.deadline`). A destination that exceeds it loses its session, and the source goes on.

### Channel vs Shared State

| Data | Mechanism |
|------|-----------|
| Forward work | Bounded channel per destination, then overflow queue |
| Peer list for readers | Atomic pointer to an immutable slice |
| Peer map, session state | `sync.RWMutex` |
| Session writes | One write path per session, with a budget |
| Shutdown | `context.Context` and `sync.WaitGroup` |

## Comparison

### Thread Model

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| **Unit** | Platform thread, or virtual thread with the `v` start flag | Goroutine |
| **Per BGP neighbour** | 2 | About 4 in session, plus a forward worker while busy |
| **Receive** | Blocking read in the neighbour's receive thread | Blocking read in the peer's goroutine |
| **Send** | The neighbour's own send thread, from table differences | Forward worker per destination, from UPDATE items; direct write on the route-server path |
| **Route computation** | One thread per BGP process, one per VRF and family | `bgp-rib` plugin, then Loc-RIB and `sysrib` |

### Slow peers

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| **Unit of pending work** | None: a flag asks for a full comparison | Queued UPDATE items |
| **Memory growth** | Bounded by the tables | Bounded by a pool budget and teardown |
| **Superseded changes** | Collapse naturally | Only byte-identical bodies are superseded in overflow |
| **Forward latency** | At least one compute round | Wire bytes can pass before best path runs, in route-server mode |

### Error Handling

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| **Panic or exception in a session** | Caught in `run()`, logged, `closeNow()` | Contained per task (`taskguard`), the session ends with a Cease NOTIFICATION, the failure is reported |
| **Forward worker** | Same as above, in the send thread | Recovered in `safeBatchHandle`; buffers released, that peer torn down |
| **Housekeeping loop** | Catch, log, continue | No single loop |
| **Stalled interface thread** | Router stops itself with a reason | Not applicable: Ze does not forward packets in process |

### Observability

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| **Counters** | `counter` on every interface and protocol | Prometheus metrics, labelled by network instance |
| **History** | `history` objects sampled every second, in the router | Metrics refreshed every 10 seconds by default; history is left to the collector |
| **Threads** | `show` output for interface stalls | Not compared here |

## Trade-Offs

### freeRtr's Strengths

**Linear readability.** `doWork()` reads top to bottom. The whole receive side of a session is one method.

**Convergent advertising.** Sending the difference between two tables is self-correcting. A missed round costs time, never correctness. Ze has to prove ordering for queued items, and `forward_pool.go` carries many generation and ownership checks for that reason.

**Built-in history and watchdog.** An operator gets rate history and a stall check with no external system.

### Ze's Strengths

**Forwarding without a table round trip.** A route server can pass wire bytes on as they arrive, unchanged when the encoding contexts match.

**Structured shutdown.** Cancelling the reactor's context reaches listeners, peers and workers, and the reactor waits for them.

**Bounded, reported failure.** A stuck write has a budget, and passing it names the peer that stopped reading.

**Batching.** One lock and one flush cover many UPDATEs.

### The Main Difference

With virtual threads available, thread cost is not the main difference. The unit of work is: freeRtr sends **table differences**, Ze forwards **messages**. The first is simpler and self-correcting. The second avoids a table round trip and is harder to get right.
