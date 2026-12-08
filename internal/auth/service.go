package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	localIssuer            = "nep-server"
	localAudience          = "nep-api"
	minPasswordCharacters  = 6
	maxPasswordCharacters  = 12
	maxBcryptPasswordBytes = 72
)

var (
	usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,31}$`)
	unauthorized    = &core.Problem{
		Status:  401,
		Code:    utils.Unauthorized,
		Message: "Invalid credentials or bearer token",
	}
	invalidCredentials = &core.Problem{
		Status:  400,
		Code:    utils.InvalidInput,
		Message: "Provide one valid username or email and a password",
	}
	loginUnavailable = &core.Problem{
		Status:  503,
		Code:    utils.ServiceUnavailable,
		Message: "Password login is unavailable",
	}
	registrationUnavailable = &core.Problem{
		Status:  503,
		Code:    utils.ServiceUnavailable,
		Message: "Password registration is unavailable",
	}
)

type Service struct {
	repo     *Repository
	secret   []byte
	provider provider
	dummy    []byte
}

func newService(repo *Repository, secret, issuer string) (*Service, error) {
	a := &Service{repo: repo, secret: []byte(secret)}
	a.provider.issuer = issuer
	a.provider.client = &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if secret != "" {
		if len(secret) < 32 {
			return nil, errors.New(
				"AUTH_SIGNING_SECRET is too short; use a high-entropy secret of at least 32 ASCII characters",
			)
		}
		var err error
		a.dummy, err = bcrypt.GenerateFromPassword(
			[]byte("unused dummy password"),
			bcrypt.DefaultCost,
		)
		if err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *Service) passwordLoginEnabled() bool { return len(a.secret) != 0 }

func (a *Service) login(ctx context.Context, input loginInput) (loginResult, error) {
	if !a.passwordLoginEnabled() {
		return loginResult{}, loginUnavailable
	}
	var identifier string
	for _, value := range []string{input.Identifier, input.Username, input.Email} {
		if value = normalize(value); value != "" {
			if identifier != "" {
				return loginResult{}, invalidCredentials
			}
			identifier = value
		}
	}
	isEmail := strings.Contains(identifier, "@")
	validIdentifier := usernamePattern.MatchString(identifier)
	if isEmail {
		validIdentifier = validEmail(identifier)
	}
	if !validIdentifier || len(input.Password) < 1 || len(input.Password) > maxBcryptPasswordBytes {
		return loginResult{}, invalidCredentials
	}
	account, found, err := a.repo.account(ctx, identifier, isEmail)
	if err != nil {
		return loginResult{}, err
	}
	hash := a.dummy
	if found {
		hash = []byte(account.PasswordHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil || !found {
		return loginResult{}, unauthorized
	}
	now := time.Now()
	const ttl = time.Hour
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer: localIssuer, Audience: jwt.ClaimStrings{localAudience}, Subject: account.ID,
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	})
	raw, err := token.SignedString(a.secret)
	if err != nil {
		return loginResult{}, err
	}
	return loginResult{AccessToken: raw, TokenType: "Bearer", ExpiresIn: int(ttl.Seconds())}, nil
}

func normalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func validEmail(value string) bool {
	if len(value) > 254 || !strings.Contains(value, "@") {
		return false
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && address.Name == ""
}

func (a *Service) createAccount(
	ctx context.Context,
	username, email string,
	password []byte,
) (profile, error) {
	username, email = normalize(username), normalize(email)
	passwordLength := utf8.RuneCount(password)
	var message string
	switch {
	case username == "" && email == "":
		message = "Provide a username or email"
	case username != "" && !usernamePattern.MatchString(username):
		message = "Username must be 3–32 letters, numbers, or ._- (start alphanumeric)"
	case email != "" && !validEmail(email):
		message = "Invalid email address"
	case passwordLength < minPasswordCharacters:
		message = "Password must be at least 6 characters long"
	case passwordLength > maxPasswordCharacters:
		message = "Password must be at most 12 characters long"
	}
	if message != "" {
		return profile{}, &core.Problem{Status: 400, Code: utils.InvalidInput, Message: message}
	}
	hash, err := bcrypt.GenerateFromPassword(password, bcrypt.DefaultCost)
	if err != nil {
		return profile{}, err
	}
	return a.repo.createAccount(ctx, username, email, string(hash))
}

func (a *Service) me(ctx context.Context, caller identity) (profile, error) {
	if !caller.local {
		return profile{ID: caller.id, Anonymous: caller.anonymous}, nil
	}
	result, found, err := a.repo.profile(ctx, caller.id)
	if err != nil {
		return profile{}, err
	}
	if !found {
		return profile{}, &core.Problem{
			Status:  404,
			Code:    utils.NotFound,
			Message: "Account not found",
		}
	}
	return result, nil
}

func (a *Service) verify(ctx context.Context, raw string) (identity, error) {
	claims := new(tokenClaims)
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"HS256", "ES256", "RS256"}),
		jwt.WithExpirationRequired(),
	)
	token, err := parser.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		if token.Method == jwt.SigningMethodHS256 && len(a.secret) != 0 &&
			claims.Issuer == localIssuer {
			return a.secret, nil
		}
		if token.Method != jwt.SigningMethodHS256 && a.provider.issuer != "" &&
			claims.Issuer == a.provider.issuer {
			return a.provider.key(ctx, token)
		}
		return nil, errors.New("unknown token issuer or signing algorithm")
	})
	if err != nil {
		return identity{}, err
	}
	local := token.Method == jwt.SigningMethodHS256
	audience := "authenticated"
	if local {
		audience = localAudience
	}
	if err := jwt.NewValidator(jwt.WithAudience(audience)).Validate(claims); err != nil {
		return identity{}, err
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || id == uuid.Nil {
		return identity{}, errors.New("invalid token subject")
	}
	return identity{id: id.String(), local: local, anonymous: !local && claims.Anonymous}, nil
}
