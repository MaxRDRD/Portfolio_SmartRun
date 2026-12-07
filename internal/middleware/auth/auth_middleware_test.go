package authmiddleware

import (
	"SmartRun/internal/auth"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuthMiddleware_JWT(t *testing.T) {
	const secret = "test-jwt-secret-key-32-bytes-long"
	mw := NewAuthMiddleware(secret)

	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid, ok := auth.GetUserID(r.Context())
		require.True(t, ok)
		assert.Equal(t, int64(42), uid)
		w.WriteHeader(http.StatusOK)
	})

	t.Run("accepts valid access token", func(t *testing.T) {
		token, err := auth.GenerateAccessToken(42, 15*time.Minute, secret)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()

		mw.JWT(nextHandler).ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("rejects 2fa pending token to prevent 2FA bypass", func(t *testing.T) {
		pendingToken, err := auth.Generate2FAPendingToken(42, 5*time.Minute, secret)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer "+pendingToken)
		rec := httptest.NewRecorder()

		mw.JWT(nextHandler).ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("rejects token signed with wrong secret", func(t *testing.T) {
		token, err := auth.GenerateAccessToken(42, 15*time.Minute, "wrong-secret")
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()

		mw.JWT(nextHandler).ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("rejects missing authorization header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		rec := httptest.NewRecorder()

		mw.JWT(nextHandler).ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}
