// Design: docs/architecture/container/runtime.md -- the supervisor: the desired set, container state and the seams it drives

package container

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// eventLog records, in order, what the fakes of this package were asked to
// do, so a test asserts the order of a start and an end. Safe for concurrent
// use.
type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) add(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *eventLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

// fakeStore is an image store that answers what the test set. Safe for
// concurrent use.
type fakeStore struct {
	mu       sync.Mutex
	answer   Resolution
	resolves int
	// requests holds every request the store was asked to resolve, in order.
	requests []ResolveRequest
}

func (f *fakeStore) setAnswer(answer Resolution) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = answer
}

func (f *fakeStore) Resolve(_ context.Context, request ResolveRequest) (Resolution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolves++
	f.requests = append(f.requests, request)
	return f.answer, nil
}

// requested answers the requests the store was asked to resolve.
func (f *fakeStore) requested() []ResolveRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

func (f *fakeStore) Hold(string, Ready) func() {
	return func() {}
}

// storeFactoryOf answers the factory that hands the supervisor store.
func storeFactoryOf(store Store) StoreFactory {
	return func(StoreNotices) Store { return store }
}

// fakeLibrary is a runtime library that creates nothing and records each
// step in events.
//
// The steps of a stop go to stops, a log of their own, "signal NAME NUMBER"
// and "kill NAME", so the tests of the start order read events unchanged. A
// container of a library with ignoresStop set outlives every signal and ends
// only when it is killed; otherwise it ends at its first signal. sweep answers
// leftovers.
type fakeLibrary struct {
	events           *eventLog
	initProcess      int
	networkNamespace string
	ignoresStop      bool
	stops            eventLog
	leftovers        []leftover
	// eventsResult and eventsErr are returned by fakeCreated.events.
	eventsMu     sync.Mutex
	eventsResult cgroupEvents
	eventsErr    error
}

func (f *fakeLibrary) setEvents(ev cgroupEvents, err error) {
	f.eventsMu.Lock()
	defer f.eventsMu.Unlock()
	f.eventsResult = ev
	f.eventsErr = err
}

func (f *fakeLibrary) sweep() []leftover {
	f.events.add("sweep")
	return f.leftovers
}

func (f *fakeLibrary) create(_ context.Context, request *startRequest) (createdContainer, error) {
	f.events.add("create " + request.instance.name)
	return &fakeCreated{library: f, name: request.instance.name, exited: make(chan struct{})}, nil
}

// creates answers how many containers the library was asked to create.
func (f *fakeLibrary) creates() int {
	count := 0
	for _, event := range f.events.all() {
		if len(event) >= len("create ") && event[:len("create ")] == "create " {
			count++
		}
	}
	return count
}

// fakeCreated is one container of fakeLibrary. Its init "exits" when it is
// killed: wait blocks until kill closed exited, and answers the code a kill
// gives, 128 plus SIGKILL.
type fakeCreated struct {
	library  *fakeLibrary
	name     string
	exited   chan struct{}
	killOnce sync.Once
}

func (c *fakeCreated) wait() (int, error) {
	<-c.exited
	return 137, nil
}

func (c *fakeCreated) kill() error {
	c.library.stops.add("kill " + c.name)
	c.killOnce.Do(func() { close(c.exited) })
	return nil
}

func (c *fakeCreated) signal(sig syscall.Signal) error {
	c.library.stops.add("signal " + c.name + " " + strconv.Itoa(int(sig)))
	if !c.library.ignoresStop {
		c.killOnce.Do(func() { close(c.exited) })
	}
	return nil
}

func (c *fakeCreated) initProcessID() int           { return c.library.initProcess }
func (c *fakeCreated) networkNamespacePath() string { return c.library.networkNamespace }

func (c *fakeCreated) release() error {
	c.library.events.add("release " + c.name)
	return nil
}

func (c *fakeCreated) events() (cgroupEvents, error) {
	c.library.eventsMu.Lock()
	defer c.library.eventsMu.Unlock()
	return c.library.eventsResult, c.library.eventsErr
}

func (c *fakeCreated) destroy() error {
	c.library.events.add("destroy " + c.name)
	return nil
}

// configOf answers a config holding instances as they are, with no rule
// applied: the tests of this file drive the supervisor past the rule set. An
// instance that states no limit or stop timeout takes the defaults the parser
// gives one, as every configured container carries all mandatory bounds.
func configOf(instances ...instanceConfig) containerConfig {
	for i := range instances {
		if instances[i].stopTimeout == 0 {
			instances[i].stopTimeout = stopTimeoutSecondsDefault * time.Second
		}
		if instances[i].memoryMiB == 0 {
			instances[i].memoryMiB = memoryMiBDefault
		}
		if instances[i].sharedMemoryMiB == 0 {
			instances[i].sharedMemoryMiB = sharedMemoryMiBDefault
		}
		if instances[i].cpuPercent == 0 {
			instances[i].cpuPercent = cpuPercentDefault
		}
		if instances[i].processLimit == 0 {
			instances[i].processLimit = processLimitDefault
		}
		if instances[i].restart == restartPolicyUnspecified {
			instances[i].restart = restartPolicyOnFailure
		}
		if instances[i].log == logModeUnspecified {
			instances[i].log = logModeBuffer
		}
	}
	return containerConfig{instances: instances}
}

