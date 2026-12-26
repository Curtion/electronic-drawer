package drawer_test

import (
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func TestNewBoxHasAllSlotsInRowOrderAfterReconnect(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	s, err := drawer.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.SaveBox(ctx, drawer.Box{Name: "　贴片电阻  ", Rows: 6, Cols: 8})
	s.Close()
	if err != nil {
		t.Fatal(err)
	}

	s, err = drawer.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	boxes, err := s.Boxes(ctx)
	if err != nil || len(boxes) != 1 || boxes[0] != (drawer.Box{ID: id, Name: "贴片电阻", Rows: 6, Cols: 8}) {
		t.Fatalf("元件盒 %v, %v", boxes, err)
	}
	slots, err := s.Slots(ctx, id)
	if err != nil || len(slots) != 48 {
		t.Fatalf("格子数 %d, %v", len(slots), err)
	}
	for i, want := range map[int]string{0: "A1", 7: "A8", 8: "B1", 47: "F8"} {
		slot := slots[i]
		if slot.ID == 0 || slot.BoxID != id || slot.Coordinate() != want {
			t.Fatalf("格子 %s 对应 %+v", want, slot)
		}
	}
}

func TestResizingBoxPreservesSlotsInTheOverlap(t *testing.T) {
	ctx := t.Context()
	s, err := drawer.Open(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	box := drawer.Box{Name: "电容", Rows: 2, Cols: 3}
	box.ID, err = s.SaveBox(ctx, box)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.Slots(ctx, box.ID)
	if err != nil || len(before) != 6 {
		t.Fatalf("格子数 %d, %v", len(before), err)
	}
	box.Name, box.Rows, box.Cols = "　电容器 ", 3, 2
	if id, err := s.SaveBox(ctx, box); err != nil || id != box.ID {
		t.Fatalf("修改元件盒得到 %d, %v", id, err)
	}
	after, err := s.Slots(ctx, box.ID)
	if err != nil || len(after) != 6 || after[0].ID != before[0].ID || after[3].ID != before[4].ID || after[5].Coordinate() != "C2" {
		t.Fatalf("调整行列前 %v, 调整后 %v, %v", before, after, err)
	}
}

func TestDeletingBoxRemovesItsSlotsAndReleasesTheName(t *testing.T) {
	ctx := t.Context()
	s, err := drawer.Open(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	box := drawer.Box{Name: "连接器", Rows: 2, Cols: 2}
	id, err := s.SaveBox(ctx, box)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBox(ctx, id); err != nil {
		t.Fatal(err)
	}
	if slots, err := s.Slots(ctx, id); err != nil || len(slots) != 0 {
		t.Fatalf("删盒后仍有格子 %v, %v", slots, err)
	}
	if _, err := s.SaveBox(ctx, box); err != nil {
		t.Fatalf("原名称不可用 %v", err)
	}
}
