package api

import (
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/panel/service"

	"gorm.io/gorm"
)

// Server wires HTTP REST endpoints, agent WebSocket endpoint, and embedded SPA assets.
type Server struct {
	gdb    *gorm.DB
	auth   *auth.Manager
	hub    *hub.Hub
	svc    *service.ForwardService
	distFS fs.FS

	loginLimiter *auth.LoginLimiter
}

// NewRouter creates the root http.Handler for flux-panel.
func NewRouter(gdb *gorm.DB, authMgr *auth.Manager, h *hub.Hub, svc *service.ForwardService, distFS fs.FS) http.Handler {
	s := &Server{
		gdb:    gdb,
		auth:   authMgr,
		hub:    h,
		svc:    svc,
		distFS: distFS,

		loginLimiter: auth.NewLoginLimiter(8, 10*time.Minute, 5*time.Minute),
	}

	mux := http.NewServeMux()

	// Auth
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("GET /api/v1/auth/me", authMgr.RequireAuth(s.handleMe))
	mux.HandleFunc("PUT /api/v1/auth/password", authMgr.RequireAuth(s.handleChangePassword))

	// Dashboard
	mux.HandleFunc("GET /api/v1/dashboard", authMgr.RequireAuth(s.handleDashboard))

	// Nodes (list readable by all authenticated users, mutations admin-only)
	mux.HandleFunc("GET /api/v1/nodes", authMgr.RequireAuth(s.handleListNodes))
	mux.HandleFunc("POST /api/v1/nodes", authMgr.RequireAdmin(s.handleCreateNode))
	mux.HandleFunc("PUT /api/v1/nodes/{id}", authMgr.RequireAdmin(s.handleUpdateNode))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}", authMgr.RequireAdmin(s.handleDeleteNode))
	mux.HandleFunc("GET /api/v1/nodes/{id}/install", authMgr.RequireAdmin(s.handleNodeInstall))
	mux.HandleFunc("POST /api/v1/nodes/{id}/traceroute", authMgr.RequireAuth(s.handleNodeTraceroute))

	// Tunnels (list returns accessible tunnels for user, mutations admin-only)
	mux.HandleFunc("GET /api/v1/tunnels", authMgr.RequireAuth(s.handleListTunnels))
	mux.HandleFunc("POST /api/v1/tunnels", authMgr.RequireAdmin(s.handleCreateTunnel))
	mux.HandleFunc("PUT /api/v1/tunnels/{id}", authMgr.RequireAdmin(s.handleUpdateTunnel))
	mux.HandleFunc("DELETE /api/v1/tunnels/{id}", authMgr.RequireAdmin(s.handleDeleteTunnel))

	// Forwards
	mux.HandleFunc("GET /api/v1/forwards", authMgr.RequireAuth(s.handleListForwards))
	mux.HandleFunc("GET /api/v1/forwards/export", authMgr.RequireAuth(s.handleExportForwards))
	mux.HandleFunc("POST /api/v1/forwards/import", authMgr.RequireAuth(s.handleImportForwards))
	mux.HandleFunc("POST /api/v1/forwards", authMgr.RequireAuth(s.handleCreateForward))
	mux.HandleFunc("PUT /api/v1/forwards/{id}", authMgr.RequireAuth(s.handleUpdateForward))
	mux.HandleFunc("DELETE /api/v1/forwards/{id}", authMgr.RequireAuth(s.handleDeleteForward))
	mux.HandleFunc("POST /api/v1/forwards/{id}/toggle", authMgr.RequireAuth(s.handleToggleForward))
	mux.HandleFunc("POST /api/v1/forwards/{id}/diagnose", authMgr.RequireAuth(s.handleDiagnoseForward))

	// Traffic Statistics, Live Monitor, Announcements, Logs & Redeem
	mux.HandleFunc("GET /api/v1/stats/traffic", authMgr.RequireAuth(s.handleTrafficStats))
	mux.HandleFunc("GET /api/v1/monitor", authMgr.RequireAuth(s.handleMonitor))
	mux.HandleFunc("GET /api/v1/announcements", authMgr.RequireAuth(s.handleListAnnouncements))
	mux.HandleFunc("POST /api/v1/announcements", authMgr.RequireAdmin(s.handleCreateAnnouncement))
	mux.HandleFunc("PUT /api/v1/announcements/{id}", authMgr.RequireAdmin(s.handleUpdateAnnouncement))
	mux.HandleFunc("DELETE /api/v1/announcements/{id}", authMgr.RequireAdmin(s.handleDeleteAnnouncement))
	mux.HandleFunc("GET /api/v1/logs", authMgr.RequireAuth(s.handleListLogs))
	mux.HandleFunc("POST /api/v1/redeem", authMgr.RequireAuth(s.handleRedeem))
	mux.HandleFunc("GET /api/v1/redeem-codes", authMgr.RequireAdmin(s.handleListRedeemCodes))
	mux.HandleFunc("POST /api/v1/redeem-codes", authMgr.RequireAdmin(s.handleCreateRedeemCodes))
	mux.HandleFunc("DELETE /api/v1/redeem-codes/{id}", authMgr.RequireAdmin(s.handleDeleteRedeemCode))

	// Users & UserTunnels (admin-only)
	mux.HandleFunc("GET /api/v1/users", authMgr.RequireAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/v1/users", authMgr.RequireAdmin(s.handleCreateUser))
	mux.HandleFunc("PUT /api/v1/users/{id}", authMgr.RequireAdmin(s.handleUpdateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", authMgr.RequireAdmin(s.handleDeleteUser))

	mux.HandleFunc("GET /api/v1/user-tunnels", authMgr.RequireAdmin(s.handleListUserTunnels))
	mux.HandleFunc("POST /api/v1/user-tunnels", authMgr.RequireAdmin(s.handleCreateUserTunnel))
	mux.HandleFunc("PUT /api/v1/user-tunnels/{id}", authMgr.RequireAdmin(s.handleUpdateUserTunnel))
	mux.HandleFunc("DELETE /api/v1/user-tunnels/{id}", authMgr.RequireAdmin(s.handleDeleteUserTunnel))

	// Speed limits (admin-only)
	mux.HandleFunc("GET /api/v1/speed-limits", authMgr.RequireAdmin(s.handleListSpeedLimits))
	mux.HandleFunc("POST /api/v1/speed-limits", authMgr.RequireAdmin(s.handleCreateSpeedLimit))
	mux.HandleFunc("PUT /api/v1/speed-limits/{id}", authMgr.RequireAdmin(s.handleUpdateSpeedLimit))
	mux.HandleFunc("DELETE /api/v1/speed-limits/{id}", authMgr.RequireAdmin(s.handleDeleteSpeedLimit))

	// WebSocket endpoint for flux-agent
	mux.HandleFunc("GET /ws/agent", h.ServeWS)

	// Public one-click agent installer & binary downloads
	mux.HandleFunc("GET /install-agent.sh", s.handleInstallAgentScript)
	mux.HandleFunc("GET /downloads/{filename}", s.handleDownloadAgent)

	// Embedded SPA fallback
	mux.HandleFunc("/", s.handleSPA)

	return withCORS(mux)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") {
		writeErr(w, http.StatusNotFound, "endpoint not found")
		return
	}
	if s.distFS == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<h1>flux-panel-ng</h1><p>Frontend assets not embedded.</p>"))
		return
	}

	reqPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if reqPath == "" || reqPath == "." {
		reqPath = "index.html"
	}

	if f, err := s.distFS.Open(reqPath); err == nil {
		defer f.Close()
		if stat, err := f.Stat(); err == nil && !stat.IsDir() {
			serveStaticFile(w, r, reqPath, f)
			return
		}
	}

	// Fallback to index.html for client-side SPA routes
	idx, err := s.distFS.Open("index.html")
	if err != nil {
		writeErr(w, http.StatusNotFound, "index.html not found")
		return
	}
	defer idx.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.Copy(w, idx)
}

func serveStaticFile(w http.ResponseWriter, _ *http.Request, name string, f fs.File) {
	switch path.Ext(name) {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	case ".ico":
		w.Header().Set("Content-Type", "image/x-icon")
	}
	_, _ = io.Copy(w, f)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// remoteHost returns the TCP peer IP (X-Forwarded-For is deliberately ignored: it is client-controlled).
func remoteHost(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(dst)
}

func parseIDParam(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}