// readyImage is a store answer for an image the store holds.
func readyImage() Ready {
	return Ready{
		Digest:         "sha256:0000000000000000000000000000000000000000000000000000000000000001",
		ImageFolder:    "/store/image",
		WritableFolder: "/store/layer",
	}
}

// TestStoreAbsentThenPresentStartsTheContainer proves the wiring of the image
// store seam, in both directions. The store answers that the image is
// absent: the container takes the waiting-image state, which is no error,
// and nothing is created. The store then reports the image present: the
// container that waited is started and named in the answer.
//
// Method: a store whose answer the test sets, and a library that records
// what it is asked to create.
func TestStoreAbsentThenPresentStartsTheContainer(t *testing.T) {
	const reference = "docker.io/library/redis:7"
	ctx := context.Background()
	events := &eventLog{}
	store := &fakeStore{}
	store.setAnswer(Absent{Reference: reference, Reason: AbsentNeverFetched})
	library := &fakeLibrary{events: events, initProcess: 4242, networkNamespace: "/proc/4242/ns/net"}
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	state, err := sup.start(ctx, "web")

	if err != nil {
		t.Fatalf("a start with an absent image answered %v, want the waiting-image state and no error", err)
	}
	if state != StateWaitingImage {
		t.Fatalf("a start with an absent image answered state %s, want %s", state, StateWaitingImage)
	}
	if held, known := sup.state("web"); !known || held != StateWaitingImage {
		t.Errorf("the container holds state %s (known=%v), want %s", held, known, StateWaitingImage)
	}
	if library.creates() != 0 {
		t.Fatalf("the library created %d containers while the image is absent, want 0", library.creates())
	}

	store.setAnswer(readyImage())

	if started := sup.ImagePresent(ctx, "docker.io/library/other:1"); len(started) != 0 {
		t.Fatalf("a notice for another image started %v, want none", started)
	}
	if library.creates() != 0 {
		t.Fatalf("a notice for another image created %d containers, want 0", library.creates())
	}

	started := sup.ImagePresent(ctx, reference)

	if !slices.Equal(started, []string{"web"}) {
		t.Fatalf("the present notice answered %v, want the container that waited: [web]", started)
	}
	if library.creates() != 1 {
		t.Errorf("the library created %d containers after the present notice, want 1", library.creates())
	}
	if held, known := sup.state("web"); !known || held != StateRunning {
		t.Errorf("the container holds state %s (known=%v) after the present notice, want %s", held, known, StateRunning)
	}
}

// TestStartResolvesTheConfiguredImage proves the supervisor asks the store
// for the image the container's config names: the image leaf, parsed through
// the one rule set, is the request's reference, beside the container's name.
//
// Method: a container parsed from a delivery, started over a store that
// records each request and answers the image absent, so nothing is created.
//
// MUTATION: send ResolveRequest{Instance: name} from startLocked and the
// request carries no reference, which the real store refuses as a container
// whose configuration names no image.
func TestStartResolvesTheConfiguredImage(t *testing.T) {
	const reference = "ghcr.io/ze/probe:1.0"
	cfg, _, err := parseContainerSections(containerSections(
		`{"container":{"instance":{"web":{"image":"` + reference + `"}}}}`))
	if err != nil {
		t.Fatalf("the delivery was refused: %v", err)
	}
	store := &fakeStore{}
	store.setAnswer(Absent{Reference: reference, Reason: AbsentNeverFetched})
	library := &fakeLibrary{events: &eventLog{}}
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("the start answered %v, want the waiting-image state and no error", err)
	}

	want := []ResolveRequest{{Instance: "web", Reference: reference}}
	got := store.requested()
	if len(got) != len(want) {
		t.Fatalf("the store was asked %d resolves, want %d", len(got), len(want))
	}
	if got[0].Instance != want[0].Instance {
		t.Errorf("the request names container %q, want %q", got[0].Instance, want[0].Instance)
	}
	if got[0].Reference != want[0].Reference {
		t.Errorf("the request names image %q, want the configured %q", got[0].Reference, want[0].Reference)
	}
}

