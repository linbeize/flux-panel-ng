package api

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/panel/service"
)

func TestInstallScriptAndEndpoints(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "install-test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	authMgr := auth.NewManager("install-secret", time.Hour)
	wsHub := hub.NewHub(gdb)
	fwdSvc := service.NewForwardService(gdb, wsHub)
	ts := httptest.NewServer(NewRouter(gdb, authMgr, wsHub, fwdSvc, nil))
	defer ts.Close()

	// 1. Verify /install-agent.sh returns bash script with legacy gost migration logic
	resp, err := http.Get(ts.URL + "/install-agent.sh")
	if err != nil {
		t.Fatalf("GET /install-agent.sh: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	script := string(body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /install-agent.sh, got %d", resp.StatusCode)
	}
	if !strings.HasPrefix(script, "#!/usr/bin/env bash") || !strings.Contains(script, "gost.service") {
		t.Fatalf("unexpected /install-agent.sh contents")
	}

	// 2. Verify disallowed download filenames return 404
	dlResp, err := http.Get(ts.URL + "/downloads/not-allowed")
	if err != nil {
		t.Fatalf("GET /downloads/not-allowed: %v", err)
	}
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for disallowed download, got %d", dlResp.StatusCode)
	}

	// 3. Verify /api/v1/nodes/{id}/install includes one_click & uninstall commands
	token := mustLogin(t, ts.URL, "admin", "admin123")
	var nodeResp struct {
		Data db.Node `json:"data"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes", token, map[string]any{
		"name":      "install-node",
		"server_ip": "127.0.0.1",
	}, http.StatusCreated, &nodeResp)

	var installResp struct {
		Data struct {
			OneClick  string `json:"one_click"`
			Uninstall string `json:"uninstall"`
			Command   string `json:"command"`
			Systemd   string `json:"systemd"`
		} `json:"data"`
	}
	doJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/nodes/%d/install", ts.URL, nodeResp.Data.ID), token, nil, http.StatusOK, &installResp)
	if !strings.Contains(installResp.Data.OneClick, "/install-agent.sh") || !strings.Contains(installResp.Data.OneClick, nodeResp.Data.Secret) {
		t.Fatalf("unexpected one_click command: %q", installResp.Data.OneClick)
	}
	if !strings.Contains(installResp.Data.Uninstall, "--uninstall") {
		t.Fatalf("unexpected uninstall command: %q", installResp.Data.Uninstall)
	}
}

func TestInstallScriptHasNoCarriageReturns(t *testing.T) {
	if bytes.Contains(installAgentScript, []byte("\r")) {
		t.Fatal("served install script must not contain CR characters")
	}
}
