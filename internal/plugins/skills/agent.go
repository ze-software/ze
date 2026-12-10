// Design: docs/features/ai-first.md — setting an operator's agent up to use Ze
// Related: register.go — the four commands' local and daemon registrations
// Related: agent_skill.go — create, show and delete agent skill on both routes
// Related: main.go — the bundled guides the ze stub sends the agent to

package skills

// The wire methods ze-skills-cmd.yang declares on the four nodes.
const (
	wireCreateAgentSkill = "ze-skills:create-agent-skill"
	wireShowAgentSkill   = "ze-skills:show-agent-skill"
	wireDeleteAgentSkill = "ze-skills:delete-agent-skill"
	wireShowAgentContext = "ze-skills:show-agent-context"
)
