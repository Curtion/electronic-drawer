package drawer_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func TestConcurrentResizeAndBatchEitherKeepBothPlacementsOrNeither(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	boxID := testSlots(t, a, drawer.Box{Name: "芯片", Rows: 1, Cols: 2})[0].BoxID
	done := make(chan error, 1)
	go func() {
		done <- a.FillSlots(ctx, boxID, drawer.FillBatch{Items: []drawer.SlotFill{
			{Coord: "A1", Component: &drawer.Component{Model: "STM32"}},
			{Coord: "A2", Component: &drawer.Component{Model: "AMS1117"}, Quantity: new(0)},
		}})
	}()
	_, resize := b.SaveBox(ctx, drawer.Box{ID: boxID, Name: "芯片", Rows: 1, Cols: 1})
	fill := <-done
	if (fill == nil) == (resize == nil) {
		t.Fatalf("缩格与填格应仅有一次成功 %v，%v", resize, fill)
	}
	grid, err := b.Grid(ctx, boxID)
	if err != nil {
		t.Fatal(err)
	}
	all, err := a.Components(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fill == nil {
		if grid.Occupied != 2 || len(all) != 2 || grid.Slots[0].Component.Model != "STM32" || grid.Slots[1].Component.Model != "AMS1117" || grid.Slots[1].Quantity == nil || *grid.Slots[1].Quantity != 0 {
			t.Fatalf("填格后未保留全部元器件与数量 %+v，%v", grid, all)
		}
	} else if len(grid.Slots) != 1 || grid.Occupied != 0 || len(all) != 0 {
		t.Fatalf("缩格后产生部分写入 %+v，%v", grid, all)
	}
}

func TestBatchReportsEveryBadItemAndRollsBackComponentsTagsAndSlots(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	slots := testSlots(t, s, drawer.Box{Name: "库存", Rows: 1, Cols: 8})
	for i, model := range []string{"A", "B"} {
		if err := s.CreateAndPlace(ctx, slots[i], drawer.Component{Model: model}, new(i), false); err != nil {
			t.Fatal(err)
		}
	}
	fresh := &drawer.Component{Model: "测试", Tags: []string{"临时标签"}}
	err := s.FillSlots(ctx, slots[0].BoxID, drawer.FillBatch{Items: []drawer.SlotFill{
		{Coord: "A3", Component: fresh},
		{Coord: "A1", Component: fresh},
		{Coord: "A2", Component: fresh},
		{Coord: " A3 ", Component: fresh},
		{Coord: "Z1", Component: fresh},
		{Coord: "A4", Component: &drawer.Component{}},
		{Coord: "A5", ComponentID: new(int64(123456))},
		{Coord: "A6", Component: fresh, Quantity: new(-1)},
		{Coord: "A7", Component: fresh, ComponentID: new(int64(12))},
		{Coord: "A8", Component: &drawer.Component{Model: "空标签", Tags: []string{" "}}},
	}})
	var issues *drawer.SlotConflicts
	if !errors.As(err, &issues) || len(issues.Conflicts) != 9 {
		t.Fatalf("未报告全部失败项 %+v %v", issues, err)
	}
	for i, coord := range []string{"A1", "A2", "A3", "Z1", "A4", "A5", "A6", "A7", "A8"} {
		p := issues.Conflicts[i]
		if p.Coord != coord || p.Reason == "" {
			t.Fatalf("坐标与原因错误 %+v", p)
		}
		if i < 2 && (p.Component == nil || p.Component.Model != []string{"A", "B"}[i] || p.Quantity == nil || *p.Quantity != i) {
			t.Fatalf("未返回原有占用详情 %+v", p)
		}
	}
	assertInventory(t, s, slots[0].BoxID, 2)
}

func assertInventory(t *testing.T, s *drawer.Service, boxID int64, count int) {
	t.Helper()
	grid, err := s.Grid(t.Context(), boxID)
	if err != nil || grid.Occupied != count {
		t.Fatalf("格子已变更 %v %v", grid, err)
	}
	cs, err := s.Components(t.Context())
	if err != nil || len(cs) != count {
		t.Fatalf("目录已变更 %v %v", cs, err)
	}
	tags, err := s.Tags(t.Context())
	if err != nil || slices.ContainsFunc(tags, func(tag drawer.Tag) bool { return tag.Name == "临时标签" }) {
		t.Fatalf("标签已变更 %v %v", tags, err)
	}
}

func TestBatchDryRunChecksSimilarityWithinTheBatchWithoutPersistingRows(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	id := testSlots(t, s, drawer.Box{Name: "电容", Rows: 27, Cols: 1})[0].BoxID
	batch := drawer.FillBatch{DryRun: true, Items: []drawer.SlotFill{
		{Coord: "A1", Component: &drawer.Component{PrimaryValueRaw: "0.1uF", Tags: []string{"临时标签"}}},
		{Coord: "AA1", Component: &drawer.Component{PrimaryValueRaw: "100nF"}},
	}}
	var issues *drawer.SlotConflicts
	if err := s.FillSlots(ctx, id, batch); !errors.As(err, &issues) || len(issues.Conflicts) != 1 || issues.Conflicts[0].Coord != "AA1" || len(issues.Conflicts[0].Matches) != 1 {
		t.Fatalf("未报告批内相似元器件 %+v %v", issues, err)
	}
	batch.OnSimilar = "reuse"
	if err := s.FillSlots(ctx, id, batch); err != nil {
		t.Fatal(err)
	}
	assertInventory(t, s, id, 0)
	batch.DryRun = false
	if err := s.FillSlots(ctx, id, batch); err != nil {
		t.Fatal(err)
	}
	all, err := s.Components(ctx)
	if err != nil || len(all) != 1 || len(all[0].SlotIDs) != 2 || all[0].PrimaryValueRaw != "0.1uF" {
		t.Fatalf("未复用首条元器件 %+v %v", all, err)
	}
}
