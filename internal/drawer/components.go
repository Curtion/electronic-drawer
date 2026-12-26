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
	ID               int64             `json:"id"`
	Tags             []string          `json:"tags"`
	Package          string            `json:"package"`
	Model            string            `json:"model"`
	LCSCCode         string            `json:"lcsc_code"`
	Notes            string            `json:"notes"`
	PrimaryValueRaw  string            `json:"primary_value_raw"`
	PrimaryValueKind string            `json:"primary_value_kind"`
	PrimaryValueSI   *float64          `json:"primary_value_si"`
	Attributes       map[string]string `json:"attributes"`
	SlotIDs          []int64           `json:"slot_ids"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

type conflict string

func (e conflict) Error() string { return string(e) }

// IsConflict identifies business-rule errors that can be shown to callers.
func IsConflict(err error) bool {
	_, ok := err.(conflict)
	return ok
}

const slotIDsSQL = `ARRAY(SELECT id FROM slots WHERE component_id=c.id ORDER BY id)`
const componentJSON = `to_jsonb(c) || jsonb_build_object('slot_ids',` + slotIDsSQL + `, 'tags',
	ARRAY(SELECT t.name FROM component_tags ct JOIN tags t ON t.id=ct.tag_id
		WHERE ct.component_id=c.id ORDER BY t.id))`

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

func validateQuantity(quantity *int) error {
	if quantity != nil && (*quantity < 0 || *quantity > math.MaxInt32) {
		return conflict("数量须为非负整数或留空")
	}
	return nil
}

// Compare the state the user saw with the row being changed. A stale
// request must also roll back any newly created component.
func setSlot(ctx context.Context, tx pgx.Tx, slot Slot, id int64, quantity *int) error {
	if err := validateQuantity(quantity); err != nil {
		return err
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

// PostgreSQL text and JSONB cannot store a zero byte.
func validateText(fields ...string) error {
	for _, text := range fields {
		if strings.IndexByte(text, 0) >= 0 {
			return conflict("文本不能包含空字符（U+0000）")
		}
	}
	return nil
}

func (c *Component) AddAttribute(key, val string) error {
	if err := validateText(key, val); err != nil {
		return err
	}
	key, val = strings.TrimSpace(key), strings.TrimSpace(val)
	if val == "" {
		return nil
	}
	if key == "" {
		return conflict("请为扩展参数填写参数名")
	}
	if _, exists := c.Attributes[key]; exists {
		return conflict("扩展参数名重复：" + key)
	}
	if c.Attributes == nil {
		c.Attributes = make(map[string]string)
	}
	c.Attributes[key] = val
	return nil
}

func (c *Component) prepare() error {
	if err := validateText(c.Package, c.Model, c.LCSCCode, c.PrimaryValueRaw, c.Notes); err != nil {
		return err
	}
	c.Package = strings.TrimSpace(c.Package)
	c.Model = strings.TrimSpace(c.Model)
	c.LCSCCode = strings.ToUpper(strings.TrimSpace(c.LCSCCode))
	c.PrimaryValueRaw = strings.TrimSpace(c.PrimaryValueRaw)
	if c.Model == "" && c.PrimaryValueRaw == "" {
		return conflict("请填写型号 / 名称或主值")
	}
	c.Tags = slices.Clone(c.Tags)
	for i, name := range c.Tags {
		trimmed, err := tagName(name)
		if err != nil {
			return err
		}
		c.Tags[i] = trimmed
	}
	attrs := c.Attributes
	c.Attributes = make(map[string]string, len(attrs))
	for key, val := range attrs {
		if err := c.AddAttribute(key, val); err != nil {
			return err
		}
	}
	c.PrimaryValueKind, c.PrimaryValueSI = "", nil
	if kind, si, ok := value.Parse(c.PrimaryValueRaw, ""); ok {
		c.PrimaryValueKind, c.PrimaryValueSI = kind, &si
	}
	return nil
}

type SimilarComponents struct{ Matches []Component }

func (*SimilarComponents) Error() string { return "已有相似元器件" }

func (c Component) checkSimilar(ctx context.Context, tx pgx.Tx, drafts []Component) error {
	const similar = `WHERE (lcsc_code = nullif($1,'')) OR (package=$2 AND (
        model = nullif($3,'') OR
        (primary_value_kind=$4 AND primary_value_si=$5) OR
        (primary_value_si IS NULL AND $5 IS NULL AND primary_value_raw=nullif($6,''))
    ))`
	query := `(SELECT ` + componentJSON + ` FROM components c ` + similar + ` ORDER BY id)`
	args := []any{c.LCSCCode, c.Package, c.Model, c.PrimaryValueKind, c.PrimaryValueSI, c.PrimaryValueRaw}
	if len(drafts) != 0 {
		// Match prior items with the same predicate, without inserting temporary rows.
		query += ` UNION ALL SELECT draft FROM jsonb_array_elements($7::jsonb) AS d(draft)
			CROSS JOIN LATERAL jsonb_populate_record(NULL::components,draft) ` + similar
		args = append(args, drafts)
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	matches, err := pgx.CollectRows(rows, pgx.RowTo[Component])
	if len(matches) > 0 && err == nil {
		return &SimilarComponents{Matches: matches}
	}
	return err
}

func insertComponent(ctx context.Context, tx pgx.Tx, c Component) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
            INSERT INTO components(package, model, lcsc_code, notes,
                primary_value_raw, primary_value_kind, primary_value_si, attributes)
            VALUES ($1,$2,nullif($3,''),$4,$5,nullif($6,''),$7,$8) RETURNING id`,
		c.Package, c.Model, c.LCSCCode, c.Notes, c.PrimaryValueRaw, c.PrimaryValueKind, c.PrimaryValueSI, c.Attributes).Scan(&id)
	if err != nil {
		return 0, err
	}
	if err := addComponentTags(ctx, tx, id, c.Tags); err != nil {
		return 0, err
	}
	return id, nil
}

