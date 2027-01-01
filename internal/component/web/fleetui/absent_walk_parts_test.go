// Design: docs/architecture/fleet-interface.md -- the parts the registry walk serves in place of the sample's
// Related: absent_walk_test.go -- the walk, which leaves a part out, fails it, or gives it other values
// Related: absent_walk_places_test.go -- the places of an answer the walk judges
//
// One type answers every part but the estate part. It passes the sample's
// answers on, or answers an error, or answers other values.

package fleetui_test

import (
	"context"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

// walkEstatePart is the part no run leaves out: no route mounts without it.
const walkEstatePart = "estate"

// walkPartNames answers the kebab-case name of every part, in the order of the
// members of Parts.
func walkPartNames() []string {
	set := reflect.TypeFor[fleetui.Parts]()
	names := make([]string, 0, set.NumField())
	for field := range set.Fields() {
		names = append(names, walkPartName(field.Name))
	}

	return names
}

// walkPartName answers the name of a part's not-available class from the name
// of its interface: "InventoryHealthPart" is "inventory-health". The event
// part is the one whose name is a plural.
func walkPartName(member string) string {
	if member == "EventPart" {
		return "events"
	}

	var name strings.Builder
	for index, letter := range strings.TrimSuffix(member, "Part") {
		if letter >= 'A' && letter <= 'Z' {
			if index > 0 {
				name.WriteByte('-')
			}
			letter += 'a' - 'A'
		}
		name.WriteRune(letter)
	}

	return name.String()
}

// walkSetPart answers a copy of parts whose member name is part, or nobody
// when part is nil.
func walkSetPart(parts *fleetui.Parts, name string, part *walkPart) *fleetui.Parts {
	set := *parts
	member := reflect.ValueOf(&set).Elem().Field(slices.Index(walkPartNames(), name))
	if part == nil {
		member.SetZero()
	} else {
		member.Set(reflect.ValueOf(part))
	}

	return &set
}

// walkMode is what a walkPart does with an answer of the part it stands for.
type walkMode uint8

const (
	// walkPasses passes the answer on, with the values walkFill gives.
	walkPasses walkMode = iota
	// walkChanges answers other values.
	walkChanges
	// walkFails answers errWalkPart.
	walkFails
)

// The words of errWalkPart, which a page shows: the problem, why and the fix.
const (
	walkFailedWords = "The walk stopped this part."
	walkFailedWhy   = "The registry walk makes one part fail."
	walkFailedFix   = "ze show doctor"
)

// errWalkPart is what a failing part answers to every question.
var errWalkPart = opererr.New(walkFailedWords, walkFailedWhy, walkFailedFix)

// walkAsked records the parts one request asked a question of. Safe for
// concurrent use.
type walkAsked struct {
	mu    sync.Mutex
	parts map[string]bool
}

// walkAskedKey is the context key of the walkAsked of a request.
type walkAskedKey struct{}

// walkUnchanged records each value a changed part answered as the part it
// stands for did. Safe for concurrent use.
type walkUnchanged struct {
	mu     sync.Mutex
	fields map[string]bool
}

// walkPart answers every part but the estate part, from the answers of whole.
// Safe for concurrent use.
type walkPart struct {
	whole *fleetui.Parts
	name  string
	mode  walkMode
	// quiet is a device with no open alarm and no active task. Every alarm
	// and every task of a changed activity part is about it, so the good news
	// of one device and the bad news of another both change.
	quiet     string
	unchanged *walkUnchanged
}

// walkSetPart puts a walkPart in any member by reflection, so the compiler has
// to be asked here whether it answers every one.
var _ interface {
	fleetui.ViewsPart
	fleetui.LabelEditPart
	fleetui.InventoryHealthPart
	fleetui.LatestSamplePart
	fleetui.RelayGrantPart
	fleetui.AssignmentPart
	fleetui.HistoryPart
	fleetui.ActivityPart
	fleetui.DeviceConfigPart
	fleetui.ConfigHistoryPart
	fleetui.DivergencePart
	fleetui.RolloutPart
	fleetui.TemplatePart
	fleetui.AccessPart
	fleetui.SettingsPart
	fleetui.DeviceViewPart
	fleetui.EventPart
} = (*walkPart)(nil)

// walkAnswerOf answers a question of part as its mode says. ask puts the
// question to the part it stands for.
func walkAnswerOf[T any](ctx context.Context, part *walkPart, method string, ask func() (T, error)) (T, error) {
	if asked, recording := ctx.Value(walkAskedKey{}).(*walkAsked); recording {
		asked.mu.Lock()
		asked.parts[part.name] = true
		asked.mu.Unlock()
	}

	var none T
	if part.mode == walkFails {
		return none, errWalkPart
	}

	answer, err := ask()
	if err != nil {
		return none, err
	}
	walkFill(&answer)
	if part.mode == walkPasses {
		return answer, nil
	}

	var changed T
	first, second := reflect.ValueOf(&answer).Elem(), reflect.ValueOf(&changed).Elem()
	second.Set(walkOther(first))
	part.place(&answer, &changed)

	same := walkSame(method, first, second)
	part.unchanged.mu.Lock()
	for _, field := range same {
		part.unchanged.fields[field] = true
	}
	part.unchanged.mu.Unlock()

	return changed, nil
}

// walkFill gives a value to each fact the sample leaves empty everywhere, so
// that the loss of its column can be seen: the detail of a health component,
// in a report that has none, and the default of the saved filters. answer
// points to an answer of any type. It copies what it changes.
func walkFill(answer any) {
	switch held := answer.(type) {
	case *map[string]fleetui.InventoryHealth:
		filled := maps.Clone(*held)
		for name := range filled {
			fact := filled[name]
			if len(fact.Health) == 0 {
				continue
			}
			if slices.ContainsFunc(fact.Health, func(component fleetui.HealthComponent) bool { return component.Detail != "" }) {
				continue
			}
			fact.Health = slices.Clone(fact.Health)
			fact.Health[0].Detail = "answers in time"
			filled[name] = fact
		}
		*held = filled
	case *[]fleetui.SavedFilter:
		if len(*held) == 0 {
			return
		}
		if slices.ContainsFunc(*held, func(filter fleetui.SavedFilter) bool { return filter.Default }) {
			return
		}
		filled := slices.Clone(*held)
		target := 0
		if len(filled) > 1 {
			target = 1
		}
		filled[target].Default = true
		*held = filled
	}
}

// walkAssigned answers the fact of a group or a template named name, or None for
// no name.
func walkAssigned(name string) fleetui.Fact[string] {
	if name == "" {
		return fleetui.None[string]()
	}

	return fleetui.Given(name)
}

// place writes the changed values that must fit the rest of the estate: the
// device of an alarm and of a task, and a version, a group and a template,
// which stay values some device has, because a group address holds them.
// answer and changed point to values of one type.
func (part *walkPart) place(answer, changed any) {
	switch first := answer.(type) {
	case *fleetui.AlarmPage:
		if other, held := changed.(*fleetui.AlarmPage); held {
			for index := range other.Alarms {
				other.Alarms[index].Device = part.quiet
			}
		}
	case *fleetui.TasksAnswer:
		if other, held := changed.(*fleetui.TasksAnswer); held {
			for index := range first.Tasks {
				other.Tasks[index].Devices = part.targets(first.Tasks[index].Devices)
			}
		}
	case *fleetui.TaskDetail:
		if other, held := changed.(*fleetui.TaskDetail); held {
			other.Task.Devices = part.targets(first.Task.Devices)
		}
	case *map[string]fleetui.InventoryHealth:
		if other, held := changed.(*map[string]fleetui.InventoryHealth); held {
			versions := walkRotated(*first, func(fact fleetui.InventoryHealth) string {
				version, _ := fact.Inventory.SoftwareVersion.Value()

				return version
			})
			for name, version := range versions {
				fact := (*other)[name]
				fact.Inventory.SoftwareVersion = fleetui.Given(version)
				(*other)[name] = fact
			}
		}
	case *map[string]fleetui.Assignment:
		if other, held := changed.(*map[string]fleetui.Assignment); held {
			groups := walkRotated(*first, func(fact fleetui.Assignment) string {
				group, _ := fact.Group.Value()

				return group
			})
			templates := walkRotated(*first, func(fact fleetui.Assignment) string {
				template, _ := fact.Template.Value()

				return template
			})
			for name := range *first {
				(*other)[name] = fleetui.Assignment{Group: walkAssigned(groups[name]), Template: walkAssigned(templates[name])}
			}
		}
	}
}

// targets answers the devices of a changed task: the quiet device, or none
// when the task was about it alone.
func (part *walkPart) targets(devices []string) []string {
	if slices.Equal(devices, []string{part.quiet}) {
		return []string{}
	}

	return []string{part.quiet}
}

// walkRotated answers, for each device, the value of the next device by name
// whose value differs. Every value of the estate stays the value of a device,
// and no device keeps its own while two values exist.
func walkRotated[F any](facts map[string]F, read func(F) string) map[string]string {
	names := slices.Sorted(maps.Keys(facts))
	rotated := make(map[string]string, len(names))
	for index, name := range names {
		value := read(facts[name])
		rotated[name] = value
		for step := range names {
			next := read(facts[names[(index+step)%len(names)]])
			if next != value {
				rotated[name] = next
				break
			}
		}
	}

	return rotated
}

// walkKept names, by type, the fields a changed answer keeps, because an
// address or the shape of a page holds them. A list of one of these types
// keeps its rows, and any other list with items becomes empty.
var walkKept = map[reflect.Type][]string{
	reflect.TypeFor[fleetui.Alarm]():          {"ID", "HiddenBehindID"},
	reflect.TypeFor[fleetui.AlarmPage]():      {"HasMore", "Cursor"},
	reflect.TypeFor[fleetui.Task]():           {"ID"},
	reflect.TypeFor[fleetui.AuditEntry]():     {"ID"},
	reflect.TypeFor[fleetui.Rollout]():        {"Name"},
	reflect.TypeFor[fleetui.Template]():       {"Name"},
	reflect.TypeFor[fleetui.Interface]():      {"Name"},
	reflect.TypeFor[fleetui.Peer]():           {"Name"},
	reflect.TypeFor[fleetui.ConfigVersion]():  {"Version"},
	reflect.TypeFor[fleetui.TreeView]():       {"Name", "Levels"},
	reflect.TypeFor[fleetui.SavedFilter]():    {"Name", "Default"},
	reflect.TypeFor[fleetui.Series]():         {"Metric"},
	reflect.TypeFor[fleetui.DeviceConfig]():   {"Device"},
	reflect.TypeFor[fleetui.Divergence]():     {"Device"},
	reflect.TypeFor[fleetui.DiagnosticTool](): {"ID"},
}

// walkArrived reports whether a field says that a report arrived. A changed
// answer sets it: with it false, no page shows the facts beside it.
func walkArrived(field string) bool {
	return field == "Reported" || field == "HealthReported"
}

// walkFact is a fact of any type, whose fields are private: export_test.go
// shows the walk its value.
type walkFact interface {
	WalkValue() (any, bool)
	WalkGiven(value any) any
}

// walkOther answers a value of the same type in which every field differs from
// value, but for the kept ones. An empty list gets one item, and a fact is
// given another value.
func walkOther(value reflect.Value) reflect.Value {
	switch held := value.Interface().(type) {
	case walkFact:
		fact, _ := held.WalkValue()

		return reflect.ValueOf(held.WalkGiven(walkOther(reflect.ValueOf(fact)).Interface()))
	case time.Time:
		if held.IsZero() {
			return reflect.ValueOf(time.Date(2026, time.November, 1, 6, 0, 0, 0, time.UTC))
		}

		return reflect.ValueOf(held.Add(-90 * time.Minute))
	case time.Duration:
		return reflect.ValueOf(held + 2*time.Hour)
	case netip.Addr:
		if !held.IsValid() {
			return reflect.ValueOf(netip.AddrFrom4([4]byte{192, 0, 2, 77}))
		}

		return reflect.ValueOf(held.Next())
	case netip.Prefix:
		return reflect.ValueOf(netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 2, 77}), 32))
	}

	other := reflect.New(value.Type()).Elem()

	// The kinds below are those the answers are made of. Another kind is an
	// answer this file does not know how to change.
	//exhaustive:ignore
	switch value.Kind() {
	case reflect.String:
		if value.Len() == 0 {
			other.SetString("other")
		} else {
			other.SetString(value.String() + " two")
		}
	case reflect.Bool:
		other.SetBool(!value.Bool())
	case reflect.Int:
		other.SetInt(value.Int()*2 + 3)
	case reflect.Uint8:
		// An enum: one of its first two states.
		other.SetUint(1)
		if value.Uint() == 1 {
			other.SetUint(2)
		}
	case reflect.Uint32:
		other.SetUint(value.Uint() + 3)
	case reflect.Uint64:
		// Enough to change a size and a rate as they are written, and the
		// share of a total.
		other.SetUint(value.Uint() + 3_000_000_000)
	case reflect.Float64:
		other.SetFloat(value.Float()/2 + 7.3)
	case reflect.Struct:
		walkOtherStruct(value, other)
	case reflect.Slice:
		walkOtherSlice(value, other)
	case reflect.Map:
		other.Set(reflect.MakeMap(value.Type()))
		for _, key := range value.MapKeys() {
			other.SetMapIndex(key, walkOther(value.MapIndex(key)))
		}
	default:
		panic("BUG: fleetui: the registry walk cannot change a value of the type " + value.Type().String())
	}

	return other
}

