package main

import (
	"math"
	"testing"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/egoist/mygo/ui"
)

func fullyVisible(cell ui.AccessInfo) bool {
	return !cell.Offscreen &&
		math.Abs(float64(cell.Bounds.X-cell.UnclippedBounds.X)) < 1 &&
		math.Abs(float64(cell.Bounds.Y-cell.UnclippedBounds.Y)) < 1 &&
		math.Abs(float64(cell.Bounds.W-cell.UnclippedBounds.W)) < 1 &&
		math.Abs(float64(cell.Bounds.H-cell.UnclippedBounds.H)) < 1
}

func TestDeleteConfirmationExpiresWhenAnotherDeviceRenamesOrResizesTheBox(t *testing.T) {
	s, db, slot := searchScreen(t)
	s.click("元件盒")
	s.expect("格子 A1")
	s.rightClick("常用")
	s.click("删除元件盒")
	s.expect("「常用」中有 4 个已占格子")
	if _, err := db.SaveBox(t.Context(), drawer.Box{ID: slot.BoxID, Name: "已改名", Rows: 2, Cols: 4}); err != nil {
		t.Fatal(err)
	}
	s.click("确认删除")
	s.leave("确认删除")
	s.expect("重新确认")
	s.click("刷新")
	s.expect("已改名", "4 / 8")
}

func TestBoxRefreshKeepsAnUnsubmittedDraftAndCatchesUpAfterClosing(t *testing.T) {
	s, db, first := searchScreen(t)
	s.click("元件盒")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.click("编辑规格")
	s.fill("型号 / 名称", "未保存的草稿")
	s.SetWindowActive(false)
	if _, err := db.SaveBox(t.Context(), drawer.Box{ID: first.BoxID, Name: "常用", Rows: 1, Cols: 5}); err != nil {
		t.Fatal(err)
	}
	s.SetWindowActive(true)
	s.Advance(5 * time.Second)
	if !s.Focused("型号 / 名称") || !s.HasText("未保存的草稿") {
		t.Fatal("刷新丢失了型号草稿或焦点")
	}
	s.click("取消")
	s.click("关闭")
	s.expect("格子 A5", "4 / 5")
	if s.Checked("格子 A1") {
		t.Fatal("关闭弹窗后不应保留格子选中状态")
	}
}

func (s screen) expectEmptyBoxes() {
	s.t.Helper()
	s.expect("新建元件盒")
	s.leave("刷新")
}

func (s screen) newBox(name, rows, cols string) {
	s.t.Helper()
	s.click("新建元件盒")
	s.fill("名称", name)
	s.fill("行数", rows)
	s.fill("列数", cols)
	s.click("保存元件盒")
}

func TestCreatingBoxShowsItsLabelDimensionsAndUsage(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("  电阻 01  ", "6", "8")
	s.expect("电阻 01", "6×8", "0 / 48")
	if !s.HasExactText("电阻 01") || s.HasText("  电阻 01  ") {
		t.Fatal("元件盒贴标未去除首尾空白")
	}
	s.click("检索与筛选")
	s.click("元件盒")
	s.expect("电阻 01", "0 / 48")
}

func TestBoxFormRejectsBlankDuplicateAndInvalidDimensionsWithoutClosing(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("　 ", "6", "8")
	s.expect("请输入元件盒名称")
	s.fill("名称", "电容")
	s.fill("行数", "0")
	s.click("保存元件盒")
	s.expect("行数和列数必须为正整数")
	s.fill("行数", "6")
	s.fill("列数", "1.5")
	s.click("保存元件盒")
	s.expect("行数和列数必须为正整数")
	s.fill("列数", "8")
	s.click("保存元件盒")
	s.expect("0 / 48")
	s.newBox(" 电容  ", "2", "3")
	s.expect("元件盒名称已存在")
	s.fill("名称", "电感")
	s.click("保存元件盒")
	s.expect("电感", "电容", "0 / 6", "0 / 48")
}