func createComponent(ctx context.Context, tx pgx.Tx, c Component, force bool) (int64, error) {
	if err := c.prepare(); err != nil {
		return 0, err
	}
	if !force {
		if err := c.checkSimilar(ctx, tx, nil); err != nil {
			return 0, err
		}
	}
	return insertComponent(ctx, tx, c)
}

func (s *Service) CreateComponent(ctx context.Context, c Component, force bool) (int64, error) {
	var id int64
	err := s.inventoryTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = createComponent(ctx, tx, c, force)
		return err
	})
	return id, inventoryError(err)
}

func (s *Service) CreateAndPlace(ctx context.Context, slot Slot, c Component, quantity *int, force bool) error {
	err := s.inventoryTx(ctx, func(tx pgx.Tx) error {
		id, err := createComponent(ctx, tx, c, force)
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
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		return moveOrSwap(ctx, tx, from, to, true)
	}))
}

func moveOrSwap(ctx context.Context, tx pgx.Tx, from, to Slot, allowSwap bool) error {
	if from.ID == to.ID {
		return conflict("目标是同一格子，无需操作")
	}
	if from.Component == nil || from.Component.ID == 0 {
		return conflict("无法从空格子移动元器件")
	}
	var replacement int64
	if to.Component != nil {
		if !allowSwap {
			return &SlotConflicts{Conflicts: []SlotConflict{{Coord: to.Coordinate(), Reason: "目标格子已占用，互换须显式确认", Component: to.Component, Quantity: to.Quantity}}}
		}
		replacement = to.Component.ID
	}
	if err := setSlot(ctx, tx, from, replacement, to.Quantity); err != nil {
		return err
	}
	return setSlot(ctx, tx, to, from.Component.ID, from.Quantity)
}

type ComponentPatch struct {
	Model           *string           `json:"model"`
	Package         *string           `json:"package"`
	LCSCCode        *string           `json:"lcsc_code"`
	PrimaryValueRaw *string           `json:"primary_value_raw"`
	Tags            []string          `json:"tags"`
	Attributes      map[string]string `json:"attributes"`
	Notes           *string           `json:"notes"`
}

func (p ComponentPatch) Apply(c Component) Component {
	if p.Model != nil {
		c.Model = *p.Model
	}
	if p.Package != nil {
		c.Package = *p.Package
	}
	if p.LCSCCode != nil {
		c.LCSCCode = *p.LCSCCode
	}
	if p.PrimaryValueRaw != nil {
		c.PrimaryValueRaw = *p.PrimaryValueRaw
	}
	if p.Tags != nil {
		c.Tags = p.Tags
	}
	if p.Attributes != nil {
		c.Attributes = p.Attributes
	}
	if p.Notes != nil {
		c.Notes = *p.Notes
	}
	return c
}

func (s *Service) PatchComponent(ctx context.Context, id int64, p ComponentPatch) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		var c Component
		err := tx.QueryRow(ctx, `SELECT `+componentJSON+` FROM components c WHERE id=$1`, id).Scan(&c)
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("元器件不存在")
		}
		if err != nil {
			return err
		}
		return updateComponent(ctx, tx, p.Apply(c))
	}))
}

func (s *Service) UpdateComponent(ctx context.Context, c Component) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		return updateComponent(ctx, tx, c)
	}))
}

func updateComponent(ctx context.Context, tx pgx.Tx, c Component) error {
	if err := c.prepare(); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
       UPDATE components c SET package=$1, model=$2, lcsc_code=nullif($3,''), notes=$4,
         primary_value_raw=$5, primary_value_kind=nullif($6,''), primary_value_si=$7, attributes=$8, updated_at=now()
       WHERE id=$9 AND updated_at=$10 AND `+slotIDsSQL+`=$11`,
		c.Package, c.Model, c.LCSCCode, c.Notes, c.PrimaryValueRaw, c.PrimaryValueKind, c.PrimaryValueSI, c.Attributes, c.ID, c.UpdatedAt, c.SlotIDs)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return conflict("元器件或存放位置已更改，请刷新后重试")
	}
	if _, err := tx.Exec(ctx, "DELETE FROM component_tags WHERE component_id=$1", c.ID); err != nil {
		return err
	}
	return addComponentTags(ctx, tx, c.ID, c.Tags)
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
	var slots *SlotConflicts
	if err != nil && !errors.As(err, &validation) && !errors.As(err, &similar) && !errors.As(err, &slots) {
		return errors.New("保存失败，请检查网络后重试")
	}
	return err
}
