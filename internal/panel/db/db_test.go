package db

import (
	"path/filepath"
	"testing"
)

func TestOpenAndSeedDefaultAdmin(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "test.db")
	gdb, err := Open(dbFile)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	var count int64
	if err := gdb.Model(&User{}).Count(&count).Error; err != nil {
		t.Fatalf("count users failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 seeded admin user, got %d", count)
	}

	var admin User
	if err := gdb.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("default admin missing: %v", err)
	}
	if admin.Role != RoleAdmin || admin.Status != StatusActive {
		t.Fatalf("unexpected admin role/status: %+v", admin)
	}

	// Re-opening must remain idempotent and not duplicate admin
	gdb2, err := Open(dbFile)
	if err != nil {
		t.Fatalf("re-open failed: %v", err)
	}
	gdb2.Model(&User{}).Count(&count)
	if count != 1 {
		t.Fatalf("expected still 1 user after re-open, got %d", count)
	}
}
