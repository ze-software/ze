// Design: docs/architecture/fleet-interface.md -- whether this Ze serves the fleet interface now
// Related: register.go -- the routes that ask before every request, and the portal entry that asks when it is drawn
// Related: registry.go -- the panic of a registration no build may make
//
// A Ze that manages no device shows no fleet. The web server asks Enabled of a
// route once, when it starts, and a reload can add the first device or remove
// the last one, so this question is asked at each request instead. This package
// reads no configuration: a build of a real hub registers the one function that
// answers. A build that registers none, as one with the sample estate, always
// serves, and so do the routes of NewRoutes.

package fleetui

import (
	"net/http"
	"sync"

	"github.com/a-h/templ"
)

// ServedQuestion answers nil while this Ze serves the fleet interface, and
// otherwise an operator error that says why it does not and what to do. Several
// requests ask at the same time, and one page can ask more than once, so it MUST
// be safe for concurrent use and MUST NOT wait for the network.
type ServedQuestion func() error

// servedSlot holds the question of a build, or nil. The zero value is ready for
// use. Safe for concurrent use.
type servedSlot struct {
	mu  sync.RWMutex
	ask ServedQuestion
}

// buildServed holds the question of this build.
var buildServed servedSlot

// MustRegisterServedQuestion sets the function that answers whether this Ze
// serves the fleet interface. Call it from init(). It panics on a nil function
// and on a second registration: each is a defect of the build's composition.
func MustRegisterServedQuestion(ask ServedQuestion) {
	const what, name, subject = "the question", "served", "the fleet routes"
	if ask == nil {
		registrationBug(what, name, subject, "is nil")
	}

	buildServed.mu.Lock()
	defer buildServed.mu.Unlock()

	if buildServed.ask != nil {
		registrationBug(what, name, subject, bugTwice)
	}
	buildServed.ask = ask
}

// refusal asks the question now, and answers nil when the interface is served.
// With no question registered it always is. It keeps no answer.
func (slot *servedSlot) refusal() error {
	slot.mu.RLock()
	ask := slot.ask
	slot.mu.RUnlock()

	// refuse-by-default: guards whileServed -- a build with no question is a sample build, whose estate is always there
	if ask == nil {
		return nil
	}

	return ask()
}

// servedNow is the Available function of the portal entry. It reads the slot
// when it is called, because the entry is made before the question registers.
func servedNow() bool {
	return buildServed.refusal() == nil
}

// whileServed asks the question before each request, and hands the request to
// next while the interface is served. Otherwise it answers 404 with the reason:
// as the component refused draws, or as text when refused is nil. A stream that
// is already open is not ended.
func whileServed(refused func(error) templ.Component, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := buildServed.refusal()
		if err == nil {
			next.ServeHTTP(w, r)
			return
		}

		if refused == nil {
			answerRefusal(w, err, http.StatusNotFound)
			return
		}
		renderAnswer(r.Context(), w, http.StatusNotFound, refused(err))
	})
}
