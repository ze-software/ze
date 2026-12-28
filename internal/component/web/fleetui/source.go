// Design: docs/architecture/fleet-interface.md -- the data source seam of the fleet interface
// Detail: source_devices.go -- the estate, the device facts, the views and the label edits
// Detail: source_history.go -- the sample history questions
// Detail: source_activity.go -- the alarm and task questions
// Detail: source_config.go -- the configuration, rollout, audit and administration questions
// Detail: source_views.go -- the questions only a device can answer, and the console
// Detail: source_events.go -- the live event subscription
// Detail: source_errors.go -- the failures a source reports, and how a page reads them
// Detail: source_parts.go -- the slot and the registration of each part, and the join of the device facts
// Related: viewer.go -- the viewer of a request, which a part reads from its context
//
// The fleet pages never read an estate themselves. They ask a set of parts, a
// Parts value, and a build registers each part once, from the package that
// answers it. Under the ze_fleet_ui_sample tag the sample estate registers as
// every part. Any other build that links this package registers the parts of
// the estate package, over the hub's own commands. The pages and their markup
// stay the same whoever answers a part.
//
// A source answers facts. Everything a page derives from them (the display
// state, the tree, a filtered and sorted page of a table, the counts on a
// card, a series reduced to the width of a chart) is computed in this package
// by pure functions, so the real source only has to supply facts.

package fleetui

// Parts is the data source of the fleet pages: a set with one member per part
// interface, one part per back end of the hub. A question asked of the set is
// answered by the member that declares it, except Devices, Device and
// DeviceSystem: the set answers these itself, and joins the facts of the four
// device-fact parts by the device's name (source_parts.go). Each method names
// the pages that ask it and the fleet spec expected to answer it for real.
//
// A build fills the set by registering each part (source_parts.go), and
// NewRoutes takes one filled by its caller. A nil member is a part nobody
// answers. A nil ViewsPart, InventoryHealthPart, LatestSamplePart,
// RelayGrantPart, AssignmentPart, HistoryPart, ActivityPart, DeviceConfigPart,
// ConfigHistoryPart, DivergencePart, RolloutPart, TemplatePart, AccessPart,
// SettingsPart or DeviceViewPart shows as not available on every page that uses
// it, and one that fails shows its error there (partFact). A filter, a sort, a
// menu of values, a tree level and the Software card over a missing part do not
// say so yet. A nil LabelEditPart shows as not available in the dialog of
// a label edit, and over a nil EventPart the event stream answers 503 and the
// pages work without live updates. Only a nil EstatePart is refused, and keeps
// the routes from mounting. A set MUST NOT change once it is served, because
// requests read it without a lock.
//
// Two optional interfaces are looked for, each on one member: Stepper on
// EventPart, and SampleSource on EstatePart.
//
// The implementation of a part MUST be safe for concurrent use: every request
// calls it from its own goroutine. Every answer MUST be the caller's own copy,
// holding no slice or map the source still writes to. Every slice or map answer is
// bounded by the constant its method names, and a source MUST NOT answer more.
//
// No method takes the name of an account. A part whose answer depends on one
// MUST read the viewer from ctx (ViewerOf) and return its error when there is
// none. The sample source reads no viewer: its estate is invented and the same
// for every account.
//
// When a source cannot answer, it MUST return an operator error
// (internal/core/opererr) wrapping one of the errors of source_errors.go where
// one fits, and MUST NOT return an empty answer in its place, because the page
// shows the error text to the operator as it is.
type Parts struct {
	EstatePart
	ViewsPart
	LabelEditPart
	InventoryHealthPart
	LatestSamplePart
	RelayGrantPart
	AssignmentPart
	HistoryPart
	ActivityPart
	DeviceConfigPart
	ConfigHistoryPart
	DivergencePart
	RolloutPart
	TemplatePart
	AccessPart
	SettingsPart
	DeviceViewPart
	EventPart
}
