package drawer

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

type SlotFill struct {
	Coord       string
	ComponentID *int64
	Component   *Component
	Quantity    *int
	// A field that could not be parsed still participates in batch validation.
	FieldError string
}

type SimilarPolicy string

const (
	SimilarError  SimilarPolicy = "error"
	SimilarReuse  SimilarPolicy = "reuse"
	SimilarCreate SimilarPolicy = "create"
)

func (p SimilarPolicy) normalized() (SimilarPolicy, error) {
	switch p {
	case "":
		return SimilarError, nil
	case SimilarError, SimilarReuse, SimilarCreate:
		return p, nil
	default:
		return "", conflict("on_similar 仅支持 error、reuse 或 create")
	}
}

type FillBatch struct {
	Items     []SlotFill
	DryRun    bool
	Overwrite bool
	OnSimilar SimilarPolicy
}

type SlotConflict struct {
	Coord     string      `json:"coord"`
	Matches   []Component `json:"matches,omitempty"`
	Reason    string      `json:"reason"`
	Component *Component  `json:"component,omitempty"`
	Quantity  *int        `json:"quantity"`
}

type SlotConflicts struct {
	Conflicts []SlotConflict `json:"conflicts"`
}

func (*SlotConflicts) Error() string { return "格子校验未通过" }

func slotsByCoord(ctx context.Context, tx pgx.Tx, boxID int64) (map[string]Slot, error) {
	grid, err := readGrid(ctx, tx, boxID)
	if err != nil {
		return nil, err
	}
	if grid.ID == 0 {
		return nil, conflict("元件盒不存在")
	}
	slots := make(map[string]Slot, len(grid.Slots))
	for _, slot := range grid.Slots {
		slots[slot.Coordinate()] = slot
	}
	return slots, nil
}

type SlotAddress struct {
	BoxID int64  `json:"box_id"`
	Coord string `json:"coord"`
}

func (a SlotAddress) lookup(ctx context.Context, tx pgx.Tx) (Slot, error) {
	slots, err := slotsByCoord(ctx, tx, a.BoxID)
	if err != nil {
		return Slot{}, err
	}
	slot, ok := slots[strings.ToUpper(strings.TrimSpace(a.Coord))]
	if !ok {
		return Slot{}, conflict("坐标无效")
	}
	return slot, nil
}

func (s *Service) ClearAt(ctx context.Context, address SlotAddress) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		slot, err := address.lookup(ctx, tx)
		if err != nil {
			return err
		}
		return setSlot(ctx, tx, slot, 0, nil)
	}))
}

// Negative IDs are references into drafts until the complete plan passes
// validation. Only committed component IDs may be supplied by callers.
type fillPlan struct {
	drafts     []Component
	placements []plannedSlot
}

type plannedSlot struct {
	slot        Slot
	componentID int64
	quantity    *int
}

func (p *fillPlan) resolve(ctx context.Context, tx pgx.Tx, item SlotFill, onSimilar SimilarPolicy) (int64, error) {
	if (item.Component == nil) == (item.ComponentID == nil) {
		return 0, conflict("请指定一个已有元器件 ID 或新建元器件")
	}
	if item.ComponentID != nil {
		id := *item.ComponentID
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM components WHERE id=$1)", id).Scan(&exists); err != nil {
			return 0, err
		}
		if id < 1 || !exists {
			return 0, conflict("元器件不存在")
		}
		return id, nil
	}
	c := *item.Component
	if err := c.prepare(); err != nil {
		return 0, err
	}
	if onSimilar != SimilarCreate {
		if err := c.checkSimilar(ctx, tx, p.drafts); err != nil {
			var similar *SimilarComponents
			if onSimilar == SimilarReuse && errors.As(err, &similar) && len(similar.Matches) == 1 {
				return similar.Matches[0].ID, nil
			}
			return 0, err
		}
	}
	c.ID = -int64(len(p.drafts) + 1)
	p.drafts = append(p.drafts, c)
	return c.ID, nil
}

func (p *fillPlan) save(ctx context.Context, tx pgx.Tx) error {
	for i, draft := range p.drafts {
		id, err := insertComponent(ctx, tx, draft)
		if err != nil {
			return err
		}
		p.drafts[i].ID = id
	}
	for _, item := range p.placements {
		id := item.componentID
		if id < 0 {
			id = p.drafts[-id-1].ID
		}
		if err := setSlot(ctx, tx, item.slot, id, item.quantity); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) FillSlots(ctx context.Context, boxID int64, batch FillBatch) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		if len(batch.Items) == 0 {
			return conflict("请至少填写一个格子")
		}
		policy, err := batch.OnSimilar.normalized()
		if err != nil {
			return err
		}
		slots, err := slotsByCoord(ctx, tx, boxID)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		var plan fillPlan
		var issues SlotConflicts
		for _, item := range batch.Items {
			coord := strings.ToUpper(strings.TrimSpace(item.Coord))
			slot, ok := slots[coord]
			var err error
			var id int64
			switch {
			case item.FieldError != "":
				err = conflict(item.FieldError)
			case !ok:
				err = conflict("坐标无效")
			case seen[coord]:
				err = conflict("批次内坐标重复")
			case slot.Component != nil && !batch.Overwrite:
				err = conflict("格子已占用")
			default:
				if err = validateQuantity(item.Quantity); err == nil {
					id, err = plan.resolve(ctx, tx, item, policy)
				}
			}
			seen[coord] = true
			if err == nil {
				plan.placements = append(plan.placements, plannedSlot{slot, id, item.Quantity})
				continue
			}
			issue := SlotConflict{Coord: coord, Reason: err.Error(), Component: slot.Component, Quantity: slot.Quantity}
			var similar *SimilarComponents
			if errors.As(err, &similar) {
				issue.Matches = similar.Matches
				for i, c := range issue.Matches {
					if c.ID < 0 {
						issue.Matches[i].ID = 0
					}
				}
			} else if !IsConflict(err) {
				return err
			}
			issues.Conflicts = append(issues.Conflicts, issue)
		}
		if len(issues.Conflicts) > 0 {
			return &issues
		}
		if batch.DryRun {
			return nil
		}
		return plan.save(ctx, tx)
	}))
}

func (s *Service) MoveAt(ctx context.Context, from, to SlotAddress, allowSwap bool) error {
	return inventoryError(s.inventoryTx(ctx, func(tx pgx.Tx) error {
		source, err := from.lookup(ctx, tx)
		if err != nil {
			return err
		}
		target, err := to.lookup(ctx, tx)
		if err != nil {
			return err
		}
		return moveOrSwap(ctx, tx, source, target, allowSwap)
	}))
}
