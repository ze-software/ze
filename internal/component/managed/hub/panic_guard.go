// Design: docs/architecture/fleet-config.md -- panic containment per managed client connection.
// Related: managed_serve.go -- ManagedServer.handleConn, the managed client task's boundary.

package hub

import (
	"sync"

	"github.com/ze-software/ze/internal/core/taskguard"
)

// taskManagedClient is the task label of ManagedServer.handleConn in
// ze_task_panics_total{component="plugin"}.
const taskManagedClient = "managed-client"

// managedClientRestart tells the operator what a contained panic does to the
// managed client it hit.
const managedClientRestart = "that managed client's connection closes and its name is released; " +
	"the client connects again on its own schedule, and every other client keeps its connection"

// managedPanicTask is the panic boundary of one managed client connection.
type managedPanicTask struct {
	guard  *taskguard.Guard
	client taskguard.Task
}

// managedPanics builds the managed client guard once, on the first
// connection that defers it.
var managedPanics = sync.OnceValue(func() *managedPanicTask {
	guard := taskguard.New("plugin", managedLogger())
	return &managedPanicTask{guard: guard, client: guard.Task(taskManagedClient, managedClientRestart)}
})
