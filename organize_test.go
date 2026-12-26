package main

import (
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/egoist/mygo/ui"
)

func TestMoveGridUsesTheLatestColumnsWhenAnotherDeviceExpandsTheBox(t *testing.T) {
	s, db, _ := searchScreen(t)
	ctx := t.Context()
	dest := drawer.Box{Name: "空盒", Rows: 2, Cols: 2}
	id, err := db.SaveBox(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	s.click("元件盒")
	s.expect("格子 A1", "空盒")
	s.click("格子 A1")
	s.click("移动 / 互换")
	dest.ID, dest.Cols = id, 3
	if _, err := db.SaveBox(ctx, dest); err != nil {
		t.Fatal(err)
	}
	s.click("目标元件盒")
	s.click("空盒")
	s.expect("目标格子 A3", "目标格子 B3")
	a, okA := s.Find("目标格子 A3")
	b, okB := s.Find("目标格子 B3")
	if !okA || !okB || a.Center().X != b.Center().X {
		t.Fatal("A3 和 B3 应排在同一列")
	}
}

func TestContinuousEntrySkipsOccupiedSlotsAndKeepsOnlySeriesFields(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A8")
	s.tag("电阻")
	s.fill("主值", "1k")
	s.click("保存到格子")
	s.expect("1 / 48")

	s.click("格子 A7")
	s.tag("电阻")
	s.tag("贴片")
	s.fill("主值", "4k7")
	s.fill("封装", "0603")
	s.attribute(1, "精度", "1%")
	s.attribute(2, "功率", "1/4W")
	s.fill("型号 / 名称", "R4700")
	s.fill("立创编号", "C123")
	s.fill("备注", "上拉")
	s.fill("数量", "30")
	s.click("连续录下一格")
	s.click("保存到格子")
	s.expect("2 / 48", "×30")
	if !s.HasExactText("电阻") || !s.HasExactText("贴片") {
		t.Fatal("应沿用两个标签")
	}
	if !s.Checked("格子 B1") || !s.Focused("主值") || !s.Checked("连续录下一格") {
		t.Fatal("应跳到 B1 并聚焦主值，继续录入")
	}
	for label, want := range map[string]string{"封装": "0603", "参数名 1": "功率", "参数值 1": "1/4W", "参数名 2": "精度", "参数值 2": "1%"} {
		field, ok := s.AccessByRole(ui.RoleComboBox, label)
		if !ok || field.Value != want {
			t.Fatalf("%s 应为 %q，得到 %q", label, want, field.Value)
		}
	}
	for _, label := range []string{"主值", "型号 / 名称", "立创编号", "备注", "数量"} {
		field, ok := s.AccessByRole(ui.RoleTextField, label)
		if !ok || field.Value != "" {
			t.Fatalf("%s 应留空，得到 %q", label, field.Value)
		}
	}
	s.Type("10k")
	s.Key(0, ui.KeyEnter)
	s.expect("3 / 48", "10k")
	if !s.Checked("格子 B2") {
		t.Fatal("应跳到 B2")
	}
	s.Key(0, ui.KeyEscape)
	s.leave("连续录下一格")
	if s.Checked("格子 B2") {
		t.Fatal("关闭连续录入弹窗后不应保留选中状态")
	}
	s.click("格子 B1")
	s.expect("10k", "0603", "1%", "1/4W", "电阻", "贴片")
}

func TestContinuousEntryWrapsValidatesAndStopsWhenTheBoxIsFull(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("备用", "1", "2")
	s.expect("0 / 2")
	s.newBox("电容", "1", "3")
	s.expect("0 / 3")
	s.click("格子 A3")
	s.tag("电容")
	s.fill("主值", "100nF")
	s.fill("封装", "0603")
	s.attribute(1, "介质", "X7R")
	s.click("连续录下一格")
	s.click("保存到格子")
	s.expect("1 / 3")
	if !s.Checked("格子 A1") {
		t.Fatal("应回绕到 A1")
	}
	s.Key(0, ui.KeyEnter)
	s.expect("请填写型号 / 名称或主值")
	if !s.Checked("格子 A1") {
		t.Fatal("校验失败时应停留在 A1")
	}
	s.Type("0.1uF")
	s.Key(0, ui.KeyEnter)
	s.expect("已有相似元器件", "100nF  ·  0603")
	s.click("选用")
	s.expect("2 / 3", "X7R")
	if !s.Checked("格子 A2") {
		t.Fatal("应跳到 A2")
	}
	s.Type("0.1μF")
	s.Key(0, ui.KeyEnter)
	s.expect("已有相似元器件", "2 格在盒")
	s.click("仍然新建")
	s.expect("本盒已录满", "3 / 3", "0 / 2", "0.1μF", "0603")
	if s.HasText("连续录下一格") || s.Checked("格子 A2") {
		t.Fatal("录满后应退出连续录入且不残留选中状态")
	}
}

func TestContinuousEntryCanStartFromAnExistingComponentAndBeTurnedOff(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.tag("电阻")
	s.fill("主值", "1k")
	s.fill("封装", "0402")
	s.attribute(1, "精度", "1%")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("格子 A2")
	s.click("从库中选用")
	s.click("连续录下一格")
	s.expect("1k  ·  0402")
	s.click("选用")
	s.expect("2 / 48", "1%", "电阻")
	if !s.Checked("格子 A3") {
		t.Fatal("应跳到 A3")
	}
	s.Type("20k")
	s.click("连续录下一格")
	s.click("保存到格子")
	s.expect("3 / 48", "20k", "0402")
	if s.Checked("格子 A3") {
		t.Fatal("关闭连续录入保存后不应保留选中状态")
	}
}

func TestMovingToAnotherBoxRefreshesBothCountsAndOpensTheDestinationBox(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("备用", "2", "3")
	s.expect("0 / 6")
	s.newBox("常用", "1", "2")
	s.expect("0 / 2")
	s.click("格子 A1")
	s.tag("电阻")
	s.fill("主值", "10k")
	s.fill("封装", "0603")
	s.fill("数量", "32")
	s.click("保存到格子")
	s.expect("1 / 2")
	s.click("格子 A1")
	s.click("移动 / 互换")
	s.click("目标格子 A1")
	s.expect("已是当前格子")
	s.click("目标元件盒")
	s.click("备用")
	s.expect("目标格子 B3")
	s.click("目标格子 B3")
	s.expect("0 / 2", "1 / 6", "10k", "0603 ×32")
	if !s.Checked("备用") || s.Checked("格子 B3") {
		t.Fatal("移动后应切换到目标元件盒且不残留格子选中状态")
	}
	s.click("常用")
	s.expect("1×2")
	if s.HasText("10k") || s.HasText("×32") {
		t.Fatal("移动后原格子仍显示旧内容")
	}
	s.click("格子 A1")
	s.expect("录入元器件")
}

func TestSwappingAcrossBoxesShowsBothSummariesAndWaitsForConfirmation(t *testing.T) {
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("备件", "2", "2")
	s.expect("0 / 4")
	s.click("格子 B2")
	s.tag("电阻")
	s.fill("主值", "4k7")
	s.fill("封装", "0805")
	s.fill("数量", "42")
	s.click("保存到格子")
	s.expect("1 / 4")
	s.newBox("工作台", "1", "2")
	s.expect("0 / 2")
	s.click("格子 A1")
	s.tag("电容")
	s.fill("主值", "100nF")
	s.fill("封装", "0603")
	s.fill("数量", "0")
	s.click("保存到格子")
	s.expect("1 / 2")

	s.click("格子 A1")
	s.click("移动 / 互换")
	s.click("目标元件盒")
	s.click("备件")
	s.expect("目标格子 B2")
	s.click("目标格子 B2")
	if !s.HasText("确认互换") {
		t.Fatal("选择已占格子时应先确认互换")
	}
	s.expect("工作台 · A1", "100nF  ·  0603 ×0", "备件 · B2", "4k7  ·  0805 ×42")
	s.click("取消")
	s.leave("确认互换")
	s.click("目标格子 B2")
	s.click("确认互换")
	s.leave("目标元件盒")
	s.expect("2×2", "1 / 4", "1 / 2", "0603 ×0")
	if !s.Checked("备件") || s.Checked("格子 B2") || s.HasText("4k7") {
		t.Fatal("互换后应切换到目标元件盒显示带有零数量的电容且不残留选中状态")
	}
	s.click("工作台")
	s.expect("1×2", "0805 ×42", "4k7")
	if s.HasText("100nF") {
		t.Fatal("原格子仍显示旧规格")
	}
}