// walkOtherStruct fills other with the changed fields of value.
func walkOtherStruct(value, other reflect.Value) {
	kept := walkKept[value.Type()]
	for index := range value.NumField() {
		name := value.Type().Field(index).Name
		switch {
		case slices.Contains(kept, name):
			other.Field(index).Set(value.Field(index))
		case walkArrived(name):
			other.Field(index).SetBool(true)
		default:
			other.Field(index).Set(walkOther(value.Field(index)))
		}
	}
}

// walkOtherSlice fills other with one item for an empty list, with the changed
// items of a list that keeps its rows, and with none for any other list.
func walkOtherSlice(value, other reflect.Value) {
	item := value.Type().Elem()
	if value.Len() == 0 {
		other.Set(reflect.Append(other, walkOther(reflect.Zero(item))))
		return
	}

	other.Set(reflect.MakeSlice(value.Type(), 0, value.Len()))
	if _, keeps := walkKept[item]; !keeps {
		return
	}
	for index := range value.Len() {
		other.Set(reflect.Append(other, walkOther(value.Index(index))))
	}
}

// walkSame answers the path of every field that is the same in both answers of
// one question, but for the kept ones.
func walkSame(path string, first, second reflect.Value) []string {
	same := []string{}

	if fact, held := reflect.TypeAssert[walkFact](first); held {
		other, fits := reflect.TypeAssert[walkFact](second)
		if !fits {
			panic("BUG: fleetui: the registry walk compares two answers of different types")
		}
		value, given := fact.WalkValue()
		changed, changedGiven := other.WalkValue()
		if given != changedGiven {
			return same
		}

		return walkSame(path, reflect.ValueOf(value), reflect.ValueOf(changed))
	}

	// A scalar is compared below, and so is a struct of another package, such
	// as a time, which is one value.
	//exhaustive:ignore
	switch first.Kind() {
	case reflect.Struct:
		if first.Type().PkgPath() != reflect.TypeFor[fleetui.Alarm]().PkgPath() {
			break
		}
		for index := range first.NumField() {
			name := first.Type().Field(index).Name
			if slices.Contains(walkKept[first.Type()], name) || walkArrived(name) {
				continue
			}
			same = append(same, walkSame(path+"."+name, first.Field(index), second.Field(index))...)
		}

		return same
	case reflect.Slice:
		if first.Len() != second.Len() {
			return same
		}
		if first.Len() == 0 {
			return []string{path}
		}
		for index := range first.Len() {
			same = append(same, walkSame(path+"[]", first.Index(index), second.Index(index))...)
		}

		return same
	case reflect.Map:
		for _, key := range first.MapKeys() {
			same = append(same, walkSame(path+"[]", first.MapIndex(key), second.MapIndex(key))...)
		}

		return same
	}

	if first.Interface() == second.Interface() {
		same = append(same, path)
	}

	return same
}

