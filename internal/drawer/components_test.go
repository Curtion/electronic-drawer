package drawer_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func openDrawer(t *testing.T, dsn string) *drawer.Service {
	t.Helper()
	s, err := drawer.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func testSlots(t *testing.T, s *drawer.Service, box drawer.Box) []drawer.Slot {
	t.Helper()
	id, err := s.SaveBox(t.Context(), box)
	if err != nil {
		t.Fatal(err)
	}
	slots, err := s.Slots(t.Context(), id)
	if err != nil || len(slots) != box.Rows*box.Cols {
		t.Fatalf("格子 %d，%v", len(slots), err)
	}
	return slots
}

func TestCreatingComponentInSlotPersistsSpecificationsAndZeroQuantity(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	s := openDrawer(t, dsn)
	empty := testSlots(t, s, drawer.Box{Name: "电源", Rows: 1, Cols: 2})
	category, err := s.CreateCategory(ctx, 0, "稳压器", "")
	if err != nil {
		t.Fatal(err)
	}
	c := drawer.Component{CategoryID: category, Model: " AMS1117-3.3 ", Package: " SOT-223 ", LCSCCode: " c12345 ", Notes: "备件"}
	if err := s.CreateAndPlace(ctx, empty[1], c, new(0), false); err != nil {
		t.Fatal(err)
	}
	other := openDrawer(t, dsn)
	boxes, err := other.Boxes(ctx)
	if err != nil || len(boxes) != 1 || boxes[0].Occupied != 1 {
		t.Fatalf("占用统计 %+v，%v", boxes, err)
	}
	slots, err := other.Slots(ctx, boxes[0].ID)
	if err != nil || len(slots) != 2 || slots[0].Component != nil || slots[1].Quantity == nil || *slots[1].Quantity != 0 {
		t.Fatalf("格子 %+v，%v", slots, err)
	}
	got := slots[1].Component
	if got == nil || got.ID == 0 || got.CategoryID != category || got.Package != "SOT-223" || got.Model != "AMS1117-3.3" || got.LCSCCode != "C12345" || got.Notes != "备件" {
		t.Fatalf("元器件 %+v", got)
	}
}
func TestPrimaryValuesPersistSIByCategoryOrExplicitUnitAndKeepUnusualText(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	cases := []struct {
		hint, raw, kind string
		si              float64
	}{
		{"", "4R7", "resistance", 4.7}, {"", "4.7Ω", "resistance", 4.7},
		{"", "4k7", "resistance", 4700}, {"", "4.7KΩ", "resistance", 4700},
		{"", "1M2", "resistance", 1.2e6}, {"", "1MΩ", "resistance", 1e6}, {"", "1mΩ", "resistance", 1e-3},
		{"", "100R", "resistance", 100}, {"", "10k", "resistance", 10000}, {"resistance", "10000", "resistance", 10000},
		{"", "10pF", "capacitance", 1e-11}, {"", "100nF", "capacitance", 1e-7}, {"", "0.1uF", "capacitance", 1e-7},
		{"capacitance", "4u7", "capacitance", 4.7e-6}, {"capacitance", "100n", "capacitance", 1e-7},
		{"", "2 mF", "capacitance", .002}, {"", "3μF", "capacitance", 3e-6}, {"", "4µF", "capacitance", 4e-6},
		{"inductance", "4u7", "inductance", 4.7e-6}, {"capacitance", "4u7H", "inductance", 4.7e-6},
		{"", "1nH", "inductance", 1e-9}, {"", "1μH", "inductance", 1e-6}, {"", "1uH", "inductance", 1e-6},
		{"", "2mH", "inductance", .002}, {"", "2H", "inductance", 2},
		{"", "8MHz", "frequency", 8e6}, {"", "32.768kHz", "frequency", 32768}, {"", "2GHz", "frequency", 2e9}, {"", "50hz", "frequency", 50},
		{"", "120mV", "voltage", .12}, {"", "3.3V", "voltage", 3.3}, {"", "100mA", "current", .1}, {"", "2A", "current", 2},
		{"", "0Ω", "resistance", 0}, {"", "双联可调", "", 0}, {"resistance", "10k±1%", "", 0},
		{"capacitance", "4.7u7", "", 0}, {"", "NaN", "", 0}, {"", "4u7", "", 0},
	}
	slots := testSlots(t, s, drawer.Box{Name: "测试", Rows: 1, Cols: len(cases)})
	categories := map[string]int64{}
	for i, tc := range cases {
		if categories[tc.hint] == 0 {
			id, err := s.CreateCategory(ctx, 0, "测试"+tc.hint, tc.hint)
			if err != nil {
				t.Fatal(err)
			}
			categories[tc.hint] = id
		}
		c := drawer.Component{CategoryID: categories[tc.hint], PrimaryValueRaw: tc.raw}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatalf("%q: %v", tc.raw, err)
		}
	}
	got, err := s.Slots(ctx, slots[0].BoxID)
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		c := got[i].Component
		if c == nil || c.PrimaryValueRaw != tc.raw || c.PrimaryValueKind != tc.kind || (c.PrimaryValueSI == nil) != (tc.kind == "") || c.PrimaryValueSI != nil && *c.PrimaryValueSI != tc.si {
			t.Errorf("量纲提示 %s，主值 %q 应为 %s %g，得到 %+v", tc.hint, tc.raw, tc.kind, tc.si, c)
		}
	}
}

