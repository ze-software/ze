// Design: docs/architecture/testing/interop.md -- PPPoE accounting against FreeRADIUS
// Related: accounting_freeradius.go -- the plan and the checker this registers
//
// The scenario needs Ze's PPPoE access concentrator and its RADIUS accountant,
// so it is offered only in a build that carries ze_l2tp, as checkers_l2tp.go
// explains for the codec scenarios.

//go:build ze_l2tp

package pppoe

// This registry entry adds the scenario's checker and its three-peer topology
// without changing any existing scenario.
func init() {
	wireCheckers[accountingScenario] = checkPPPoEAccountingFreeRADIUS
	scenarioPlans[accountingScenario] = accountingPlan
}