// The questions of every part, in the order of Parts. A question about one
// device of a device-fact part is answered from the batch, so both answer the
// same facts.

func (part *walkPart) TreeViews(ctx context.Context) ([]fleetui.TreeView, error) {
	return walkAnswerOf(ctx, part, "TreeViews", func() ([]fleetui.TreeView, error) {
		return part.whole.TreeViews(ctx)
	})
}

func (part *walkPart) SavedFilters(ctx context.Context) ([]fleetui.SavedFilter, error) {
	return walkAnswerOf(ctx, part, "SavedFilters", func() ([]fleetui.SavedFilter, error) {
		return part.whole.SavedFilters(ctx)
	})
}

// The walk sends no request that writes, so each write refuses.

func (*walkPart) SaveFilter(context.Context, string, string) error { return errWalkPart }

func (*walkPart) RenameFilter(context.Context, string, string) error { return errWalkPart }

func (*walkPart) RemoveFilter(context.Context, string) error { return errWalkPart }

func (*walkPart) SetDefaultFilter(context.Context, string) error { return errWalkPart }

func (*walkPart) SetLabel(context.Context, []string, fleetui.Label) (fleetui.LabelEdit, error) {
	return fleetui.LabelEdit{}, errWalkPart
}

func (*walkPart) RemoveLabel(context.Context, []string, string) (fleetui.LabelEdit, error) {
	return fleetui.LabelEdit{}, errWalkPart
}

