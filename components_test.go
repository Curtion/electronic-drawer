package main

import (
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSlotEntryAcceptsGenericNameMultipleTagsAndATypedNewTag(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.click("保存到格子")
	s.expect("请填写型号 / 名称或主值")
	if _, exists := s.AccessByRole(ui.RoleComboBox, "分类"); exists {
		t.Fatal("录入不应再要求分类")
	}
	s.fill("标签", "le")
	s.click("LED")
	s.Type("贴片")
	s.Key(0, ui.KeyEnter)
	s.Type("指示灯")
	s.fill("型号 / 名称", "蓝光 LED")
	s.click("保存到格子")
	s.expect("1 / 48", "蓝光 LED")
	s.click("格子 A1")
	s.expect("格子详情", "LED", "贴片", "指示灯")
	s.Key(0, ui.KeyEscape)
	s.click("标签")
	s.expect("指示灯")
}

func TestSlotEntryAutocompletesAttributeNamesAndTheirValuesFromTheLibrary(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.fill("型号 / 名称", "四脚轻触开关")
	s.attribute(1, "触发压力", "160gf")
	s.attribute(2, "高度", "5mm")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("格子 A2")
	s.fill("型号 / 名称", "两脚开关")
	s.click("添加参数")
	s.fill("参数名 1", "触发")
	s.click("触发压力")
	s.click("参数值 1")
	if s.HasExactText("5mm") {
		t.Fatal("参数值补全不应混入其他参数的值")
	}
	s.click("160gf")
	s.click("保存到格子")
	s.expect("2 / 48")
	s.click("格子 A2")
	s.expect("格子详情", "触发压力", "160gf")
}

func boxScreen(t *testing.T) screen {
	t.Helper()
	s := workspace(t)
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("散件", "6", "8")
	s.expect("0 / 48")
	return s
}

func (s screen) tag(name string) {
	s.t.Helper()
	s.fill("标签", name)
	s.Key(0, ui.KeyEnter)
}

func (s screen) attribute(n int, name, value string) {
	s.t.Helper()
	s.click("添加参数")
	s.fill("参数名 "+strconv.Itoa(n), name)
	s.fill("参数值 "+strconv.Itoa(n), value)
}

func TestSlotEntryPreservesDraftWhenBrowsingReuseAndValidatesFreeAttributes(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.tag("电容")
	s.fill("主值", "100nF")
	s.fill("封装", "06")
	s.click("0603")
	s.attribute(1, "耐压", "50V")
	s.attribute(2, "", "X7R")
	s.click("保存到格子")
	s.expect("请为扩展参数填写参数名")
	s.fill("参数名 2", " 耐压 ")
	s.click("保存到格子")
	s.expect("参数名重复")
	s.fill("参数名 2", "介质")
	s.fill("立创编号", "c14663")
	s.click("从库中选用")
	s.click("新建元器件")
	if !s.HasText("X7R") || !s.HasText("50V") || !s.HasExactText("电容") {
		t.Fatal("查看元器件库后丢失了正在填写的标签或扩展参数")
	}
	s.fill("备注", "去耦")
	s.fill("数量", "-1")
	s.click("保存到格子")
	s.expect("非负整数")
	s.fill("数量", "0")
	s.click("保存到格子")
	s.expect("1 / 48", "100nF", "0603", "×0")
	cell, ok := s.AccessByRole(ui.RoleButton, "格子 A1")
	for _, field := range []string{"100nF", "0603", "C14663", "电容", "耐压 50V", "介质 X7R"} {
		if !ok || !strings.Contains(cell.Description, field) {
			t.Fatalf("网格预览缺少 %q，得到 %q", field, cell.Description)
		}
	}
	s.click("格子 A1")
	s.expect("格子详情", "电容", "耐压", "50V", "介质", "X7R", "去耦", "C14663")
	if s.HasText("同时存放于") {
		t.Fatal("仅存放于单个格子时不应展示共用计数提示")
	}
}

func TestSlotReuseSearchMatchesEquivalentValuesAndIgnoresStatusLabels(t *testing.T) {
	s, db, first := searchScreen(t)
	if err := db.ClearSlot(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	s.click("元件盒")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.click("从库中选用")
	s.fill("搜索元器件", "在盒")
	s.expect("没有匹配的元器件")
	s.fill("搜索元器件", "0.1uF 去耦")
	s.expect("100nF  ·  CL10B104KB8NNNC", "选用")
	s.click("选用")
	s.expect("4 / 4")
}

func TestSimilarNoticeAllowsReuseAndIntentionalDuplicateWithCustomPackage(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.tag("电阻")
	s.fill("主值", "4k7")
	s.fill("封装", "MELF-0204")
	s.attribute(1, "精度", "±1%")
	s.click("保存到格子")
	s.expect("1 / 48")
	for i, coord := range []string{"A2", "A3"} {
		s.click("格子 " + coord)
		s.tag("排阻")
		s.fill("主值", "4700Ω")
		s.fill("封装", "MEL")
		s.click("MELF-0204")
		s.click("保存到格子")
		s.expect("已有相似元器件", "4k7  ·  MELF-0204")
		if !s.HasText("电阻") || !s.HasText("精度 ±1%") {
			t.Fatal("相似候选应显示已有元器件的标签和参数")
		}
		if i == 0 {
			s.click("选用")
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
	s.click("从库中选用")
	s.fill("搜索元器件", "MELF 4700")
	s.expect("4700Ω  ·  MELF-0204", "4k7  ·  MELF-0204")
	s.fill("搜索元器件", "排阻 MELF 4700")
	s.expect("4700Ω  ·  MELF-0204")
	if s.HasExactText("4k7  ·  MELF-0204") {
		t.Fatal("仍显示不匹配的复用结果")
	}
	s.fill("数量", "3")
	s.click("选用")
	s.expect("4 / 48", "×3")
}

func TestSlotDetailsEditSharedSpecificationsOrReplaceOnlyThisSlotAndClearKeepsCatalog(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.tag("电阻")
	s.fill("主值", "4k7")
	s.attribute(1, "精度", "1%")
	s.fill("备注", "信号")
	s.fill("立创编号", "c123")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("格子 A2")
	s.click("从库中选用")
	s.expect("4k7  ·  C123")
	s.click("选用")
	s.expect("2 / 48")
	s.click("格子 A1")
	s.expect("C123", "1%", "信号", "精度", "同时存放于 2 个格子", "更换元器件")
	s.fill("数量", "20")
	s.click("更新数量")
	s.expect("×20")
	s.click("格子 A1")
	s.click("编辑规格")
	s.expect("共用于 2 个格子，保存将同步更新", "改为更换本格")
	s.fill("主值", "10k")
	s.click("保存规格")
	s.leave("保存规格")
	s.expect("10k")
	s.click("格子 A2")
	s.expect("10k", "C123")
	s.click("编辑规格")
	s.click("改为更换本格")
	s.tag("电阻")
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
	s.click("从库中选用")
	s.fill("搜索元器件", "C123")
	s.expect("未入盒", "10k  ·  C123", "电阻", "精度 1%")
	s.click("选用")
	s.expect("2 / 48", "10k")
}

func TestOccupiedBoxCannotShrinkAndDeletingItKeepsTheTaggedComponent(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 F8")
	s.tag("电阻")
	s.fill("主值", "1k")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.rightClick("散件")
	s.click("编辑元件盒")
	s.fill("行数", "5")
	s.click("保存元件盒")
	s.expect("请先移动或清空格子：F8")
	s.click("取消")
	s.rightClick("散件")
	s.click("删除元件盒")
	if !s.HasText("1 个已占格子") || !s.HasText("元器件库中的规格仍会保留") {
		t.Fatal("未明确提示删除已占格子的影响")
	}
	s.click("取消")
	s.expect("1 / 48")
	s.rightClick("散件")
	s.click("删除元件盒")
	s.click("确认删除")
	s.leave("散件")
	s.expectEmptyBoxes()
	s.newBox("新盒", "1", "2")
	s.expect("0 / 2")
	s.click("格子 A1")
	s.click("从库中选用")
	s.expect("未入盒", "1k", "电阻")
}
