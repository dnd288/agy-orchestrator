package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func runMCP(_ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	wd, _ := os.Getwd()
	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, wd)
	if err != nil {
		return err
	}
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(cfg.DataDir, "traces"), Secrets: cfg.CollectSecrets()})
	eng := runtime.NewEngine(runtime.EngineOpts{Store: st, Config: cfg, Playbooks: byID, Tracer: tr})
	srv := mcp.NewServer(mcp.ServerOptions{Store: st, Engine: eng, Config: cfg})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return srv.ServeStdio(ctx)
}