func TestPlacementValidatesCategoryAndIdentityAndPreservesCategoryAttributes(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	slots := testSlots(t, s, drawer.Box{Name: "散件", Rows: 1, Cols: 1})
	categories, err := s.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cat int64
	for _, c := range categories {
		if c.Name == "贴片电阻" {
			cat = c.ID
		}
	}
	c := drawer.Component{CategoryID: cat, PrimaryValueRaw: "4k7", Attributes: map[string]string{"tolerance": " 1% ", "power": "1/4W"}}
	for _, tc := range []struct {
		draft   drawer.Component
		n       *int
		message string
	}{
		{drawer.Component{Model: "示例"}, nil, "请选择分类"},
		{drawer.Component{CategoryID: cat, Model: "  ", PrimaryValueRaw: "　"}, nil, "型号或主值"},
		{c, new(-1), "非负整数"},
	} {
		err := s.CreateAndPlace(ctx, slots[0], tc.draft, tc.n, false)
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatalf("应提示 %q，得到 %v", tc.message, err)
		}
	}
	if err := s.CreateAndPlace(ctx, slots[0], c, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCategory(ctx, cat); err == nil || !strings.Contains(err.Error(), "分类仍被元器件引用") {
		t.Fatalf("删除已使用分类：%v", err)
	}
	got, err := s.Slots(ctx, slots[0].BoxID)
	if err != nil || got[0].Component == nil || got[0].Component.Attributes["tolerance"] != "1%" || got[0].Component.Attributes["power"] != "1/4W" || got[0].Quantity != nil {
		t.Fatalf("录入后规格或数量错误：%+v，%v", got, err)
	}
}

func TestConcurrentCreationInSameSlotLeavesOneComponentAndRetryElsewhereWorks(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	slots := testSlots(t, a, drawer.Box{Name: "芯片盒", Rows: 1, Cols: 2})
	cat, err := a.CreateCategory(ctx, 0, "新芯片", "")
	if err != nil {
		t.Fatal(err)
	}
	first, second := drawer.Component{CategoryID: cat, Model: "STM32"}, drawer.Component{CategoryID: cat, Model: "CH32"}
	done := make(chan error, 1)
	go func() { done <- a.CreateAndPlace(ctx, slots[0], first, nil, false) }()
	e2 := b.CreateAndPlace(ctx, slots[0], second, new(2), false)
	e1 := <-done
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("应只有一人成功：%v，%v", e1, e2)
	}
	all, err := a.Components(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("库中应只有一条记录：%+v，%v", all, err)
	}
	retry := second
	if e1 != nil {
		retry = first
	}
	if err := b.CreateAndPlace(ctx, slots[1], retry, nil, false); err != nil {
		t.Fatal(err)
	}
	got, err := b.Slots(ctx, slots[0].BoxID)
	if err != nil || got[0].Component.ID != all[0].ID || got[1].Component.Model != retry.Model {
		t.Fatalf("重试后格子：%+v，%v", got, err)
	}
}

