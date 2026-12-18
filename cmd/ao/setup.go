package main

import (
	"flag"
	"fmt"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/setup"
)

func runSetup(args []string) error {
	cfg, _ := config.Load()
	defaultPort := 3095
	if cfg != nil && cfg.Port > 0 {
		defaultPort = cfg.Port
	}
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	yes := fs.Bool("yes", false, "Apply host setup non-interactively")
	dryRun := fs.Bool("dry-run", false, "Preview host setup actions without writing files")
	port := fs.Int("port", defaultPort, "Port of ao serve MCP endpoint")
	transport := fs.String("transport", "http", "MCP transport: http | stdio")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_ = yes
	res, err := setup.Apply(setup.InstallPlan{
		Port:      *port,
		Transport: *transport,
		DryRun:    *dryRun,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Agy Orchestrator Host Setup (%s)\n", map[bool]string{true: "DRY RUN", false: "APPLIED"}[*dryRun])
	for _, a := range res.Actions {
		fmt.Printf("  - %-28s -> %s (%s)\n", a.Action, a.Target, a.Detail)
	}
	return nil
}
