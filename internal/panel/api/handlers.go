package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/service"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeErr(w, http.StatusBadRequest, "username and password are required")
		return
	}

	clientIP := remoteHost(r)
	if ok, wait := s.loginLimiter.Allow(clientIP, req.Username); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, "too many failed attempts, please try again later")
		return
	}

	var usr db.User
	if err := s.gdb.Where("username = ?", req.Username).First(&usr).Error; err != nil {
		s.loginLimiter.Fail(clientIP, req.Username)
		writeErr(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if !auth.CheckPassword(usr.PasswordHash, req.Password) {
		s.loginLimiter.Fail(clientIP, req.Username)
		writeErr(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	s.loginLimiter.Success(clientIP, req.Username)
	if usr.Status != db.StatusActive {
		writeErr(w, http.StatusForbidden, "account is disabled")
		return
	}
	if auth.IsLegacyMD5Hash(usr.PasswordHash) {
		if newHash, err := auth.HashPassword(req.Password); err == nil {
			_ = s.gdb.Model(&usr).Update("password_hash", newHash).Error
			usr.PasswordHash = newHash
		}
	}

	token, err := s.auth.IssueToken(usr)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to issue token")
		return
	}

	s.recordAudit(r, usr.ID, usr.Username, "audit", "auth.login", usr.Username, "login success")

	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  usr,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var usr db.User
	if err := s.gdb.First(&usr, claims.UserID).Error; err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	writeJSON(w, http.StatusOK, usr)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.NewPassword) < 6 {
		writeErr(w, http.StatusBadRequest, "new password must be at least 6 characters")
		return
	}

	var usr db.User
	if err := s.gdb.First(&usr, claims.UserID).Error; err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if !auth.CheckPassword(usr.PasswordHash, req.OldPassword) {
		writeErr(w, http.StatusBadRequest, "current password is incorrect")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to hash password")
		return
	}
	if err := s.gdb.Model(&usr).Update("password_hash", hash).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "auth.password", claims.Username, "password updated")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	isAdmin := claims.Role == db.RoleAdmin

	var totalNodes, onlineNodes int64
	s.gdb.Model(&db.Node{}).Count(&totalNodes)
	s.gdb.Model(&db.Node{}).Where("status = ?", db.StatusActive).Count(&onlineNodes)

	var totalForwards, activeForwards, totalTunnels int64
	if isAdmin {
		s.gdb.Model(&db.Forward{}).Count(&totalForwards)
		s.gdb.Model(&db.Forward{}).Where("status = ?", db.StatusActive).Count(&activeForwards)
		s.gdb.Model(&db.Tunnel{}).Count(&totalTunnels)
	} else {
		s.gdb.Model(&db.Forward{}).Where("user_id = ?", claims.UserID).Count(&totalForwards)
		s.gdb.Model(&db.Forward{}).Where("user_id = ? AND status = ?", claims.UserID, db.StatusActive).Count(&activeForwards)
		s.gdb.Model(&db.UserNode{}).Where("user_id = ?", claims.UserID).Count(&totalTunnels)
	}

	var usr db.User
	_ = s.gdb.First(&usr, claims.UserID).Error

	var totalInBytes, totalOutBytes int64
	if isAdmin {
		type sumRes struct {
			InSum  int64
			OutSum int64
		}
		var sr sumRes
		s.gdb.Model(&db.Forward{}).Select("COALESCE(SUM(in_flow),0) as in_sum, COALESCE(SUM(out_flow),0) as out_sum").Scan(&sr)
		totalInBytes = sr.InSum
		totalOutBytes = sr.OutSum
	} else {
		totalInBytes = usr.InFlow
		totalOutBytes = usr.OutFlow
	}

	// Build 24h hourly series
	now := time.Now().Truncate(time.Hour)
	buckets := make([]string, 24)
	for i := 0; i < 24; i++ {
		buckets[i] = now.Add(time.Duration(i-23) * time.Hour).Format("2006-01-02 15:00")
	}

	type hourAgg struct {
		HourBucket string
		InBytes    int64
		OutBytes   int64
	}
	var rows []hourAgg
	q := s.gdb.Model(&db.FlowStat{}).
		Select("hour_bucket, COALESCE(SUM(in_bytes),0) as in_bytes, COALESCE(SUM(out_bytes),0) as out_bytes").
		Where("hour_bucket IN ?", buckets).
		Group("hour_bucket")
	if !isAdmin {
		q = q.Where("user_id = ?", claims.UserID)
	}
	q.Scan(&rows)

	aggMap := make(map[string]hourAgg, len(rows))
	for _, row := range rows {
		aggMap[row.HourBucket] = row
	}
	series := make([]map[string]any, 0, 24)
	for _, b := range buckets {
		row := aggMap[b]
		label := b
		if len(b) >= 16 {
			label = b[11:16]
		}
		series = append(series, map[string]any{
			"hour":      b,
			"label":     label,
			"in_bytes":  row.InBytes,
			"out_bytes": row.OutBytes,
		})
	}

	todayIn, todayOut, _, _ := s.computeTrafficRange(claims.UserID, isAdmin, "today")
	monthIn, monthOut, dailySeries, topForwards := s.computeTrafficRange(claims.UserID, isAdmin, "month")
	if len(topForwards) > 5 {
		topForwards = topForwards[:5]
	}

	var liveInBps, liveOutBps uint64
	for _, nm := range s.hub.GetAllNodeMetrics() {
		liveInBps += nm.FwdInBps
		liveOutBps += nm.FwdOutBps
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_nodes":      totalNodes,
		"online_nodes":     onlineNodes,
		"total_tunnels":    totalTunnels,
		"total_forwards":   totalForwards,
		"active_forwards":  activeForwards,
		"total_in_bytes":   totalInBytes,
		"total_out_bytes":  totalOutBytes,
		"today_in_bytes":   todayIn,
		"today_out_bytes":  todayOut,
		"month_in_bytes":   monthIn,
		"month_out_bytes":  monthOut,
		"live_in_bps":      liveInBps,
		"live_out_bps":     liveOutBps,
		"user_exp_time":    usr.ExpTime,
		"user_max_forwards": usr.MaxForwards,
		"user_flow_limit":  usr.FlowLimitBytes,
		"user_in_flow":     usr.InFlow,
		"user_out_flow":    usr.OutFlow,
		"traffic_series":   series,
		"daily_series":     dailySeries,
		"top_forwards":     topForwards,
	})
}