func (part *walkPart) PendingChanges(ctx context.Context) (int, error) {
	return walkAnswerOf(ctx, part, "PendingChanges", func() (int, error) {
		return part.whole.PendingChanges(ctx)
	})
}

func (part *walkPart) DropUndeclaredLabelEdits(ctx context.Context) ([]string, error) {
	return walkAnswerOf(ctx, part, "DropUndeclaredLabelEdits", func() ([]string, error) {
		return part.whole.DropUndeclaredLabelEdits(ctx)
	})
}

func (part *walkPart) InventoryHealth(ctx context.Context) (map[string]fleetui.InventoryHealth, error) {
	return walkAnswerOf(ctx, part, "InventoryHealth", func() (map[string]fleetui.InventoryHealth, error) {
		return part.whole.InventoryHealth(ctx)
	})
}

func (part *walkPart) InventoryHealthOf(ctx context.Context, name string) (fleetui.InventoryHealth, error) {
	facts, err := part.InventoryHealth(ctx)

	return facts[name], err
}

func (part *walkPart) LatestSamples(ctx context.Context) (map[string]fleetui.LatestSample, error) {
	return walkAnswerOf(ctx, part, "LatestSamples", func() (map[string]fleetui.LatestSample, error) {
		return part.whole.LatestSamples(ctx)
	})
}

