package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/panel/service"
	"flux-panel-ng/internal/protocol"

	"gorm.io/gorm"
)

func clientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) recordAudit(r *http.Request, userID int64, username, category, action, target, detail string) {
	if category == "" {
		category = "audit"
	}
	entry := db.AuditLog{
		UserID:   userID,
		Username: username,
		Category: category,
		Action:   action,
		Target:   target,
		Detail:   detail,
		SourceIP: clientIP(r),
	}
	_ = s.gdb.Create(&entry).Error
}

// --- Forwards Import / Export ---

func (s *Server) handleExportForwards(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var forwards []db.Forward
	q := s.gdb.Order("id ASC")
	if claims.Role != db.RoleAdmin {
		q = q.Where("user_id = ?", claims.UserID)
	}
	if err := q.Find(&forwards).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	type exportItem struct {
		Name       string `json:"name"`
		TunnelID   int64  `json:"tunnel_id"`
		InPort     int    `json:"in_port"`
		OutPort    int    `json:"out_port,omitempty"`
		RemoteAddr string `json:"remote_addr"`
	}
	out := make([]exportItem, 0, len(forwards))
	for _, f := range forwards {
		out = append(out, exportItem{
			Name:       f.Name,
			TunnelID:   f.TunnelID,
			InPort:     f.InPort,
			OutPort:    f.OutPort,
			RemoteAddr: f.RemoteAddr,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleImportForwards(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var items []service.CreateForwardReq
	if err := decodeJSON(r, &items); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON array")
		return
	}
	if len(items) == 0 {
		writeErr(w, http.StatusBadRequest, "empty import list")
		return
	}
	if len(items) > 100 {
		writeErr(w, http.StatusBadRequest, "cannot import more than 100 rules at once")
		return
	}

	isAdmin := claims.Role == db.RoleAdmin
	created := 0
	var errs []string
	for idx, item := range items {
		if _, err := s.svc.CreateForward(claims.UserID, isAdmin, item); err != nil {
			errs = append(errs, fmt.Sprintf("#%d (%s): %v", idx+1, item.Name, err))
			continue
		}
		created++
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "forward.import", fmt.Sprintf("%d rules", created), fmt.Sprintf("created=%d failed=%d", created, len(errs)))
	writeJSON(w, http.StatusOK, map[string]any{
		"created": created,
		"failed":  len(errs),
		"errors":  errs,
	})
}

// --- Traffic Statistics ---

type statsSeriesPoint struct {
	Bucket   string `json:"bucket"`
	Label    string `json:"label"`
	InBytes  int64  `json:"in_bytes"`
	OutBytes int64  `json:"out_bytes"`
}

type topForwardItem struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	TunnelType int     `json:"tunnel_type"`
	InBytes    int64   `json:"in_bytes"`
	OutBytes   int64   `json:"out_bytes"`
	InBps      uint64  `json:"in_bps"`
	OutBps     uint64  `json:"out_bps"`
	SharePct   float64 `json:"share_pct"`
}

func (s *Server) computeTrafficRange(userID int64, isAdmin bool, rangeKey string) (totalIn int64, totalOut int64, series []statsSeriesPoint, top []topForwardItem) {
	now := time.Now()
	todayStr := now.Format("2006-01-02")
	yesterdayStr := now.AddDate(0, 0, -1).Format("2006-01-02")

	var dayBuckets []string
	switch rangeKey {
	case "today", "yesterday":
		targetDay := todayStr
		if rangeKey == "yesterday" {
			targetDay = yesterdayStr
		}
		hourBuckets := make([]string, 24)
		for h := 0; h < 24; h++ {
			hourBuckets[h] = fmt.Sprintf("%s %02d:00", targetDay, h)
		}
		type hAgg struct {
			HourBucket string
			InBytes    int64
			OutBytes   int64
		}
		var rows []hAgg
		q := s.gdb.Model(&db.FlowStat{}).
			Select("hour_bucket, COALESCE(SUM(in_bytes),0) as in_bytes, COALESCE(SUM(out_bytes),0) as out_bytes").
			Where("hour_bucket IN ?", hourBuckets).
			Group("hour_bucket")
		if !isAdmin {
			q = q.Where("user_id = ?", userID)
		}
		q.Scan(&rows)
		m := make(map[string]hAgg, len(rows))
		for _, row := range rows {
			m[row.HourBucket] = row
		}
		series = make([]statsSeriesPoint, 0, 24)
		for h, b := range hourBuckets {
			row := m[b]
			totalIn += row.InBytes
			totalOut += row.OutBytes
			series = append(series, statsSeriesPoint{
				Bucket:   b,
				Label:    fmt.Sprintf("%02d", h),
				InBytes:  row.InBytes,
				OutBytes: row.OutBytes,
			})
		}
		dayBuckets = []string{targetDay}

	case "7d":
		for i := 6; i >= 0; i-- {
			dayBuckets = append(dayBuckets, now.AddDate(0, 0, -i).Format("2006-01-02"))
		}
	case "30d":
		for i := 29; i >= 0; i-- {
			dayBuckets = append(dayBuckets, now.AddDate(0, 0, -i).Format("2006-01-02"))
		}
	case "last_month":
		firstThis := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		firstLast := firstThis.AddDate(0, -1, 0)
		for d := firstLast; d.Before(firstThis); d = d.AddDate(0, 0, 1) {
			dayBuckets = append(dayBuckets, d.Format("2006-01-02"))
		}
	default: // "month"
		firstThis := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		nextMonth := firstThis.AddDate(0, 1, 0)
		for d := firstThis; d.Before(nextMonth); d = d.AddDate(0, 0, 1) {
			dayBuckets = append(dayBuckets, d.Format("2006-01-02"))
		}
	}

	if rangeKey != "today" && rangeKey != "yesterday" && len(dayBuckets) > 0 {
		type dAgg struct {
			DayBucket string
			InBytes   int64
			OutBytes  int64
		}
		var rows []dAgg
		q := s.gdb.Model(&db.ForwardFlowStat{}).
			Select("day_bucket, COALESCE(SUM(in_bytes),0) as in_bytes, COALESCE(SUM(out_bytes),0) as out_bytes").
			Where("day_bucket IN ?", dayBuckets).
			Group("day_bucket")
		if !isAdmin {
			q = q.Where("user_id = ?", userID)
		}
		q.Scan(&rows)
		m := make(map[string]dAgg, len(rows))
		for _, row := range rows {
			m[row.DayBucket] = row
		}
		series = make([]statsSeriesPoint, 0, len(dayBuckets))
		for _, dbk := range dayBuckets {
			row := m[dbk]
			totalIn += row.InBytes
			totalOut += row.OutBytes
			label := dbk
			if len(dbk) == 10 {
				label = dbk[8:10]
			}
			series = append(series, statsSeriesPoint{
				Bucket:   dbk,
				Label:    label,
				InBytes:  row.InBytes,
				OutBytes: row.OutBytes,
			})
		}
	}

	// Compute Top Forwards in dayBuckets
	type fwdAgg struct {
		ForwardID int64
		InBytes   int64
		OutBytes  int64
	}
	var fRows []fwdAgg
	fq := s.gdb.Model(&db.ForwardFlowStat{}).
		Select("forward_id, COALESCE(SUM(in_bytes),0) as in_bytes, COALESCE(SUM(out_bytes),0) as out_bytes").
		Where("day_bucket IN ?", dayBuckets).
		Group("forward_id")
	if !isAdmin {
		fq = fq.Where("user_id = ?", userID)
	}
	fq.Scan(&fRows)

	var forwards []db.Forward
	qFwd := s.gdb.Find(&forwards)
	if !isAdmin {
		qFwd = s.gdb.Where("user_id = ?", userID).Find(&forwards)
	}
	_ = qFwd
	fwdMap := make(map[int64]db.Forward, len(forwards))
	for _, f := range forwards {
		fwdMap[f.ID] = f
	}

	var tunnels []db.Tunnel
	_ = s.gdb.Find(&tunnels).Error
	tunType := make(map[int64]int, len(tunnels))
	for _, t := range tunnels {
		tunType[t.ID] = t.Type
	}

	liveRules := s.hub.GetAllRuleMetrics()
	aggByFwd := make(map[int64]fwdAgg, len(fRows))
	var grandTotal int64
	for _, row := range fRows {
		aggByFwd[row.ForwardID] = row
		grandTotal += row.InBytes + row.OutBytes
	}

	// Ensure existing forwards without daily rows still appear if they have live speeds or cumulative flow
	for _, f := range forwards {
		if _, ok := aggByFwd[f.ID]; !ok {
			aggByFwd[f.ID] = fwdAgg{ForwardID: f.ID}
		}
	}

	top = make([]topForwardItem, 0, len(aggByFwd))
	for id, agg := range aggByFwd {
		f, ok := fwdMap[id]
		if !ok {
			continue
		}
		lm := liveRules[id]
		total := agg.InBytes + agg.OutBytes
		if total == 0 && lm.InBps == 0 && lm.OutBps == 0 {
			continue
		}
		pct := 0.0
		if grandTotal > 0 {
			pct = float64(total) * 100.0 / float64(grandTotal)
		}
		top = append(top, topForwardItem{
			ID:         f.ID,
			Name:       f.Name,
			TunnelType: tunType[f.TunnelID],
			InBytes:    agg.InBytes,
			OutBytes:   agg.OutBytes,
			InBps:      lm.InBps,
			OutBps:     lm.OutBps,
			SharePct:   pct,
		})
	}
	sort.Slice(top, func(i, j int) bool {
		ti := top[i].InBytes + top[i].OutBytes
		tj := top[j].InBytes + top[j].OutBytes
		if ti != tj {
			return ti > tj
		}
		return (top[i].InBps + top[i].OutBps) > (top[j].InBps + top[j].OutBps)
	})
	return totalIn, totalOut, series, top
}

func (s *Server) handleTrafficStats(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	rangeKey := r.URL.Query().Get("range")
	if rangeKey == "" {
		rangeKey = "month"
	}
	totalIn, totalOut, series, top := s.computeTrafficRange(claims.UserID, claims.Role == db.RoleAdmin, rangeKey)
	writeJSON(w, http.StatusOK, map[string]any{
		"range":        rangeKey,
		"total_in":     totalIn,
		"total_out":    totalOut,
		"series":       series,
		"top_forwards": top,
	})
}

// --- Live Node Monitor ---

func (s *Server) handleMonitor(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	isAdmin := claims.Role == db.RoleAdmin

	var nodes []db.Node
	if err := s.gdb.Order("id ASC").Find(&nodes).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var tunnels []db.Tunnel
	_ = s.gdb.Find(&tunnels).Error
	tunMap := make(map[int64]db.Tunnel, len(tunnels))
	for _, t := range tunnels {
		tunMap[t.ID] = t
	}

	var forwards []db.Forward
	fq := s.gdb.Where("status = ?", db.StatusActive)
	if !isAdmin {
		fq = fq.Where("user_id = ?", claims.UserID)
	}
	_ = fq.Find(&forwards).Error

	nodeMetrics := s.hub.GetAllNodeMetrics()
	ruleMetrics := s.hub.GetAllRuleMetrics()

	type ruleStatusItem struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		InPort      int    `json:"in_port"`
		Protocol    string `json:"protocol"`
		InBps       uint64 `json:"in_bps"`
		OutBps      uint64 `json:"out_bps"`
		ActiveConns int    `json:"active_conns"`
	}

	type monitorNodeItem struct {
		ID             int64            `json:"id"`
		Name           string           `json:"name"`
		ServerIP       string           `json:"server_ip"`
		Status         int              `json:"status"`
		OS             string           `json:"os"`
		Arch           string           `json:"arch"`
		Kernel         string           `json:"kernel"`
		UptimeSeconds  uint64           `json:"uptime_seconds"`
		CPUPercent     float64          `json:"cpu_percent"`
		MemUsedBytes   uint64           `json:"mem_used_bytes"`
		MemTotalBytes  uint64           `json:"mem_total_bytes"`
		DiskUsedBytes  uint64           `json:"disk_used_bytes"`
		DiskTotalBytes uint64           `json:"disk_total_bytes"`
		Load1          float64          `json:"load1"`
		ActiveConns    int              `json:"active_conns"`
		NetRxBps       uint64           `json:"net_rx_bps"`
		NetTxBps       uint64           `json:"net_tx_bps"`
		FwdInBps       uint64           `json:"fwd_in_bps"`
		FwdOutBps      uint64           `json:"fwd_out_bps"`
		History        []uint64         `json:"history"`
		NftablesReady  bool             `json:"nftables_ready"`
		TCReady        bool             `json:"tc_ready"`
		Rules          []ruleStatusItem `json:"rules"`
	}

	var onlineCount int
	var sumNicRx, sumNicTx, sumFwdIn, sumFwdOut uint64
	var sumConns int

	items := make([]monitorNodeItem, 0, len(nodes))
	for _, n := range nodes {
		m, hasM := nodeMetrics[n.ID]
		if !hasM {
			m = hub.LiveNodeMetrics{
				MemUsedBytes:  n.MemUsedBytes,
				MemTotalBytes: n.MemTotalBytes,
			}
		}
		if n.Status == db.StatusActive {
			onlineCount++
			sumNicRx += m.NetRxBps
			sumNicTx += m.NetTxBps
			sumFwdIn += m.FwdInBps
			sumFwdOut += m.FwdOutBps
			sumConns += m.ActiveConns
		}

		var nodeRules []ruleStatusItem
		for _, f := range forwards {
			tun, ok := tunMap[f.TunnelID]
			if !ok || (tun.InNodeID != n.ID && tun.OutNodeID != n.ID) {
				continue
			}
			rm := ruleMetrics[f.ID]
			nodeRules = append(nodeRules, ruleStatusItem{
				ID:          f.ID,
				Name:        f.Name,
				InPort:      f.InPort,
				Protocol:    tun.Protocol,
				InBps:       rm.InBps,
				OutBps:      rm.OutBps,
				ActiveConns: rm.ActiveConns,
			})
		}

		serverIP := n.ServerIP
		if !isAdmin {
			serverIP = ""
		}

		items = append(items, monitorNodeItem{
			ID:             n.ID,
			Name:           n.Name,
			ServerIP:       serverIP,
			Status:         n.Status,
			OS:             n.OS,
			Arch:           n.Arch,
			Kernel:         n.Kernel,
			UptimeSeconds:  n.UptimeSeconds,
			CPUPercent:     m.CPUPercent,
			MemUsedBytes:   m.MemUsedBytes,
			MemTotalBytes:  m.MemTotalBytes,
			DiskUsedBytes:  m.DiskUsedBytes,
			DiskTotalBytes: m.DiskTotalBytes,
			Load1:          m.Load1,
			ActiveConns:    m.ActiveConns,
			NetRxBps:       m.NetRxBps,
			NetTxBps:       m.NetTxBps,
			FwdInBps:       m.FwdInBps,
			FwdOutBps:      m.FwdOutBps,
			History:        m.History,
			NftablesReady:  n.NftablesReady,
			TCReady:        n.TCReady,
			Rules:          nodeRules,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"online_nodes":      onlineCount,
			"total_nodes":       len(nodes),
			"total_nic_rx_bps":  sumNicRx,
			"total_nic_tx_bps":  sumNicTx,
			"total_fwd_in_bps":  sumFwdIn,
			"total_fwd_out_bps": sumFwdOut,
			"total_conns":       sumConns,
		},
		"nodes": items,
	})
}

// --- Announcements ---

func (s *Server) handleListAnnouncements(w http.ResponseWriter, r *http.Request) {
	var items []db.Announcement
	if err := s.gdb.Where("status = ?", db.StatusActive).Order("pinned DESC, id DESC").Find(&items).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Pinned  bool   `json:"pinned"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Content = strings.TrimSpace(req.Content)
	if req.Title == "" || req.Content == "" {
		writeErr(w, http.StatusBadRequest, "title and content are required")
		return
	}
	item := db.Announcement{
		Title:   req.Title,
		Content: req.Content,
		Pinned:  req.Pinned,
		Status:  db.StatusActive,
	}
	if err := s.gdb.Create(&item).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "announcement.create", req.Title, "")
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdateAnnouncement(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var item db.Announcement
	if err := s.gdb.First(&item, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "announcement not found")
		return
	}
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Pinned  *bool  `json:"pinned"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Title) != "" {
		item.Title = strings.TrimSpace(req.Title)
	}
	if strings.TrimSpace(req.Content) != "" {
		item.Content = strings.TrimSpace(req.Content)
	}
	if req.Pinned != nil {
		item.Pinned = *req.Pinned
	}
	if err := s.gdb.Save(&item).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.gdb.Delete(&db.Announcement{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "announcement.delete", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Audit & Connection Logs ---

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	q := s.gdb.Order("id DESC").Limit(200)
	if claims.Role != db.RoleAdmin {
		q = q.Where("user_id = ?", claims.UserID)
	}

	if cat := strings.TrimSpace(r.URL.Query().Get("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if action := strings.TrimSpace(r.URL.Query().Get("action")); action != "" {
		q = q.Where("action LIKE ?", "%"+action+"%")
	}
	if ip := strings.TrimSpace(r.URL.Query().Get("ip")); ip != "" {
		q = q.Where("source_ip LIKE ?", "%"+ip+"%")
	}
	if from := strings.TrimSpace(r.URL.Query().Get("from")); from != "" {
		if t, err := time.ParseInLocation("2006-01-02", from, time.Local); err == nil {
			q = q.Where("created_at >= ?", t)
		}
	}
	if to := strings.TrimSpace(r.URL.Query().Get("to")); to != "" {
		if t, err := time.ParseInLocation("2006-01-02", to, time.Local); err == nil {
			q = q.Where("created_at < ?", t.AddDate(0, 0, 1))
		}
	}

	var logs []db.AuditLog
	if err := q.Find(&logs).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

// --- Redeem Codes ---

func generateRedeemCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	h := strings.ToUpper(hex.EncodeToString(b))
	return fmt.Sprintf("FLUX-%s-%s", h[:4], h[4:8])
}

func (s *Server) handleListRedeemCodes(w http.ResponseWriter, r *http.Request) {
	var codes []db.RedeemCode
	if err := s.gdb.Order("id DESC").Find(&codes).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, codes)
}

func (s *Server) handleCreateRedeemCodes(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var req struct {
		Name        string `json:"name"`
		FlowGB      int64  `json:"flow_gb"`
		Days        int    `json:"days"`
		MaxForwards int    `json:"max_forwards"`
		TunnelID    int64  `json:"tunnel_id"`
		NodeID      int64  `json:"node_id"`
		Count       int    `json:"count"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.FlowGB <= 0 && req.Days <= 0 && req.MaxForwards <= 0 && req.TunnelID <= 0 && req.NodeID <= 0 {
		writeErr(w, http.StatusBadRequest, "at least one benefit (flow_gb, days, max_forwards, or node_id) is required")
		return
	}
	if req.Count <= 0 {
		req.Count = 1
	}
	if req.Count > 50 {
		req.Count = 50
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("%dGB 流量包", req.FlowGB)
	}

	created := make([]db.RedeemCode, 0, req.Count)
	for i := 0; i < req.Count; i++ {
		rc := db.RedeemCode{
			Code:        generateRedeemCode(),
			Name:        name,
			FlowGB:      req.FlowGB,
			Days:        req.Days,
			MaxForwards: req.MaxForwards,
			TunnelID:    req.TunnelID,
			NodeID:      req.NodeID,
		}
		if err := s.gdb.Create(&rc).Error; err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		created = append(created, rc)
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "redeem.generate", name, fmt.Sprintf("count=%d flow_gb=%d days=%d", len(created), req.FlowGB, req.Days))
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleDeleteRedeemCode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.gdb.Delete(&db.RedeemCode{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRedeem(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if code == "" {
		writeErr(w, http.StatusBadRequest, "redeem code is required")
		return
	}

	var redeemed db.RedeemCode
	var updatedUser db.User
	err := s.gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("code = ?", code).First(&redeemed).Error; err != nil {
			return fmt.Errorf("兑换码不存在")
		}
		now := time.Now()
		res := tx.Model(&db.RedeemCode{}).
			Where("id = ? AND used_by = 0", redeemed.ID).
			Updates(map[string]any{
				"used_by":      claims.UserID,
				"used_by_name": claims.Username,
				"used_at":      &now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("该兑换码已被使用")
		}

		if err := tx.First(&updatedUser, claims.UserID).Error; err != nil {
			return err
		}
		if redeemed.FlowGB > 0 {
			updatedUser.FlowLimitBytes += redeemed.FlowGB * 1024 * 1024 * 1024
		}
		if redeemed.Days > 0 {
			base := now.UnixMilli()
			if updatedUser.ExpTime > base {
				base = updatedUser.ExpTime
			}
			updatedUser.ExpTime = base + int64(redeemed.Days)*86400*1000
		}
		if redeemed.MaxForwards > 0 {
			updatedUser.MaxForwards += redeemed.MaxForwards
		}
		updatedUser.Status = db.StatusActive
		if err := tx.Save(&updatedUser).Error; err != nil {
			return err
		}

		grantNodeID := redeemed.NodeID
		if grantNodeID == 0 && redeemed.TunnelID > 0 { // legacy codes: use the tunnel's entry node
			var legacyTun db.Tunnel
			if err := tx.First(&legacyTun, redeemed.TunnelID).Error; err == nil {
				grantNodeID = legacyTun.InNodeID
			}
		}
		if grantNodeID > 0 {
			var ut db.UserNode
			err := tx.Where("user_id = ? AND node_id = ?", claims.UserID, grantNodeID).First(&ut).Error
			if err == gorm.ErrRecordNotFound {
				ut = db.UserNode{
					UserID:         claims.UserID,
					NodeID:         grantNodeID,
					MaxForwards:    maxInt(redeemed.MaxForwards, 10),
					FlowLimitBytes: redeemed.FlowGB * 1024 * 1024 * 1024,
					FlowResetDay:   1,
					ExpTime:        updatedUser.ExpTime,
					Status:         db.StatusActive,
				}
				if err := tx.Create(&ut).Error; err != nil {
					return err
				}
			} else if err == nil {
				ut.FlowLimitBytes += redeemed.FlowGB * 1024 * 1024 * 1024
				if redeemed.MaxForwards > 0 {
					ut.MaxForwards += redeemed.MaxForwards
				}
				if updatedUser.ExpTime > ut.ExpTime {
					ut.ExpTime = updatedUser.ExpTime
				}
				ut.Status = db.StatusActive
				if err := tx.Save(&ut).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	s.recordAudit(r, claims.UserID, claims.Username, "audit", "redeem.use", redeemed.Code, fmt.Sprintf("%s (+%dGB, +%dd)", redeemed.Name, redeemed.FlowGB, redeemed.Days))
	writeJSON(w, http.StatusOK, map[string]any{
		"code": redeemed,
		"user": updatedUser,
	})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// --- Node Route Traceroute (nexttrace-style) ---

func (s *Server) handleNodeTraceroute(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid node id")
		return
	}
	var node db.Node
	if err := s.gdb.First(&node, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	}
	if !s.hub.IsOnline(id) {
		writeErr(w, http.StatusBadRequest, "节点离线，无法执行路由测试")
		return
	}

	var req protocol.TracerouteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Target = strings.TrimSpace(req.Target)
	if req.Target == "" {
		writeErr(w, http.StatusBadRequest, "target IP or domain is required")
		return
	}
	req.Protocol = strings.ToLower(strings.TrimSpace(req.Protocol))
	if req.Protocol != "tcp" && req.Protocol != "udp" {
		req.Protocol = "icmp"
	}
	if (req.Protocol == "tcp" || req.Protocol == "udp") && (req.Port <= 0 || req.Port > 65535) {
		req.Port = 443
	}
	if req.MaxHops <= 0 || req.MaxHops > 30 {
		req.MaxHops = 24
	}

	resp, err := s.hub.SendRPC(id, protocol.TypeTraceroute, req, 45*time.Second)
	if err != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "conn", "node.traceroute", node.Name, req.Target+" error: "+err.Error())
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var result protocol.TracerouteResult
	if err := resp.DecodePayload(&result); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "conn", "node.traceroute", node.Name, fmt.Sprintf("%s [%s:%d] (%s, %d hops)", req.Target, req.Protocol, req.Port, result.Method, len(result.Hops)))
	writeJSON(w, http.StatusOK, result)
}
