package drawer

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Attribute struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Presets []string `json:"presets"`
}

type Category struct {
	ID          int64
	ParentID    int64 // 0 identifies a root.
	Name        string
	DefaultKind string
	Attributes  []Attribute
}

func (s *Service) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.pool.Query(ctx, `
   SELECT c.id,coalesce(c.parent_id,0),c.name,coalesce(c.default_quantity_kind,''),c.attribute_schema
   FROM categories c LEFT JOIN categories p ON p.id=c.parent_id
   ORDER BY coalesce(p.sort_order,c.sort_order),coalesce(p.id,c.id),
            c.parent_id IS NOT NULL,c.sort_order,c.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
}

// CreateCategory copies the parent's template once, so the child can then
// be customized independently. Parent IDs are immutable.
func (s *Service) CreateCategory(ctx context.Context, parentID int64, name, kind string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("分类名称不能为空")
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO categories (parent_id, name, default_quantity_kind, attribute_schema)
		SELECT parent.id, $2, nullif($3,''), coalesce(parent.attribute_schema,'[]'::jsonb)
		FROM (SELECT nullif($1::bigint,0) AS id) requested
		LEFT JOIN categories parent ON requested.id=parent.id
		WHERE requested.id IS NULL OR (parent.id IS NOT NULL AND parent.parent_id IS NULL)
		RETURNING id`, parentID, name, kind).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errors.New("分类最多两级，请选择现有大类作为父级")
	}
	return id, categoryError(err)
}

func (s *Service) UpdateCategory(ctx context.Context, id int64, name, kind string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("分类名称不能为空")
	}
	err := s.inventoryTx(ctx, func(tx pgx.Tx) error {
		var previous string
		if err := tx.QueryRow(ctx, "SELECT coalesce(default_quantity_kind,'') FROM categories WHERE id=$1 FOR UPDATE", id).Scan(&previous); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE categories SET name=$2,default_quantity_kind=nullif($3,''),updated_at=now()
			WHERE id=$1`, id, name, kind)
		if err != nil || previous == kind {
			return err
		}
		// Reparse from the original marking, never from the old SI value.
		rows, err := tx.Query(ctx, "SELECT id,primary_value_raw FROM components WHERE category_id=$1", id)
		if err != nil {
			return err
		}
		defer rows.Close()
		batch := &pgx.Batch{}
		for rows.Next() {
			var c Component
			if err := rows.Scan(&c.ID, &c.PrimaryValueRaw); err != nil {
				return err
			}
			c.normalize(kind)
			batch.Queue(`UPDATE components SET primary_value_kind=nullif($2,''),primary_value_si=$3,updated_at=now()
				WHERE id=$1 AND (primary_value_kind, primary_value_si) IS DISTINCT FROM (nullif($2,''), $3)`,
				c.ID, c.PrimaryValueKind, c.PrimaryValueSI)
		}
		if err := rows.Err(); err != nil || batch.Len() == 0 {
			return err
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("分类不存在，请刷新")
	}
	return categoryError(err)
}

func (s *Service) DeleteCategory(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM categories WHERE id=$1", id)
	var pg *pgconn.PgError
	// RESTRICT may be reported as restrict_violation or foreign_key_violation.
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
		if pg.ConstraintName == "categories_parent_id_fkey" {
			return errors.New("该大类仍有子类，请先删除子类")
		}
		return errors.New("该分类仍被元器件引用，请先为这些元器件更换分类")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return errors.New("分类不存在，请刷新")
	}
	return categoryError(err)
}

// SaveAttribute assigns a new key only on creation. Component JSON refers
// to the key, so a change of label must leave that key intact.
func (s *Service) SaveAttribute(ctx context.Context, id int64, attr Attribute) error {
	attr.Label = strings.TrimSpace(attr.Label)
	if attr.Label == "" {
		return errors.New("参数标签不能为空")
	}
	presets := make([]string, 0, len(attr.Presets))
	for _, value := range attr.Presets {
		if value = strings.TrimSpace(value); value != "" && !slices.Contains(presets, value) {
			presets = append(presets, value)
		}
	}
	attr.Presets = presets
	return s.changeAttributes(ctx, id, func(attrs []Attribute) ([]Attribute, error) {
		for _, current := range attrs {
			if current.Label == attr.Label && current.Key != attr.Key {
				return nil, errors.New("参数标签已存在，请换一个标签")
			}
		}
		if attr.Key == "" {
			attr.Key = rand.Text()
			return append(attrs, attr), nil
		}
		for i, current := range attrs {
			if current.Key == attr.Key {
				attrs[i] = attr
				return attrs, nil
			}
		}
		return nil, errors.New("扩展参数已被移除，请刷新")
	})
}

func (s *Service) RemoveAttribute(ctx context.Context, id int64, key string) error {
	return s.changeAttributes(ctx, id, func(attrs []Attribute) ([]Attribute, error) {
		for i, current := range attrs {
			if current.Key == key {
				return slices.Delete(attrs, i, i+1), nil
			}
		}
		return nil, errors.New("扩展参数已被移除，请刷新")
	})
}

// Lock the category before reading, so edits to different attributes on
// two devices don't overwrite each other's changes to the JSON array.
func (s *Service) changeAttributes(ctx context.Context, id int64, edit func([]Attribute) ([]Attribute, error)) error {
	var validation error
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var attrs []Attribute
		err := tx.QueryRow(ctx, "SELECT attribute_schema FROM categories WHERE id=$1 FOR UPDATE", id).Scan(&attrs)
		if err != nil {
			return err
		}
		attrs, validation = edit(attrs)
		if validation != nil {
			return validation
		}
		_, err = tx.Exec(ctx, "UPDATE categories SET attribute_schema=$2, updated_at=now() WHERE id=$1", id, attrs)
		return err
	})
	if validation != nil {
		return validation
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("分类不存在，请刷新")
	}
	return categoryError(err)
}

func categoryError(err error) error {
	if err == nil {
		return nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return errors.New("同级分类名称已存在，请换一个名称")
		case "23514":
			return errors.New("请选择有效的主值量纲")
		}
	}
	return errors.New("分类操作失败，请检查连接后重试")
}
