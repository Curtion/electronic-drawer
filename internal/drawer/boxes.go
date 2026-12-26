package drawer

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Box struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Rows     int    `json:"rows"`
	Cols     int    `json:"cols"`
	Occupied int    `json:"occupied"`
}

type Slot struct {
	ID, BoxID int64
	Row, Col  int
	Quantity  *int
	Component *Component
}

// RowLabel formats a one-based row number as A, ..., Z, AA, ...
func RowLabel(row int) string {
	var label string
	for row > 0 {
		row--
		label = string(rune('A'+row%26)) + label
		row /= 26
	}
	return label
}

func (s Slot) Coordinate() string {
	return RowLabel(s.Row) + strconv.Itoa(s.Col)
}

func (s *Service) Boxes(ctx context.Context) ([]Box, error) {
	rows, err := s.pool.Query(ctx, `
        SELECT b.id, b.name, b.rows, b.cols, count(s.component_id) AS occupied
        FROM boxes b LEFT JOIN slots s ON s.box_id=b.id GROUP BY b.id ORDER BY b.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByNameLax[Box])
}

func (s *Service) Slots(ctx context.Context, boxID int64) ([]Slot, error) {
	grid, err := s.Grid(ctx, boxID)
	return grid.Slots, err
}

type BoxGrid struct {
	Box
	Slots []Slot
}

// Grid reads headers and cells in one PostgreSQL statement so a resize
// cannot change the number of columns between the two.
func (s *Service) Grid(ctx context.Context, boxID int64) (BoxGrid, error) {
	return readGrid(ctx, s.pool, boxID)
}

func readGrid(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, boxID int64) (BoxGrid, error) {
	var grid BoxGrid
	rows, err := db.Query(ctx, `
		SELECT b.name, b.rows, b.cols, s.id, s.box_id, row_index, col_index, quantity, `+componentJSON+`
		FROM slots s JOIN boxes b ON b.id=s.box_id LEFT JOIN components c ON s.component_id=c.id
		WHERE box_id=$1 ORDER BY row_index, col_index`, boxID)
	if err != nil {
		return grid, err
	}
	grid.Slots, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Slot, error) {
		var slot Slot
		err := row.Scan(&grid.Name, &grid.Rows, &grid.Cols, &slot.ID, &slot.BoxID, &slot.Row, &slot.Col, &slot.Quantity, &slot.Component)
		grid.ID = slot.BoxID
		if slot.Component != nil {
			grid.Occupied++
		}
		return slot, err
	})
	return grid, err
}

type OccupiedSlots []string

func (coords OccupiedSlots) Error() string {
	return "以下格子仍有元器件，请先移动或清空格子：" + strings.Join(coords, "、")
}

// SaveBox creates a box when ID is zero, or renames and resizes it in place.
func (s *Service) SaveBox(ctx context.Context, box Box) (int64, error) {
	return s.SaveBoxPatch(ctx, box.ID, BoxPatch{Name: &box.Name, Rows: &box.Rows, Cols: &box.Cols})
}

type BoxPatch struct {
	Name *string `json:"name"`
	Rows *int    `json:"rows"`
	Cols *int    `json:"cols"`
}

// SaveBoxPatch resolves omitted fields under the same inventory lock as the resize.
func (s *Service) SaveBoxPatch(ctx context.Context, id int64, patch BoxPatch) (int64, error) {
	box := Box{ID: id}
	err := s.inventoryTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			err := tx.QueryRow(ctx, `SELECT name,rows,cols FROM boxes WHERE id=$1 FOR UPDATE`, id).Scan(&box.Name, &box.Rows, &box.Cols)
			if err != nil {
				return err
			}
		}
		oldRows, oldCols := box.Rows, box.Cols
		if patch.Name != nil {
			box.Name = strings.TrimSpace(*patch.Name)
		}
		if patch.Rows != nil {
			box.Rows = *patch.Rows
		}
		if patch.Cols != nil {
			box.Cols = *patch.Cols
		}
		if box.Name == "" {
			return conflict("请输入元件盒名称")
		}
		if box.Rows < 1 || box.Cols < 1 || box.Rows > math.MaxInt32 || box.Cols > math.MaxInt32 {
			return conflict("行数和列数必须为正整数")
		}
		var err error
		if box.ID == 0 {
			err = tx.QueryRow(ctx, `
				INSERT INTO boxes (name, rows, cols) VALUES ($1, $2, $3)
				RETURNING id`, box.Name, box.Rows, box.Cols).Scan(&box.ID)
		} else {
			_, err = tx.Exec(ctx, `
				UPDATE boxes SET name=$2, rows=$3, cols=$4, updated_at=now()
				WHERE id=$1`, box.ID, box.Name, box.Rows, box.Cols)
		}
		if err != nil {
			return err
		}
		if box.Rows < oldRows || box.Cols < oldCols {
			rows, err := tx.Query(ctx, `
                SELECT row_index, col_index FROM slots
                WHERE box_id=$1 AND (row_index>$2 OR col_index>$3) AND component_id IS NOT NULL
                ORDER BY row_index, col_index`, box.ID, box.Rows, box.Cols)
			if err != nil {
				return err
			}
			coords, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
				var slot Slot
				err := row.Scan(&slot.Row, &slot.Col)
				return slot.Coordinate(), err
			})
			if err != nil {
				return err
			}
			if len(coords) > 0 {
				return OccupiedSlots(coords)
			}
			_, err = tx.Exec(ctx, `
				DELETE FROM slots
				WHERE box_id=$1 AND (row_index > $2 OR col_index > $3)`, box.ID, box.Rows, box.Cols)
			if err != nil {
				return err
			}
		}
		if box.Rows <= oldRows && box.Cols <= oldCols {
			return nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO slots (box_id, row_index, col_index)
			SELECT $1, r, c FROM generate_series(1, $2::int) r
			CROSS JOIN generate_series(1, $3::int) c
			WHERE r > $4 OR c > $5`, box.ID, box.Rows, box.Cols, oldRows, oldCols)
		return err
	})
	if err != nil {
		var pg *pgconn.PgError
		var occupied OccupiedSlots
		switch {
		case IsConflict(err), errors.As(err, &occupied):
			return 0, err
		case errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "boxes_name_key":
			return 0, conflict("元件盒名称已存在，请换一个名称")
		case errors.Is(err, pgx.ErrNoRows):
			return 0, conflict("元件盒已被删除，请刷新列表")
		default:
			return 0, errors.New("无法保存元件盒，请检查网络后重试")
		}
	}
	return box.ID, nil
}

