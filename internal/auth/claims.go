package auth

import "github.com/golang-jwt/jwt/v5"

const (
	TokenTypeAccess     = "access"
	TokenType2FAPending = "2fa_pending"
)

type AccessTokenClaims struct {
	UserID    int64  `json:"sub"`
	TokenType string `json:"typ,omitempty"`
	jwt.RegisteredClaims
}
