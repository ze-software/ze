# Session observer and continuous quality measurement

Per-session event rings record the session lifecycle. Per-login sample rings
record echo round-trip quality in 100-second buckets.

<!-- source: internal/component/l2tp/observer.go -- Observer, ObserverEvent, eventRing -->
<!-- source: internal/core/blockpool/blockpool.go -- Pool -->
<!-- source: internal/component/l2tp/cqm.go -- CQMBucket, BucketState, sampleRing, BucketInterval -->

## Decisions

**Rings take their slots from `blockpool` pools, which grow by block.** The configured session
and login maxima limit both pools. A pool takes about 1 MiB of rings when it has
no free ring, so an idle router holds none and most sessions that come up
allocate nothing. A session that goes down returns its ring for reuse, and the
pool keeps its blocks. Until 2026-12-31 both pools took all their memory at
startup, which is 200 MiB for the default of 8192 sessions.

**Quality history is keyed by login, events by the complete original Birth.**
Equal tunnel and session numbers on different listeners keep separate event
rings. A login reconnecting continues its bounded quality history while the
new admission receives its own event ring. Reads and release use the carried
Birth, never a reconstructed numeric key.

Raw events expose this reference as `subscriber-id`. Session summaries also
carry the original `tunnel-id`. An absent reference is omitted when an empty
formatting DTO is serialized; actual event admission requires a valid Birth.

<!-- source: internal/component/l2tp/observer.go -- ObserverEvent, SessionSummary, SessionEvents, releaseSessionLocked -->

**Least-recently-used eviction for logins.** A doubly-linked list orders the
logins. When the login maximum is reached, the least recently used login's
sample ring is reclaimed and the new login takes the slot.

**One mutex for all observer state.** Observer writes are rare next to packet
processing, so there is no contention to split.

Delivery checks a valid, matching native observation generation and admission
state under that mutex before changing rings, login state or metric inputs.
Retirement seals unknown lifecycle admission while preserving known originals.
A selected login contributor without an event ring can still deliver its first
Down; this matters when the event pool is full. An explicit captured disconnect
can allocate its own retained ring, but cannot write after closure. Stop closes
admission before unsubscribing, so an already copied callback is refused too.
History and quality snapshots remain readable after Stop.

<!-- source: internal/component/l2tp/observer_events.go -- observeEvent, recordDisconnect, wireObserverSubscriptions -->
<!-- source: internal/component/l2tp/observer.go -- RetainKnownSessions, Stop -->

**A login phase belongs to its selected contributor.** IP assignment selects
that Birth and establishes the phase. The first echo creating a login slot
selects a negotiating contributor; later echoes add samples without taking
over the phase. Only the selected contributor's first Down ends it. Older or
consumed Down does not promote the login in the LRU. Same-Birth assignment
reopens the phase, and a named pre-IP failure can create a Down observation.
Evicting the bounded slot forgets its provenance rather than growing history.

<!-- source: internal/component/l2tp/observer_events.go -- observeEvent -->
<!-- source: internal/component/l2tp/observer.go -- touchLogin, evictLRU -->

**A 100-second bucket.** Each bucket holds a start timestamp, the state
(established, negotiating, down), an echo count, and the minimum, maximum and
summed round-trip time. The average is the sum over the count. A negative
round-trip time is clamped to zero.

Echo counts and expected counts use 64 bits. The positive duration override
accepts intervals down to one nanosecond, which means up to 100 billion expected
echoes in a 100-second bucket. Summaries retain the complete bucket count.

The observer retains its original positive sampling interval separately from
the expected echo count. EchoState reports that exact interval even when it
does not divide 100 seconds or exceeds the bucket duration. Non-positive direct
observer intervals remain disabled.

**A loss counts the echoes due so far.** `echoLoss` is the one computation:
the missing echoes over the due ones, or unknown when none was due. What is due
depends on who asks:

| Reader | Echoes due |
|--------|------------|
| The Prometheus loss histogram, when a bucket closes | Those of the whole 100-second bucket, or none (below) |
| `show l2tp echo` and `show l2tp health`, at any moment | Those PPP sent in the current bucket at least one interval ago, or since a later reconnect (below) |

The second row is why a healthy login reads zero ten seconds into its bucket.
Measured against the whole bucket, it would read 90% loss. An echo has one
interval to come back, so one still on its way is not counted lost.

The live views count from the moment PPP starts its echo ticker, which is when
the network phase completes. An address assignment is too early, because the
other address family can still be negotiating. The reactor tells the observer
directly at session-up, and again after an LCP renegotiation, where the ticker
restarts. An answered echo starts the count too, for a login that was evicted
while its session was up. The time with no session up, and the time after Stop,
owes no echo. PPP sends none during a renegotiation either, and the live views do
count the whole intervals one lasts, less the last, as loss.

