package agent

import (
	"context"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.Agent = (*RouterAgent)(nil)

// RouterAgent dispatches each TaskAssignment to the provider requested via
// assignment.ProviderOverride (e.g. "claude-cli", "claude-docker", "codex-cli", "gemini-cli", "stub"),
// falling back gracefully to the configured default agent.
type RouterAgent struct {
	defaultAgent contracts.Agent
	providers    map[string]contracts.Agent
}

func NewRouterAgent(defaultAgent contracts.Agent, providers map[string]contracts.Agent) *RouterAgent {
	normalized := make(map[string]contracts.Agent, len(providers))
	for k, v := range providers {
		if v == nil {
			continue
		}
		normalized[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return &RouterAgent{
		defaultAgent: defaultAgent,
		providers:    normalized,
	}
}

func (r *RouterAgent) Name() string {
	if r.defaultAgent != nil {
		return "router(" + r.defaultAgent.Name() + ")"
	}
	return "router"
}

func (r *RouterAgent) Capabilities() contracts.AgentCapabilities {
	if r.defaultAgent != nil {
		return r.defaultAgent.Capabilities()
	}
	return contracts.AgentCapabilities{SupportsCancellation: true}
}

func (r *RouterAgent) resolve(providerOverride string) contracts.Agent {
	key := strings.ToLower(strings.TrimSpace(providerOverride))
	if key != "" && key != "auto" {
		if ag, ok := r.providers[key]; ok {
			return ag
		}
	}
	return r.defaultAgent
}

func (r *RouterAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	return r.resolve(assignment.ProviderOverride).Inspect(ctx, assignment)
}

func (r *RouterAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	return r.resolve(assignment.ProviderOverride).Execute(ctx, assignment)
}
