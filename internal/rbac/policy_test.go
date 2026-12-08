package rbac

import "testing"

func TestPolicyUsesRouteAndMethod(t *testing.T) {
	p, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		role   Role
		method string
		path   string
		allow  bool
	}{
		{Guest, "GET", "/docs/*any", true},
		{Guest, "GET", "/docs-extra/*any", false},
		{Guest, "POST", "/v1/auth/login", false},
		{Guest, "GET", "/v1/users/me", false},
		{User, "GET", "/v1/policy", true},
		{User, "POST", "/v1/gems/:id/unlock", true},
		{User, "GET", "/v1/gems/:id/unlock", false},
		{User, "GET", "/v1/admin-only", false},
		{Admin, "GET", "/v1/admin-only", true},
		{Admin, "GET", "", false},
	}
	for _, tt := range tests {
		if got := p.Allows(tt.role, tt.method, tt.path); got != tt.allow {
			t.Errorf("%s %s %s: got %t, want %t", tt.role, tt.method, tt.path, got, tt.allow)
		}
	}
}
