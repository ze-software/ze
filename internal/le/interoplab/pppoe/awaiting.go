// Design: docs/labs/pppoe-interop.md -- scenarios a whole-suite run leaves out until their feature exists
// Related: pppoe.go -- RunAt, which drops them when no scenario is selected

package pppoe

import (
	"io"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// specSubscriberIPv6 owns IPv6 for L2TP and PPPoE subscribers.
const specSubscriberIPv6 = "plan/post-release/features/spec-l2tp-ipv6-subscriber.md"

// awaitingSpec names the scenarios a whole-suite run leaves out, each with the
// spec whose feature it needs. They prove behavior Ze does not have yet, so
// they can only fail, and a nightly they keep red would hide a real failure.
// Selecting one by name still runs it. The work that lands the feature MUST
// remove its scenarios from this map.
var awaitingSpec = map[string]string{
	"ipv6cp-missing-option":  specSubscriberIPv6,
	"ipv6cp-zero-identifier": specSubscriberIPv6,
}

// withoutAwaiting drops the scenarios awaitingSpec names and writes one line to
// out for each, so a green run never reads as a proof of them.
func withoutAwaiting(sources []interoplab.ScenarioSource, out io.Writer) []interoplab.ScenarioSource {
	kept := make([]interoplab.ScenarioSource, 0, len(sources))
	for _, source := range sources {
		spec, awaiting := awaitingSpec[source.Name]
		if !awaiting {
			kept = append(kept, source)
			continue
		}
		var line textbuf.Buffer
		line.Str("interop: ").Str(source.Name).Str(": LEFT OUT: Ze does not have this feature yet, and ").
			Str(spec).Str(" adds it. Run it anyway: ").Str(selectorVariable).Byte('=').Str(source.Name).
			Str(" ./le test deployment docker-pppoe-accel\n")
		//nolint:errcheck // progress narration, as interoplab.Suite writes it; the report carries every verdict
		out.Write(line.Bytes())
	}
	return kept
}
