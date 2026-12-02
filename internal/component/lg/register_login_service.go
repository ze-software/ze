// Design: ai/patterns/registration.md -- looking-glass login-service registration
// Related: register.go -- looking-glass service block and doctor registrations

package lg

import "github.com/ze-software/ze/internal/component/config/loginservice"

// loginServiceLG is the registered login-service name for looking-glass
// per-user authentication.
const loginServiceLG = "looking-glass"

func init() {
	loginservice.MustRegister(loginservice.Entry{
		Name:        loginServiceLG,
		Owner:       "internal/component/lg",
		Description: "Looking glass form, Basic Auth, and session cookie login",
	})
}
