package drawer_test

import (
	"strings"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func readSlot(t *testing.T, s *drawer.Service, at drawer.Slot) drawer.Slot {
	t.Helper()
	grid, err := s.Slots(t.Context(), at.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range grid {
		if slot.ID == at.ID {
			return slot
		}
	}
	t.Fatalf("格子 %s 不存在", at.Coordinate())
	return drawer.Slot{}
}

func occupiedPair(t *testing.T, s *drawer.Service) (drawer.Slot, drawer.Slot) {
	t.Helper()
	ctx := t.Context()
	first := testSlots(t, s, drawer.Box{Name: "电阻", Rows: 1, Cols: 1})[0]
	second := testSlots(t, s, drawer.Box{Name: "电容", Rows: 1, Cols: 1})[0]
	cat, err := s.CreateCategory(ctx, 0, "无源器件", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAndPlace(ctx, first, drawer.Component{CategoryID: cat, PrimaryValueRaw: "10k"}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAndPlace(ctx, second, drawer.Component{CategoryID: cat, PrimaryValueRaw: "100nF"}, new(7), false); err != nil {
		t.Fatal(err)
	}
	return readSlot(t, s, first), readSlot(t, s, second)
}

func TestConcurrentOppositeSwapsBetweenBoxesCommitOnceAndCanBeRetried(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	first, second := occupiedPair(t, a)
	done := make(chan error, 1)
	go func() { done <- a.MoveOrSwap(ctx, first, second) }()
	right := b.MoveOrSwap(ctx, second, first)
	left := <-done
	if (left == nil) == (right == nil) {
		t.Fatalf("两次互换应恰好一次成功，得到 %v，%v", left, right)
	}
	x, y := readSlot(t, a, first), readSlot(t, b, second)
	if x.Component == nil || x.Component.ID != second.Component.ID || x.Quantity == nil || *x.Quantity != 7 || y.Component == nil || y.Component.ID != first.Component.ID || y.Quantity != nil {
		t.Fatalf("跨盒互换应连同数量完整生效，得到 %+v，%+v", x, y)
	}
	if err := a.MoveOrSwap(ctx, x, y); err != nil {
		t.Fatal(err)
	}
	x, y = readSlot(t, b, first), readSlot(t, a, second)
	if x.Component == nil || x.Component.ID != first.Component.ID || x.Quantity != nil || y.Component == nil || y.Component.ID != second.Component.ID || y.Quantity == nil || *y.Quantity != 7 {
		t.Fatalf("重新确认后应可换回，得到 %+v，%+v", x, y)
	}
}

func TestMovingToEmptySlotChecksSourceAndPreservesZeroQuantity(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	slots := testSlots(t, a, drawer.Box{Name: "芯片", Rows: 1, Cols: 2})
	cat, err := a.CreateCategory(ctx, 0, "主控", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.CreateAndPlace(ctx, slots[0], drawer.Component{CategoryID: cat, Model: "STM32"}, new(0), false); err != nil {
		t.Fatal(err)
	}
	from := readSlot(t, b, slots[0])
	if err := b.MoveOrSwap(ctx, from, from); err == nil || !strings.Contains(err.Error(), "无需操作") {
		t.Fatalf("同一格子应提示无需操作，得到 %v", err)
	}
	if err := b.MoveOrSwap(ctx, slots[1], from); err == nil {
		t.Fatal("不能从空格子发起移动")
	}
	if err := b.MoveOrSwap(ctx, from, slots[1]); err != nil {
		t.Fatal(err)
	}
	empty, moved := readSlot(t, a, from), readSlot(t, a, slots[1])
	if empty.Component != nil || empty.Quantity != nil || moved.Component == nil || moved.Component.ID != from.Component.ID || moved.Quantity == nil || *moved.Quantity != 0 {
		t.Fatalf("移动后原格子或目标格子异常：%+v，%+v", empty, moved)
	}
}

func TestChangedDestinationCancelsTheEntireSwapUntilReconfirmed(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	from, to := occupiedPair(t, a)
	if err := b.Place(ctx, to, *to.Component, new(0)); err != nil {
		t.Fatal(err)
	}
	if err := a.MoveOrSwap(ctx, from, to); err == nil || !strings.Contains(err.Error(), "刷新") {
		t.Fatalf("目标格子数量已变，应要求重新确认，得到 %v", err)
	}
	to = readSlot(t, a, to)
	draft := *to.Component
	draft.PrimaryValueRaw = "220nF"
	if err := b.UpdateComponent(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if err := a.MoveOrSwap(ctx, from, to); err == nil || !strings.Contains(err.Error(), "刷新") {
		t.Fatalf("确认时的元器件规格已变，应要求重新确认，得到 %v", err)
	}
	x, y := readSlot(t, b, from), readSlot(t, b, to)
	if x.Component == nil || x.Component.ID != from.Component.ID || x.Quantity != nil || y.Component == nil || y.Component.ID != to.Component.ID || y.Quantity == nil || *y.Quantity != 0 || y.Component.PrimaryValueRaw != "220nF" {
		t.Fatalf("冲突后应保留原格子和目标格子的最新状态，得到 %+v，%+v", x, y)
	}
	if err := a.MoveOrSwap(ctx, x, y); err != nil {
		t.Fatal(err)
	}
}
