package main

import (
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/egoist/mygo/ui"
)

func TestEditingModelKeepsTheCategoryWhenTwoPathsLookIdentical(t *testing.T) {
	s, db, first := searchScreen(t)
	ctx := t.Context()
	id, err := db.CreateCategory(ctx, 0, "电容 / 贴片陶瓷电容", "")
	if err != nil {
		t.Fatal(err)
	}
	slots, err := db.Slots(ctx, first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	c := *slots[0].Component
	c.CategoryID, c.Attributes = id, nil
	if err := db.UpdateComponent(ctx, c); err != nil {
		t.Fatal(err)
	}
	s.click("元件盒")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.click("编辑元器件")
	s.fill("型号", "只修改型号")
	s.click("保存规格")
	s.leave("保存规格")
	rows, err := db.Search(ctx, drawer.SearchQuery{Keywords: "只修改型号"})
	if err != nil || len(rows) != 1 || rows[0].CategoryID != id {
		t.Fatalf("修改型号改变了分类，期望 %d，得到 %+v，%v", id, rows, err)
	}
}

func TestEditingVisibleFieldsKeepsTheHistoryOfRemovedAttributes(t *testing.T) {
	s, db, first := searchScreen(t)
	if err := db.RemoveAttribute(t.Context(), first.Component.CategoryID, "dielectric"); err != nil {
		t.Fatal(err)
	}
	s.click("元件盒")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.click("编辑元器件")
	if s.HasText("X7R") {
		t.Fatal("仍显示已移除的介质")
	}
	s.fill("型号", "修改型号后")
	s.click("保存规格")
	s.leave("保存规格")
	rows, err := db.Search(t.Context(), drawer.SearchQuery{Keywords: "修改型号后"})
	if err != nil || len(rows) != 1 || rows[0].Attributes["dielectric"] != "X7R" {
		t.Fatalf("修改型号丢失了历史介质，得到 %v %v", rows, err)
	}
}

func boxScreen(t *testing.T) screen {
	t.Helper()
	s := workspace(t)
	s.click("元件盒")
	s.expect("还没有元件盒")
	s.newBox("散件", "6", "8")
	s.expect("0 / 48")
	return s
}

func (s screen) category(name string) {
	s.t.Helper()
	s.fill("分类", name)
	s.Key(0, ui.KeyEnter)
}

func TestSlotEntryValidatesInputAndShowsTheSelectedCategoryFieldsAndGridSummary(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.click("保存到格子")
	s.expect("请选择分类")
	s.category("贴片电阻")
	s.expect("精度", "功率")
	s.click("保存到格子")
	s.expect("请填写型号或主值")
	s.category("贴片陶瓷电容")
	s.expect("介质", "耐压")
	if s.HasExactText("功率") {
		t.Fatal("切换分类后仍显示电阻的扩展参数")
	}
	s.fill("主值", "100nF")
	s.fill("封装", "06")
	s.click("0603")
	s.fill("耐压", "50V")
	s.fill("介质", "X7R")
	s.fill("立创编号", "c14663")
	s.click("从库中复用")
	s.click("新建元器件")
	if !s.HasText("X7R") || !s.HasText("50V") {
		t.Fatal("查看元器件库后丢失了正在填写的扩展参数")
	}
	s.fill("备注", "去耦")
	s.fill("数量", "-1")
	s.click("保存到格子")
	s.expect("非负整数")
	s.fill("数量", "0")
	s.click("保存到格子")
	s.expect("1 / 48", "100nF", "0603", "×0")
	s.click("格子 A2")
	s.category("微控制器")
	s.fill("型号", "STM32F103")
	s.click("保存到格子")
	s.expect("2 / 48", "STM32F103")
}

func TestSlotReuseSearchMatchesEquivalentValuesAndIgnoresStatusLabels(t *testing.T) {
	s, db, first := searchScreen(t)
	if err := db.ClearSlot(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	s.click("元件盒")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.click("从库中复用")
	s.fill("搜索元器件", "在盒")
	s.expect("没有匹配的元器件")
	s.fill("搜索元器件", "0.1uF 去耦")
	s.expect("100nF  ·  CL10B104KB8NNNC", "复用此项")
	s.click("复用此项")
	s.expect("已占  4 / 4")
}

func TestSimilarNoticeAllowsReuseAndIntentionalDuplicateWithCustomPackage(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.category("贴片电阻")
	s.fill("主值", "4k7")
	s.fill("封装", "MELF-0204")
	s.click("保存到格子")
	s.expect("1 / 48")
	for i, coord := range []string{"A2", "A3"} {
		s.click("格子 " + coord)
		s.category("贴片电阻")
		s.fill("主值", "4700Ω")
		s.fill("封装", "MEL")
		s.click("MELF-0204")
		s.click("保存到格子")
		s.expect("已有相似元器件", "4k7  ·  MELF-0204")
		if i == 0 {
			s.click("复用此项")
			s.expect("2 / 48")
			if s.HasText("4700Ω") {
				t.Fatal("复用不应创建新的主值记录")
			}
		} else {
			s.click("仍然新建")
			s.expect("3 / 48", "4700Ω")
		}
	}
	s.click("格子 B1")
	s.click("从库中复用")
	s.fill("搜索元器件", "MELF 4700")
	s.expect("4700Ω  ·  MELF-0204")
	if s.HasExactText("4k7  ·  MELF-0204") {
		t.Fatal("仍显示不匹配的复用结果")
	}
	s.fill("数量", "3")
	s.click("复用此项")
	s.expect("4 / 48", "×3")
}

func TestSlotDetailsEditSharedSpecificationsOrReplaceOnlyThisSlotAndClearKeepsCatalog(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.category("贴片电阻")
	s.fill("主值", "4k7")
	s.fill("精度", "1%")
	s.fill("备注", "信号")
	s.fill("立创编号", "c123")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("格子 A2")
	s.click("从库中复用")
	s.expect("复用此项")
	s.click("复用此项")
	s.expect("2 / 48")
	s.click("格子 A1")
	s.expect("C123", "1%", "信号", "精度")
	s.fill("数量", "20")
	s.click("更新数量")
	s.expect("×20")
	s.click("格子 A1")
	s.click("编辑元器件")
	s.expect("当前共用于 2 个格子，修改将同步影响所有位置", "仅为本格子更换")
	s.fill("主值", "10k")
	s.click("保存规格")
	s.leave("保存规格")
	s.expect("10k")
	s.click("格子 A2")
	s.expect("10k  ·  C123")
	s.click("编辑元器件")
	s.click("仅为本格子更换 / 新建元器件")
	s.category("贴片电阻")
	s.fill("主值", "20k")
	s.click("保存到格子")
	s.leave("保存到格子")
	s.expect("20k", "10k", "×20")
	s.click("格子 A1")
	s.click("清空格子")
	s.click("取消")
	s.expect("×20")
	s.click("清空格子")
	s.click("确认清空")
	s.expect("1 / 48")
	if s.HasText("×20") {
		t.Fatal("清空格子后仍有数量")
	}
	s.click("格子 A3")
	s.click("从库中复用")
	s.fill("搜索元器件", "C123")
	s.expect("0 格在盒", "10k  ·  C123")
	s.click("复用此项")
	s.expect("2 / 48", "10k")
}

func TestOccupiedBoxCannotShrinkAndDeletingItKeepsComponentAndCategoryProtection(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 F8")
	s.category("贴片电阻")
	s.fill("主值", "1k")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("编辑元件盒")
	s.fill("行数", "5")
	s.click("保存修改")
	s.expect("请先移动或清空格子：F8")
	s.click("取消")
	s.click("删除元件盒")
	if !s.HasText("1 个已占格子") || !s.HasText("保留元器件库记录") {
		t.Fatal("未明确提示删除已占格子的影响")
	}
	s.click("取消")
	s.expect("1 / 48")
	s.click("删除元件盒")
	s.click("确认删除")
	s.expect("还没有元件盒")
	s.newBox("新盒", "1", "2")
	s.expect("0 / 2")
	s.click("格子 A1")
	s.click("从库中复用")
	s.expect("0 格在盒", "1k")
	s.click("分类管理")
	s.expect("贴片电阻")
	s.click("贴片电阻")
	s.click("删除分类")
	s.click("确认删除")
	s.expect("该分类仍被元器件引用")
}
