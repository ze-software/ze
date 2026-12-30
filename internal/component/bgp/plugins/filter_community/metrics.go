// Design: docs/plugin-development/metrics.md -- community rewrite operator signal
// Related: scrub.go -- scrubOwnGACommunities, the caller of recordScrub
// Related: filter.go -- applyRelationTag, the caller of recordRelationTag
// Related: blackhole.go -- blackholePropagationGuard, the caller of recordBlackholeGuard
// Related: register.go -- Registration.ConfigureMetrics, which binds the registry
//
// The counters of the received-route rewrites this plugin performs.
//
// Each mechanism below changes the attributes of a route a neighbor sent, and
// the route itself was the only trace: the Info line says a rewrite happened on
// one peer, not how often across the router. The counters answer how often; the
// log line answers which peer. A peer address in a label would grow the series
// count with the session count, so it stays in the log.
//
// Every label value is a compile-time constant, so the series count is fixed
// whatever an operator configures: two widths, two guard communities, one tag.
package filter_community

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Metric names, following docs/plugin-development/metrics.md
// (ze_{scope}_{subject}_{event}_total) with the scope filter_community, the
// package name, as bgp-filter-path-asn does.
const (
	metricScrubbed      = "ze_filter_community_value_scrubbed_total"
	metricRelationTag   = "ze_filter_community_relation_tag_written_total"
	metricBlackholeTag  = "ze_filter_community_blackhole_guard_added_total"
	metricLabelInstance = "network_instance"
	widthLabelStandard  = "standard"
	widthLabelLarge     = "large"
)

// communityMetrics holds every child counter for the default network instance
// (resolved once at build time to keep the default hot path allocation-free)
// beside the underlying vectors for named network instances.
type communityMetrics struct {
	scrubbedVec      metrics.CounterVec
	relationTagVec   metrics.CounterVec
	guardVec         metrics.CounterVec
	scrubbedStandard metrics.Counter
	scrubbedLarge    metrics.Counter
	relationTag      metrics.Counter
	guardNoExport    metrics.Counter
	guardNoAdvertise metrics.Counter
}

var communityMetricsPtr atomic.Pointer[communityMetrics]

func metricInstanceLabel(instance string) string {
	if instance == "" {
		return ni.DefaultName
	}
	if instance == ni.DefaultName {
		return ni.DefaultName
	}
	return instance
}

// buildMetrics registers the metric set against reg.
func buildMetrics(reg metrics.Registry) *communityMetrics {
	scrubbed := reg.CounterVec(metricScrubbed,
		"COMMUNITY and LARGE_COMMUNITY values carrying the local AS as Global Administrator removed from received routes by scrub-own-ga (RFC 7454 Section 11), by width and network instance.",
		[]string{"width", metricLabelInstance})
	relationTag := reg.CounterVec(metricRelationTag,
		"Received routes written the RFC 8195 relation-to-origin large community (Section 3.2), by network instance.",
		[]string{metricLabelInstance})
	guard := reg.CounterVec(metricBlackholeTag,
		"Received BLACKHOLE routes the blackhole-propagation guard added a propagation community to (RFC 7999 Section 3.2), by the community added and network instance.",
		[]string{communityKey, metricLabelInstance})
	return &communityMetrics{
		scrubbedVec:      scrubbed,
		relationTagVec:   relationTag,
		guardVec:         guard,
		scrubbedStandard: scrubbed.With(widthLabelStandard, ni.DefaultName),
		scrubbedLarge:    scrubbed.With(widthLabelLarge, ni.DefaultName),
		relationTag:      relationTag.With(ni.DefaultName),
		guardNoExport:    guard.With(blackholeGuardNoExport, ni.DefaultName),
		guardNoAdvertise: guard.With(blackholeGuardNoAdvertise, ni.DefaultName),
	}
}

// setMetricsRegistry publishes metrics backed by the host registry. Called
// through registry.Registration.ConfigureMetrics before the plugin's engine
// runs: the members run in the plugin's process (evaluateCommunityFilter),
// so the counters live where the rewrites happen.
func setMetricsRegistry(reg metrics.Registry) {
	communityMetricsPtr.Store(buildMetrics(reg))
}

// cmetrics returns the current metric set, lazily defaulting to a no-op
// registry. Telemetry can be off, so a missing registry is a no-op counter
// rather than a nil dereference on the ingress path.
func cmetrics() *communityMetrics {
	if m := communityMetricsPtr.Load(); m != nil {
		return m
	}
	communityMetricsPtr.CompareAndSwap(nil, buildMetrics(metrics.NopRegistry{}))
	return communityMetricsPtr.Load()
}

// recordScrubInInstance counts own-GA values one rewrite removed in instance.
// The caller MUST call it only after the rebuild that removes them succeeded.
func recordScrubInInstance(instance string, code attribute.AttributeCode, removedValues int) {
	m := cmetrics()
	inst := metricInstanceLabel(instance)
	if inst == ni.DefaultName {
		if code == attribute.AttrLargeCommunity {
			m.scrubbedLarge.Add(float64(removedValues))
			return
		}
		m.scrubbedStandard.Add(float64(removedValues))
		return
	}
	width := widthLabelStandard
	if code == attribute.AttrLargeCommunity {
		width = widthLabelLarge
	}
	m.scrubbedVec.With(width, inst).Add(float64(removedValues))
}

// recordRelationTagInInstance counts one route written its relation tag in instance.
// The caller MUST call it only after the tag was appended.
func recordRelationTagInInstance(instance string) {
	m := cmetrics()
	inst := metricInstanceLabel(instance)
	if inst == ni.DefaultName {
		m.relationTag.Inc()
		return
	}
	m.relationTagVec.With(inst).Inc()
}

// recordBlackholeGuardInInstance counts one route the guard added a community to in instance.
// The caller MUST call it only after the community was appended, with the
// community blackholeGuardCommunity answered: those two are the only values it
// can add, and each has its own series.
func recordBlackholeGuardInInstance(instance string, added attribute.Community) {
	m := cmetrics()
	inst := metricInstanceLabel(instance)
	if inst == ni.DefaultName {
		if added == attribute.CommunityNoAdvertise {
			m.guardNoAdvertise.Inc()
		}
		if added == attribute.CommunityNoExport {
			m.guardNoExport.Inc()
		}
		return
	}
	if added == attribute.CommunityNoAdvertise {
		m.guardVec.With(blackholeGuardNoAdvertise, inst).Inc()
	}
	if added == attribute.CommunityNoExport {
		m.guardVec.With(blackholeGuardNoExport, inst).Inc()
	}
}
