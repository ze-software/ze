# Ruling: the build cache age floor is 90 minutes

- **Date:** 2026-12-07
- **Owner:** Thomas Mangin
- **Context:** The cache disk filled every few hours, with more than 80G used by Go. Go's build cache has no size option, only its own five-day trim (`cmd/go/internal/cache`). le's store trim caps the le caches at 20G (`ze.le.store.go-cache-budget`), but never removes an entry younger than `cacheEntryAgeFloor`, three hours under owner decision D-3 (`internal/le/scratch/cachetrim.go`), and a busy session writes 25-45G in three hours, so the trim reported the budget unmet while the disk filled. Shortening the floor to 90 minutes was proposed: Go refreshes an entry's mtime when it uses one, but at most once an hour (`mtimeInterval`), so an entry older than 90 minutes was last looked up at least 30 minutes ago.

## Decision

Thomas's words, as voice-transcribed and relayed by the main session, approving the proposal to shorten the floor to 90 minutes:

> "ok"

## What this requires

1. `cacheEntryAgeFloor` is 90 minutes. The store trim, `./le scratch clean` in its default mode and the removal of a `cache.stale-*` copy all read it, so all three keep an entry or a copy younger than 90 minutes, whatever the budget, and may remove one older.
2. Every page, help text and report that states the floor says 90 minutes (`1h30m0s` in a report row), and the 30 minutes an entry is safe after Go last looked it up.
3. The known cost stands: a single go command that opens an entry more than about 30 minutes after it looked it up can fail once with a missing cache file, and needs a rerun.
4. The job registry's dead files (`tmp/.ze-jobs`) are pruned by the same floor. This is the implementer's reading, not part of the ruling: the registry's own bound is `job.PruneAgeMin`, 17 seconds (one poll, one process query and the result wait of a follower reading its holder's receipt), and a follower that misses a receipt reruns the job rather than reporting a wrong verdict (`internal/le/job/prune.go`), so nothing in the registry needs three hours.
5. The other fixed ages are separate facts and keep their values: the 3-hour staging age of a patched GOROOT build (`stagingIdleAge`), and the liveness floors of the store trim (`goBuildIdleAge`, `testTempIdleAge` and the rest in `internal/le/scratch/livetrim.go`).