The histogram knows less. In a bucket with an answer it counts a gap between two
sessions as loss. A bucket with no answer owes echoes only when the session that
sends them now was up before the bucket ended. Otherwise its loss is unknown, and
it is not counted ([l2tp-10-metrics.md](l2tp-10-metrics.md)).

The loss is unknown in four cases:

- No echo is due yet, which is so for about two intervals after session-up and at
  the start of each bucket.
- The interval is longer than the bucket.
- The peer Code-Rejected Echo-Request, after which PPP sends it none
  (`ppp.EventEchoUnsupported`). This holds until another session takes the login
  over.
- Two live sessions share the login, and the selected contributor goes down. The
  answers of the other session still close buckets, but only a contributor's
  echoes are due. From the next bucket on, the loss is unknown for as long as the
  other session stays up, or until a new session takes the login over.

Both views keep an unknown loss apart from a computed zero: `loss-ratio` is absent
from the answer, and `show l2tp health` puts the login after those whose loss is
known.

**A silent login keeps the loss of its last bucket until it reconnects.** Only an
answered echo closes a bucket, and an echo that a session of the bucket sends
after its end is not due in it. So a login that goes silent near the end of a
bucket shows that bucket's loss until an echo is answered or PPP ends the session,
about two minutes with a 30-second interval. Counting past the end would give a
loss for echoes that the row's echo count and round-trip time do not cover, and a
bucket with one answer that nothing closed would no longer read as the histogram
will count it.

**Echoes that start after the bucket ended have a loss of their own.** A login
that reconnects, or renegotiates LCP, after its bucket's end has nothing left to
measure in that bucket. The live views then set the bucket aside: the loss is
unknown until one of the new echoes is due, and one after that, because an answer
would have closed the bucket. The count goes on through the next sessions and
the time between them, so a login that redials a dead line stays at the top of
`show l2tp health`. The first answer closes the old bucket and ends it. The echo
count and the round-trip time of the row stay those of the old bucket until then.
<!-- test: internal/component/l2tp/observer_loss_reconnect_test.go TestEchoLossOfASilentReconnect -->
<!-- test: internal/component/l2tp/observer_loss_reconnect_test.go TestEchoLossOfARedialLoop -->
<!-- test: internal/component/l2tp/observer_loss_reconnect_test.go TestEchoLossOfAHealthyReconnect -->

<!-- source: internal/component/l2tp/observer_loss.go -- echoLoss, startEchoes, refuseEchoes, echoesDue, echoesDueAtClose, lossLocked -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleSessionUp, handleSessionParamsChanged, handleEchoUnsupported -->
<!-- source: internal/component/l2tp/show_health.go -- compareEchoLoss, handleShowL2TPHealth -->

The observer assigns bucket phases and event types locally, rather than reading
their numbers from a peer. Their `String` methods name every declared value and
panic with `BUG:` for an unnamed internal value. Existing zeros retain their
meaning: a zero bucket phase is `established`, and a zero event type is the empty
record, displayed as `unknown`.

## Traps this code exists to avoid

**Closing a bucket must not spin on a large time gap.** A system suspend or an
NTP jump moves the clock by more than the ring holds. The close loop caps its
iterations at the ring capacity plus one.

<!-- source: internal/component/l2tp/observer.go -- maybeCloseBucket -->

## Observation scope value

`events.ObservationGeneration` identifies one native generation within the
daemon process. Its constructor allocates a nonzero monotonically increasing
value under a cold-path mutex. Exhaustion returns an error without wrapping
or recycling a value. Copies compare directly without formatting or parsing.

The value is separate from a subscriber's identity and grants no authority to
change a session or a native resource. Its event JSON representation is a
canonical positive decimal string. Zero, malformed input and overflow are
refused; failed decoding preserves the receiver's previous value.

<!-- source: internal/component/l2tp/events/observation_generation.go -- ObservationGeneration, NewObservationGeneration, IsValid, MarshalText, UnmarshalText -->

One Start mints one scope before publishing any listener or observer. Its
reactors retain that same immutable scope and observer through delayed terminal
publication and unresolved native cleanup. Each observer uses fresh configured
pools. Partial Start unwinds its subscriptions, including a kernel-module probe
refusal after observer creation; the last original root closes its retained
observer. A pending original cleanup still refuses replacement
Start. Captures select that original observer rather than the subsystem's
current pointer, and a history read never allocates a ring.

<!-- source: internal/component/l2tp/subsystem.go -- Start, Stop, unwindLocked -->
<!-- source: internal/component/l2tp/session_retirement.go -- retireObserverLocked, closeUnretainedObserversLocked -->
<!-- source: internal/component/l2tp/session_capture.go -- CaptureSession, SessionEvents -->

## Patterns worth reusing

- A free-list pool for ring buffers that grows by block up to a limit: hand one
  out on session up, return it on session down. Memory follows the peak number of
  sessions, and few sessions allocate.
- Keying quality data by login rather than by session survives a reconnect.
