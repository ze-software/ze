// Design: docs/plugin-development/metrics.md -- how a plugin outside Ze writes a subject
// Related: metrics_subjects.go -- how the subjects of this process reach the engine
// Related: ../../../internal/core/metrics/subject.go -- canonical contract

package sdk

import (
	"errors"

	"github.com/ze-software/ze/internal/core/metrics"
)

// The types of a subject: every metric of an object, for as long as the object
// exists. They are those that the plugins of Ze use, and their methods carry the
// contract. Plugin.DeclareSubject makes a Subject.
type (
	SubjectDeclaration = metrics.SubjectDeclaration
	NumberDeclaration  = metrics.NumberDeclaration
	DetailDeclaration  = metrics.DetailDeclaration
	NumberKind         = metrics.NumberKind
	Subject            = metrics.Subject
	SubjectListing     = metrics.Listing
	ObjectName         = metrics.ObjectName
	ObjectUse          = metrics.ObjectUse
	SubjectUse         = metrics.Use
	SubjectState       = metrics.State
	RawTotal           = metrics.RawTotal
	MetricDevice       = metrics.Device
)

// The kinds of a number, and how the configuration uses a subject on an object.
const (
	NumberCounter  = metrics.NumberCounter
	NumberRawTotal = metrics.NumberRawTotal
	NumberGauge    = metrics.NumberGauge

	UseOff      = metrics.UseOff
	UseDisabled = metrics.UseDisabled
	UseOn       = metrics.UseOn

	NoMetricDevice = metrics.NoDevice
)

// DeclareSubject declares a subject that this plugin publishes to the engine,
// from a plugin that runs in its own process. It MUST be called before Run, once
// for each subject. The Owner of the declaration is this plugin, and MUST be
// left empty or be its name. The engine refuses a subject that Ze itself or
// another plugin has, with one WARN line here.
func (p *Plugin) DeclareSubject(declaration SubjectDeclaration) (*Subject, error) {
	if declaration.Owner == "" {
		declaration.Owner = p.name
	}
	if declaration.Owner != p.name {
		return nil, errors.New("the owner of the subject is " + declaration.Owner + " and not this plugin, " + p.name)
	}
	subject, err := metrics.DeclareSubject(declaration)
	if err != nil {
		return nil, err
	}
	p.metricsPublisher().PublishSubjects(p.name)
	return subject, nil
}