func TestSimilarComponentsWarnForLCSCOrMatchingPackageCategoryAndIdentity(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	slots := testSlots(t, s, drawer.Box{Name: "器件", Rows: 1, Cols: 4})
	cat, err := s.CreateCategory(ctx, 0, "陶瓷", "capacitance")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateCategory(ctx, 0, "薄膜", "capacitance")
	if err != nil {
		t.Fatal(err)
	}
	original := drawer.Component{CategoryID: cat, Model: "CL10B", Package: "0603", PrimaryValueRaw: "100nF", LCSCCode: "C14663"}
	if err := s.CreateAndPlace(ctx, slots[0], original, nil, false); err != nil {
		t.Fatal(err)
	}
	alias := drawer.Component{CategoryID: cat, Package: "0603", PrimaryValueRaw: "0.1uF"}
	for _, c := range []drawer.Component{
		alias,
		{CategoryID: cat, Package: "0603", Model: "CL10B"},
		{CategoryID: other, Package: "0805", Model: "X", LCSCCode: " c14663 "},
	} {
		err := s.CreateAndPlace(ctx, slots[1], c, nil, false)
		var warning *drawer.SimilarComponents
		if !errors.As(err, &warning) || len(warning.Matches) != 1 || warning.Matches[0].Model != original.Model {
			t.Fatalf("%+v 应提示相似元器件，得到 %v", c, err)
		}
	}
	if err := s.CreateAndPlace(ctx, slots[1], alias, nil, true); err != nil {
		t.Fatalf("坚持新建：%v", err)
	}
	alias.CategoryID = other
	if err := s.CreateAndPlace(ctx, slots[2], alias, nil, false); err != nil {
		t.Fatalf("不同分类：%v", err)
	}
	alias.Package = "0402"
	if err := s.CreateAndPlace(ctx, slots[3], alias, nil, false); err != nil {
		t.Fatalf("不同封装：%v", err)
	}
}

