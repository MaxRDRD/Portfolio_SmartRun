package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func GenerateRefreshToken() (string, error) {
	b := make([]byte, 64) // 64 байта = 512 бит
	_, err := rand.Read(b)
	if err != nil {
		return "", fmt.Errorf("ошибка генерации байтов: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// GenerateAccessToken генерирует подписанный HS256 JWT access-токен
func GenerateAccessToken(userID int64, duration time.Duration, secret string) (string, error) {
	if secret == "" {
		return "", fmt.Errorf("JWT_SECRET not set")
	}

	claims := AccessTokenClaims{
		UserID:    userID,
		TokenType: TokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(duration)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// Generate2FAPendingToken генерирует короткоживущий токен для прохождения 2FA (не подходит для доступа к API и /refresh)
func Generate2FAPendingToken(userID int64, duration time.Duration, secret string) (string, error) {
	if secret == "" {
		return "", fmt.Errorf("JWT_SECRET not set")
	}

	claims := AccessTokenClaims{
		UserID:    userID,
		TokenType: TokenType2FAPending,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(duration)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// Validate2FAPendingToken проверяет временный токен 2FA и возвращает userID
func Validate2FAPendingToken(tokenString, secret string) (int64, error) {
	if secret == "" {
		return 0, fmt.Errorf("JWT_SECRET not set")
	}

	claims := &AccessTokenClaims{}
	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(token *jwt.Token) (interface{}, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
			return []byte(secret), nil
		},
	)
	if err != nil || !token.Valid {
		return 0, fmt.Errorf("invalid 2fa pending token")
	}
	if claims.TokenType != TokenType2FAPending || claims.UserID <= 0 {
		return 0, fmt.Errorf("invalid token type for 2fa verification")
	}

	return claims.UserID, nil
}
