package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"flux-panel-ng/internal/panel/db"
)

func TestPasswordAndJWTMiddleware(t *testing.T) {
	hash, err := HashPassword("secret123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !CheckPassword(hash, "secret123") {
		t.Fatal("CheckPassword failed for valid password")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("CheckPassword succeeded for wrong password")
	}

	mgr := NewManager("unit-test-secret", time.Hour)
	user := db.User{ID: 7, Username: "alice", Role: db.RoleUser}
	tok, err := mgr.IssueToken(user)
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	claims, err := mgr.ParseToken(tok)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}
	if claims.UserID != 7 || claims.Username != "alice" || claims.Role != db.RoleUser {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Protected user endpoint
	handler := mgr.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", rec.Code)
	}

	// Admin-only endpoint rejects normal user
	adminHandler := mgr.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	rec = httptest.NewRecorder()
	adminHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin user, got %d", rec.Code)
	}
}
