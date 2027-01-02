package rpc

import (
	"slices"
	"strings"
	"testing"
)

// VALIDATES: what only a metric of a subject may have, and the limits of its
// words, on both sides of the connection.
// PREVENTS: a declaration that the publisher sends and the daemon refuses with
// the whole message, at each flush.
//
// MUTATION: drop one check of validateSubject, validateStates or
// validateComplete.
func TestSubjectFieldsOfAPublish(t *testing.T) {
	word := strings.Repeat("a", MetricWordMax)
	states := make([]string, MetricStatesMax)
	for i := range states {
		states[i] = word
	}
	declared := func(change func(*MetricDeclaration)) MetricsPublishInput {
		d := MetricDeclaration{
			Name: "ze_probe_state", About: "reach", Help: "The state.", Kind: MetricStateVec,
			Labels: []string{"probe"}, States: []string{"up", "unreadable"},
		}
		change(&d)
		return MetricsPublishInput{Declare: []MetricDeclaration{d}}
	}
	for name, c := range map[string]struct {
		in    MetricsPublishInput
		valid bool
	}{
		"states":                   {declared(func(*MetricDeclaration) {}), true},
		"states without labels":    {declared(func(d *MetricDeclaration) { d.Labels = nil }), true},
		"longest words":            {declared(func(d *MetricDeclaration) { d.About, d.States = word, states }), true},
		"about too long":           {declared(func(d *MetricDeclaration) { d.About = word + "a" }), false},
		"state too long":           {declared(func(d *MetricDeclaration) { d.States = []string{word + "a"} }), false},
		"one state too many":       {declared(func(d *MetricDeclaration) { d.States = append(slices.Clone(states), "b") }), false},
		"empty state":              {declared(func(d *MetricDeclaration) { d.States = []string{""} }), false},
		"no states":                {declared(func(d *MetricDeclaration) { d.States = nil }), false},
		"states without about":     {declared(func(d *MetricDeclaration) { d.About = "" }), false},
		"a label twice":            {declared(func(d *MetricDeclaration) { d.Labels = []string{"probe", "probe"} }), false},
		"buckets on states":        {declared(func(d *MetricDeclaration) { d.Buckets = []float64{1} }), false},
		"counter with states":      {declared(func(d *MetricDeclaration) { d.Kind = MetricCounterVec }), false},
		"counter with about":       {declared(func(d *MetricDeclaration) { d.Kind, d.States = MetricCounterVec, nil }), true},
		"histogram with about":     {declared(func(d *MetricDeclaration) { d.Kind, d.States, d.Buckets = MetricHistogramVec, nil, []float64{1} }), false},
		"complete":                 {MetricsPublishInput{Complete: []MetricSubject{{Target: word, About: word}}}, true},
		"complete without target":  {MetricsPublishInput{Complete: []MetricSubject{{About: word}}}, false},
		"complete without about":   {MetricsPublishInput{Complete: []MetricSubject{{Target: word}}}, false},
		"complete target too long": {MetricsPublishInput{Complete: []MetricSubject{{Target: word + "a", About: word}}}, false},
		"complete about too long":  {MetricsPublishInput{Complete: []MetricSubject{{Target: word, About: word + "a"}}}, false},
		"update about too long":    {MetricsPublishInput{Update: []MetricUpdate{{Name: "ze_probe_state", About: word + "a"}}}, false},
		"delete about too long":    {MetricsPublishInput{Delete: []MetricSeries{{Name: "ze_probe_state", About: word + "a"}}}, false},
	} {
		err := ValidateMetricsPublish(&c.in)
		if c.valid && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !c.valid && err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
