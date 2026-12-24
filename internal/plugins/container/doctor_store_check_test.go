// Design: docs/architecture/container/image-store.md -- the doctor check over the store root

package container

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// checkedStore is a store whose check of its root answers refusal and whose
// check of its free space answers spaceRefusal. spaceAsked records that the
// space was asked. It resolves nothing: the doctor check never asks it to.
type checkedStore struct {
	refusal      error
	spaceRefusal error
	spaceAsked   *bool
}

func (checkedStore) Resolve(context.Context, ResolveRequest) (Resolution, error) {
	return nil, errors.New("checkedStore resolves nothing")
}

func (checkedStore) Hold(string, Ready) func() { return func() {} }

func (c checkedStore) CheckStore() error { return c.refusal }

func (c checkedStore) CheckStoreSpace() error {
	if c.spaceAsked != nil {
		*c.spaceAsked = true
	}
	return c.spaceRefusal
}

// uncheckedStore is a store with no folder of its own, as the runtime's
// fixture store is: it is no StoreChecker.
type uncheckedStore struct{}

func (uncheckedStore) Resolve(context.Context, ResolveRequest) (Resolution, error) {
	return nil, errors.New("uncheckedStore resolves nothing")
}

func (uncheckedStore) Hold(string, Ready) func() { return func() {} }