func (part *walkPart) LatestSampleOf(ctx context.Context, name string) (fleetui.LatestSample, error) {
	facts, err := part.LatestSamples(ctx)

	return facts[name], err
}

func (part *walkPart) RelayGrants(ctx context.Context) (map[string]fleetui.RelayGrant, error) {
	return walkAnswerOf(ctx, part, "RelayGrants", func() (map[string]fleetui.RelayGrant, error) {
		return part.whole.RelayGrants(ctx)
	})
}

func (part *walkPart) RelayGrantOf(ctx context.Context, name string) (fleetui.RelayGrant, error) {
	facts, err := part.RelayGrants(ctx)

	return facts[name], err
}

func (part *walkPart) Assignments(ctx context.Context) (map[string]fleetui.Assignment, error) {
	return walkAnswerOf(ctx, part, "Assignments", func() (map[string]fleetui.Assignment, error) {
		return part.whole.Assignments(ctx)
	})
}

func (part *walkPart) AssignmentOf(ctx context.Context, name string) (fleetui.Assignment, error) {
	facts, err := part.Assignments(ctx)

	return facts[name], err
}

func (part *walkPart) DeviceSeries(
	ctx context.Context, device string, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int,
) (fleetui.Series, error) {
	return walkAnswerOf(ctx, part, "DeviceSeries", func() (fleetui.Series, error) {
		return part.whole.DeviceSeries(ctx, device, metric, span, maxPoints)
	})
}

