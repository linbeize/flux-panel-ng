package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	agentclient "flux-panel-ng/internal/agent/client"
	"flux-panel-ng/internal/agent/engine"
	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/panel/service"
	"flux-panel-ng/internal/protocol"
)

func TestPanelAndAgentEndToEnd(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	authMgr := auth.NewManager("e2e-secret", time.Hour)
	wsHub := hub.NewHub(gdb)
	fwdSvc := service.NewForwardService(gdb, wsHub)

	spaFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>flux-panel-ng-spa</body></html>")},
	}
	router := NewRouter(gdb, authMgr, wsHub, fwdSvc, spaFS)
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Verify embedded SPA serves index.html
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Contains(body, []byte("flux-panel-ng-spa")) {
		t.Fatalf("unexpected SPA response: %d %s", resp.StatusCode, string(body))
	}

	// 2. Login as default admin
	token := mustLogin(t, ts.URL, "admin", "admin123")

	// 3. Create node
	var nodeResp struct {
		Data db.Node `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes", token, map[string]any{
		"name":       "local-test-node",
		"server_ip":  "127.0.0.1",
		"port_start": 10000,
		"port_end":   65000,
	}, http.StatusCreated, &nodeResp)

	// 4. Start agent connecting to httptest panel
	tc := engine.NewTCShaper()
	mgr := engine.NewManager(engine.NewNftablesEngine(tc), engine.NewUserspaceEngine(), engine.NewEBPFEngine(), tc)
	defer mgr.Close()

	agentCtx, cancelAgent := context.WithCancel(context.Background())
	defer cancelAgent()
	go func() {
		_ = agentclient.NewClient(ts.URL, nodeResp.Data.Secret, mgr).Run(agentCtx)
	}()

	// Wait until hub shows node online
	deadline := time.Now().Add(5 * time.Second)
	for !wsHub.IsOnline(nodeResp.Data.ID) {
		if time.Now().After(deadline) {
			t.Fatal("agent did not come online in time")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 5. Create tunnel (userspace so it works on any OS without root)
	var tunResp struct {
		Data db.Tunnel `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/tunnels", token, map[string]any{
		"name":       "e2e-userspace",
		"engine":     "userspace",
		"type":       1,
		"protocol":   "tcp",
		"flow_mode":  2,
		"in_node_id": nodeResp.Data.ID,
	}, http.StatusCreated, &tunResp)

	// Start local echo server as target
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	// Pick free port inside node range
	fwdLn, _ := net.Listen("tcp", "127.0.0.1:0")
	inPort := fwdLn.Addr().(*net.TCPAddr).Port
	_ = fwdLn.Close()
	if inPort < 10000 || inPort > 64990 {
		inPort = 28901
	}

	// 6. Create forward rule via REST API
	var fwdResp struct {
		Data db.Forward `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/forwards", token, map[string]any{
		"name":        "echo-fwd",
		"tunnel_id":   tunResp.Data.ID,
		"in_port":     inPort,
		"remote_addr": echoLn.Addr().String(),
	}, http.StatusCreated, &fwdResp)

	// 7. Send TCP traffic through forwarded port
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", jsonInt(inPort)), 2*time.Second)
	if err != nil {
		t.Fatalf("dial forwarded port: %v", err)
	}
	msg := []byte("panel-agent-e2e-ok")
	_, _ = conn.Write(msg)
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("read forwarded echo: %v", err)
	}
	_ = conn.Close()
	if !bytes.Equal(got, msg) {
		t.Fatalf("echo mismatch: %q", got)
	}

	// 8. Diagnose forward via API -> Agent RPC
	var diagResp struct {
		Data protocol.DiagnoseResult `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/forwards/"+jsonInt(int(fwdResp.Data.ID))+"/diagnose", token, nil, http.StatusOK, &diagResp)
	if len(diagResp.Data.Results) == 0 || !diagResp.Data.Results[0].Reachable {
		t.Fatalf("expected reachable diagnose result, got %+v", diagResp.Data)
	}

	// 9. Verify quota enforcement pauses non-admin user forwards on flow report
	usr := db.User{
		Username:       "quotauser",
		PasswordHash:   "unused",
		Role:           db.RoleUser,
		FlowLimitBytes: 100,
		MaxForwards:    5,
		Status:         db.StatusActive,
	}
	gdb.Create(&usr)
	qFwd := db.Forward{
		UserID:     usr.ID,
		Name:       "q-rule",
		TunnelID:   tunResp.Data.ID,
		InPort:     inPort + 1,
		RemoteAddr: echoLn.Addr().String(),
		Status:     db.StatusActive,
	}
	gdb.Create(&qFwd)

	if err := fwdSvc.OnFlowReport(nodeResp.Data.ID, protocol.FlowReportPayload{
		Deltas: []protocol.FlowDelta{{RuleID: qFwd.ID, InBytes: 80, OutBytes: 80}},
	}); err != nil {
		t.Fatalf("OnFlowReport: %v", err)
	}

	var refreshed db.Forward
	gdb.First(&refreshed, qFwd.ID)
	if refreshed.Status != db.StatusDisabled {
		t.Fatalf("expected quota-exceeded forward to be auto-paused, status=%d", refreshed.Status)
	}

	// 10. Verify traffic stats ranges & monitor endpoint
	var statsResp struct {
		Data struct {
			Range   string `json:"range"`
			TotalIn int64  `json:"total_in"`
		} `json:"data"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/v1/stats/traffic?range=month", token, nil, http.StatusOK, &statsResp)
	if statsResp.Data.Range != "month" || statsResp.Data.TotalIn <= 0 {
		t.Fatalf("unexpected traffic stats: %+v", statsResp.Data)
	}

	var monResp struct {
		Data struct {
			Summary struct {
				OnlineNodes int `json:"online_nodes"`
			} `json:"summary"`
		} `json:"data"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/v1/monitor", token, nil, http.StatusOK, &monResp)
	if monResp.Data.Summary.OnlineNodes != 1 {
		t.Fatalf("expected 1 online node in monitor, got %+v", monResp.Data)
	}

	// 11. Verify announcements CRUD
	var annResp struct {
		Data db.Announcement `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/announcements", token, map[string]any{
		"title":   "维护通知",
		"content": "测试公告正文",
		"pinned":  true,
	}, http.StatusCreated, &annResp)
	var annList struct {
		Data []db.Announcement `json:"data"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/v1/announcements", token, nil, http.StatusOK, &annList)
	if len(annList.Data) != 1 || !annList.Data[0].Pinned {
		t.Fatalf("unexpected announcements list: %+v", annList.Data)
	}

	// 12. Verify audit & conn logs recorded
	var auditList struct {
		Data []db.AuditLog `json:"data"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/v1/logs?category=conn", token, nil, http.StatusOK, &auditList)
	if len(auditList.Data) == 0 {
		t.Fatal("expected diagnose conn log entry")
	}

	// 13. Verify forward export & import
	var expResp struct {
		Data []map[string]any `json:"data"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/v1/forwards/export", token, nil, http.StatusOK, &expResp)
	if len(expResp.Data) == 0 {
		t.Fatal("expected exported forwards")
	}
	var impResp struct {
		Data struct {
			Created int `json:"created"`
		} `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/forwards/import", token, []map[string]any{
		{
			"name":        "imported-rule",
			"tunnel_id":   tunResp.Data.ID,
			"in_port":     inPort + 2,
			"remote_addr": echoLn.Addr().String(),
		},
	}, http.StatusOK, &impResp)
	if impResp.Data.Created != 1 {
		t.Fatalf("expected 1 imported forward, got %+v", impResp.Data)
	}

	// 14. Verify redeem code generation, redemption, and duplicate prevention
	var genCodes struct {
		Data []db.RedeemCode `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/redeem-codes", token, map[string]any{
		"name":         "50GB 体验包",
		"flow_gb":      50,
		"days":         30,
		"max_forwards": 3,
		"tunnel_id":    tunResp.Data.ID,
		"count":        1,
	}, http.StatusCreated, &genCodes)
	if len(genCodes.Data) != 1 {
		t.Fatalf("expected 1 generated code")
	}
	// Create normal user and redeem the code
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/users", token, map[string]any{
		"username":         "normal",
		"password":         "pass1234",
		"role":             1,
		"flow_limit_bytes": 0,
		"max_forwards":     2,
	}, http.StatusCreated, nil)
	userTok := mustLogin(t, ts.URL, "normal", "pass1234")
	var redeemRes struct {
		Data struct {
			User db.User `json:"user"`
		} `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/redeem", userTok, map[string]string{
		"code": genCodes.Data[0].Code,
	}, http.StatusOK, &redeemRes)
	if redeemRes.Data.User.FlowLimitBytes != 50*1024*1024*1024 || redeemRes.Data.User.MaxForwards != 5 {
		t.Fatalf("unexpected user after redeem: %+v", redeemRes.Data.User)
	}
	// Second redeem of same code must fail
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/redeem", userTok, map[string]string{
		"code": genCodes.Data[0].Code,
	}, http.StatusBadRequest, nil)

	// 15. Verify random entry port allocation (in_port = 0) & FEC tunnel fields
	var randFwd struct {
		Data db.Forward `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/forwards", token, map[string]any{
		"name":        "random-port-fwd",
		"tunnel_id":   tunResp.Data.ID,
		"in_port":     0,
		"remote_addr": echoLn.Addr().String(),
	}, http.StatusCreated, &randFwd)
	if randFwd.Data.InPort < 10000 || randFwd.Data.InPort > 65000 {
		t.Fatalf("expected random in_port in [10000,65000], got %d", randFwd.Data.InPort)
	}

	var exitNodeResp struct {
		Data db.Node `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes", token, map[string]any{
		"name":       "local-exit-node",
		"server_ip":  "127.0.0.1",
		"port_start": 10000,
		"port_end":   65000,
	}, http.StatusCreated, &exitNodeResp)

	var fecTun struct {
		Data db.Tunnel `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/tunnels", token, map[string]any{
		"name":              "fec-tunnel",
		"type":              2,
		"in_node_id":        nodeResp.Data.ID,
		"out_node_id":       exitNodeResp.Data.ID,
		"fec_enabled":       true,
		"fec_data_shards":   10,
		"fec_parity_shards": 3,
	}, http.StatusCreated, &fecTun)
	if !fecTun.Data.FECEnabled || fecTun.Data.FECDataShards != 10 || fecTun.Data.FECParityShards != 3 {
		t.Fatalf("unexpected fec tunnel: %+v", fecTun.Data)
	}

	var traceResp struct {
		Data protocol.TracerouteResult `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+jsonInt(int(nodeResp.Data.ID))+"/traceroute", token, map[string]any{
		"target":   "127.0.0.1",
		"max_hops": 4,
	}, http.StatusOK, &traceResp)
	if traceResp.Data.Target != "127.0.0.1" {
		t.Fatalf("unexpected traceroute response: %+v", traceResp.Data)
	}
}

func jsonInt(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func mustLogin(t *testing.T, baseURL, username, password string) string {
	t.Helper()
	var res struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	doJSON(t, http.MethodPost, baseURL+"/api/v1/auth/login", "", map[string]string{
		"username": username,
		"password": password,
	}, http.StatusOK, &res)
	if res.Data.Token == "" {
		t.Fatal("empty jwt token")
	}
	return res.Data.Token
}

func doJSON(t *testing.T, method, url, token string, payload any, wantStatus int, out any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status=%d want=%d body=%s", method, url, resp.StatusCode, wantStatus, string(raw))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("unmarshal %s: %v (%s)", url, err, string(raw))
		}
	}
}
