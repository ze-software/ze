//go:build (ze_web && ze_bgp) || (ze_web && ze_ssh && ze_rest && ze_grpc)

// Design: docs/architecture/api/commands.md -- stream command accounting test helper.

package hub

type webStreamAccounting struct{ starts, stops []string }

func (a *webStreamAccounting) CommandStart(username, remote, input string) string {
	a.starts = append(a.starts, username+"|"+remote+"|"+input)
	return "web-stream-task"
}

func (a *webStreamAccounting) CommandStop(_, username, remote, input string) {
	a.stops = append(a.stops, username+"|"+remote+"|"+input)
}
