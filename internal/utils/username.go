package utils

import (
	"regexp"
	"strings"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,31}$`)

// NormalizeUsername applies the same rules to registration, login and profile edits.
func NormalizeUsername(value string) (string, bool) {
	username := strings.ToLower(strings.TrimSpace(value))
	return username, usernamePattern.MatchString(username)
}
