package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestGenerateJWTDoesNotSetExpiry(t *testing.T) {
	t.Parallel()

	tokenStr, err := GenerateJWT(42, "alice", "admin", []byte("secret"))
	if err != nil {
		t.Fatalf("GenerateJWT() error = %v", err)
	}

	claims, err := ParseJWT(tokenStr, []byte("secret"))
	if err != nil {
		t.Fatalf("ParseJWT() error = %v", err)
	}
	if claims.ExpiresAt != nil {
		t.Fatalf("GenerateJWT() ExpiresAt = %v, want nil", claims.ExpiresAt)
	}
}

func TestParseJWTAcceptsExpiredSavedToken(t *testing.T) {
	t.Parallel()

	secret := []byte("secret")
	tokenStr, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		UserID:   42,
		Username: "alice",
		Role:     "admin",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
	}).SignedString(secret)
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}

	claims, err := ParseJWT(tokenStr, secret)
	if err != nil {
		t.Fatalf("ParseJWT() error = %v", err)
	}
	if claims.UserID != 42 || claims.Username != "alice" || claims.Role != "admin" {
		t.Fatalf("ParseJWT() claims = %#v, want saved user claims", claims)
	}
}
