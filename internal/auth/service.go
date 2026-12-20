package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"nep-server/internal/rbac"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var unauthorized = &core.Problem{
	Status:  http.StatusUnauthorized,
	Code:    utils.Unauthorized,
	Message: "Invalid or expired bearer token",
}

type Identity struct {
	ID        string
	Anonymous bool
	Role      rbac.Role
	ExpiresAt time.Time
}

type Service struct {
	repo     *Repository
	provider provider
}

func (a *Service) verify(ctx context.Context, raw string) (Identity, error) {
	var claims struct {
		jwt.RegisteredClaims
		Anonymous bool `json:"is_anonymous"`
	}
	_, err := jwt.ParseWithClaims(
		raw,
		&claims,
		func(token *jwt.Token) (any, error) {
			if claims.Issuer != a.provider.issuer {
				return nil, errors.New("unknown token issuer")
			}
			return a.provider.key(ctx, token)
		},
		jwt.WithValidMethods([]string{"ES256", "RS256"}),
		jwt.WithIssuer(
			a.provider.issuer,
		),
		jwt.WithAudience("authenticated"),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return Identity{}, err
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || id == uuid.Nil {
		return Identity{}, errors.New("invalid token subject")
	}
	return Identity{ID: id.String(), Anonymous: claims.Anonymous, ExpiresAt: claims.ExpiresAt.Time}, nil
}

func (a *Service) authenticate(ctx context.Context, token string) (Identity, error) {
	caller, err := a.verify(ctx, token)
	if err != nil {
		return Identity{}, unauthorized
	}
	role, err := a.repo.accountRole(ctx, caller.ID)
	if err != nil || (role != "" && !role.Valid()) {
		return Identity{}, &core.Problem{
			Status:  http.StatusServiceUnavailable,
			Code:    utils.ServiceUnavailable,
			Message: "Unable to verify account access",
		}
	}
	if role == "" {
		return Identity{}, unauthorized
	}
	caller.Role = role
	return caller, nil
}
