---
journal: parked-work-returns-out-of-order 2026-11-13
topic: BGP
---

## Before

When an export policy change or a session start made Ze send a neighbor its
routes again, Ze held back the changes that arrived meanwhile. If the hold ended
at the moment Ze took those changes out of the queue, two of them could leave in
the wrong order. A withdrawal and a new announcement of the same prefix could
then arrive as announcement and withdrawal, and the neighbor lost a route that
Ze still advertised.

## After

The changes held back for a neighbor always leave in the order they arrived.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