// TestChangedImageEndsTheWaitForTheOldOne proves a container waiting for one
// image stops waiting for it when its config names another: the wait is for
// a reference, and the notice of the new image would match nothing while the
// container still waited for the old one, so it would never start.
//
// Method: a container started over a store that answers its image absent,
// which leaves it waiting; the same container installed again with another
// image; then converge, which resolves only a container that does not wait.
//
// MUTATION: drop the image comparison from the waiting loop of install and
// the container keeps waiting, so converge asks the store nothing more.
func TestChangedImageEndsTheWaitForTheOldOne(t *testing.T) {
	const first, second = "ghcr.io/ze/probe:1.0", "ghcr.io/ze/probe:2.0"
	configOf := func(reference string) containerConfig {
		t.Helper()
		cfg, _, err := parseContainerSections(containerSections(
			`{"container":{"instance":{"web":{"image":"` + reference + `"}}}}`))
		if err != nil {
			t.Fatalf("the delivery naming %s was refused: %v", reference, err)
		}
		return cfg
	}
	store := &fakeStore{}
	store.setAnswer(Absent{Reference: first, Reason: AbsentNeverFetched})
	library := &fakeLibrary{events: &eventLog{}}
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	if err := sup.install(configOf(first)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("the start answered %v, want the waiting-image state and no error", err)
	}
	if !sup.isWaiting("web") {
		t.Fatal("the container does not wait for its absent image, so the test proves nothing")
	}

	store.setAnswer(Absent{Reference: second, Reason: AbsentNeverFetched})
	if err := sup.install(configOf(second)); err != nil {
		t.Fatalf("the install naming the second image failed: %v", err)
	}
	if sup.isWaiting("web") {
		t.Fatalf("the container still waits for %s after its config named %s", first, second)
	}
	sup.converge("web")

	got := store.requested()
	if len(got) != 2 {
		t.Fatalf("the store was asked %d resolves, want one for each image", len(got))
	}
	if got[1].Reference != second {
		t.Errorf("the second request names image %q, want the newly configured %q", got[1].Reference, second)
	}
}

// fakeClaim is a tunable claim that records its calls in events and refuses
// the claim with refusal while it is set.
type fakeClaim struct {
	events  *eventLog
	refusal error
}

func (c *fakeClaim) claim(context.Context) error {
	c.events.add("claim")
	return c.refusal
}

func (c *fakeClaim) release(context.Context) error {
	c.events.add("release-claim")
	return nil
}

// workerCount answers how many workers the supervisor holds.
func workerCount(sup *supervisor) int {
	sup.mu.Lock()
	defer sup.mu.Unlock()
	return len(sup.workers)
}

