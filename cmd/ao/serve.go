package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/server"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func runServe(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", cfg.Port, "HTTP/MCP port")
	bind := fs.String("bind", cfg.Bind, "Bind IP address")
	tailscale := fs.Bool("tailscale", cfg.Tailscale, "Also bind Tailscale IPv4 if available")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.Port = *port
	cfg.Bind = *bind
	cfg.Tailscale = *tailscale

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	_, _ = st.MarkStaleRunsInterrupted(context.Background())
	_, _ = st.MarkStaleBatchesInterrupted(context.Background())

	var projectDirs []string
	if wd, werr := os.Getwd(); werr == nil {
		projectDirs = append(projectDirs, wd)
	}
	if rms, rerr := st.ListRooms(context.Background(), "", "", ""); rerr == nil {
		for _, rm := range rms {
			if rm.RepoPath != "" {
				projectDirs = append(projectDirs, rm.RepoPath)
			}
		}
	}

	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, projectDirs...)
	if err != nil {
		return err
	}

	var otlpClient *telemetry.OTLPClient
	if cfg.OtlpEndpoint != "" {
		otlpClient = telemetry.NewOTLPClient(cfg.OtlpEndpoint, "agy-orchestrator")
		defer otlpClient.Shutdown(context.Background())
	}
	tracer := telemetry.NewTracer(telemetry.TracerOpts{
		Store:     st,
		TracesDir: filepath.Join(cfg.DataDir, "traces"),
		OTLP:      otlpClient,
		Secrets:   cfg.CollectSecrets(),
	})

	eng := runtime.NewEngine(runtime.EngineOpts{
		Store:     st,
		Config:    cfg,
		Playbooks: byID,
		Tracer:    tracer,
	})

	var srv *server.Server
	mcpSrv := mcp.NewServer(mcp.ServerOptions{
		Store:  st,
		Engine: eng,
		Config: cfg,
		ReloadCallback: func() error {
			if srv != nil {
				return srv.ReloadRuntime()
			}
			return nil
		},
		EmitEvent: func(ev domain.SSEEvent) {
			if srv != nil && srv.Hub() != nil {
				srv.Hub().Broadcast(ev)
			}
		},
	})
	srv = server.NewServer(server.Deps{
		Config:    cfg,
		Store:     st,
		Engine:    eng,
		MCPServer: mcpSrv,
		Tracer:    tracer,
		Playbooks: byID,
	})

	addrs := []string{fmt.Sprintf("%s:%d", cfg.Bind, cfg.Port)}
	if cfg.Tailscale && cfg.TailscaleIP != "" && cfg.TailscaleIP != cfg.Bind {
		addrs = append(addrs, fmt.Sprintf("%s:%d", cfg.TailscaleIP, cfg.Port))
	}

	errCh := make(chan error, len(addrs))
	var servers []*http.Server
	for _, addr := range addrs {
		ln, lerr := net.Listen("tcp", addr)
		if lerr != nil {
			return fmt.Errorf("listen %s: %w", addr, lerr)
		}
		log.Printf("[ao] listening on http://%s (MCP: http://%s/mcp)", addr, addr)
		hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
		servers = append(servers, hs)
		go func(s *http.Server, l net.Listener) {
			if err := s.Serve(l); err != nil && err != http.ErrServerClosed {
				errCh <- err
			}
		}(hs, ln)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-sigCh:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, hs := range servers {
			_ = hs.Shutdown(ctx)
		}
		return nil
	case err := <-errCh:
		return err
	}
}
