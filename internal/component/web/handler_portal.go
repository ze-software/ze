// Design: docs/architecture/web-interface.md -- Portal frame for embedded services
// Related: render.go -- Template rendering and LayoutData
// Related: handler.go -- URL routing

package web

import (
	"fmt"
	"net/http"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
)

// noPortalService refuses an address under /portal/ that opens no service.
// It is one text for a key nobody registered and for a service that is not
// available, because portalTarget sees no difference between them.
func noPortalService() *opererr.Error {
	return opererr.New(
		"This address opens no service.",
		"Ze has no service of this name, or the service is not available now, so there is no page to show.",
		"open /show/ and choose a service from the Services menu",
	)
}

// PortalService describes a service that the portal menu lists. The menu opens
// it in the portal frame, or at its own address when it is Direct.
type PortalService struct {
	Key   string
	Title string
	Path  string
	Icon  string
	// Direct opens the registered path without surrounding it with live
	// editor chrome. Embedded external services retain their default frame.
	Direct bool
	// Mode, when true, lists the service in every shell's topbar mode switch
	// beside Workbench, YANG editor, and CLI while it is available. Choosing
	// it navigates directly to NavigationURL without changing ze-ui-mode.
	Mode bool
	// Available, when non-nil, answers whether the service can be opened now.
	// PortalServices asks it each time a page or a fragment is drawn and keeps
	// no answer, so a service can leave the menus and come back without a
	// restart. Nil means always available.
	//
	// Several requests can ask at the same time, and one page can ask more than
	// once, so it MUST be safe for concurrent use and MUST answer without
	// waiting for the network. It hides the entry only: the route of the
	// service MUST still refuse a request by itself.
	Available func() bool
}

// NavigationURL is the one menu target for a registered service declaration.
func (service PortalService) NavigationURL() string {
	if service.Direct {
		return service.Path
	}
	return "/portal/" + service.Key
}

var (
	portalMu       sync.RWMutex
	portalServices []PortalService
)

// RegisterPortalService adds a service to the portal menu. Call during
// startup before the HTTP server begins serving.
func RegisterPortalService(svc PortalService) {
	portalMu.Lock()
	portalServices = append(portalServices, svc)
	portalMu.Unlock()
}

// PortalServices returns the registered portal services that are available now,
// in the order they registered. It asks each service again at every call, so a
// page that is drawn MUST call it and MUST NOT keep the answer for a later one.
//
// Every reader of the registry MUST go through it: it is the one place that
// leaves out a service that is not available. Safe for concurrent use.
func PortalServices() []PortalService {
	portalMu.RLock()
	registered := slices.Clone(portalServices)
	portalMu.RUnlock()

	// The registry is not locked here, because an answer can read the running
	// configuration and take locks of its own.
	return slices.DeleteFunc(registered, func(svc PortalService) bool {
		return svc.Available != nil && !svc.Available()
	})
}

// portalTarget looks up an available service by key.
func portalTarget(key string) (PortalService, bool) {
	for _, svc := range PortalServices() {
		if svc.Key == key {
			return svc, true
		}
	}
	return PortalService{}, false
}

// portalFrameData is what portalFrame renders. Both values come from a
// registered PortalService, never from the request, which is what keeps the
// frame free of an open redirect.
type portalFrameData struct {
	URL   string
	Title string
}

// HandlePortal returns an HTTP handler that renders the ze layout with an
// iframe embedding the requested service. The URL pattern is /portal/{key}
// where key matches a registered PortalService. This avoids open redirects
// by only allowing pre-registered targets. A service that is not available gets
// the same 404 as a key nobody registered. A frame that is already open stays
// as it was drawn until its next request.
//
// The portal page renders inside the server-selected shell so the topbar remains
// visible for navigation back.
func HandlePortal(renderer *Renderer, defaultMode UIMode) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := extractPortalKey(r)
		if key == "" {
			http.Redirect(w, r, showPathPrefix, http.StatusFound)
			return
		}

		svc, ok := portalTarget(key)
		if !ok {
			http.Error(w, noPortalService().Error(), http.StatusNotFound)
			return
		}
		if svc.Direct {
			http.Redirect(w, r, svc.Path, http.StatusFound)
			return
		}

		username := GetUsernameFromRequest(r)

		content := renderer.renderComponent("portal_frame",
			portalFrame(portalFrameData{URL: svc.Path, Title: svc.Title}))

		breadcrumbs := []BreadcrumbSegment{
			{Name: prefixPortal, URL: showPathPrefix},
			{Name: svc.Title, URL: "/portal/" + svc.Key, Active: true},
		}

		mode := ReadUIModeFromRequest(r, defaultMode)
		layoutData := LayoutData{
			Title:       "Ze: " + svc.Title,
			Content:     content,
			HasSession:  RequestHasSession(r),
			Breadcrumbs: breadcrumbs,
			Username:    username,
			ActiveUI:    mode.String(),
		}

		if mode == UIModeWorkbench {
			wb := workbenchData{
				LayoutData: layoutData,
				Sections:   workbenchSections(nil),
			}
			if err := renderer.RenderWorkbench(w, wb); err != nil {
				http.Error(w, fmt.Sprintf("render: %v", err), http.StatusInternalServerError)
			}
			return
		}

		if err := renderer.RenderLayout(w, layoutData); err != nil {
			http.Error(w, fmt.Sprintf("render: %v", err), http.StatusInternalServerError)
		}
	}
}

// extractPortalKey extracts the service key from /portal/{key}.
func extractPortalKey(r *http.Request) string {
	path := r.URL.Path
	const prefix = "/portal/"
	if len(path) <= len(prefix) {
		return ""
	}
	key := path[len(prefix):]
	if key != "" && key[len(key)-1] == '/' {
		key = key[:len(key)-1]
	}
	return key
}
