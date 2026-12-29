package web

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// registerProbeService registers a service for one test and takes it out again
// when the test ends.
func registerProbeService(t *testing.T, service PortalService) {
	t.Helper()
	RegisterPortalService(service)
	t.Cleanup(func() {
		portalMu.Lock()
		defer portalMu.Unlock()
		portalServices = slices.DeleteFunc(portalServices, func(s PortalService) bool { return s.Key == service.Key })
	})
}

// TestUnavailablePortalServiceLeftOut draws every page and fragment that holds
// the portal menu three times: while a service is available, while it is not,
// and when it is available again.
//
// VALIDATES: AC-20, the menus -- a service that answers no is in no portal menu,
// and it comes back when it answers yes, with no restart. A service without the
// question is listed in all three.
// PREVENTS: a menu that reads the registry past PortalServices, and an answer
// that is kept from one drawing to the next.
// MUTATION: answer every registered service from PortalServices.
func TestUnavailablePortalServiceLeftOut(t *testing.T) {
	available := true
	registerProbeService(t, PortalService{
		Key: "sometimes-probe", Title: "Sometimes", Path: "/sometimes-probe/",
		Available: func() bool { return available },
	})
	registerProbeService(t, PortalService{
		Key: "sometimes-mode", Title: "Mode Probe", Path: "/sometimes-mode/", Direct: true, Mode: true,
		Available: func() bool { return available },
	})
	registerProbeService(t, PortalService{Key: "always-probe", Title: "Always", Path: "/always-probe/"})

	const (
		menu          = `data-action="toggle-portal"`
		sometimes     = `href="/portal/sometimes-probe"`
		sometimesMode = `href="/sometimes-mode/"`
		always        = `href="/portal/always-probe"`
	)

	renderer, err := newHubRenderer()
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	finder := HandleFragment(renderer, schema, config.NewTree(), nil, true, nil)
	workbench := HandleWorkbench(renderer, schema, config.NewTree(), nil, true)
	admin := HandleAdminView(renderer, StaticCommandTree(testCommandTree()))

	tests := []struct {
		name    string
		handler http.Handler
		request *webRequest
	}{
		{"YANG editor page", finder, newGET("/show/")},
		{"YANG editor fragment", finder, newGET("/show/").htmx()},
		{"Workbench page", workbench, newGET("/show/")},
		{"Workbench page with its own content", workbench, newGET("/show/web/")},
		{"Workbench fragment", workbench, newGET("/show/").htmx()},
		{"admin page", admin, newGET("/admin/peer/")},
		{"admin fragment", admin, newGET("/admin/peer/").htmx()},
		{"portal frame in the YANG editor", HandlePortal(renderer, UIModeFinder), newGET("/portal/always-probe")},
		{"portal frame in the Workbench", HandlePortal(renderer, UIModeWorkbench), newGET("/portal/always-probe")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, answer := range []bool{true, false, true} {
				available = answer
				rec := tt.request.serve(t, tt.handler)
				requireStatus(t, http.StatusOK, rec)

				body := rec.Body.String()
				require.Contains(t, body, menu)
				assert.Contains(t, body, always)
				if answer {
					assert.Contains(t, body, sometimes)
					assert.Contains(t, body, sometimesMode)
				} else {
					assert.NotContains(t, body, sometimes)
					assert.NotContains(t, body, sometimesMode)
				}
			}
		})
	}
}

// TestModeSwitchListsRegisteredMode verifies that a PortalService marked with
// Mode=true appears in every hub shell's topbar mode switch only while
// registered, without carrying data-action="switch-ui".
func TestModeSwitchListsRegisteredMode(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	cliHandler := InsecureMiddleware(HandleCLIPageHTTP(renderer, true, nil))
	shells := []struct {
		name    string
		handler http.Handler
		path    string
	}{
		{"YANG editor", HandleFragment(renderer, schema, config.NewTree(), nil, true, nil), "/show/"},
		{"Workbench", HandleWorkbench(renderer, schema, config.NewTree(), nil, true), "/show/"},
		{"Admin", HandleAdminView(renderer, StaticCommandTree(testCommandTree())), "/admin/peer/"},
		{"CLI", cliHandler, "/cli"},
	}

	const wantLink = `<a class="view-toggle" href="/mode-target/" title="Open Mode Target">Mode Target</a>`
	for _, sh := range shells {
		rec := newGET(sh.path).serve(t, sh.handler)
		requireStatus(t, http.StatusOK, rec)
		assert.NotContains(t, rec.Body.String(), wantLink, sh.name)
	}

	registerProbeService(t, PortalService{
		Key: "mode-probe", Title: "Mode Target", Path: "/mode-target/", Direct: true, Mode: true,
	})
	for _, sh := range shells {
		rec := newGET(sh.path).serve(t, sh.handler)
		requireStatus(t, http.StatusOK, rec)
		assert.Contains(t, rec.Body.String(), wantLink, sh.name)
	}
}

