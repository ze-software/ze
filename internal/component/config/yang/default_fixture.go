// Design: docs/architecture/config/yang-config-design.md -- isolated test fixtures.

package yang

import "github.com/ze-software/ze/internal/component/config/yang/model"

type defaultSchemaFixture struct {
	schema *Resolved
	err    error
}

// UseDefaultSchemaFixture supplies an already compiled case or its compile
// error to the process-reader tests that need to drive the actual default
// entry point. The caller MUST restore it and must run serially with other
// tests that use the process schema. The registered modules stay immutable.
func UseDefaultSchemaFixture(declarations []*model.Module, compileErr error) (restore func()) {
	fixture := &defaultSchemaFixture{err: compileErr}
	if compileErr == nil {
		fixture.schema, fixture.err = LinkWithBusParticipants(declarations, BusParticipantTargets())
	}
	defaultSchema.mu.Lock()
	previous := defaultSchema.fixture
	defaultSchema.fixture = fixture
	defaultSchema.mu.Unlock()
	return func() {
		defaultSchema.mu.Lock()
		defaultSchema.fixture = previous
		defaultSchema.mu.Unlock()
	}
}
