// Design: ai/patterns/registration.md -- gNMI login-service registration
// Related: register.go -- gNMI service block and doctor registrations

package gnmi

import "github.com/ze-software/ze/internal/component/config/loginservice"

// loginServiceGNMI is the registered login-service name for gNMI per-user
// authentication.
const loginServiceGNMI = "gnmi"

func init() {
	loginservice.MustRegister(loginservice.Entry{
		Name:        loginServiceGNMI,
		Owner:       "internal/component/gnmi",
		Description: "gNMI per-user metadata authentication",
	})
}
