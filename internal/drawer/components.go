package drawer

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Curtion/electronic-drawer/internal/value"
	"github.com/jackc/pgx/v5"
)

type Component struct {
	ID               int64
	CategoryID       int64 `json:"category_id"`
	Package          string
	Model            string
	LCSCCode         string `json:"lcsc_code"`
	Notes            string
	PrimaryValueRaw  string   `json:"primary_value_raw"`
	PrimaryValueKind string   `json:"primary_value_kind"`
	PrimaryValueSI   *float64 `json:"primary_value_si"`
	Attributes       map[string]string
	SlotIDs          []int64   `json:"slot_ids"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type conflict string

func (e conflict) Error() string { return string(e) }

const slotIDsSQL = `ARRAY(SELECT id FROM slots WHERE component_id=c.id ORDER BY id)`
const componentJSON = `to_jsonb(c) || jsonb_build_object('slot_ids',` + slotIDsSQL + `)`

func (s *Service) Components(ctx context.Context) ([]Component, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+componentJSON+` FROM components c ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[Component])
}

// A single transaction lock per personal inventory keeps checks and writes
// atomic across devices, even when resizing a box races a slot change.
func (s *Service) inventoryTx(ctx context.Context, change func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('electronic-drawer'),hashtext(current_schema()))`)
		if err != nil {
			return err
		}
		return change(tx)
	})
}

// Compare the state the user saw with the row being changed. A stale
// request must also roll back any newly created component.
func setSlot(ctx context.Context, tx pgx.Tx, slot Slot, id int64, quantity *int) error {
	if quantity != nil && (*quantity < 0 || *quantity > math.MaxInt32) {
		return conflict("数量须为非负整数或留空")
	}
	var previous int64
	var updatedAt time.Time
	if slot.Component != nil {
		previous = slot.Component.ID
		updatedAt = slot.Component.UpdatedAt
	}
	tag, err := tx.Exec(ctx, `
    UPDATE slots SET component_id=nullif($3::bigint,0),quantity=$4,updated_at=now()
    WHERE id=$1 AND box_id=$2 AND coalesce(component_id,0)=$5 AND quantity IS NOT DISTINCT FROM $6
      AND ($5 = 0 OR EXISTS (SELECT FROM components WHERE id=$5 AND updated_at=$7))`,
		slot.ID, slot.BoxID, id, quantity, previous, slot.Quantity, updatedAt)
	if err == nil && tag.RowsAffected() != 1 {
		return conflict("格子已更改，请刷新后重试")
	}
	return err
}

func (c *Component) prepare(ctx context.Context, tx pgx.Tx) error {
	c.Package = strings.TrimSpace(c.Package)
	c.Model = strings.TrimSpace(c.Model)
	c.LCSCCode = strings.ToUpper(strings.TrimSpace(c.LCSCCode))
	c.PrimaryValueRaw = strings.TrimSpace(c.PrimaryValueRaw)
	if c.CategoryID == 0 {
		return conflict("请选择分类")
	}
	if c.Model == "" && c.PrimaryValueRaw == "" {
		return conflict("请填写型号或主值")
	}
	attrs := make(map[string]string)
	for k, v := range c.Attributes {
		if v = strings.TrimSpace(v); v != "" {
			attrs[k] = v
		}
	}
	c.Attributes = attrs
	var hint string
	err := tx.QueryRow(ctx, "SELECT coalesce(default_quantity_kind,'') FROM categories WHERE id=$1 FOR SHARE", c.CategoryID).Scan(&hint)
	if errors.Is(err, pgx.ErrNoRows) {
		return conflict("分类已被删除，请刷新后重试")
	}
	if err != nil {
		return err
	}
	c.normalize(hint)
	return nil
}

func (c *Component) normalize(hint string) {
	c.PrimaryValueKind, c.PrimaryValueSI = "", nil
	if kind, si, ok := value.Parse(c.PrimaryValueRaw, hint); ok {
		c.PrimaryValueKind, c.PrimaryValueSI = kind, &si
	}
}

type SimilarComponents struct{ Matches []Component }

func (*SimilarComponents) Error() string { return "已有相似元器件" }

func (c Component) checkSimilar(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `
    SELECT `+componentJSON+` FROM components c
    WHERE (lcsc_code = nullif($1,'')) OR (category_id=$2 AND package=$3 AND (
        model = nullif($4,'') OR
        (primary_value_kind=$5 AND primary_value_si=$6) OR
        (primary_value_si IS NULL AND $6 IS NULL AND primary_value_raw=nullif($7,''))
    )) ORDER BY id`, c.LCSCCode, c.CategoryID, c.Package, c.Model, c.PrimaryValueKind, c.PrimaryValueSI, c.PrimaryValueRaw)
	if err != nil {
		return err
	}
	matches, err := pgx.CollectRows(rows, pgx.RowTo[Component])
	if len(matches) > 0 && err == nil {
		return &SimilarComponents{Matches: matches}
	}
	return err
}

func (s *Service) CreateAndPlace(ctx context.Context, slot Slot, c Component, quantity *int, force bool) error {
	err := s.inventoryTx(ctx, func(tx pgx.Tx) error {
		if err := c.prepare(ctx, tx); err != nil {
			return err
		}
		if !force {
			if err := c.checkSimilar(ctx, tx); err != nil {
				return err
			}
		}
		var id int64
		err := tx.QueryRow(ctx, `
            INSERT INTO components(category_id, package, model, lcsc_code, notes,
                primary_value_raw, primary_value_kind, primary_value_si, attributes)
            VALUES ($1,$2,$3,nullif($4,''),$5,$6,nullif($7,''),$8,$9) RETURNING id`,
			c.CategoryID, c.Package, c.Model, c.LCSCCode, c.Notes, c.PrimaryValueRaw, c.PrimaryValueKind, c.PrimaryValueSI, c.Attributes).Scan(&id)
		if err != nil {
			return err
		}
		return setSlot(ctx, tx, slot, id, quantity)
	})
	return inventoryError(err)
}

// Place also adjusts quantity when the component is already in this slot.
func (s *Service) Place(ctx context.Context, slot Slot, c Component, quantity *int) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		var current bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM components WHERE id=$1 AND updated_at=$2)`, c.ID, c.UpdatedAt).Scan(&current)
		if err != nil {
			return err
		}
		if !current {
			return conflict("元器件已更改，请刷新后重试")
		}
		return setSlot(ctx, tx, slot, c.ID, quantity)
	}))
}

