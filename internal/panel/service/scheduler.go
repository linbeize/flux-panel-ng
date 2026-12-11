package service

import (
	"context"
	"log"
	"time"

	"flux-panel-ng/internal/panel/db"
)

// RunScheduler periodically enforces account/tunnel expiration and monthly traffic resets.
func (s *ForwardService) RunScheduler(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	// Run one pass shortly after startup
	s.runSchedulerTick()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runSchedulerTick()
		}
	}
}

func (s *ForwardService) runSchedulerTick() {
	now := time.Now()
	nowMs := now.UnixMilli()
	monthKey := now.Format("2006-01")
	day := now.Day()

	// 1. Check expired users
	var expiredUsers []db.User
	if err := s.gdb.Where("role <> ? AND status = ? AND exp_time > 0 AND exp_time < ?",
		db.RoleAdmin, db.StatusActive, nowMs).Find(&expiredUsers).Error; err == nil {
		for _, u := range expiredUsers {
			log.Printf("[scheduler] user #%d (%s) expired, disabling", u.ID, u.Username)
			_ = s.gdb.Model(&db.User{}).Where("id = ?", u.ID).Update("status", db.StatusDisabled).Error
			s.PauseUserForwards(u.ID)
		}
	}

	// 2. Check expired user-node grants
	var expiredUTs []db.UserNode
	if err := s.gdb.Where("status = ? AND exp_time > 0 AND exp_time < ?",
		db.StatusActive, nowMs).Find(&expiredUTs).Error; err == nil {
		for _, ut := range expiredUTs {
			log.Printf("[scheduler] user_node #%d expired, disabling", ut.ID)
			_ = s.gdb.Model(&db.UserNode{}).Where("id = ?", ut.ID).Update("status", db.StatusDisabled).Error
			s.PauseUserNodeForwards(ut.UserID, ut.NodeID, false)
		}
	}

	// 3. Monthly traffic reset for users
	var resetUsers []db.User
	if err := s.gdb.Where("flow_reset_day = ? AND last_reset_month <> ?", day, monthKey).Find(&resetUsers).Error; err == nil {
		for _, u := range resetUsers {
			_ = s.gdb.Model(&db.User{}).Where("id = ?", u.ID).Updates(map[string]any{
				"in_flow":          0,
				"out_flow":         0,
				"last_reset_month": monthKey,
			}).Error
		}
	}

	// 4. Monthly traffic reset for user-node grants
	var resetUTs []db.UserNode
	if err := s.gdb.Where("flow_reset_day = ? AND last_reset_month <> ?", day, monthKey).Find(&resetUTs).Error; err == nil {
		for _, ut := range resetUTs {
			_ = s.gdb.Model(&db.UserNode{}).Where("id = ?", ut.ID).Updates(map[string]any{
				"in_flow":          0,
				"out_flow":         0,
				"last_reset_month": monthKey,
			}).Error
		}
	}
}
