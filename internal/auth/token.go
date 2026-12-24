package auth

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ErrTokenExpired and ErrTokenInvalid are the two ways Parse rejects a token.
var (
	ErrTokenExpired = errors.New("token has expired")
	ErrTokenInvalid = errors.New("invalid token")
)

// The claim names match the Python service, so tokens it issued stay valid.
type claims struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// Tokens issues and verifies HMAC-signed JWTs.
type Tokens struct {
	secret []byte
	method jwt.SigningMethod
	ttl    time.Duration
	now    func() time.Time
}

// NewTokens returns a token issuer. algorithm must be HS256, HS384 or HS512.
func NewTokens(secret, algorithm string, ttl time.Duration) (*Tokens, error) {
	if secret == "" {
		return nil, errors.New("SECRET_KEY is required")
	}
	methods := map[string]jwt.SigningMethod{
		"HS256": jwt.SigningMethodHS256,
		"HS384": jwt.SigningMethodHS384,
		"HS512": jwt.SigningMethodHS512,
	}
	method, ok := methods[algorithm]
	if !ok {
		return nil, fmt.Errorf("unsupported ALGORITHM %q", algorithm)
	}
	return &Tokens{secret: []byte(secret), method: method, ttl: ttl, now: time.Now}, nil
}

// Issue returns a signed token for the user.
func (t *Tokens) Issue(userID int32, username string) (string, error) {
	return jwt.NewWithClaims(t.method, claims{
		UserID:   strconv.FormatInt(int64(userID), 10),
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(t.now().Add(t.ttl)),
		},
	}).SignedString(t.secret)
}

// Parse verifies a token and returns the user ID it was issued for.
func (t *Tokens) Parse(token string) (int32, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{t.method.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(t.now),
	)
	if errors.Is(err, jwt.ErrTokenExpired) {
		return 0, ErrTokenExpired
	}
	if err != nil {
		return 0, ErrTokenInvalid
	}
	id, err := strconv.ParseInt(c.UserID, 10, 32)
	if err != nil || id <= 0 {
		return 0, ErrTokenInvalid
	}
	return int32(id), nil
}
