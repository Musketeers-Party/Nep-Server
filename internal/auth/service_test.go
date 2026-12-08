package auth

import (
	"errors"
	"strings"
	"testing"

	"nep-server/internal/utils"
	"nep-server/pkg/core"
)

func TestRegistrationPasswordLengthMessages(t *testing.T) {
	for _, test := range []struct {
		name     string
		password string
		message  string
	}{
		{"short Unicode password", strings.Repeat("é", 5), "at least 6 characters"},
		{"long ASCII password", strings.Repeat("a", 13), "at most 12 characters"},
		{"long Unicode password", strings.Repeat("🔑", 13), "at most 12 characters"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var service Service
			_, err := service.createAccount(t.Context(), "tester", "", []byte(test.password))
			var problem *core.Problem
			if !errors.As(err, &problem) || problem.Code != utils.InvalidInput ||
				!strings.Contains(problem.Message, test.message) || strings.Contains(problem.Message, "bytes") {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

func TestChangePasswordRejectsSupabaseIdentity(t *testing.T) {
	var service Service
	err := service.changePassword(t.Context(), Identity{Anonymous: true}, changePasswordInput{})
	var problem *core.Problem
	if !errors.As(err, &problem) || problem.Code != utils.Forbidden {
		t.Fatalf("expected Supabase-managed password to be rejected, got %v", err)
	}
}