// TestUnavailablePortalServiceNotOpened opens the address of a service in the
// portal while it is available, while it is not, and when it is available again,
// for a service in the frame and for a direct one.
//
// VALIDATES: AC-20 -- /portal/<key> of a service that answers no is a 404 that
// says how to go on, and the address works again when the service answers yes.
// PREVENTS: an address that still opens what the menus no longer list.
// MUTATION: search portalServices in portalTarget instead of PortalServices.
func TestUnavailablePortalServiceNotOpened(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	handler := HandlePortal(renderer, UIModeFinder)

	tests := []struct {
		name   string
		direct bool
		opened int
	}{
		{"in the frame", false, http.StatusOK},
		{"direct", true, http.StatusFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			available := true
			registerProbeService(t, PortalService{
				Key: "opened-probe", Title: "Opened", Path: "/opened-probe/", Direct: tt.direct,
				Available: func() bool { return available },
			})

			requireStatus(t, tt.opened, newGET("/portal/opened-probe").serve(t, handler))

			available = false
			refused := newGET("/portal/opened-probe").serve(t, handler)
			requireStatus(t, http.StatusNotFound, refused)
			assert.Contains(t, refused.Body.String(), "not available now")
			assert.Contains(t, refused.Body.String(), "fix: open /show/")

			available = true
			requireStatus(t, tt.opened, newGET("/portal/opened-probe").serve(t, handler))
		})
	}
}

// TestPortalServiceAskedWithoutTheLock asks a service that tries to take the
// lock of the registry while it answers.
//
// VALIDATES: the registry is not locked while a service answers.
// PREVENTS: a deadlock, or menus that wait, when an answer reads the running
// configuration and takes locks of its own.
// MUTATION: release portalMu at the end of PortalServices.
func TestPortalServiceAskedWithoutTheLock(t *testing.T) {
	asked, free := 0, 0
	registerProbeService(t, PortalService{
		Key: "lock-probe", Title: "Lock", Path: "/lock-probe/",
		Available: func() bool {
			asked++
			if portalMu.TryLock() {
				free++
				portalMu.Unlock()
			}
			return true
		},
	})

	PortalServices()
	_, found := portalTarget("lock-probe")

	assert.True(t, found)
	assert.Equal(t, 2, asked, "each reader must ask the service again")
	assert.Equal(t, asked, free, "a service must be asked while the registry is not locked")
}

func TestExtractPortalKey(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"/portal/", ""},
		{"/portal/gokrazy", "gokrazy"},
		{"/portal/gokrazy/", "gokrazy"},
		{"/portal/health", "health"},
		{"/portal/l2tp", "l2tp"},
	}
	for _, tt := range tests {
		r := httptest.NewRequestWithContext(t.Context(), "GET", tt.path, http.NoBody)
		got := extractPortalKey(r)
		if got != tt.want {
			t.Errorf("extractPortalKey(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestHandlePortal_UnknownService(t *testing.T) {
	renderer, err := newHubRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := HandlePortal(renderer, UIModeFinder)

	r := httptest.NewRequestWithContext(t.Context(), "GET", "/portal/nonexistent", http.NoBody)
	w := httptest.NewRecorder()
	handler(w, r)

	if w.Code != http.StatusNotFound {
		t.Errorf("got status %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestHandlePortal_RegisteredService(t *testing.T) {
	RegisterPortalService(PortalService{
		Key: "test-svc", Title: "Test Service", Path: "/test-svc/",
	})
	defer func() {
		portalMu.Lock()
		filtered := portalServices[:0]
		for _, s := range portalServices {
			if s.Key != "test-svc" {
				filtered = append(filtered, s)
			}
		}
		portalServices = filtered
		portalMu.Unlock()
	}()

	renderer, err := newHubRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := HandlePortal(renderer, UIModeFinder)

	r := httptest.NewRequestWithContext(t.Context(), "GET", "/portal/test-svc", http.NoBody)
	w := httptest.NewRecorder()
	handler(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", w.Code, http.StatusOK)
	}
	body := w.Body.String()
	if !strings.Contains(body, `<iframe`) {
		t.Error("response missing iframe element")
	}
	if !strings.Contains(body, `src="/test-svc/"`) {
		t.Errorf("iframe missing correct src, got:\n%s", body)
	}
	if !strings.Contains(body, `class="portal-frame"`) {
		t.Error("iframe missing portal-frame class")
	}
}

func TestHandlePortal_EmptyKey_Redirects(t *testing.T) {
	renderer, err := newHubRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := HandlePortal(renderer, UIModeFinder)

	r := httptest.NewRequestWithContext(t.Context(), "GET", "/portal/", http.NoBody)
	w := httptest.NewRecorder()
	handler(w, r)

	if w.Code != http.StatusFound {
		t.Errorf("got status %d, want %d", w.Code, http.StatusFound)
	}
}

func TestPortalServices_Isolation(t *testing.T) {
	before := len(PortalServices())
	RegisterPortalService(PortalService{Key: "iso-test", Title: "Isolation", Path: "/iso/"})
	after := PortalServices()
	if len(after) != before+1 {
		t.Errorf("expected %d services, got %d", before+1, len(after))
	}

	// Mutating the returned slice must not affect the registry.
	after[0].Key = "mutated"
	current := PortalServices()
	for _, s := range current {
		if s.Key == "mutated" {
			t.Error("PortalServices returned a reference instead of a copy")
		}
	}

	// Cleanup.
	portalMu.Lock()
	filtered := portalServices[:0]
	for _, s := range portalServices {
		if s.Key != "iso-test" {
			filtered = append(filtered, s)
		}
	}
	portalServices = filtered
	portalMu.Unlock()
}
