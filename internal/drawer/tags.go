package drawer

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Tag struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	ComponentCount int    `json:"component_count"`
}

func (s *Service) Tags(ctx context.Context) ([]Tag, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.name, count(ct.component_id)
		FROM tags t LEFT JOIN component_tags ct ON ct.tag_id=t.id
		GROUP BY t.id ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Tag])
}

func tagName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", conflict("标签名称不能为空")
	}
	return name, validateText(name)
}

func (s *Service) CreateTag(ctx context.Context, name string) (int64, error) {
	name, err := tagName(name)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.inventoryTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "INSERT INTO tags (name) VALUES ($1) RETURNING id", name).Scan(&id)
	})
	return id, tagError(err)
}

// Component forms carry tag names. Invalidate old forms in the same transaction
// before a rename or removal can make those names available again.
func (s *Service) changeTag(ctx context.Context, id int64, change func(pgx.Tx) error) error {
	return tagError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE components SET updated_at=clock_timestamp()
			WHERE id IN (SELECT component_id FROM component_tags WHERE tag_id=$1)`, id)
		if err != nil {
			return err
		}
		return change(tx)
	}))
}

func (s *Service) RenameTag(ctx context.Context, id int64, name string) error {
	name, err := tagName(name)
	if err != nil {
		return err
	}
	return s.changeTag(ctx, id, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, "UPDATE tags SET name=$2, updated_at=now() WHERE id=$1", id, name)
		if err == nil && result.RowsAffected() == 0 {
			return conflict("标签不存在，请刷新后重试")
		}
		return err
	})
}

func (s *Service) MergeTags(ctx context.Context, sourceID, targetID int64) error {
	return s.mergeTags(ctx, Tag{ID: sourceID}, Tag{ID: targetID})
}

const ErrTagMergeChanged = conflict("标签已更改，请重新确认目标后合并")

func (s *Service) ConfirmMergeTags(ctx context.Context, source, target Tag) error {
	if source.Name == "" || target.Name == "" {
		return ErrTagMergeChanged
	}
	return s.mergeTags(ctx, source, target)
}

func (s *Service) mergeTags(ctx context.Context, source, target Tag) error {
	if source.ID == target.ID {
		return conflict("不能将标签合并到自身")
	}
	return s.changeTag(ctx, source.ID, func(tx pgx.Tx) error {
		var sourceName, targetName string
		err := tx.QueryRow(ctx, `SELECT a.name, b.name FROM tags a CROSS JOIN tags b
			WHERE a.id=$1 AND b.id=$2`, source.ID, target.ID).Scan(&sourceName, &targetName)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTagMergeChanged
		}
		if err != nil {
			return err
		}
		// HTTP callers merge by ID. Desktop users confirm the displayed names.
		if source.Name != "" && (sourceName != source.Name || targetName != target.Name) {
			return ErrTagMergeChanged
		}
		_, err = tx.Exec(ctx, `INSERT INTO component_tags (component_id, tag_id)
			SELECT component_id, $2 FROM component_tags WHERE tag_id=$1
			ON CONFLICT DO NOTHING`, source.ID, target.ID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM tags WHERE id=$1", source.ID)
		return err
	})
}

func (s *Service) ConfirmDeleteTag(ctx context.Context, shown Tag) error {
	return s.changeTag(ctx, shown.ID, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `DELETE FROM tags WHERE id=$1 AND name=$2
			AND (SELECT count(*) FROM component_tags WHERE tag_id=$1)=$3`,
			shown.ID, shown.Name, shown.ComponentCount)
		if err == nil && result.RowsAffected() == 0 {
			return conflict("标签或关联数量已更改，请刷新后重新确认删除")
		}
		return err
	})
}

func tagError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return conflict("标签名称已存在，请换一个名称")
	}
	return inventoryError(err)
}

func addComponentTags(ctx context.Context, tx pgx.Tx, id int64, names []string) error {
	if len(names) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	batch.Queue(`INSERT INTO tags (name) SELECT unnest($1::text[]) ON CONFLICT DO NOTHING`, names)
	batch.Queue(`INSERT INTO component_tags (component_id, tag_id)
		SELECT $1, id FROM tags WHERE lower(name) IN (SELECT lower(unnest($2::text[])))`, id, names)
	return tx.SendBatch(ctx, batch).Close()
}