// TestStoreDoctorCheckAnswersTheStoresRefusal proves the runtime check
// container-store is declared at Stage 1 under the store-unwritable and the
// store-full codes and
// answers through the doctor callback what the store's own check answers:
// nothing for a usable root, one error finding with the store's problem,
// cause and fix for a refused one, and a refusal of its own for a store that
// answers with no fix.
//
// Method: engineRegistration's declarations, then answerDoctorCheck on
// supervisors built over stores whose check answers each case, and over a
// store that keeps no folder.
//
// MUTATION: drop storeDoctorChecks from runtimeDoctorCheckDecls and the check
// is not declared; answer no finding in answerStoreUsable and the refused
// root is not reported.
func TestStoreDoctorCheckAnswersTheStoresRefusal(t *testing.T) {
	const name = "container-store"
	var decl *rpc.DoctorCheckDecl
	for _, declared := range engineRegistration().DoctorChecks {
		if declared.Name == name {
			decl = &declared
		}
	}
	if decl == nil {
		t.Fatalf("check %s is not declared in the Stage 1 registration", name)
	}
	if decl.Phase != rpc.DoctorPhaseRuntime {
		t.Errorf("check %s is declared at phase %s, want %s", name, decl.Phase, rpc.DoctorPhaseRuntime)
	}
	if !slices.Equal(decl.Codes, []string{codeStoreUnwritable, codeStoreFull}) {
		t.Fatalf("check %s declares codes %v, want [%s %s]", name, decl.Codes, codeStoreUnwritable, codeStoreFull)
	}
	for _, code := range decl.Codes {
		if diagnostic.Lookup(code) == nil {
			t.Errorf("code %s is not in the code registry", code)
		}
	}

	answer := func(store Store) ([]rpc.DoctorCheckDiagnostic, error) {
		t.Helper()
		sup := newSupervisor(slogutil.DiscardLogger(), nil, func(StoreNotices) Store { return store }, nil)
		return sup.answerDoctorCheck(name)
	}

	healthy, err := answer(checkedStore{})
	if err != nil {
		t.Fatalf("a usable store root was refused: %v", err)
	}
	if len(healthy) != 0 {
		t.Errorf("a usable store root answered %v, want no finding", healthy)
	}

	cause := errors.New("permission denied")
	refusal := opererr.Wrap(cause,
		"the container store /data/container is open to group or others",
		"an image holds set-user files",
		"chmod 0700 /data/container",
	)
	spaceAsked := false
	findings, err := answer(checkedStore{refusal: refusal, spaceAsked: &spaceAsked})
	if spaceAsked {
		t.Error("the free space of an unusable store root was read, want only the root's refusal")
	}
	if err != nil {
		t.Fatalf("the check refused instead of reporting the store's refusal: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("a refused store root answered %d findings, want 1: %v", len(findings), findings)
	}
	finding := findings[0]
	if finding.Code != codeStoreUnwritable {
		t.Errorf("the finding's code is %s, want %s", finding.Code, codeStoreUnwritable)
	}
	if finding.Severity != severityError {
		t.Errorf("the finding's severity is %q, want %q", finding.Severity, severityError)
	}
	for _, part := range []string{refusal.Problem(), refusal.Why(), cause.Error()} {
		if !strings.Contains(finding.Message, part) {
			t.Errorf("the finding's message %q does not hold %q", finding.Message, part)
		}
	}
	if finding.Fix != refusal.Fix() {
		t.Errorf("the finding's fix is %q, want the store's %q", finding.Fix, refusal.Fix())
	}

	if _, err := answer(checkedStore{refusal: errors.New("no fix")}); err == nil {
		t.Error("a store check that answered no operator error was reported as a finding, want a refusal naming the defect")
	}

	// The guard: a store that keeps no folder has no root to be unusable.
	none, err := answer(uncheckedStore{})
	if err != nil {
		t.Fatalf("a store with no folder of its own was refused: %v", err)
	}
	if len(none) != 0 {
		t.Errorf("a store with no folder of its own answered %v, want no finding", none)
	}
}

// TestStoreDoctorCheckReportsTheReserve proves container-store reports the
// store's free-space reserve under the store-full code, at warning severity:
// a usable store root whose filesystem holds less than the reserve answers
// one finding with the store's numbers and the fix that frees space; a
// filesystem that holds the reserve answers none; and a filesystem whose
// space cannot be read answers a finding too, never silence.
//
// Method: answerDoctorCheck on supervisors built over stores whose root
// check passes and whose space check answers each case, the refusals worded
// as the image store words them (imagestore CheckStoreSpace).
//
// MUTATION: drop the CheckStoreSpace call from answerStoreUsable and the
// below-reserve and unreadable cases answer no finding; answer them at error
// severity and the severity assertion fails.
func TestStoreDoctorCheckReportsTheReserve(t *testing.T) {
	answer := func(store Store) ([]rpc.DoctorCheckDiagnostic, error) {
		t.Helper()
		sup := newSupervisor(slogutil.DiscardLogger(), nil, func(StoreNotices) Store { return store }, nil)
		return sup.answerDoctorCheck("container-store")
	}

	spaceAsked := false
	above, err := answer(checkedStore{spaceAsked: &spaceAsked})
	if err != nil {
		t.Fatalf("a store that holds its reserve was refused: %v", err)
	}
	if !spaceAsked {
		t.Error("the check did not read the free space of a usable store root")
	}
	if len(above) != 0 {
		t.Errorf("a store that holds its reserve answered %v, want no finding", above)
	}

	unreadable := errors.New("input/output error")
	cases := []struct {
		name    string
		refusal *opererr.Error
		cause   error
	}{
		{
			name: "below the reserve",
			refusal: opererr.New(
				"the filesystem of the container store /data/container has 1048576 bytes free, below its reserve of 67108864 bytes",
				"a fetch of an image the store does not hold is refused, so the filesystem the configuration lives on stays writable",
				FixDeleteAllImages,
			),
		},
		{
			name: "space unreadable",
			refusal: opererr.Wrap(unreadable,
				"the free space of the container store /data/container cannot be read",
				"a fetch that does not know the space it takes could fill the filesystem the configuration lives on, so a fetch of an image the store does not hold is refused",
				FixShowKernelLog,
			),
			cause: unreadable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := answer(checkedStore{spaceRefusal: tc.refusal})
			if err != nil {
				t.Fatalf("the check refused instead of reporting the store's space: %v", err)
			}
			if len(findings) != 1 {
				t.Fatalf("answered %d findings, want 1: %v", len(findings), findings)
			}
			finding := findings[0]
			if finding.Code != codeStoreFull {
				t.Errorf("the finding's code is %s, want %s", finding.Code, codeStoreFull)
			}
			if finding.Severity != severityWarning {
				t.Errorf("the finding's severity is %q, want %q", finding.Severity, severityWarning)
			}
			parts := []string{tc.refusal.Problem(), tc.refusal.Why()}
			if tc.cause != nil {
				parts = append(parts, tc.cause.Error())
			}
			for _, part := range parts {
				if !strings.Contains(finding.Message, part) {
					t.Errorf("the finding's message %q does not hold %q", finding.Message, part)
				}
			}
			if finding.Fix != tc.refusal.Fix() {
				t.Errorf("the finding's fix is %q, want the store's %q", finding.Fix, tc.refusal.Fix())
			}
		})
	}

	if _, err := answer(checkedStore{spaceRefusal: errors.New("no fix")}); err == nil {
		t.Error("a space check that answered no operator error was reported as a finding, want a refusal naming the defect")
	}
}

// usageCheckedStore implements Store and StoreUsageChecker for doctor tests.
type usageCheckedStore struct {
	findings []StorageUsageFinding
	err      error
}

func (usageCheckedStore) Resolve(context.Context, ResolveRequest) (Resolution, error) {
	return nil, errors.New("usageCheckedStore resolves nothing")
}

func (usageCheckedStore) Hold(string, Ready) func() { return func() {} }

func (u usageCheckedStore) CheckStorageUsage() ([]StorageUsageFinding, error) {
	return u.findings, u.err
}