func (part *walkPart) SetSeries(
	ctx context.Context, set fleetui.DeviceSet, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int,
) (fleetui.Series, error) {
	return walkAnswerOf(ctx, part, "SetSeries", func() (fleetui.Series, error) {
		return part.whole.SetSeries(ctx, set, metric, span, maxPoints)
	})
}

func (part *walkPart) HistoryUsage(ctx context.Context) (fleetui.HistoryUsage, error) {
	return walkAnswerOf(ctx, part, "HistoryUsage", func() (fleetui.HistoryUsage, error) {
		return part.whole.HistoryUsage(ctx)
	})
}

func (part *walkPart) Alarms(ctx context.Context, cursor string) (fleetui.AlarmPage, error) {
	return walkAnswerOf(ctx, part, "Alarms", func() (fleetui.AlarmPage, error) {
		return part.whole.Alarms(ctx, cursor)
	})
}

func (part *walkPart) AlarmHistory(ctx context.Context, device string) (fleetui.AlarmHistory, error) {
	return walkAnswerOf(ctx, part, "AlarmHistory", func() (fleetui.AlarmHistory, error) {
		return part.whole.AlarmHistory(ctx, device)
	})
}

func (part *walkPart) Tasks(ctx context.Context) (fleetui.TasksAnswer, error) {
	return walkAnswerOf(ctx, part, "Tasks", func() (fleetui.TasksAnswer, error) {
		return part.whole.Tasks(ctx)
	})
}

func (part *walkPart) Task(ctx context.Context, id, cursor string) (fleetui.TaskDetail, error) {
	return walkAnswerOf(ctx, part, "Task", func() (fleetui.TaskDetail, error) {
		return part.whole.Task(ctx, id, cursor)
	})
}

func (part *walkPart) CanCancelTask(ctx context.Context) (bool, error) {
	return walkAnswerOf(ctx, part, "CanCancelTask", func() (bool, error) {
		return part.whole.CanCancelTask(ctx)
	})
}

func (part *walkPart) CancelTask(ctx context.Context, id string) (fleetui.Task, error) {
	return walkAnswerOf(ctx, part, "CancelTask", func() (fleetui.Task, error) {
		return part.whole.CancelTask(ctx, id)
	})
}

func (part *walkPart) CanRetryTask(ctx context.Context) (bool, error) {
	return walkAnswerOf(ctx, part, "CanRetryTask", func() (bool, error) {
		return part.whole.CanRetryTask(ctx)
	})
}

func (part *walkPart) RetryTask(ctx context.Context, id string) (fleetui.TaskActionResult, error) {
	return walkAnswerOf(ctx, part, "RetryTask", func() (fleetui.TaskActionResult, error) {
		return part.whole.RetryTask(ctx, id)
	})
}

func (part *walkPart) DiagnosticTools(ctx context.Context) ([]fleetui.DiagnosticTool, error) {
	return walkAnswerOf(ctx, part, "DiagnosticTools", func() ([]fleetui.DiagnosticTool, error) {
		return part.whole.DiagnosticTools(ctx)
	})
}

func (part *walkPart) RunDiagnostic(ctx context.Context, tool string, devices []string) (fleetui.Task, error) {
	return walkAnswerOf(ctx, part, "RunDiagnostic", func() (fleetui.Task, error) {
		return part.whole.RunDiagnostic(ctx, tool, devices)
	})
}

func (part *walkPart) DeviceConfig(ctx context.Context, device string) (fleetui.DeviceConfig, error) {
	return walkAnswerOf(ctx, part, "DeviceConfig", func() (fleetui.DeviceConfig, error) {
		return part.whole.DeviceConfig(ctx, device)
	})
}

func (part *walkPart) ConfigVersions(ctx context.Context, device string) (fleetui.ConfigVersions, error) {
	return walkAnswerOf(ctx, part, "ConfigVersions", func() (fleetui.ConfigVersions, error) {
		return part.whole.ConfigVersions(ctx, device)
	})
}

func (part *walkPart) ConfigVersion(ctx context.Context, device, version string) (fleetui.VersionDetail, error) {
	return walkAnswerOf(ctx, part, "ConfigVersion", func() (fleetui.VersionDetail, error) {
		return part.whole.ConfigVersion(ctx, device, version)
	})
}