func (s *Server) handleListForwards(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var forwards []db.Forward
	// Rules are private to their owner: even admins only list their own here.
	q := s.gdb.Order("id DESC").Where("user_id = ?", claims.UserID)
	if err := q.Find(&forwards).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	liveRules := s.hub.GetAllRuleMetrics()
	type forwardWithLive struct {
		db.Forward
		InBps       uint64 `json:"in_bps"`
		OutBps      uint64 `json:"out_bps"`
		ActiveConns int    `json:"active_conns"`
	}
	out := make([]forwardWithLive, 0, len(forwards))
	for _, f := range forwards {
		lm := liveRules[f.ID]
		out = append(out, forwardWithLive{
			Forward:     f,
			InBps:       lm.InBps,
			OutBps:      lm.OutBps,
			ActiveConns: lm.ActiveConns,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateForward(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var req service.CreateForwardReq
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	fwd, err := s.svc.CreateForward(claims.UserID, claims.Role == db.RoleAdmin, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "forward.create", fwd.Name, fmt.Sprintf(":%d -> %s", fwd.InPort, fwd.RemoteAddr))
	writeJSON(w, http.StatusCreated, fwd)
}

func (s *Server) handleUpdateForward(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid forward id")
		return
	}
	var req service.UpdateForwardReq
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	fwd, err := s.svc.UpdateForward(claims.UserID, claims.Role == db.RoleAdmin, id, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "forward.update", fwd.Name, fmt.Sprintf(":%d -> %s", fwd.InPort, fwd.RemoteAddr))
	writeJSON(w, http.StatusOK, fwd)
}

func (s *Server) handleDeleteForward(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid forward id")
		return
	}
	if err := s.svc.DeleteForward(claims.UserID, claims.Role == db.RoleAdmin, id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "forward.delete", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleToggleForward(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid forward id")
		return
	}
	fwd, err := s.svc.ToggleForward(claims.UserID, claims.Role == db.RoleAdmin, id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "forward.toggle", fwd.Name, fmt.Sprintf("status=%d", fwd.Status))
	writeJSON(w, http.StatusOK, fwd)
}

func (s *Server) handleDiagnoseForward(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid forward id")
		return
	}
	res, err := s.svc.DiagnoseForward(claims.UserID, claims.Role == db.RoleAdmin, id)
	if err != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "conn", "forward.diagnose", strconv.FormatInt(id, 10), "error: "+err.Error())
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := ""
	if len(res.Results) > 0 {
		first := res.Results[0]
		if first.Reachable {
			detail = fmt.Sprintf("%s reachable %.2fms", first.Target, first.LatencyMs)
		} else {
			detail = fmt.Sprintf("%s unreachable: %s", first.Target, first.Error)
		}
	}
	s.recordAudit(r, claims.UserID, claims.Username, "conn", "forward.diagnose", strconv.FormatInt(id, 10), detail)
	writeJSON(w, http.StatusOK, res)
}