func TestLongModelKeepsFirstColumnClearOfRowHeader(t *testing.T) {
	v := &boxView{current: drawer.Box{Rows: 1, Cols: 2}, slots: []drawer.Slot{
		{Row: 1, Col: 1},
		{Row: 1, Col: 2, Component: &drawer.Component{Model: "SN74LVC8T245PWR"}},
	}}
	tt := ui.NewTester(func() {
		p := boxPage{
			job:        newTask(),
			located:    ui.NewSignal(&v.slots[1]),
			inspecting: ui.NewSignal(slotEntry{}),
			moving:     ui.NewSignal[*drawer.Slot](nil),
			clearing:   ui.NewSignal[*drawer.Slot](nil),
		}
		p.slotGrid(v, "", func(*drawer.Slot) {})
	}, 200, 100)
	defer tt.Close()
	tt.Frame()
	grid, ok := tt.Find("元件盒网格")
	first, found := tt.Find("格子 A1")
	if !ok || !found || first.X-grid.X < 32+6 {
		t.Fatalf("定位 A2 后，A1 应保留行标和间距：grid=%+v A1=%+v", grid, first)
	}
}

func TestBoxGridHeadersAndClosingSlotDialogsLeaveNoSelection(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("电阻", "6", "8")
	s.expect("0 / 48")
	for _, header := range []string{"A", "B", "C", "D", "E", "F", "1", "2", "3", "4", "5", "6", "7", "8"} {
		if !s.HasExactText(header) {
			t.Fatalf("缺少表头 %s", header)
		}
	}
	s.click("格子 A1")
	s.expect("保存到格子")
	s.Key(0, ui.KeyEscape)
	s.leave("保存到格子")
	if s.Checked("格子 A1") || s.HasText("录入元器件") || s.HasText("查看详情") {
		t.Fatal("关闭空格子弹窗后不应保留选中状态或底部操作栏")
	}
	s.click("格子 A1")
	s.fill("主值", "10k")
	s.click("保存到格子")
	s.expect("1 / 48", "10k")
	if s.Checked("格子 A1") || s.HasText("查看详情") {
		t.Fatal("保存后不应保留格子选中状态")
	}
	s.click("格子 A1")
	s.expect("格子详情")
	s.Key(0, ui.KeyEscape)
	s.leave("格子详情")
	if s.Checked("格子 A1") {
		t.Fatal("关闭详情弹窗后不应保留格子选中状态")
	}
	s.rightClick("格子 A1")
	s.click("移动 / 互换")
	s.expect("目标元件盒")
	s.click("取消")
	s.leave("目标元件盒")
	if s.Checked("格子 A1") {
		t.Fatal("取消移动后不应保留格子选中状态")
	}
	s.rightClick("格子 A1")
	s.click("清空格子")
	s.expect("确认清空")
	s.click("取消")
	s.leave("确认清空")
	if s.Checked("格子 A1") {
		t.Fatal("取消清空后不应保留格子选中状态")
	}
	s.rightClick("格子 A1")
	s.click("清空格子")
	s.click("确认清空")
	s.expect("0 / 48")
	if s.Checked("格子 A1") {
		t.Fatal("清空格子后不应保留选中状态")
	}
	s.click("格子 F8")
	s.expect("保存到格子")
	s.Key(0, ui.KeyEscape)
	s.leave("保存到格子")
	if s.Checked("格子 A1") || s.Checked("格子 F8") {
		t.Fatal("关闭弹窗后不应高亮任何格子")
	}
}

