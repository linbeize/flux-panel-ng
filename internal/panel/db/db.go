package db

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open initializes a SQLite database with WAL mode, auto-migrates schema,
// and seeds a default administrator account if the users table is empty.
func Open(dbPath string) (*gorm.DB, error) {
	if dbPath != ":memory:" {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, fmt.Errorf("create db dir %s: %w", dir, err)
			}
		}
	}

	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = fmt.Sprintf("%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	}

	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}

	// Keep SQLite single-writer safe.
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}

	if err := gdb.AutoMigrate(
		&User{},
		&Node{},
		&Tunnel{},
		&UserTunnel{},
		&UserNode{},
		&Forward{},
		&SpeedLimit{},
		&FlowStat{},
		&ForwardFlowStat{},
		&Announcement{},
		&AuditLog{},
		&RedeemCode{},
	); err != nil {
		return nil, fmt.Errorf("automigrate: %w", err)
	}

	// Ensure nodes are marked offline on panel startup until agents reconnect.
	gdb.Model(&Node{}).Where("status = ?", StatusActive).Update("status", StatusDisabled)

	if err := seedDefaultAdmin(gdb); err != nil {
		return nil, err
	}
	if err := EnsureAllDirectTunnels(gdb); err != nil {
		return nil, fmt.Errorf("backfill direct tunnels: %w", err)
	}
	if err := MigrateUserTunnelsToNodes(gdb); err != nil {
		return nil, fmt.Errorf("migrate user tunnels: %w", err)
	}

	return gdb, nil
}

func seedDefaultAdmin(gdb *gorm.DB) error {
	var count int64
	if err := gdb.Model(&User{}).Count(&count).Error; err != nil {
		return fmt.Errorf("count users: %w", err)
	}
	if count > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash default admin password: %w", err)
	}
	admin := User{
		Username:       "admin",
		PasswordHash:   string(hash),
		Role:           RoleAdmin,
		ExpTime:        0,
		FlowLimitBytes: 0,
		FlowResetDay:   1,
		MaxForwards:    99999,
		Status:         StatusActive,
	}
	if err := gdb.Create(&admin).Error; err != nil {
		return fmt.Errorf("seed default admin: %w", err)
	}
	return nil
}