func (s *Service) DeleteBox(ctx context.Context, id int64) error {
	return s.deleteBox(ctx, id, nil, nil)
}

// ConfirmDeleteBox checks the label, dimensions and occupied slots the user saw.
func (s *Service) ConfirmDeleteBox(ctx context.Context, shown Box, grid []Slot) error {
	return s.deleteBox(ctx, shown.ID, &shown, grid)
}

func (s *Service) deleteBox(ctx context.Context, id int64, shown *Box, grid []Slot) error {
	type binding struct {
		SlotID, ComponentID int64
		Quantity            int
	}
	var confirmed []binding
	for _, slot := range grid {
		if slot.Component == nil {
			continue
		}
		n := -1
		if slot.Quantity != nil {
			n = *slot.Quantity
		}
		confirmed = append(confirmed, binding{slot.ID, slot.Component.ID, n})
	}
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
            SELECT id, component_id, coalesce(quantity,-1) FROM slots
            WHERE box_id=$1 AND component_id IS NOT NULL ORDER BY row_index,col_index`, id)
		if err != nil {
			return err
		}
		actual, err := pgx.CollectRows(rows, pgx.RowToStructByPos[binding])
		if err != nil {
			return err
		}
		if !slices.Equal(actual, confirmed) {
			return conflict("请刷新并重新确认已占格子后再删除元件盒")
		}
		if shown != nil {
			tag, err := tx.Exec(ctx, `DELETE FROM boxes WHERE id=$1 AND name=$2 AND rows=$3 AND cols=$4`,
				id, shown.Name, shown.Rows, shown.Cols)
			if err == nil && tag.RowsAffected() == 0 {
				return conflict("元件盒已变更，请刷新并重新确认后再删除")
			}
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM boxes WHERE id=$1`, id)
		return err
	}))
}
