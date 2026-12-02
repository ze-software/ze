// Design: docs/architecture/edge-cases/as4.md -- the announce rail encodes the AS-path family in the destination's width
// RFC: standards/rfc/short/rfc6793.md -- Section 4.1, Section 4.2.2, Section 4.2.3
// Related: reactor_api_batch.go -- planBatchAttrs, which plans the AS_PATH and AGGREGATOR this reads
// Related: replay_input.go -- replayInputWire, which labels a replayed input with its recorded width
package reactor

import (
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// twoOctetBaseTruth answers the AS path and the aggregating node of base as
// four-octet truth, for a base block whose AS numbers are encoded in two
// octets: the export input of an advertisement first sent to an OLD BGP
// speaker (replayInputWire). The announce rail plans from the answer whenever
// it re-encodes that base, so a prepend extends the real path and a NEW
// destination is never sent AS_TRANS in place of it.
//
// The construction is the receive-side one (attribute.ReconcileASPathFamily):
// a two-octet block built for an OLD speaker carries the same AS_PATH with
// AS_TRANS, AS4_PATH, AGGREGATOR and AS4_AGGREGATOR a received one does.
//
// path is nil when base carries no AS_PATH or one that does not read at two
// octets. aggregator is nil when base carries no AGGREGATOR that widens to
// eight octets; the caller then leaves the base's own AGGREGATOR in place.
func twoOctetBaseTruth(base []byte) (path *attribute.ASPath, aggregator *attribute.Aggregator) {
	_, _, asPathValue, _ := attribute.AttrFind(base, attribute.AttrASPath)
	_, _, as4PathValue, _ := attribute.AttrFind(base, attribute.AttrAS4Path)
	_, _, aggregatorValue, _ := attribute.AttrFind(base, attribute.AttrAggregator)
	_, _, as4AggregatorValue, _ := attribute.AttrFind(base, attribute.AttrAS4Aggregator)
	canonical, err := attribute.ReconcileASPathFamily(attribute.ReceivedASPathFamily{
		ASPath:        asPathValue,
		AS4Path:       as4PathValue,
		Aggregator:    aggregatorValue,
		AS4Aggregator: as4AggregatorValue,
		SourceASN4:    false,
	})
	if err != nil {
		const problem = "route refresh input not widened: its recorded two-octet AS_PATH does not read at two octets, " +
			"so the refresh plans the AS_PATH from the route's parsed attributes, or refuses the route"
		routesLogger().Warn(problem, "code", codeDoctorBGPExportInputUnusable, "error", err, "fix", fixExportInputUnusable)
		raiseExportInputUnusable(exportInputSubjectReplay, problem+": "+err.Error())
		return nil, nil
	}
	// RFC 6793 Section 6: "The error SHOULD be logged locally for analysis."
	for _, discard := range canonical.Discards {
		const problem = "route refresh input widened without one of its AS4 attributes: the recorded attribute is malformed, " +
			"so the refresh sends the AS_PATH or AGGREGATOR the two-octet attributes carry"
		routesLogger().Warn(problem, "code", codeDoctorBGPExportInputUnusable,
			"attribute", uint8(discard.Code), "reason", discard.Reason, "fix", fixExportInputUnusable)
		raiseExportInputUnusable(exportInputSubjectReplay, problem)
	}
	if len(canonical.ASPath) != 0 {
		parsed, parseErr := attribute.ParseASPath(canonical.ASPath, true)
		if parseErr != nil {
			const problem = "route refresh input not widened: its reconciled AS_PATH does not decode, " +
				"so the refresh plans the AS_PATH from the route's parsed attributes, or refuses the route"
			routesLogger().Warn(problem, "code", codeDoctorBGPExportInputUnusable, "error", parseErr, "fix", fixExportInputUnusable)
			raiseExportInputUnusable(exportInputSubjectReplay, problem+": "+parseErr.Error())
			return nil, nil
		}
		path = parsed
	}
	// An eight-octet value is the widened aggregating node. Anything else is
	// absent or left as the base carries it (CanonicalASPathFamily).
	if len(canonical.Aggregator) == 8 {
		parsed, parseErr := attribute.ParseAggregator(canonical.Aggregator, true)
		if parseErr != nil {
			const problem = "route refresh input keeps its two-octet AGGREGATOR: the widened value does not decode, " +
				"so the refresh sends the AGGREGATOR as it was recorded"
			routesLogger().Warn(problem, "code", codeDoctorBGPExportInputUnusable, "error", parseErr, "fix", fixExportInputUnusable)
			raiseExportInputUnusable(exportInputSubjectReplay, problem+": "+parseErr.Error())
			return path, nil
		}
		aggregator = parsed
	}
	return path, aggregator
}

// planASPathWidth plans the AS4_PATH that goes with emitted, the AS_PATH the
// announce rail is about to encode for the destination instead of copying it
// from base.
//
// asn4 is the destination's width and srcASN4 the base's. callerAS4Path
// reports an AS4_PATH the caller supplied beside a four-octet block, which is
// the caller's own statement and is kept as it is.
func planASPathWidth(plan *announceAttrs, emitted *attribute.ASPath, base []byte, asn4, srcASN4, callerAS4Path bool) {
	_, _, _, baseAS4Path := attribute.AttrFind(base, attribute.AttrAS4Path)
	// A two-octet base's AS4_PATH was merged into emitted (twoOctetBaseTruth),
	// so it never travels as it stands.
	merged := !srcASN4 && baseAS4Path
	if asn4 {
		// RFC 6793 Section 4.1: "The new attributes, AS4_PATH and
		// AS4_AGGREGATOR, MUST NOT be carried in an UPDATE message between NEW
		// BGP speakers."
		if merged {
			plan.drop(uint8(attribute.AttrAS4Path))
		}
		return
	}
	if !asPathHasNonMappableAS(emitted) {
		// RFC 6793 Section 4.2.2: "In this case, the NEW BGP speaker MUST NOT
		// send the AS4_PATH attribute."
		if merged {
			plan.drop(uint8(attribute.AttrAS4Path))
		}
		return
	}
	if callerAS4Path {
		return
	}
	// RFC 6793 Section 4.2.2: "The NEW BGP speaker MUST also send the AS path
	// information in the AS4_PATH attribute (encoded with four-octet AS
	// numbers), except for the case where all of the AS path information is
	// composed of mappable four-octet AS numbers only."
	//
	// RFC 6793 Section 3: "the path segment types AS_CONFED_SEQUENCE and
	// AS_CONFED_SET [RFC5065] MUST NOT be carried in the AS4_PATH attribute of
	// an UPDATE message".
	plan.add(plan.as4PathFor(emitted.Segments).FilterConfedSegments(), nil)
}
