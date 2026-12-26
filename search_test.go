package main

import (
	"testing"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
	"github.com/egoist/mygo/ui"
)

func searchScreen(t *testing.T) (screen, *drawer.Service, drawer.Slot) {
	t.Helper()
	dsn := testdb.New(t)
	ctx := t.Context()
	service, err := drawer.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	makeBox := func(name string, rows, cols int) []drawer.Slot {
		id, err := service.SaveBox(ctx, drawer.Box{Name: name, Rows: rows, Cols: cols})
		if err != nil {
			t.Fatal(err)
		}
		slots, err := service.Slots(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return slots
	}
	slots := makeBox("常用", 1, 4)
	spare := makeBox("备用", 27, 18)
	cats, err := service.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cap int64
	for _, cat := range cats {
		if cat.Name == "贴片陶瓷电容" {
			cap = cat.ID
		}
	}
	for i, part := range []struct{ value, pkg, voltage, dielectric string }{
		{"100nF", "0603", "50V", "X7R"},
		{"100nF", "0603", "25V", "X7R"},
		{"100nF", "0402", "50V", "X7R"},
		{"4.7uF", "0603", "50V", "X5R"},
	} {
		c := drawer.Component{CategoryID: cap, PrimaryValueRaw: part.value, Package: part.pkg,
			Attributes: map[string]string{"voltage": part.voltage, "dielectric": part.dielectric}}
		if i == 0 {
			c.LCSCCode = "C14663"
			c.Model = "CL10B104KB8NNNC"
			c.Notes = "去耦"
		}
		if err := service.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	bound, err := service.Slots(ctx, slots[0].BoxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Place(ctx, spare[len(spare)-1], *bound[0].Component, new(12)); err != nil {
		t.Fatal(err)
	}
	s := launch(t, t.TempDir())
	s.Resize(1000, 660)
	s.fill("PostgreSQL 连接串", dsn)
	s.click("测试连接")
	s.expect("连接成功")
	s.click("保存并连接")
	s.expect("检索与筛选", "常用 · A1")
	return s, service, bound[0]
}

func TestSearchFollowsRemoteLocationsOnFocusAndWhileActive(t *testing.T) {
	s, db, first := searchScreen(t)
	s.fill("全局搜索", "C14663")
	s.expect("找到 1 项", "常用 · A1")
	s.SetWindowActive(false)
	if err := db.ClearSlot(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	s.SetWindowActive(true)
	s.leave("常用 · A1")
	s.expect("备用 · AA18")
	if err := db.Place(t.Context(), drawer.Slot{ID: first.ID, BoxID: first.BoxID}, *first.Component, new(5)); err != nil {
		t.Fatal(err)
	}
	s.Advance(5 * time.Second)
	s.expect("常用 · A1", "×5", "找到 1 项")
	if !s.Focused("全局搜索") {
		t.Fatal("刷新丢失了搜索框焦点")
	}
}

func TestSearchCombinesCategoryFiltersAndEquivalentValueThenHighlightsDistantSlot(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.click("大类")
	s.click("电容")
	s.click("子类")
	s.click("贴片陶瓷电容")
	s.expect("耐压 50V", "介质 X7R", "封装 0603")
	s.click("封装 0603")
	s.expect("找到 3 项")
	s.click("耐压 50V")
	s.expect("找到 2 项")
	s.click("介质 X5R")
	s.expect("找到 1 项", "常用 · A4")
	s.fill("全局搜索", "0.1uF")
	s.expect("没有匹配的元器件")
	s.click("介质 X7R")
	s.expect("找到 1 项", "100nF", "0603", "CL10B104KB8NNNC", "C14663", "常用 · A1", "备用 · AA18", "×12")
	s.leave("常用 · A2")
	s.click("备用 · AA18")
	s.expect("已选格子 AA18")
	cell, ok := s.AccessByRole(ui.RoleButton, "格子 AA18")
	if !s.Checked("备用") || !s.Checked("格子 AA18") || !ok || cell.Offscreen || cell.Bounds != cell.UnclippedBounds {
		t.Fatalf("没有滚动并高亮备用元件盒中的 AA18，%+v / %+v", cell.Bounds, cell.UnclippedBounds)
	}
	s.click("格子 AA18")
	s.expect("更新数量", "C14663")
}

func TestSearchCanCorrectAnInvalidRangeAndResetAllFilters(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.click("大类")
	s.click("电容")
	s.click("主值排序")
	s.click("主值升序")
	s.expect("主值升序")
	s.fill("主值下限", "4u7")
	s.expect("找到 1 项", "常用 · A4")
	s.fill("主值上限", "100nF")
	s.expect("主值下限不能大于上限")
	s.fill("主值上限", "4.7uF")
	s.expect("找到 1 项", "常用 · A4")
	s.click("封装 0402")
	s.expect("没有匹配的元器件")
	s.fill("全局搜索", "0.1uF")
	s.click("清空筛选")
	s.expect("全部大类", "找到 4 项")
	if s.Checked("封装 0402") || s.HasText("主值上限") || s.HasText("0.1uF") {
		t.Fatal("清空筛选仍留有旧条件")
	}
}

func TestSearchIncludesHistoryOnRequestAndRejectsStaleLocations(t *testing.T) {
	s, service, first := searchScreen(t)
	slots, err := service.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ClearSlot(t.Context(), slots[3]); err != nil {
		t.Fatal(err)
	}
	s.fill("全局搜索", "4u7")
	s.expect("没有匹配的元器件")
	s.click("包含 0 格未入盒")
	s.expect("4.7uF", "0 格在盒")
	s.click("清空筛选")
	s.expect("找到 3 项")
	if s.HasText("4.7uF") {
		t.Fatal("清空筛选后应恢复仅看在盒")
	}
	if err := service.ClearSlot(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	s.click("常用 · A1")
	s.expect("存放位置已变更", "格子 A1")
	if s.Checked("格子 A1") {
		t.Fatal("已清空的位置不应继续高亮")
	}
}

func TestSearchEmptyInventoryOffersBoxEntry(t *testing.T) {
	s := workspace(t)
	s.expect("找到 0 项")
	s.click("前往元件盒")
	s.expect("还没有元件盒", "新建元件盒")
}
