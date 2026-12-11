package api

import (
	"bytes"
	_ "embed"
	"net/http"
	"os"
	"path/filepath"
)

//go:embed install_agent.sh
var installAgentScriptRaw []byte

// installAgentScript is the embedded installer with Windows line endings stripped:
// a binary built from a CRLF checkout would otherwise serve a script that bash
// rejects ("set: pipefail<CR>: invalid option name").
var installAgentScript = bytes.ReplaceAll(installAgentScriptRaw, []byte("\r\n"), []byte("\n"))

var allowedAgentDownloads = map[string]bool{
	"flux-agent-linux-amd64":  true,
	"flux-agent-linux-arm64":  true,
	"flux-agent-darwin-amd64": true,
	"flux-agent-darwin-arm64": true,
}

func (s *Server) handleInstallAgentScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(installAgentScript)
}

func (s *Server) handleDownloadAgent(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !allowedAgentDownloads[filename] {
		writeErr(w, http.StatusNotFound, "agent binary not available")
		return
	}

	candidates := make([]string, 0, 3)
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), filename))
	}
	candidates = append(candidates,
		filepath.Join("bin", filename),
		filename,
	)

	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
			http.ServeFile(w, r, p)
			return
		}
	}

	writeErr(w, http.StatusNotFound, "binary file not found on panel host; place "+filename+" next to flux-panel or in ./bin/")
}
