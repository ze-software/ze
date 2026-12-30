// Design: docs/architecture/api/process-protocol.md -- Shutdown, what ends before Run returns.
// Related: sdk.go -- Run, which joins the running handlers
package sdk

// OnStopping sets the function that Run calls once when its event loop has ended, for
// whatever reason, before it joins the event handler that still runs. An event handler of
// an internal plugin can wait for the engine then, and Run waits for it. So a plugin ends
// the context of such a call here. Cleanup that needs the handlers to be over runs after
// Run returned. A Run that fails before its event loop does not call fn.
//
// It covers the event handler alone. The callbacks that run on workers of their own, such
// as those of OnEventSettlement and OnSourcePolicy, are joined inside the event loop, so
// before fn. The SDK cancels the context that it gave them, and they MUST end by it.
//
// fn MUST NOT wait for a handler. The engine can already refuse calls when it runs.
// Callers MUST register it before Run.
func (p *Plugin) OnStopping(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onStopping = fn
}

// stopping runs the registered OnStopping function, if any.
func (p *Plugin) stopping() {
	p.mu.Lock()
	fn := p.onStopping
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
}