func (s *Service) ClearSlot(ctx context.Context, slot Slot) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		return setSlot(ctx, tx, slot, 0, nil)
	}))
}

// MoveOrSwap expects the two slots shown to the user. An occupied destination
// means the caller has confirmed the swap. Either stale slot cancels both writes.
func (s *Service) MoveOrSwap(ctx context.Context, from, to Slot) error {
	if from.ID == to.ID {
		return conflict("目标是同一格子，无需操作")
	}
	if from.Component == nil || from.Component.ID == 0 {
		return conflict("无法从空格子移动元器件")
	}
	var replacement int64
	if to.Component != nil {
		replacement = to.Component.ID
	}
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		if err := setSlot(ctx, tx, from, replacement, to.Quantity); err != nil {
			return err
		}
		return setSlot(ctx, tx, to, from.Component.ID, from.Quantity)
	}))
}

func (s *Service) UpdateComponent(ctx context.Context, c Component) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		if err := c.prepare(ctx, tx); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
       UPDATE components c SET category_id=$1, package=$2, model=$3, lcsc_code=nullif($4,''), notes=$5,
         primary_value_raw=$6, primary_value_kind=nullif($7,''), primary_value_si=$8, attributes=$9, updated_at=now()
       WHERE id=$10 AND updated_at=$11 AND `+slotIDsSQL+`=$12`,
			c.CategoryID, c.Package, c.Model, c.LCSCCode, c.Notes, c.PrimaryValueRaw, c.PrimaryValueKind, c.PrimaryValueSI, c.Attributes, c.ID, c.UpdatedAt, c.SlotIDs)
		if err == nil && tag.RowsAffected() != 1 {
			return conflict("元器件或存放位置已更改，请刷新后重试")
		}
		return err
	}))
}

// ConfirmDeleteComponent accepts the result shown in the confirmation dialog.
// Recheck the entire list, since moving stock can leave its length unchanged.
func (s *Service) ConfirmDeleteComponent(ctx context.Context, shown SearchResult) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		var current []Location
		err := tx.QueryRow(ctx, `SELECT `+locationsSQL+`
			FROM components c WHERE id=$1 AND updated_at=$2 FOR UPDATE`, shown.ID, shown.UpdatedAt).Scan(&current)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err != nil || !slices.EqualFunc(current, shown.Locations, func(a, b Location) bool {
			sameQuantity := a.Quantity == b.Quantity || a.Quantity != nil && b.Quantity != nil && *a.Quantity == *b.Quantity
			return a.ID == b.ID && a.BoxName == b.BoxName && sameQuantity
		}) {
			return conflict("元器件、存放位置或数量已更改，请刷新后重新确认删除")
		}
		if _, err = tx.Exec(ctx, `UPDATE slots SET component_id=NULL,quantity=NULL,updated_at=now()
			WHERE component_id=$1`, shown.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM components WHERE id=$1`, shown.ID)
		return err
	}))
}

func inventoryError(err error) error {
	var validation conflict
	var similar *SimilarComponents
	if err != nil && !errors.As(err, &validation) && !errors.As(err, &similar) {
		return errors.New("保存失败，请检查网络后重试")
	}
	return err
}
