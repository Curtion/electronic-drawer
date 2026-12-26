package main

import (
	"fmt"
	"strings"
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
	for i, part := range []struct{ value, pkg, voltage, dielectric string }{
		{"100nF", "0603", "50V", "X7R"},
		{"100nF", "0603", "25V", "X7R"},
		{"100nF", "0402", "50V", "X7R"},
		{"4.7uF", "0603", "50V", "X5R"},
	} {
		c := drawer.Component{Tags: []string{"电容", "贴片"}, PrimaryValueRaw: part.value, Package: part.pkg,
			Attributes: map[string]string{"耐压": part.voltage, "介质": part.dielectric}}
		if i == 2 {
			c.Tags = []string{"电容"}
			c.Attributes["颜色"] = "棕"
			c.Attributes["介质"] = "C0G"
		}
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

func TestExternalWritesPreserveTheRangeDraftWhenDimensionsBecomeMixed(t *testing.T) {
	s, db, _ := searchScreen(t)
	boxes, err := db.Boxes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.click("AI 接入")
	endpoint := fmt.Sprintf("%s/api/boxes/%d/slots/batch", s.apiAddress(), boxes[1].ID)
	s.click("检索与筛选")
	s.expect("主值区间 · 容值")
	s.fill("主值下限", "125nF")
	s.expect("找到 1 项")
	postInventory(t, endpoint, `{"items":[{"coord":"A1","component":{"primary_value_raw":"4k7"}}]}`)
	s.Advance(4 * time.Second)
	for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); {
		s.Frame()
		field, ok := s.AccessByRole(ui.RoleTextField, "主值下限")
		if !ok || !s.Focused("主值下限") || field.Value != "125nF" {
			t.Fatal("外部入库和定时刷新不应打断区间输入")
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.click("清空筛选")
	s.expect("4k7", "找到 5 项")
	s.leave("主值下限")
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

func TestSearchCombinesTagsFiltersAndEquivalentValueThenHighlightsDistantSlot(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.expect("标签", "耐压 50V", "介质 X7R", "封装 0603", "封装 0402")
	s.click("筛选标签")
	s.click("电容")
	s.click("贴片")
	s.Key(0, ui.KeyEscape)
	s.expect("找到 3 项")
	s.leave("封装 0402")
	s.click("封装 0603")
	s.click("耐压 50V")
	s.expect("找到 2 项")
	s.click("介质 X5R")
	s.expect("找到 1 项", "常用 · A4")
	s.fill("全局搜索", "0.1uF")
	s.expect("找到 0 项")
	s.click("介质 X7R")
	s.expect("找到 1 项", "电容 · 贴片", "100nF", "0603", "CL10B104KB8NNNC", "C14663", "常用 · A1", "备用 · AA18", "×12")
	s.leave("常用 · A2")
	s.click("备用 · AA18")
	s.expect("格子 AA18")
	if s.HasText("查看详情") {
		t.Fatal("跳转定位不应显示冗余的底部操作栏")
	}
	cell, ok := s.AccessByRole(ui.RoleButton, "格子 AA18")
	if !s.Checked("备用") || !s.Checked("格子 AA18") || !ok || cell.Offscreen || cell.Bounds != cell.UnclippedBounds {
		t.Fatalf("没有滚动并高亮备用元件盒中的 AA18，%+v / %+v", cell.Bounds, cell.UnclippedBounds)
	}
	s.click("格子 AA18")
	s.expect("更新数量", "C14663")
	s.Key(0, ui.KeyEscape)
	s.leave("更新数量")
	if s.Checked("格子 AA18") {
		t.Fatal("查看并关闭定位格子弹窗后不应保留高亮")
	}
}

func TestSearchRetainsCheckedValuesWhenTagSelectionChangesAvailableFilters(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.Resize(1120, 880)
	s.expect("封装 0402", "颜色 棕", "介质 C0G")
	s.click("封装 0402")
	s.click("颜色 棕")
	s.expect("找到 1 项", "常用 · A3")
	s.click("筛选标签")
	s.click("贴片")
	s.Key(0, ui.KeyEscape)
	s.expect("找到 0 项")
	s.leave("介质 C0G")
	if !s.Checked("封装 0402") || !s.Checked("颜色 棕") {
		t.Fatal("切换标签后应保留已勾选的封装、参数名和取值")
	}
	s.click("颜色 棕")
	s.click("封装 0402")
	s.expect("找到 3 项")
	s.leave("颜色 棕")
	s.leave("封装 0402")
}

func TestSearchCanCorrectAnInvalidRangeAndResetAllFilters(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.expect("自动", "主值区间 · 容值", "封装 0402")
	s.click("筛选标签")
	s.click("电容")
	s.Key(0, ui.KeyEscape)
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
	s.expect("找到 0 项")
	s.fill("全局搜索", "0.1uF")
	s.click("清空筛选")
	s.expect("全部", "自动", "默认排序", "找到 4 项")
	if s.Checked("封装 0402") || s.HasText("4u7") || s.HasText("0.1uF") {
		t.Fatal("清空筛选仍留有旧条件")
	}
}

func TestSearchManualRangeAndSortThenAutoUnlocksOnlyComparableMatches(t *testing.T) {
	s, db, first := searchScreen(t)
	slots, err := db.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	bead := *slots[1].Component
	bead.Tags = []string{"磁珠", "滤波"}
	bead.PrimaryValueRaw = "600Ω"
	if err := db.UpdateComponent(t.Context(), bead); err != nil {
		t.Fatal(err)
	}
	s.click("刷新")
	s.expect("600Ω")
	if s.HasText("主值排序") || s.HasText("主值下限") {
		t.Fatal("自动模式不应比较电容和磁珠的主值")
	}
	s.click("主值量纲")
	s.click("容值")
	s.expect("主值区间 · 容值")
	s.fill("主值下限", "0.1uF")
	s.expect("找到 3 项")
	s.click("主值排序")
	s.click("主值升序")
	firstResult := func(label string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			for _, text := range s.Texts() {
				if strings.HasPrefix(text, "常用 · ") {
					if text == label {
						return
					}
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("首个结果应为 %s，界面为 %q", label, s.Texts())
			}
			s.Frame()
		}
	}
	firstResult("常用 · A3")
	s.click("主值排序")
	s.click("主值降序")
	firstResult("常用 · A4")
	s.click("主值量纲")
	s.click("自动")
	s.expect("找到 4 项")
	s.leave("主值排序")
	s.fill("全局搜索", "磁珠")
	s.expect("主值区间 · 阻值", "找到 1 项")
	s.fill("主值上限", "599Ω")
	s.expect("找到 0 项")
	s.fill("全局搜索", "电容")
	s.expect("主值区间 · 容值", "找到 3 项")
	s.leave("599Ω")
	s.fill("主值下限", "4u7")
	s.expect("找到 1 项")
	s.fill("全局搜索", "")
	s.expect("找到 4 项")
	s.leave("主值上限")
	s.leave("主值排序")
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
	s.expect("找到 0 项")
	s.click("包含未入盒")
	s.expect("4.7uF", "未入盒")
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
	s.expectEmptyBoxes()
}

func TestSearchDetailsShowsSpecsLocationsAndNavigatesToSlot(t *testing.T) {
	s, service, first := searchScreen(t)
	s.fill("全局搜索", "C14663")
	s.expect("找到 1 项", "CL10B104KB8NNNC", "详情", "编辑")

	for _, check := range []struct {
		role  ui.AccessRole
		label string
	}{
		{ui.RoleButton, "详情"},
		{ui.RoleButton, "编辑"},
		{ui.RoleLink, "C14663"},
	} {
		info, ok := s.AccessByRole(check.role, check.label)
		if !ok || !fullyVisible(info) {
			t.Fatalf("窄屏下卡片上的 %q 应完整可见：ok=%v bounds=%+v unclipped=%+v", check.label, ok, info.Bounds, info.UnclippedBounds)
		}
	}

	s.click("详情")
	s.expect("元器件详情", "100nF", "CL10B104KB8NNNC", "0603", "电容", "贴片", "耐压", "50V", "介质", "X7R", "去耦", "常用 · A1", "备用 · AA18", "×12")

	// Entering edit mode from details returns to details on cancel.
	s.click("编辑规格")
	s.expect("保存规格", "共用于 2 个格子，保存将同步更新")
	s.click("取消")
	s.leave("保存规格")
	s.expect("元器件详情", "备用 · AA18")

	// Clicking a location chip inside details jumps directly to that slot.
	s.click("备用 · AA18")
	s.expect("格子 AA18")
	cell, ok := s.AccessByRole(ui.RoleButton, "格子 AA18")
	if !s.Checked("备用") || !s.Checked("格子 AA18") || !ok || !fullyVisible(cell) {
		t.Fatalf("从元器件详情跳转没有完整显示并高亮备用元件盒的 AA18：%+v / %+v", cell.Bounds, cell.UnclippedBounds)
	}

	// Unplaced components also show details with the unplaced status and close cleanly.
	slots, err := service.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ClearSlot(t.Context(), slots[3]); err != nil {
		t.Fatal(err)
	}
	s.click("检索与筛选")
	s.click("包含未入盒")
	s.fill("全局搜索", "4u7")
	s.expect("找到 1 项", "4.7uF", "未入盒")
	s.click("详情")
	s.expect("元器件详情", "4.7uF", "介质", "X5R", "未入盒")
	s.click("关闭")
	s.leave("元器件详情")
}

func TestSearchEditsSpecsRefreshesFiltersAndHandlesConcurrentUpdates(t *testing.T) {
	s, db, first := searchScreen(t)
	s.Resize(1280, 800)
	s.fill("全局搜索", "C14663")
	s.expect("找到 1 项", "CL10B104KB8NNNC")

	// Opening edit directly from a card closes on cancel instead of showing details.
	s.click("编辑")
	s.expect("保存规格", "共用于 2 个格子，保存将同步更新")
	s.click("取消")
	s.leave("保存规格")
	if s.HasText("元器件详情") {
		t.Fatal("直接点击编辑后取消不应回退到元器件详情")
	}

	// Validation error stays open, and saving updates results, filter options, and slots.
	s.click("编辑")
	s.expect("保存规格")
	s.fill("主值", "")
	s.fill("型号 / 名称", "")
	s.click("保存规格")
	s.expect("请填写型号 / 名称或主值")

	s.fill("主值", "100nF")
	s.fill("型号 / 名称", "CC0603KRX7R9BB104")
	s.fill("封装", "0805")
	s.tag("旁路")
	s.attribute(3, "精度", "±5%")
	s.fill("备注", "电源去耦")
	s.click("保存规格")
	s.leave("保存规格")

	s.expect("CC0603KRX7R9BB104", "0805", "旁路", "精度 ±5%", "电源去耦", "封装 0805")
	if _, ok := s.AccessByRole(ui.RoleButton, "封装 0805"); !ok {
		t.Fatal("保存新封装后左侧筛选项未刷新出 0805")
	}
	if _, ok := s.AccessByRole(ui.RoleButton, "精度 ±5%"); !ok {
		t.Fatal("保存新扩展参数后左侧筛选项未刷新出 精度 ±5%")
	}
	s.click("筛选标签")
	s.expect("旁路")
	s.Key(0, ui.KeyEscape)

	// Open edit dialog, keep draft across background refresh, reject stale save, then catch up on close.
	s.click("编辑")
	s.expect("保存规格")
	s.fill("型号 / 名称", "未保存的搜索页草稿")
	slots, err := db.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	remote := *slots[0].Component
	remote.Model = "REMOTE-CAP-0805"
	if err := db.UpdateComponent(t.Context(), remote); err != nil {
		t.Fatal(err)
	}
	s.SetWindowActive(false)
	s.SetWindowActive(true)
	s.Advance(5 * time.Second)
	if !s.Focused("型号 / 名称") || !s.HasText("未保存的搜索页草稿") {
		t.Fatal("背景刷新丢失了检索页编辑规格弹窗中的草稿或焦点")
	}
	s.click("保存规格")
	s.expect("元器件或存放位置已更改，请刷新后重试")
	s.click("取消")
	s.leave("保存规格")
	s.expect("REMOTE-CAP-0805")
}