func TestSharedEditingRechecksAllLocationsAndClearingKeepsTheComponent(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	slots := testSlots(t, s, drawer.Box{Name: "电容器", Rows: 1, Cols: 3})
	cat, err := s.CreateCategory(ctx, 0, "陶瓷", "capacitance")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAndPlace(ctx, slots[0], drawer.Component{CategoryID: cat, PrimaryValueRaw: "100n"}, nil, false); err != nil {
		t.Fatal(err)
	}
	read := func() []drawer.Slot {
		t.Helper()
		rows, err := s.Slots(ctx, slots[0].BoxID)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if err := s.Place(ctx, slots[1], *read()[0].Component, new(12)); err != nil {
		t.Fatal(err)
	}
	shared := read()
	draft := *shared[0].Component
	if len(draft.SlotIDs) != 2 || shared[1].Component.ID != draft.ID {
		t.Fatal("应为同一元器件的两个格子")
	}
	draft.PrimaryValueRaw = "4u7"
	if err := s.Place(ctx, shared[2], *shared[1].Component, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSlot(ctx, shared[1]); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateComponent(ctx, draft); err == nil || !strings.Contains(err.Error(), "位置") {
		t.Fatalf("位置已变应要求再次确认：%v", err)
	}
	draft = *read()[0].Component
	draft.PrimaryValueRaw = "4u7"
	if err := s.UpdateComponent(ctx, draft); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after[0].Component.PrimaryValueRaw != "4u7" || *after[2].Component.PrimaryValueSI != 4.7e-6 || after[1].Quantity != nil || after[1].Component != nil {
		t.Fatal("共享编辑或清空失败")
	}
	if err := s.Place(ctx, after[0], *after[0].Component, new(0)); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSlot(ctx, after[0]); err == nil {
		t.Fatal("旧数量不应覆盖新数量")
	}
	after = read()
	for _, i := range []int{0, 2} {
		if err := s.ClearSlot(ctx, after[i]); err != nil {
			t.Fatal(err)
		}
	}
	components, err := s.Components(ctx)
	if err != nil || len(components) != 1 || len(components[0].SlotIDs) != 0 {
		t.Fatalf("清空后应保留零格记录，得到 %+v, %v", components, err)
	}
}

func TestShrinkingAndDeletingCheckActualOccupiedSlotsBeforeDiscardingPositions(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	box := drawer.Box{Name: "接插件", Rows: 2, Cols: 2}
	slots := testSlots(t, s, box)
	box.ID = slots[0].BoxID
	cat, err := s.CreateCategory(ctx, 0, "排线", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAndPlace(ctx, slots[1], drawer.Component{CategoryID: cat, Model: "FPC"}, nil, false); err != nil {
		t.Fatal(err)
	}
	old, err := s.Slots(ctx, box.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Place(ctx, slots[2], *old[1].Component, new(12)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveBox(ctx, drawer.Box{ID: box.ID, Name: "更改", Rows: 1, Cols: 1}); err == nil || !strings.Contains(err.Error(), "A2、B1") {
		t.Fatalf("缺少冲突坐标：%v", err)
	}
	current, err := s.Boxes(ctx)
	if err != nil || current[0].Name != box.Name || current[0].Occupied != 2 {
		t.Fatalf("应回滚缩格：%+v，%v", current, err)
	}
	if err := s.DeleteBox(ctx, box.ID); err == nil {
		t.Fatal("未确认不应允许删除已占元件盒")
	}
	if err := s.ConfirmDeleteBox(ctx, box, old); err == nil {
		t.Fatal("应先重新确认新位置")
	}
	now, err := s.Slots(ctx, box.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmDeleteBox(ctx, box, now); err != nil {
		t.Fatal(err)
	}
	all, err := s.Components(ctx)
	if err != nil || len(all) != 1 || len(all[0].SlotIDs) != 0 {
		t.Fatalf("删盒应保留元器件 %+v，%v", all, err)
	}
}

func TestConcurrentResizeAndEntryNeverLoseASuccessfullyPlacedComponent(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	slots := testSlots(t, a, drawer.Box{Name: "芯片", Rows: 1, Cols: 2})
	cat, err := a.CreateCategory(ctx, 0, "主控", "")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- a.CreateAndPlace(ctx, slots[1], drawer.Component{CategoryID: cat, Model: "STM32"}, nil, false)
	}()
	_, resize := b.SaveBox(ctx, drawer.Box{ID: slots[0].BoxID, Name: "芯片", Rows: 1, Cols: 1})
	entry := <-done
	if (entry == nil) == (resize == nil) {
		t.Fatalf("应只有一次操作成功：%v，%v", entry, resize)
	}
	got, err := b.Slots(ctx, slots[0].BoxID)
	if err != nil {
		t.Fatal(err)
	}
	all, err := a.Components(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if entry == nil {
		if len(got) != 2 || len(all) != 1 || got[1].Component == nil || got[1].Component.Model != "STM32" {
			t.Fatal("已放入的元器件丢失")
		}
	} else if len(got) != 1 || len(all) != 0 {
		t.Fatal("缩格后不应创建孤立记录")
	}
}

func TestDeletingAComponentRechecksAllLocationsAndQuantitiesAcrossDevices(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	first, second := occupiedPair(t, a)
	spare := testSlots(t, a, drawer.Box{Name: "备用", Rows: 1, Cols: 2})
	if err := a.Place(ctx, spare[0], *first.Component, new(12)); err != nil {
		t.Fatal(err)
	}
	lookup := func() drawer.SearchResult {
		t.Helper()
		results, err := a.Search(ctx, drawer.SearchQuery{Keywords: "10k"})
		if err != nil || len(results) != 1 || len(results[0].Locations) != 2 {
			t.Fatalf("应仍有两个位置，得到 %+v，%v", results, err)
		}
		return results[0]
	}
	reject := func(shown drawer.SearchResult) {
		t.Helper()
		if err := a.ConfirmDeleteComponent(ctx, shown); err == nil || !strings.Contains(err.Error(), "刷新") {
			t.Fatalf("应拒绝过期的删除请求并提示刷新，得到 %v", err)
		}
	}
	shown := lookup()
	if err := b.MoveOrSwap(ctx, readSlot(t, b, spare[0]), spare[1]); err != nil {
		t.Fatal(err)
	}
	reject(shown)
	shown = lookup()
	if err := b.Place(ctx, readSlot(t, b, spare[1]), *first.Component, new(0)); err != nil {
		t.Fatal(err)
	}
	reject(shown)
	shown = lookup()
	draft := shown.Component
	draft.Notes = "已补货"
	if err := b.UpdateComponent(ctx, draft); err != nil {
		t.Fatal(err)
	}
	reject(shown)
	if slot := readSlot(t, b, spare[1]); slot.Quantity == nil || *slot.Quantity != 0 {
		t.Fatal("中止删除后应保留新数量")
	}
	if err := a.ConfirmDeleteComponent(ctx, lookup()); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []drawer.Slot{first, spare[1]} {
		if slot := readSlot(t, b, loc); slot.Component != nil || slot.Quantity != nil {
			t.Fatalf("关联格子应完全清空，得到 %+v", slot)
		}
	}
	all, err := b.Components(ctx)
	if err != nil || len(all) != 1 || all[0].ID != second.Component.ID {
		t.Fatalf("应只保留未涉及的元器件，得到 %+v，%v", all, err)
	}
}