func TestEditingBoxCanGrowPastZAndTrimBackToOneSlot(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("电感", "1", "1")
	s.expect("0 / 1")
	s.newBox("电阻", "2", "3")
	s.expect("0 / 6")
	s.rightClick("电阻")
	s.click("编辑元件盒")
	s.fill("名称", "  电感  ")
	s.fill("行数", "27")
	s.fill("列数", "12")
	s.click("保存元件盒")
	s.expect("元件盒名称已存在")
	s.fill("名称", "  贴片电阻  ")
	s.click("保存元件盒")
	s.expect("贴片电阻", "27×12", "0 / 324", "格子 AA12")
	if !s.HasExactText("Z") || !s.HasExactText("AA") || !s.HasExactText("贴片电阻") {
		t.Fatal("缺少 Z、AA 表头或名称首尾仍有空白")
	}
	grid, ok := s.Find("元件盒网格")
	if !ok {
		t.Fatal("元件盒网格未显示")
	}
	s.Scroll(grid.Center(), 5000, 5000)
	s.click("格子 AA12")
	s.expect("保存到格子")
	s.Key(0, ui.KeyEscape)
	s.leave("保存到格子")
	cell, ok := s.AccessByRole(ui.RoleButton, "格子 AA12")
	if !ok || !fullyVisible(cell) || s.Checked("格子 AA12") {
		t.Fatalf("关闭弹窗后 AA12 应可见且无选中态：%+v / %+v", cell.Bounds, cell.UnclippedBounds)
	}
	s.rightClick("贴片电阻")
	s.click("编辑元件盒")
	s.fill("行数", "28")
	s.fill("列数", "13")
	s.click("保存元件盒")
	s.expect("28×13", "0 / 364", "格子 AB13")
	if s.Checked("格子 AA12") {
		t.Fatal("扩容后不应残留旧的格子选中状态")
	}
	s.rightClick("贴片电阻")
	s.click("编辑元件盒")
	s.fill("行数", "1")
	s.fill("列数", "1")
	s.click("保存元件盒")
	s.expect("1×1")
	if s.HasText("格子 AA12") || s.HasText("格子 A2") || !s.HasText("格子 A1") {
		t.Fatal("缩小元件盒后格子或选中状态错误")
	}
}

func TestDeletingOnlyTheSelectedBoxRefreshesTheListAndGrid(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("电阻", "3", "2")
	s.expect("0 / 6")
	s.newBox("电感", "1", "4")
	s.expect("0 / 4")
	s.click("电阻")
	s.expect("格子 C2")
	s.rightClick("电阻")
	s.click("删除元件盒")
	s.click("取消")
	s.expect("格子 C2")
	s.rightClick("电阻")
	s.click("删除元件盒")
	s.click("确认删除")
	s.leave("电阻")
	s.expect("电感", "格子 A4")
	if s.HasText("格子 C2") {
		t.Fatal("删除元件盒后仍展示旧网格")
	}
	s.rightClick("电感")
	s.click("删除元件盒")
	s.click("确认删除")
	s.leave("电感")
	s.expectEmptyBoxes()
}

func TestBoxActionsUseContextMenuAndSlotDialogPreservesFullGridWidth(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.click("元件盒")
	s.expect("格子 A1", "常用", "备用")
	if s.HasText("编辑元件盒") || s.HasText("删除元件盒") {
		t.Fatal("未右键元件盒时不应持久显示编辑或删除元件盒按钮")
	}
	if s.HasText("点击空格子录入元器件") {
		t.Fatal("空闲态不应展示多余的引导文案")
	}
	gridBefore, ok := s.Find("元件盒网格")
	if !ok || gridBefore.W < 700 {
		t.Fatalf("元件盒网格应占满右侧空间，实际宽度为 %+v", gridBefore)
	}
	// Clicking a slot opens a modal dialog without squeezing the grid underneath.
	s.click("格子 A1")
	s.expect("格子详情", "更换元器件", "编辑规格")
	gridDuring, ok := s.Find("元件盒网格")
	if !ok || gridDuring.W != gridBefore.W || gridDuring.X != gridBefore.X {
		t.Fatalf("打开格子弹窗不应挤压或移动网格：before=%+v during=%+v", gridBefore, gridDuring)
	}
	s.Key(0, ui.KeyEscape)
	s.leave("格子详情")

	// Right-clicking an occupied slot opens quick actions directly.
	s.rightClick("格子 A1")
	s.click("编辑规格")
	s.expect("保存规格")
	s.click("取消")
	s.leave("保存规格")

	// Right-clicking an inactive box deletes that box without disturbing the active one.
	s.rightClick("备用")
	s.click("删除元件盒")
	s.expect("「备用」中有 1 个已占格子")
	s.click("确认删除")
	s.leave("备用")
	s.expect("常用", "格子 A1")
}
