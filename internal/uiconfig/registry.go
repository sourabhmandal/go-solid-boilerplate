package uiconfig

import (
	"context"
	"strings"
	"sync"

	"go-backend-template/internal/security"
)

// ComponentRuleMap maps component/action keys to their evaluator functions.
type ComponentRuleMap map[string]Evaluator

// Registry defines the contract for registering and evaluating centralized UI permissions.
type Registry interface {
	RegisterGroup(group string, rules ComponentRuleMap)
	EvaluateAll(ctx context.Context, principal security.Principal) map[string]bool
}

// GroupBuilder provides a fluent builder API to define component rules under a group prefix.
type GroupBuilder struct {
	group string
	rules ComponentRuleMap
}

// NewGroup initializes a new GroupBuilder for the given group name.
func NewGroup(group string) *GroupBuilder {
	cleanGroup := strings.Trim(group, "/")
	cleanGroup = strings.ReplaceAll(cleanGroup, "/", "_")
	return &GroupBuilder{
		group: cleanGroup,
		rules: make(ComponentRuleMap),
	}
}

// WithComponent attaches a component rule to the group.
func (b *GroupBuilder) WithComponent(key string, evaluator Evaluator) *GroupBuilder {
	b.rules[key] = evaluator
	return b
}

// Register registers all group rules with their prefixed keys into the target Registry.
func (b *GroupBuilder) Register(reg Registry) {
	reg.RegisterGroup(b.group, b.rules)
}

// RegistryOption configures a Registry created by NewRegistry.
type RegistryOption func(*registry)

// WithAuthorizer configures the Registry to evaluate RequirePermission rules
// using the given security.Authorizer.
func WithAuthorizer(a security.Authorizer) RegistryOption {
	return func(r *registry) {
		r.authorizer = a
	}
}

type registry struct {
	mu         sync.RWMutex
	rules      map[string]Evaluator
	authorizer security.Authorizer
}

// NewRegistry creates a new Registry and initializes it with starter application rules.
func NewRegistry(opts ...RegistryOption) Registry {
	r := &registry{
		rules: make(map[string]Evaluator),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	r.registerDefaultRules()
	return r
}

func (r *registry) RegisterGroup(group string, rules ComponentRuleMap) {
	r.mu.Lock()
	defer r.mu.Unlock()

	cleanGroup := strings.Trim(group, "/")
	cleanGroup = strings.ReplaceAll(cleanGroup, "/", "_")

	for key, evaluator := range rules {
		prefixedKey := cleanGroup + "_" + key
		r.rules[prefixedKey] = evaluator
	}
}

func (r *registry) EvaluateAll(ctx context.Context, principal security.Principal) map[string]bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.authorizer != nil {
		ctx = withAuthorizer(ctx, r.authorizer)
	}

	result := make(map[string]bool, len(r.rules))
	for key, evaluator := range r.rules {
		result[key] = evaluator(ctx, principal)
	}
	return result
}