func (part *walkPart) AuditEntries(ctx context.Context, query fleetui.AuditQuery) (fleetui.AuditPage, error) {
	return walkAnswerOf(ctx, part, "AuditEntries", func() (fleetui.AuditPage, error) {
		return part.whole.AuditEntries(ctx, query)
	})
}

func (part *walkPart) Divergence(ctx context.Context, device string) (fleetui.Divergence, error) {
	return walkAnswerOf(ctx, part, "Divergence", func() (fleetui.Divergence, error) {
		return part.whole.Divergence(ctx, device)
	})
}

func (part *walkPart) Rollouts(ctx context.Context) ([]fleetui.Rollout, error) {
	return walkAnswerOf(ctx, part, "Rollouts", func() ([]fleetui.Rollout, error) {
		return part.whole.Rollouts(ctx)
	})
}

func (part *walkPart) Rollout(ctx context.Context, name string) (fleetui.RolloutDetail, error) {
	return walkAnswerOf(ctx, part, "Rollout", func() (fleetui.RolloutDetail, error) {
		return part.whole.Rollout(ctx, name)
	})
}

func (part *walkPart) Templates(ctx context.Context) ([]fleetui.Template, error) {
	return walkAnswerOf(ctx, part, "Templates", func() ([]fleetui.Template, error) {
		return part.whole.Templates(ctx)
	})
}

func (part *walkPart) AccessProfiles(ctx context.Context) ([]fleetui.AccessProfile, error) {
	return walkAnswerOf(ctx, part, "AccessProfiles", func() ([]fleetui.AccessProfile, error) {
		return part.whole.AccessProfiles(ctx)
	})
}

func (part *walkPart) Settings(ctx context.Context) (fleetui.Settings, error) {
	return walkAnswerOf(ctx, part, "Settings", func() (fleetui.Settings, error) {
		return part.whole.Settings(ctx)
	})
}

func (part *walkPart) DeviceSystem(ctx context.Context, device string) (fleetui.DeviceSystem, error) {
	return walkAnswerOf(ctx, part, "DeviceSystem", func() (fleetui.DeviceSystem, error) {
		return part.whole.DeviceViewPart.DeviceSystem(ctx, device)
	})
}

func (part *walkPart) DeviceInterfaces(ctx context.Context, device string) ([]fleetui.Interface, error) {
	return walkAnswerOf(ctx, part, "DeviceInterfaces", func() ([]fleetui.Interface, error) {
		return part.whole.DeviceInterfaces(ctx, device)
	})
}

func (part *walkPart) DevicePeers(ctx context.Context, device string) ([]fleetui.Peer, error) {
	return walkAnswerOf(ctx, part, "DevicePeers", func() ([]fleetui.Peer, error) {
		return part.whole.DevicePeers(ctx, device)
	})
}

func (part *walkPart) DeviceFamilies(ctx context.Context, device string) ([]fleetui.FamilySummary, error) {
	return walkAnswerOf(ctx, part, "DeviceFamilies", func() ([]fleetui.FamilySummary, error) {
		return part.whole.DeviceFamilies(ctx, device)
	})
}

func (part *walkPart) DeviceAdjacencies(ctx context.Context, device string) ([]fleetui.ProtocolAdjacencies, error) {
	return walkAnswerOf(ctx, part, "DeviceAdjacencies", func() ([]fleetui.ProtocolAdjacencies, error) {
		return part.whole.DeviceAdjacencies(ctx, device)
	})
}

func (part *walkPart) DeviceLogs(ctx context.Context, device string) ([]fleetui.LogLine, error) {
	return walkAnswerOf(ctx, part, "DeviceLogs", func() ([]fleetui.LogLine, error) {
		return part.whole.DeviceLogs(ctx, device)
	})
}

func (part *walkPart) Console(ctx context.Context, device, command string) (fleetui.ConsoleAnswer, error) {
	return walkAnswerOf(ctx, part, "Console", func() (fleetui.ConsoleAnswer, error) {
		return part.whole.Console(ctx, device, command)
	})
}

// Subscribe refuses: the walk opens no event stream.
func (*walkPart) Subscribe(context.Context) (*fleetui.Subscription, error) {
	return nil, errWalkPart
}
