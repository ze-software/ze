// Design: docs/plugin-development/metrics.md -- the Netdata-compatible metrics keep the names of Netdata
// Overview: metricform.go -- refuses an entry that matches nothing
// Related: source.go -- reads the names
//
// places.go is the small list of the check: the places where the source does
// not give the name of a metric.

package archmetricform

import "strings"

// place is one place whose unreadable names are accepted. A name that can be
// read is judged there as everywhere else.
type place struct {
	dir string
	// function is Type.Method or the name of a function. An empty one means the
	// whole package.
	function string
	// starts are the first words of the old names that the place builds. The
	// rows that begin with one of them are registered there.
	starts []string
	reason string
}

// shippedPlaces is the small list. An entry goes with the code it names.
var shippedPlaces = []place{
	{
		dir:    "internal/component/telemetry/collector",
		reason: "the Netdata-compatible metrics: the configuration can change the start of their names",
	},
	{
		dir:      "internal/component/plugin/server",
		function: "pluginMetricSet.create",
		reason:   "it forwards what a plugin declared",
	},
	{
		dir:      "internal/component/traffic",
		function: "newStatsGaugeSet",
		starts:   []string{"ze_traffic_class_", "ze_traffic_qdisc_"},
		reason:   "it puts seven names together from a start and an end, until child 5 converts them",
	},
}

// String names the place for a reader.
func (p place) String() string {
	if p.function == "" {
		return p.dir
	}
	return p.function + " in " + p.dir
}

// holds reports whether the registration stands in the place.
func (p place) holds(one registration) bool {
	if p.dir != one.dir {
		return false
	}
	return p.function == "" || p.function == one.function
}

// builds reports whether the place puts the old name together.
func (p place) builds(name string) bool {
	for _, start := range p.starts {
		if strings.HasPrefix(name, start) {
			return true
		}
	}
	return false
}
