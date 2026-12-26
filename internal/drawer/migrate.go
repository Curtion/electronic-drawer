package drawer

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	scripts, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialize first launch on two devices before even the version table exists.
		// Bootstrap the original layout. Migration 004 adds the identity key.
		_, err := tx.Exec(ctx, `
   SELECT pg_advisory_xact_lock(hashtext('electronic-drawer'),hashtext(current_schema()));
   CREATE TABLE IF NOT EXISTS schema_migrations (
    version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
   )`)
		if err != nil {
			return err
		}
		for _, file := range scripts {
			name := file.Name()
			result, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1) ON CONFLICT (version) DO NOTHING", name)
			if err != nil {
				return err
			}
			if result.RowsAffected() == 0 {
				continue
			}
			sql, err := migrations.ReadFile("migrations/" + name)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		return nil
	})
}
