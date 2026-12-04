# Ruling: the RIB's selected output owes no order between different prefixes

- **Date:** 2026-12-04
- **Owner:** Thomas Mangin
- **Context:** `bgp-rib`'s ordinary selected output keeps the keys owed to one destination Session in a set (`selectedDestination.pending`, a `map[advertiseKey]struct{}` in `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`). `itemsForKeysLocked` (`rib_selected_refresh.go`) ranges that map and `selectedBatchEnvelope.pack` (`rib_selected_batch.go`) fills `batch.Routes` in the order it is given, so when two keys are pending for one destination in one batch, their order on the wire is the map's iteration order. RFC 4271 imposes no order between UPDATEs for different prefixes. Functional tests that split two distinct prefixes into consecutive `seq` groups on one destination (`test/plugin/export-chain-nexthop-precedence.ci`, `test/plugin/wellknown-no-advertise-egress.ci`) asserted an order the code does not produce deterministically.

## Decision

The main session put the question to Thomas: does the RIB owe an order between different prefixes it sends together, or do the tests that depend on that order get relaxed to accept either order?

Thomas's answer, as voice-transcribed, was "yes" to this reading:

> "the RIB owes no order between different prefixes it sends together; the tests that depend on the order get relaxed to accept either order."

This record was written by the implementing agent from the brief the main session gave it, which carried the question and the answer above. The main session holds the conversation and corrects this record if its reading differs.

## What this requires

1. Selected output to one destination owes no order between UPDATEs for different prefixes. A test of that output puts such prefixes, when the RIB can hold them pending together with no barrier between the steps that produce them, in one `seq` group and keeps every content assertion.
2. The order of one prefix's own states is unchanged: a key is held once in the pending set and packed with its state current at batch time, and a destination has one long-lived worker with at most one batch in flight, so the worker never offers a later state of a prefix before an earlier one. An intermediate state may be coalesced away.
3. The forward rail's per-source FIFO delivery order, which `docs/architecture/testing/ci-format.md` describes under "BGP Wire Expectations", is a separate path and is not changed by this ruling.