// TestContainerStorageUsageDoctorCheck proves container-storage-usage is
// declared at runtime phase order 812 under codeStorageFull, formats warning
// findings and exact fixes for full and nearly full writable layers and
// declared volumes, answers empty when clean or when the store does not implement
// StoreUsageChecker, and propagates store check errors.
//
// Method: engineRegistration declaration check, then answerDoctorCheck across
// supervisors backed by usageCheckedStore and uncheckedStore.
func TestContainerStorageUsageDoctorCheck(t *testing.T) {
	const name = "container-storage-usage"
	var decl *rpc.DoctorCheckDecl
	for _, declared := range engineRegistration().DoctorChecks {
		if declared.Name == name {
			d := declared
			decl = &d
		}
	}
	if decl == nil {
		t.Fatalf("check %s is not declared in the Stage 1 registration", name)
	}
	if decl.Phase != rpc.DoctorPhaseRuntime {
		t.Errorf("check %s phase = %s, want %s", name, decl.Phase, rpc.DoctorPhaseRuntime)
	}
	if decl.Order != 812 {
		t.Errorf("check %s order = %d, want 812", name, decl.Order)
	}
	if !slices.Equal(decl.Codes, []string{codeStorageFull}) {
		t.Fatalf("check %s codes = %v, want [%s]", name, decl.Codes, codeStorageFull)
	}
	if diagnostic.Lookup(codeStorageFull) == nil {
		t.Errorf("code %s is not registered in diagnostic registry", codeStorageFull)
	}

	answer := func(store Store) ([]rpc.DoctorCheckDiagnostic, error) {
		t.Helper()
		sup := newSupervisor(slogutil.DiscardLogger(), nil, func(StoreNotices) Store { return store }, nil)
		return sup.answerDoctorCheck(name)
	}

	// What a layer's message adds, after its usage, when no larger cap helps.
	const noSpace = ": its cap cannot go high enough, because the data filesystem has too little free space" +
		". Clearing the layer deletes everything the container has written there"

	t.Run("layer and volume warnings", func(t *testing.T) {
		store := usageCheckedStore{
			findings: []StorageUsageFinding{
				{Instance: "app", Volume: "", UsedBytes: 2097152, LimitBytes: 2097152, NoLargerCap: NoLargerCapNoSpace},
				{Instance: "app", Volume: "data", UsedBytes: 1048576, LimitBytes: 1048576},
			},
		}
		got, err := answer(store)
		if err != nil {
			t.Fatalf("answerDoctorCheck: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("got %d findings, want 2: %+v", len(got), got)
		}
		wantLayerMsg := "container app writable layer reached its storage cap (2 of 2 MiB)" + noSpace
		wantLayerFix := "ze clear container layer name app"
		if got[0].Code != codeStorageFull || got[0].Severity != severityWarning || got[0].Message != wantLayerMsg || got[0].Fix != wantLayerFix {
			t.Errorf("layer finding = %+v, want code=%s severity=%s message=%q fix=%q", got[0], codeStorageFull, severityWarning, wantLayerMsg, wantLayerFix)
		}
		wantVolMsg := "container app volume data reached its storage cap (1 of 1 MiB)"
		wantVolFix := "set container instance app volume data size <SIZE>"
		if got[1].Code != codeStorageFull || got[1].Severity != severityWarning || got[1].Message != wantVolMsg || got[1].Fix != wantVolFix {
			t.Errorf("volume finding = %+v, want code=%s severity=%s message=%q fix=%q", got[1], codeStorageFull, severityWarning, wantVolMsg, wantVolFix)
		}
	})

	// The usage is rounded down to one decimal, so it never reads as the cap
	// while it is below it.
	for _, tc := range []struct {
		name    string
		finding StorageUsageFinding
		message string
	}{
		{
			"layer nearly full in whole MiB",
			StorageUsageFinding{Instance: "app", UsedBytes: 92 << 20, LimitBytes: 100 << 20, NoLargerCap: NoLargerCapNoSpace},
			"container app writable layer is nearly full (92 of 100 MiB)" + noSpace,
		},
		{
			"volume 64 KiB below a 1 MiB cap",
			StorageUsageFinding{Instance: "app", Volume: "data", UsedBytes: 1<<20 - 64<<10, LimitBytes: 1 << 20},
			"container app volume data is nearly full (0.9 of 1 MiB)",
		},
		{
			"layer one byte below its cap",
			StorageUsageFinding{Instance: "app", UsedBytes: 100<<20 - 1, LimitBytes: 100 << 20, NoLargerCap: NoLargerCapNoSpace},
			"container app writable layer is nearly full (99.9 of 100 MiB)" + noSpace,
		},
		{
			"layer at its cap",
			StorageUsageFinding{Instance: "app", UsedBytes: 100 << 20, LimitBytes: 100 << 20, NoLargerCap: NoLargerCapNoSpace},
			"container app writable layer reached its storage cap (100 of 100 MiB)" + noSpace,
		},
		{
			"volume above its cap",
			StorageUsageFinding{Instance: "app", Volume: "data", UsedBytes: 33<<20 + 512<<10, LimitBytes: 32 << 20},
			"container app volume data reached its storage cap (33.5 of 32 MiB)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := answer(usageCheckedStore{findings: []StorageUsageFinding{tc.finding}})
			if err != nil {
				t.Fatalf("answerDoctorCheck: %v", err)
			}
			wantFix := "ze clear container layer name app"
			if tc.finding.Volume != "" {
				wantFix = "set container instance app volume data size <SIZE>"
			}
			want := []rpc.DoctorCheckDiagnostic{{Code: codeStorageFull, Severity: severityWarning, Message: tc.message, Fix: wantFix}}
			if !slices.Equal(got, want) {
				t.Errorf("findings = %+v, want %+v", got, want)
			}
		})
	}

	// A larger cap is proposed when the store has one, and a restart when the
	// configuration already holds it. The command that deletes data comes only
	// with the reason no larger cap helps.
	for _, tc := range []struct {
		name    string
		finding StorageUsageFinding
		message string
		fix     string
	}{
		{
			"nearly full layer gets a larger cap",
			StorageUsageFinding{Instance: "app", UsedBytes: 92 << 20, LimitBytes: 100 << 20, LargerCapMiB: 200},
			"container app writable layer is nearly full (92 of 100 MiB)",
			"set container instance app storage 200",
		},
		{
			"full layer gets a larger cap",
			StorageUsageFinding{Instance: "app", UsedBytes: 2 << 20, LimitBytes: 2 << 20, LargerCapMiB: 4},
			"container app writable layer reached its storage cap (2 of 2 MiB)",
			"set container instance app storage 4",
		},
		{
			"nearly full layer whose larger cap is configured",
			StorageUsageFinding{Instance: "app", UsedBytes: 92 << 20, LimitBytes: 100 << 20, PendingCapMiB: 200},
			"container app writable layer is nearly full (92 of 100 MiB)" +
				": a cap of 200 MiB is configured and applies when the container restarts",
			"ze request container restart name app",
		},
		{
			"layer at the largest cap",
			StorageUsageFinding{Instance: "app", UsedBytes: 1 << 40, LimitBytes: 1 << 40, NoLargerCap: NoLargerCapMaximum},
			"container app writable layer reached its storage cap (1048576 of 1048576 MiB)" +
				": its cap cannot go high enough, because the largest storage value is 1048576 MiB" +
				". Clearing the layer deletes everything the container has written there",
			"ze clear container layer name app",
		},
		{
			"layer of a container that is not configured",
			StorageUsageFinding{Instance: "app", UsedBytes: 92 << 20, LimitBytes: 100 << 20, NoLargerCap: NoLargerCapNotConfigured},
			"container app writable layer is nearly full (92 of 100 MiB)" +
				": its cap cannot be raised, because the configuration has no container app" +
				". Clearing the layer deletes everything the container has written there",
			"ze clear container layer name app",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := answer(usageCheckedStore{findings: []StorageUsageFinding{tc.finding}})
			if err != nil {
				t.Fatalf("answerDoctorCheck: %v", err)
			}
			want := []rpc.DoctorCheckDiagnostic{{Code: codeStorageFull, Severity: severityWarning, Message: tc.message, Fix: tc.fix}}
			if !slices.Equal(got, want) {
				t.Errorf("findings = %+v, want %+v", got, want)
			}
		})
	}

	t.Run("layer with neither a larger cap nor a reason", func(t *testing.T) {
		got, err := answer(usageCheckedStore{findings: []StorageUsageFinding{{Instance: "app", UsedBytes: 2 << 20, LimitBytes: 2 << 20}}})
		if err == nil {
			t.Fatalf("got %+v with no error, want the Ze defect refused", got)
		}
		if !strings.Contains(err.Error(), "neither a larger cap nor the reason") {
			t.Errorf("error %q does not name what the finding lacks", err)
		}
	})

	t.Run("empty findings", func(t *testing.T) {
		got, err := answer(usageCheckedStore{})
		if err != nil {
			t.Fatalf("answerDoctorCheck: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("got %+v, want no findings", got)
		}
	})

	t.Run("store without StoreUsageChecker", func(t *testing.T) {
		got, err := answer(uncheckedStore{})
		if err != nil {
			t.Fatalf("answerDoctorCheck: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("got %+v, want no findings", got)
		}
	})

	t.Run("error propagated", func(t *testing.T) {
		wantErr := errors.New("quota read failed")
		if _, err := answer(usageCheckedStore{err: wantErr}); !errors.Is(err, wantErr) {
			t.Errorf("got err=%v, want %v", err, wantErr)
		}
	})
}
