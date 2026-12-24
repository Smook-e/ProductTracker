package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const testSecret = "test-secret-key-that-is-32-bytes!!"

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("s3cret-password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Errorf("unexpected hash format: %s", hash)
	}
	for password, want := range map[string]bool{"s3cret-password": true, "wrong": false} {
		got, err := VerifyPassword(password, hash)
		if err != nil || got != want {
			t.Errorf("VerifyPassword(%q) = %v, %v; want %v", password, got, err, want)
		}
	}
}

// The hash below was produced by pwdlib, which the Python service used.
func TestVerifiesPythonHash(t *testing.T) {
	const hash = "$argon2id$v=19$m=65536,t=3,p=4$gGXGYa4UiWUue8TT4jLXVg$A+RKNQ3gAaBRp74HkJe1fYNBTQopCHuPZrs8ONk+y2Y"
	ok, err := VerifyPassword("correct horse battery", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword = %v, %v; want true", ok, err)
	}
}

func newTokens(t *testing.T) *Tokens {
	t.Helper()
	tokens, err := NewTokens(testSecret, "HS256", 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func TestTokenRoundTrip(t *testing.T) {
	tokens := newTokens(t)
	token, err := tokens.Issue(42, "g")
	if err != nil {
		t.Fatal(err)
	}
	id, err := tokens.Parse(token)
	if err != nil || id != 42 {
		t.Fatalf("Parse = %d, %v; want 42", id, err)
	}
}

// The token below was produced by PyJWT with the same claims the old API used.
func TestParsesPythonToken(t *testing.T) {
	const token = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiNyIsInVzZXJuYW1lIjoiZyIsImV4cCI6NDEwMjQ0NDgwMH0.3Pbyk2oZu460iWgA3yz0jBgT7rx4DPBpnMFZyKcTRzc"
	id, err := newTokens(t).Parse(token)
	if err != nil || id != 7 {
		t.Fatalf("Parse = %d, %v; want 7", id, err)
	}
}

func TestTokenRejection(t *testing.T) {
	tokens := newTokens(t)
	valid, err := tokens.Issue(1, "g")
	if err != nil {
		t.Fatal(err)
	}

	expired := newTokens(t)
	expired.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, err := expired.Parse(valid); !errors.Is(err, ErrTokenExpired) {
		t.Errorf("expired token: got %v", err)
	}

	other, err := NewTokens("a-completely-different-secret-key!", "HS256", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Parse(valid); !errors.Is(err, ErrTokenInvalid) {
		t.Errorf("wrong secret: got %v", err)
	}

	const unsigned = "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJ1c2VyX2lkIjoiMSIsImV4cCI6NDEwMjQ0NDgwMH0."
	for _, token := range []string{"", "garbage", unsigned} {
		if _, err := tokens.Parse(token); !errors.Is(err, ErrTokenInvalid) {
			t.Errorf("Parse(%q): got %v", token, err)
		}
	}
}

func TestNewTokensRejectsBadSettings(t *testing.T) {
	if _, err := NewTokens("", "HS256", time.Minute); err == nil {
		t.Error("empty secret accepted")
	}
	if _, err := NewTokens(testSecret, "none", time.Minute); err == nil {
		t.Error("alg none accepted")
	}
}
