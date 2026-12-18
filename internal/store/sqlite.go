package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"agy-orchestrator/internal/domain"
)

type Store struct {
	db *sql.DB
}

func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" && dbPath != "" {
		dir := filepath.Dir(dbPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("mkdir db dir: %w", err)
			}
		}
	}

	dsn := dbPath
	if dsn == "" {
		dsn = ":memory:"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dsn, err)
	}
	// Single connection guarantees WAL safety without SQLITE_BUSY and keeps :memory: consistent across goroutines.
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("apply sqlite schema: %w", err)
	}
	return s.seedBuiltinActors(ctx)
}

func (s *Store) seedBuiltinActors(ctx context.Context) error {
	now := domain.NowRFC3339()
	builtins := []domain.Actor{
		{ID: "act_human_owner", Kind: domain.ActorHuman, Slug: "you", DisplayName: "Owner (@you)", CreatedAt: now},
		{ID: "act_sys_0", Kind: domain.ActorSystem, Slug: "system0", DisplayName: "System 0 Guardrail", CreatedAt: now},
		{ID: "act_sys_1", Kind: domain.ActorSystem, Slug: "system1", DisplayName: "System 1 Decision Router", CreatedAt: now},
		{ID: "act_sys_2", Kind: domain.ActorSystem, Slug: "system2", DisplayName: "System 2 Orchestrator", CreatedAt: now},
		{ID: "act_sys_ao", Kind: domain.ActorSystem, Slug: "ao", DisplayName: "Agy Orchestrator", CreatedAt: now},
		{ID: "act_sys_pm", Kind: domain.ActorAgent, Slug: "pm", DisplayName: "@pm Shared Context", CreatedAt: now},
	}
	for _, a := range builtins {
		if err := s.UpsertActor(ctx, a); err != nil {
			return err
		}
	}
	return nil
}
