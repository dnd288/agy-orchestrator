package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"agy-orchestrator/internal/agy"
)

func runWorktree(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(`Usage:
  ao worktree list [--repo <path>] [--base <branch>] [--json]
  ao worktree prune [--repo <path>] [--base <branch>] [--include-unmerged] [--force] [--dry-run] [--json]`)
		return nil
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list":
		return runWorktreeList(rest)
	case "prune":
		return runWorktreePrune(rest)
	default:
		return fmt.Errorf("unknown worktree subcommand %q (expected list|prune)", sub)
	}
}

func runWorktreeList(args []string) error {
	fs := flag.NewFlagSet("worktree list", flag.ContinueOnError)
	repo := fs.String("repo", ".", "Repository path")
	base := fs.String("base", "", "Base branch to check merge status against (defaults to HEAD)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	absRepo, _ := filepath.Abs(*repo)
	list, err := agy.ListManagedWorktrees(context.Background(), absRepo, strings.TrimSpace(*base))
	if err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{"repoPath": absRepo, "worktrees": list}, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	if len(list) == 0 {
		fmt.Println("No ao-managed worktrees (.worktrees/rm_*) found.")
		return nil
	}
	for _, wt := range list {
		state := "unmerged"
		if wt.MergedInto {
			state = "merged"
		} else if !wt.Linked && wt.Branch == "" {
			state = "stale"
		}
		dirty := "clean"
		if wt.Dirty {
			dirty = "dirty"
		}
		fmt.Printf("%-28s  %-8s  %-5s  branch=%-30s  %s\n", wt.Name, state, dirty, wt.Branch, wt.Path)
	}
	return nil
}

func runWorktreePrune(args []string) error {
	fs := flag.NewFlagSet("worktree prune", flag.ContinueOnError)
	repo := fs.String("repo", ".", "Repository path")
	base := fs.String("base", "", "Base branch to check merge status against (defaults to HEAD)")
	includeUnmerged := fs.Bool("include-unmerged", false, "Also prune clean unmerged ao worktrees (e.g. failed/superseded runs)")
	force := fs.Bool("force", false, "Allow pruning dirty worktrees and force-deleting unmerged ao/* branches")
	dryRun := fs.Bool("dry-run", false, "Print worktrees that would be pruned without deleting")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx := context.Background()
	absRepo, _ := filepath.Abs(*repo)
	list, err := agy.ListManagedWorktrees(ctx, absRepo, strings.TrimSpace(*base))
	if err != nil {
		return err
	}

	wm := agy.NewWorkspaceManager("")
	type pruneItem struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		Branch string `json:"branch,omitempty"`
		Action string `json:"action"` // pruned | would_prune | skipped | error
		Reason string `json:"reason,omitempty"`
	}
	var results []pruneItem
	prunedCount := 0

	for _, wt := range list {
		isStale := !wt.Linked && wt.Branch == ""
		eligible := wt.MergedInto || isStale || *includeUnmerged
		if !eligible {
			results = append(results, pruneItem{Name: wt.Name, Path: wt.Path, Branch: wt.Branch, Action: "skipped", Reason: "unmerged (pass --include-unmerged to remove)"})
			continue
		}
		if wt.Dirty && !*force {
			results = append(results, pruneItem{Name: wt.Name, Path: wt.Path, Branch: wt.Branch, Action: "skipped", Reason: "dirty working tree (pass --force to override)"})
			continue
		}
		if *dryRun {
			results = append(results, pruneItem{Name: wt.Name, Path: wt.Path, Branch: wt.Branch, Action: "would_prune", Reason: "eligible"})
			continue
		}
		if rerr := wm.RemoveWorktree(ctx, absRepo, wt.Path, !wt.Linked); rerr != nil {
			results = append(results, pruneItem{Name: wt.Name, Path: wt.Path, Branch: wt.Branch, Action: "error", Reason: rerr.Error()})
			continue
		}
		if wt.Branch != "" {
			_ = agy.DeleteManagedBranch(ctx, absRepo, wt.Branch, *force || *includeUnmerged)
		}
		prunedCount++
		results = append(results, pruneItem{Name: wt.Name, Path: wt.Path, Branch: wt.Branch, Action: "pruned"})
	}

	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{"repoPath": absRepo, "pruned": prunedCount, "dryRun": *dryRun, "items": results}, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	for _, r := range results {
		if r.Reason != "" {
			fmt.Printf("%-28s  %-11s  (%s)\n", r.Name, r.Action, r.Reason)
		} else {
			fmt.Printf("%-28s  %-11s  branch=%s\n", r.Name, r.Action, r.Branch)
		}
	}
	if *dryRun {
		fmt.Printf("Dry-run complete (%d inspected).\n", len(results))
	} else {
		fmt.Printf("Pruned %d/%d ao-managed worktree(s).\n", prunedCount, len(results))
	}
	return nil
}
