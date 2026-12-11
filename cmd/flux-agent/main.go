package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"flux-panel-ng/internal/agent/client"
	"flux-panel-ng/internal/agent/engine"
	"flux-panel-ng/internal/agent/sysinfo"
)

func main() {
	panelURL := flag.String("panel", os.Getenv("FLUX_PANEL_URL"), "Panel base URL or WebSocket URL (e.g. http://127.0.0.1:8080)")
	secret := flag.String("secret", os.Getenv("FLUX_NODE_SECRET"), "Node authentication secret")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		log.Printf("flux-agent version %s", sysinfo.Version)
		return
	}

	if *panelURL == "" || *secret == "" {
		log.Fatal("usage: flux-agent -panel <url> -secret <node-secret> (or set FLUX_PANEL_URL & FLUX_NODE_SECRET)")
	}

	tc := engine.NewTCShaper()
	nft := engine.NewNftablesEngine(tc)
	usr := engine.NewUserspaceEngine()
	ebpf := engine.NewEBPFEngine()
	mgr := engine.NewManager(nft, usr, ebpf, tc)
	defer func() {
		if err := mgr.Close(); err != nil {
			log.Printf("[agent] engine cleanup error: %v", err)
		}
	}()

	caps := mgr.ProbeCapabilities()
	log.Printf("[agent] starting flux-agent %s | engines=%v | nftables=%v (%s) | tc=%v | ebpf_btf=%v",
		sysinfo.Version, caps.SupportedEngines, caps.NftablesReady, caps.NftablesReason, caps.TCReady, caps.EBPFBTFReady)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cli := client.NewClient(*panelURL, *secret, mgr)
	if err := cli.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("[agent] fatal: %v", err)
	}
	log.Println("[agent] shutdown complete")
}
