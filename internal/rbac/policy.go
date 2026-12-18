package rbac

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

type Role string

const (
	Guest Role = "guest"
	User  Role = "user"
	Admin Role = "admin"
)

var rank = map[Role]int{Guest: 1, User: 2, Admin: 3}

func (r Role) Valid() bool { return rank[r] != 0 }

//go:embed policy.json
var defaultPolicy []byte

type Policy struct {
	Roles    []Role            `json:"roles"`
	Inherits map[Role][]Role   `json:"inherits"`
	API      map[Role][]string `json:"api"`
	ProPass  []string          `json:"pro_pass"`
}

func Load() (Policy, error) {
	var policy Policy
	if err := json.Unmarshal(defaultPolicy, &policy); err != nil {
		return policy, fmt.Errorf("decode RBAC policy: %w", err)
	}
	declared := make(map[Role]bool, len(policy.Roles))
	for _, role := range policy.Roles {
		if !role.Valid() || declared[role] {
			return policy, fmt.Errorf("invalid or duplicate RBAC role %q", role)
		}
		declared[role] = true
	}
	if len(declared) != len(rank) {
		return policy, fmt.Errorf("RBAC policy must declare guest, user and admin")
	}
	for role, parents := range policy.Inherits {
		if !declared[role] {
			return policy, fmt.Errorf("unknown inheriting RBAC role %q", role)
		}
		for _, parent := range parents {
			if !declared[parent] || rank[parent] >= rank[role] {
				return policy, fmt.Errorf("role %q cannot inherit %q", role, parent)
			}
		}
	}
	for role, rules := range policy.API {
		if !declared[role] {
			return policy, fmt.Errorf("unknown RBAC role %q in API policy", role)
		}
		for _, rule := range rules {
			if !validRule(role, rule) {
				return policy, fmt.Errorf("invalid RBAC rule %q for %q", rule, role)
			}
		}
	}
	for _, rule := range policy.ProPass {
		method, route, _ := strings.Cut(rule, ":")
		if !validRule(User, rule) || strings.Contains(route, "*") ||
			policy.Allows(Guest, method, route) || !policy.Allows(User, method, route) {
			return policy, fmt.Errorf("invalid Pro Pass rule %q", rule)
		}
	}
	return policy, nil
}

func (p Policy) RequiresProPass(method, route string) bool {
	for _, rule := range p.ProPass {
		if rule == method+":"+route {
			return true
		}
	}
	return false
}

func validRule(role Role, rule string) bool {
	if rule == "*" {
		return role == Admin
	}
	method, path, ok := strings.Cut(rule, ":")
	if !ok || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " \t\r\n?#") {
		return false
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	default:
		return false
	}
	return !strings.Contains(strings.TrimSuffix(path, "/*"), "*")
}

func (p Policy) Allows(role Role, method, route string) bool {
	if route == "" || !role.Valid() {
		return false
	}
	target := method + ":" + route
	for _, rule := range p.API[role] {
		if rule == "*" || rule == target {
			return true
		}
		if prefix, wildcard := strings.CutSuffix(
			rule,
			"/*",
		); wildcard &&
			strings.HasPrefix(target, prefix+"/") {
			return true
		}
	}
	for _, parent := range p.Inherits[role] {
		if p.Allows(parent, method, route) {
			return true
		}
	}
	return false
}