// TestTunablesAreClaimedBeforeEveryCreate proves the kernel tunable claim: a
// start claims the tunables before the library creates the container, whose
// network namespace the kernel builds under them; a refused claim refuses
// the create and fails the start with the claim's own fix; the claim is
// released once the config holds no enabled container, and only once.
//
// Method: the worker's own steps, converge and releaseTunablesWhenIdle, over
// a library and a claim that record each call in one log.
//
// MUTATION: create before the claim in createWithTunables and the order
// fails; drop the anyEnabled test from releaseTunablesWhenIdle and the claim
// is released while a container is enabled.
func TestTunablesAreClaimedBeforeEveryCreate(t *testing.T) {
	ctx := context.Background()
	events := &eventLog{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	library := &fakeLibrary{events: events, initProcess: 4242}
	claim := &fakeClaim{events: events}
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	sup.tunables = claim
	if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	sup.converge("web")

	if got, want := events.all(), []string{"claim", "create web", "release web"}; !slices.Equal(got, want) {
		t.Fatalf("a start made %v, want %v: the claim comes before the create", got, want)
	}
	sup.releaseTunablesWhenIdle()
	if slices.Contains(events.all(), "release-claim") {
		t.Fatalf("the claim was released while the config enables a container: %v", events.all())
	}
	if err := sup.stop(ctx, "web"); err != nil {
		t.Fatalf("the stop failed: %v", err)
	}

	if err := sup.install(configOf(instanceConfig{name: "web", enabled: false})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	sup.releaseTunablesWhenIdle()
	sup.releaseTunablesWhenIdle()
	released := 0
	for _, event := range events.all() {
		if event == "release-claim" {
			released++
		}
	}
	if released != 1 {
		t.Fatalf("the claim was released %d times once no container is enabled, want once: %v", released, events.all())
	}

	claim.refusal = noRuntime("db")
	if err := sup.install(configOf(instanceConfig{name: "db", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	creates := library.creates()
	sup.converge("db")
	if library.creates() != creates {
		t.Fatalf("a refused claim still created the container: %v", events.all())
	}
	if state, _ := sup.state("db"); state != StateRestarting {
		t.Fatalf("first refused claim left state %s, want %s", state, StateRestarting)
	}
	for range failedStartLimit - 1 {
		sup.mu.Lock()
		sup.meta["db"].retryTimer = nil
		sup.mu.Unlock()
		sup.converge("db")
	}
	if state, _ := sup.state("db"); state != StateFailed {
		t.Fatalf("fifth refused claim left state %s, want %s", state, StateFailed)
	}
	findings, err := sup.answerDoctorCheck("container-failed")
	if err != nil {
		t.Fatalf("check container-failed refused: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("the refused claim is reported as %v, want one finding", findings)
	}
	if findings[0].Fix != "set container instance db enabled false" {
		t.Errorf("the refused claim's finding has fix %q, want the claim's own", findings[0].Fix)
	}
}

// TestBootConfigureStartsNothingBeforeBegin proves the boot configure only
// installs: a worker's claim is a call to the engine, which refuses it before
// the startup handshake ended, so no worker exists until begin, and begin
// wakes one for each configured container.
//
// MUTATION: drop the started test from apply and the boot configure starts
// workers before begin.
func TestBootConfigureStartsNothingBeforeBegin(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	t.Cleanup(sup.close)

	if err := sup.apply(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if count := workerCount(sup); count != 0 {
		t.Fatalf("the boot configure started %d workers before begin, want 0", count)
	}

	sup.begin()

	if count := workerCount(sup); count != 1 {
		t.Fatalf("begin left %d workers, want one for the configured container", count)
	}
}

// blockingLibrary holds create open until releaseCreate is closed, signaling
// entered once a worker reached create.
type blockingLibrary struct {
	entered       chan struct{}
	releaseCreate chan struct{}
	enterOnce     sync.Once
	events        *eventLog
}

func (b *blockingLibrary) sweep() []leftover { return nil }

func (b *blockingLibrary) create(_ context.Context, request *startRequest) (createdContainer, error) {
	b.enterOnce.Do(func() { close(b.entered) })
	<-b.releaseCreate
	b.events.add("create " + request.instance.name)
	return &fakeCreated{library: &fakeLibrary{events: b.events}, name: request.instance.name, exited: make(chan struct{})}, nil
}

// TestApplyReturnsBeforeContainersStart proves apply installs the desired set
// and returns immediately while a container start is blocked in the runtime
// library.
//
// Method: begin first so apply wakes workers, block create on a channel, and
// require apply to return before unblocking create.
func TestApplyReturnsBeforeContainersStart(t *testing.T) {
	events := &eventLog{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	library := &blockingLibrary{
		entered:       make(chan struct{}),
		releaseCreate: make(chan struct{}),
		events:        events,
	}
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	sup.begin()
	t.Cleanup(func() {
		sup.close()
	})

	if err := sup.apply(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if _, configured := sup.instance("web"); !configured {
		t.Fatal("apply returned without recording the desired container")
	}
	select {
	case <-library.entered:
	case <-time.After(2 * time.Second):
		close(library.releaseCreate)
		t.Fatal("worker did not reach create while apply had already returned")
	}
	if sup.isRunning("web") {
		close(library.releaseCreate)
		t.Fatal("container reported running while create was still blocked")
	}

	close(library.releaseCreate)
	deadline := time.Now().Add(2 * time.Second)
	for !sup.isRunning("web") {
		if !time.Now().Before(deadline) {
			t.Fatal("container did not reach running after create was unblocked")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := sup.stop(context.Background(), "web"); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
}

type holdRecordingStore struct {
	events *eventLog
	ready  Ready
}

func (s *holdRecordingStore) Resolve(context.Context, ResolveRequest) (Resolution, error) {
	return s.ready, nil
}

func (s *holdRecordingStore) Hold(name string, _ Ready) func() {
	s.events.add("hold " + name)
	return func() {
		s.events.add("release-hold " + name)
	}
}

type failingCreateLibrary struct {
	events *eventLog
	err    error
}

func (f *failingCreateLibrary) sweep() []leftover { return nil }

func (f *failingCreateLibrary) create(_ context.Context, request *startRequest) (createdContainer, error) {
	f.events.add("create-fail " + request.instance.name)
	return nil, f.err
}

type holdRecordingParticipant struct {
	events     *eventLog
	createdErr error
}

func (p *holdRecordingParticipant) Name() string { return "network" }

func (p *holdRecordingParticipant) Contribute(context.Context, string) ([]FileMount, error) {
	return nil, nil
}

func (p *holdRecordingParticipant) Created(_ context.Context, call CreatedCall) error {
	p.events.add("created " + call.Instance)
	return p.createdErr
}

func (p *holdRecordingParticipant) Ended(_ context.Context, instance string) {
	p.events.add("ended " + instance)
}

// TestStoreResolutionIsHeldUntilCleanupEnds proves the supervisor holds the
// image store resolution from before create until after destroy and participant
// ended calls complete, on normal stop, create failure, and created-call
// failure paths.
func TestStoreResolutionIsHeldUntilCleanupEnds(t *testing.T) {
	ctx := context.Background()

	t.Run("stop after running", func(t *testing.T) {
		events := &eventLog{}
		store := &holdRecordingStore{events: events, ready: readyImage()}
		library := &fakeLibrary{events: events, initProcess: 101, networkNamespace: "/proc/101/ns/net"}
		participant := &holdRecordingParticipant{events: events}
		sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), []Participant{participant})
		if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(ctx, "web"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		if err := sup.stop(ctx, "web"); err != nil {
			t.Fatalf("stop failed: %v", err)
		}
		want := []string{
			"hold web",
			"create web",
			"created web",
			"release web",
			"destroy web",
			"ended web",
			"release-hold web",
		}
		if got := events.all(); !slices.Equal(got, want) {
			t.Fatalf("stop path events = %v, want %v", got, want)
		}
	})

	t.Run("create fails", func(t *testing.T) {
		events := &eventLog{}
		store := &holdRecordingStore{events: events, ready: readyImage()}
		library := &failingCreateLibrary{events: events, err: noRuntime("web")}
		sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
		if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(ctx, "web"); err == nil {
			t.Fatal("start succeeded unexpectedly when create failed")
		}
		want := []string{"hold web", "create-fail web", "release-hold web"}
		if got := events.all(); !slices.Equal(got, want) {
			t.Fatalf("create-failure path events = %v, want %v", got, want)
		}
	})

	t.Run("created call fails", func(t *testing.T) {
		events := &eventLog{}
		store := &holdRecordingStore{events: events, ready: readyImage()}
		library := &fakeLibrary{events: events, initProcess: 102, networkNamespace: "/proc/102/ns/net"}
		participant := &holdRecordingParticipant{events: events, createdErr: noRuntime("web")}
		sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), []Participant{participant})
		if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(ctx, "web"); err == nil {
			t.Fatal("start succeeded unexpectedly when created call failed")
		}
		want := []string{
			"hold web",
			"create web",
			"created web",
			"destroy web",
			"ended web",
			"release-hold web",
		}
		if got := events.all(); !slices.Equal(got, want) {
			t.Fatalf("created-call failure path events = %v, want %v", got, want)
		}
	})
}

// TestWithStoppedInstance proves WithStoppedInstance stops a running
// container and releases its hold before running work, restarts it only when
// it was running beforehand and work succeeded, and leaves a stopped container
// stopped.
func TestWithStoppedInstance(t *testing.T) {
	ctx := context.Background()

	t.Run("running instance stopped, work runs after release-hold, restarted", func(t *testing.T) {
		events := &eventLog{}
		store := &holdRecordingStore{events: events, ready: readyImage()}
		library := &fakeLibrary{events: events, initProcess: 201}
		sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
		if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(ctx, "web"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		restarted, err := sup.WithStoppedInstance(ctx, "web", func() error {
			events.add("work")
			return nil
		})
		if err != nil {
			t.Fatalf("WithStoppedInstance failed: %v", err)
		}
		if !restarted {
			t.Fatal("restarted = false, want true")
		}
		if !sup.isRunning("web") {
			t.Fatal("container is not running after WithStoppedInstance")
		}
		want := []string{
			"hold web",
			"create web",
			"release web",
			"destroy web",
			"release-hold web",
			"work",
			"hold web",
			"create web",
			"release web",
		}
		if got := events.all(); !slices.Equal(got, want) {
			t.Fatalf("events = %v, want %v", got, want)
		}
	})

	t.Run("stopped instance runs work and stays stopped", func(t *testing.T) {
		events := &eventLog{}
		store := &holdRecordingStore{events: events, ready: readyImage()}
		library := &fakeLibrary{events: events, initProcess: 202}
		sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
		if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		restarted, err := sup.WithStoppedInstance(ctx, "web", func() error {
			events.add("work")
			return nil
		})
		if err != nil {
			t.Fatalf("WithStoppedInstance failed: %v", err)
		}
		if restarted {
			t.Fatal("restarted = true, want false")
		}
		if sup.isRunning("web") {
			t.Fatal("stopped container was started unexpectedly")
		}
		want := []string{"work"}
		if got := events.all(); !slices.Equal(got, want) {
			t.Fatalf("events = %v, want %v", got, want)
		}
	})

	t.Run("failed work does not restart running instance", func(t *testing.T) {
		events := &eventLog{}
		store := &holdRecordingStore{events: events, ready: readyImage()}
		library := &fakeLibrary{events: events, initProcess: 203}
		sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
		if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(ctx, "web"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		workErr := noRuntime("web")
		restarted, err := sup.WithStoppedInstance(ctx, "web", func() error {
			events.add("work-fail")
			return workErr
		})
		if err == nil {
			t.Fatal("WithStoppedInstance succeeded unexpectedly when work failed")
		}
		if restarted {
			t.Fatal("restarted = true after failed work, want false")
		}
		if sup.isRunning("web") {
			t.Fatal("container restarted after failed work")
		}
		want := []string{
			"hold web",
			"create web",
			"release web",
			"destroy web",
			"release-hold web",
			"work-fail",
		}
		if got := events.all(); !slices.Equal(got, want) {
			t.Fatalf("events = %v, want %v", got, want)
		}
	})
}

// gatedLibrary is a fakeLibrary whose creates wait until proceed is closed,
// so a test commits a config while a start is in progress. entered carries
// the config of each create as it is asked for, and destroyed one value for
// each container destroyed. Both hold more than any test here makes.
type gatedLibrary struct {
	fake      *fakeLibrary
	entered   chan instanceConfig
	proceed   chan struct{}
	openOnce  sync.Once
	destroyed chan struct{}
}

func newGatedLibrary() *gatedLibrary {
	return &gatedLibrary{
		fake:      &fakeLibrary{events: &eventLog{}, initProcess: 4242},
		entered:   make(chan instanceConfig, 16),
		proceed:   make(chan struct{}),
		destroyed: make(chan struct{}, 16),
	}
}

// open lets the create in progress and every later one go on.
func (g *gatedLibrary) open() { g.openOnce.Do(func() { close(g.proceed) }) }

func (g *gatedLibrary) sweep() []leftover { return nil }

func (g *gatedLibrary) create(ctx context.Context, request *startRequest) (createdContainer, error) {
	g.entered <- request.instance
	<-g.proceed
	created, err := g.fake.create(ctx, request)
	if err != nil {
		return nil, err
	}
	return &gatedCreated{createdContainer: created, destroyed: g.destroyed}, nil
}

// gatedCreated is a container of gatedLibrary, which reports its destroy.
type gatedCreated struct {
	createdContainer
	destroyed chan struct{}
}

func (c *gatedCreated) destroy() error {
	err := c.createdContainer.destroy()
	c.destroyed <- struct{}{}
	return err
}

// receiveWithin answers the next value of ch. The limit bounds a failing test
// only: a passing one goes on as soon as the value is there.
func receiveWithin[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not happen", what)
	}
	panic("BUG: t.Fatalf returned")
}

// settledWeb answers the run of the container web, nil when it does not run,
// once the start or stop in progress for it ended: each holds the container's
// lifecycle lock until then.
func settledWeb(sup *supervisor) *runningContainer {
	lifecycle := sup.lifecycle("web")
	lifecycle.Lock()
	defer lifecycle.Unlock()
	return runningWeb(sup)
}

// runningWeb answers the run of the container web, nil when it does not run.
func runningWeb(sup *supervisor) *runningContainer {
	sup.mu.Lock()
	defer sup.mu.Unlock()
	return sup.running["web"]
}

// webConfig answers a config whose one container, web, has a memory limit of
// memoryMiB.
func webConfig(memoryMiB uint32) containerConfig {
	return configOf(instanceConfig{name: "web", image: "probe", enabled: true, memoryMiB: memoryMiB})
}

// gatedFixture is a supervisor over a gated library with no container.
func gatedFixture(t *testing.T) (*supervisor, *gatedLibrary) {
	t.Helper()
	store := &fakeStore{}
	store.setAnswer(readyImage())
	library := newGatedLibrary()
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	// The cleanups run last first: a create still held goes on, what runs is
	// killed, then the workers end.
	t.Cleanup(sup.close)
	t.Cleanup(sup.killRunning)
	t.Cleanup(library.open)
	return sup, library
}

// restartInBackground makes the restart command start web, and returns once
// the start is held in the create. The channel carries the command's error.
func restartInBackground(t *testing.T, sup *supervisor, library *gatedLibrary) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := sup.restart(context.Background(), "web")
		done <- err
	}()
	receiveWithin(t, library.entered, "the start of web")
	return done
}

// TestCommitDuringStartRestartsOnTheNewConfig proves a config committed while
// a container starts reaches it: the container is restarted once, on the new
// config, whether its worker or the restart command made the start.
//
// Method: the first create is held while a config with another memory limit
// is committed. The second create must then ask for that limit, and nothing
// is left to restart after it.
//
// MUTATION: drop settleStartLocked from run and no second create is made.
func TestCommitDuringStartRestartsOnTheNewConfig(t *testing.T) {
	const before, after = 256, 512

	assertRestartedOnce := func(t *testing.T, sup *supervisor, library *gatedLibrary) {
		t.Helper()
		second := receiveWithin(t, library.entered, "the restart on the committed config")
		if second.memoryMiB != after {
			t.Fatalf("the restart asked for %d MiB, want the committed %d", second.memoryMiB, after)
		}
		if settledWeb(sup) == nil {
			t.Fatal("the container does not run after its restart")
		}
		if sup.consumeRestartPending("web") {
			t.Fatal("the container is still marked to restart after it started on the committed config")
		}
		sup.converge("web")
		if creates := library.fake.creates(); creates != 2 {
			t.Fatalf("the library created %d containers, want 2: the start and one restart", creates)
		}
	}

	t.Run("started by its worker", func(t *testing.T) {
		sup, library := gatedFixture(t)
		sup.begin()
		if err := sup.apply(webConfig(before)); err != nil {
			t.Fatalf("apply failed: %v", err)
		}
		first := receiveWithin(t, library.entered, "the start of web")
		if first.memoryMiB != before {
			t.Fatalf("the start asked for %d MiB, want %d", first.memoryMiB, before)
		}
		if err := sup.apply(webConfig(after)); err != nil {
			t.Fatalf("the apply during the start failed: %v", err)
		}
		library.open()

		assertRestartedOnce(t, sup, library)
	})

	// install without the wake apply gives: the worker may take that wake
	// while the container does not run yet, and then nothing is left of it.
	t.Run("started by the restart command", func(t *testing.T) {
		sup, library := gatedFixture(t)
		sup.begin()
		if err := sup.install(webConfig(before)); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		done := restartInBackground(t, sup, library)
		if err := sup.install(webConfig(after)); err != nil {
			t.Fatalf("the install during the start failed: %v", err)
		}
		library.open()
		if err := receiveWithin(t, done, "the end of the restart command"); err != nil {
			t.Fatalf("the restart command failed: %v", err)
		}

		assertRestartedOnce(t, sup, library)
	})
}

// TestCommitDuringStartLeavesAnUnchangedContainerRunning proves a commit that
// changes nothing a run depends on does not restart the container it finds
// starting: the same config again, and a config that changes only the health
// check, which the run takes over without a restart.
//
// Method: no begin, so no worker acts and the mark to restart stays where the
// test reads it; then converge, which is the worker's own step.
//
// MUTATION: mark the restart in settleStartLocked without comparing the two
// configs and both cases restart.
func TestCommitDuringStartLeavesAnUnchangedContainerRunning(t *testing.T) {
	const probeInterval = 25
	withHealthCheck := webConfig(256)
	withHealthCheck.instances[0].healthCheck = testHealthCfg("/bin/probe", probeInterval, 3, 2, 0)

	for _, tc := range []struct {
		name       string
		committed  containerConfig
		wantProbes int
	}{
		{name: "same config", committed: webConfig(256)},
		{name: "only the health check changed", committed: withHealthCheck, wantProbes: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sup, library := gatedFixture(t)
			clock := newFakeClock()
			sup.now = clock.current
			sup.afterFunc = clock.after
			if err := sup.install(webConfig(256)); err != nil {
				t.Fatalf("install failed: %v", err)
			}
			done := restartInBackground(t, sup, library)
			if err := sup.install(tc.committed); err != nil {
				t.Fatalf("the install during the start failed: %v", err)
			}
			library.open()
			if err := receiveWithin(t, done, "the end of the restart command"); err != nil {
				t.Fatalf("the restart command failed: %v", err)
			}

			started := runningWeb(sup)
			if started == nil {
				t.Fatal("the container does not run after its start")
			}
			if sup.consumeRestartPending("web") {
				t.Fatal("the commit marked the container to restart")
			}
			sup.converge("web")
			if runningWeb(sup) != started {
				t.Fatal("the container was replaced")
			}
			if creates := library.fake.creates(); creates != 1 {
				t.Fatalf("the library created %d containers, want 1", creates)
			}
			probes := 0
			for _, delay := range clock.delays() {
				if delay == probeInterval*time.Second {
					probes++
				}
			}
			if probes != tc.wantProbes {
				t.Errorf("%d probes are scheduled at the committed interval, want %d", probes, tc.wantProbes)
			}
		})
	}
}

// TestCommitDuringStartStopsADisabledOrRemovedContainer proves a container
// the config disables or removes while it starts is stopped, and that a
// disabled one is shown disabled.
//
// Method: begin with no container and install rather than apply, so no worker
// and no wake exist but the one the start itself makes.
//
// MUTATION: drop the wake from settleStartLocked and no container is
// destroyed; record the state of a disabled container in setState and it is
// shown running once stopped.
func TestCommitDuringStartStopsADisabledOrRemovedContainer(t *testing.T) {
	disabled := webConfig(256)
	disabled.instances[0].enabled = false

	assertStopped := func(t *testing.T, sup *supervisor) {
		t.Helper()
		if settledWeb(sup) != nil {
			t.Fatal("the container still runs")
		}
	}
	assertDisabled := func(t *testing.T, sup *supervisor) {
		t.Helper()
		if state, known := sup.state("web"); !known || state != StateDisabled {
			t.Errorf("the container holds state %s (known=%v), want %s", state, known, StateDisabled)
		}
	}

	for _, tc := range []struct {
		name      string
		committed containerConfig
		disabled  bool
	}{
		{name: "disabled", committed: disabled, disabled: true},
		{name: "removed", committed: configOf()},
	} {
		t.Run(tc.name+" while the restart command starts it", func(t *testing.T) {
			sup, library := gatedFixture(t)
			sup.begin()
			if err := sup.install(webConfig(256)); err != nil {
				t.Fatalf("install failed: %v", err)
			}
			done := restartInBackground(t, sup, library)
			if err := sup.install(tc.committed); err != nil {
				t.Fatalf("the install during the start failed: %v", err)
			}
			library.open()
			if err := receiveWithin(t, done, "the end of the restart command"); err != nil {
				t.Fatalf("the restart command failed: %v", err)
			}

			receiveWithin(t, library.destroyed, "the stop of the container")
			assertStopped(t, sup)
			if tc.disabled {
				assertDisabled(t, sup)
			}
		})
	}

	// apply wakes the workers of the configured and the running containers.
	// This one is neither during its start.
	t.Run("removed while its worker starts it", func(t *testing.T) {
		sup, library := gatedFixture(t)
		sup.begin()
		if err := sup.apply(webConfig(256)); err != nil {
			t.Fatalf("apply failed: %v", err)
		}
		receiveWithin(t, library.entered, "the start of web")
		if err := sup.apply(configOf()); err != nil {
			t.Fatalf("the apply during the start failed: %v", err)
		}
		library.open()

		receiveWithin(t, library.destroyed, "the stop of the container")
		assertStopped(t, sup)
	})

	// The start reads a config that already disables the container.
	t.Run("disabled while the store works on its stopped layer", func(t *testing.T) {
		sup, library := gatedFixture(t)
		library.open()
		sup.begin()
		if err := sup.install(webConfig(256)); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(context.Background(), "web"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		if _, err := sup.WithStoppedInstance(context.Background(), "web", func() error {
			return sup.install(disabled)
		}); err != nil {
			t.Fatalf("WithStoppedInstance failed: %v", err)
		}

		receiveWithin(t, library.destroyed, "the stop before the work")
		receiveWithin(t, library.destroyed, "the stop of the disabled container")
		assertStopped(t, sup)
		assertDisabled(t, sup)
	})
}

// TestCommitDuringStartWakesNoWorkerAfterClose proves a start that ends after
// close starts no worker, which nothing would end.
//
// MUTATION: drop the closed test from settleStartLocked and one worker is
// left.
func TestCommitDuringStartWakesNoWorkerAfterClose(t *testing.T) {
	sup, library := gatedFixture(t)
	sup.begin()
	if err := sup.install(webConfig(256)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	done := restartInBackground(t, sup, library)
	if err := sup.install(configOf()); err != nil {
		t.Fatalf("the install during the start failed: %v", err)
	}
	// What close records. The cleanup makes the one call of close.
	sup.mu.Lock()
	sup.closed = true
	sup.mu.Unlock()
	library.open()
	if err := receiveWithin(t, done, "the end of the restart command"); err != nil {
		t.Fatalf("the restart command failed: %v", err)
	}

	if count := workerCount(sup); count != 0 {
		t.Fatalf("the start left %d workers after close, want 0", count)
	}
}

// committingStore answers every resolve absent. During the first it runs
// commit, as a config commit that lands while the store works.
type committingStore struct {
	commit   func()
	resolved []string
}

func (s *committingStore) Resolve(_ context.Context, request ResolveRequest) (Resolution, error) {
	s.resolved = append(s.resolved, request.Reference)
	if len(s.resolved) == 1 {
		s.commit()
	}
	return Absent{Reference: request.Reference, Reason: AbsentNeverFetched}, nil
}

func (s *committingStore) Hold(string, Ready) func() { return func() {} }

// TestCommitDuringResolveEndsTheWaitForTheOldImage proves a container does not
// wait for an image its config stopped naming while the store looked for it:
// with another image it asks for that one next, and a disabled container
// waits for none.
//
// Method: a store that commits a config inside the resolve, then converge,
// which resolves only a container that does not wait.
//
// MUTATION: record the wait without reading the config in recordWaiting and
// the container waits for the old image in both cases.
func TestCommitDuringResolveEndsTheWaitForTheOldImage(t *testing.T) {
	const first, second = "ghcr.io/ze/probe:1.0", "ghcr.io/ze/probe:2.0"
	for _, tc := range []struct {
		name         string
		committed    instanceConfig
		wantResolved []string
	}{
		{
			name:         "another image",
			committed:    instanceConfig{name: "web", image: second, enabled: true},
			wantResolved: []string{first, second},
		},
		{
			name:         "disabled",
			committed:    instanceConfig{name: "web", image: first},
			wantResolved: []string{first},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &committingStore{}
			library := &fakeLibrary{events: &eventLog{}}
			sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
			store.commit = func() {
				if err := sup.install(configOf(tc.committed)); err != nil {
					t.Errorf("the install during the resolve failed: %v", err)
				}
			}
			if err := sup.install(configOf(instanceConfig{name: "web", image: first, enabled: true})); err != nil {
				t.Fatalf("install failed: %v", err)
			}

			if _, err := sup.start(context.Background(), "web"); err != nil {
				t.Fatalf("start failed: %v", err)
			}

			if sup.isWaiting("web") {
				t.Fatalf("the container waits for %s, which its config no longer asks for", first)
			}
			sup.converge("web")
			if !slices.Equal(store.resolved, tc.wantResolved) {
				t.Errorf("the store was asked for %v, want %v", store.resolved, tc.wantResolved)
			}
		})
	}
}
