package main

import (
	"testing"

	"github.com/Curtion/electronic-drawer/internal/testdb"
	"github.com/egoist/mygo/ui"
)

func TestLibraryCombinesStockAndKeywordsAndHighlightsTheChosenLocation(t *testing.T) {
	s, service, first := searchScreen(t)
	slots, err := service.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ClearSlot(t.Context(), slots[3]); err != nil {
		t.Fatal(err)
	}
	s.click("元器件库")
	s.expect("找到 4 项", "4.7uF", "未入盒", "常用 · A1", "备用 · AA18", "×12")
	s.click("在盒")
	s.expect("找到 3 项")
	s.leave("4.7uF")
	s.click("未入盒")
	s.expect("找到 1 项", "4.7uF")
	s.leave("常用 · A1")
	s.fill("搜索元器件库", "去耦 0.1uF")
	s.expect("找到 0 项")
	s.click("全部")
	s.expect("找到 1 项", "CL10B104KB8NNNC", "耐压 50V", "介质 X7R", "常用 · A1", "备用 · AA18")
	s.click("备用 · AA18")
	s.expect("格子 AA18")
	cell, ok := s.AccessByRole(ui.RoleButton, "格子 AA18")
	if !s.Checked("备用") || !s.Checked("格子 AA18") || !ok || cell.Offscreen || cell.Bounds != cell.UnclippedBounds {
		t.Fatal("从元器件库跳转没有完整显示并高亮备用元件盒的 AA18")
	}
}

func TestLibraryEditsUnplacedHistoryAndWarnsBeforeChangingSharedSpecifications(t *testing.T) {
	s, _, _ := searchScreen(t)
	s.click("元件盒")
	s.expect("格子 A4")
	s.click("格子 A4")
	s.click("清空格子")
	s.click("确认清空")
	s.expect("3 / 4")
	s.click("元器件库")
	s.click("未入盒")
	s.expect("找到 1 项", "4.7uF")
	s.click("编辑")
	s.expect("保存规格")
	s.fill("主值", "")
	s.click("保存规格")
	s.expect("请填写型号 / 名称或主值")
	s.fill("主值", "22uF")
	s.click("保存规格")
	s.leave("保存规格")
	s.expect("22uF", "未入盒", "介质 X5R")
	s.click("全部")
	s.fill("搜索元器件库", "C14663")
	s.expect("找到 1 项", "备用 · AA18")
	s.leave("22uF")
	s.click("编辑")
	s.expect("共用于 2 个格子，保存将同步更新")
	s.fill("型号 / 名称", "CC0603KRX7R9BB104")
	s.click("保存规格")
	s.leave("保存规格")
	s.expect("CC0603KRX7R9BB104", "常用 · A1", "备用 · AA18")
	s.click("常用 · A1")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.expect("格子详情", "CC0603KRX7R9BB104")
}

func TestLibraryEditsTagsAndFreeAttributesAndUpdatesTheOriginalSlot(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.tag("LED")
	s.tag("贴片")
	s.fill("型号 / 名称", "蓝光 LED")
	s.fill("封装", "0603")
	s.fill("主值", "3V")
	s.fill("立创编号", "c777")
	s.attribute(1, "颜色", "蓝色")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("元器件库")
	s.expect("散件 · A1", "3V", "蓝光 LED", "0603", "C777")
	if !s.HasText("LED · 贴片") || !s.HasText("颜色 蓝色") {
		t.Fatalf("元器件库卡片缺少标签或参数，得到 %q", s.Texts())
	}
	s.click("编辑")
	s.expect("保存规格")
	s.click("标签")
	s.Key(0, ui.KeyBackspace)
	s.tag("直插")
	s.click("移除参数 1")
	s.attribute(2, "亮度", "5mcd")
	s.click("保存规格")
	s.leave("保存规格")
	s.expect("LED · 直插", "亮度 5mcd")
	s.click("散件 · A1")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.expect("格子详情", "LED", "直插", "亮度", "5mcd")
	if s.HasText("蓝色") || s.HasText("贴片") {
		t.Fatal("修改后的格子详情仍显示旧标签或扩展参数")
	}
}

func TestLibraryDeletesAnUnplacedComponentOnlyAfterConfirmation(t *testing.T) {
	s := boxScreen(t)
	s.click("格子 A1")
	s.tag("微控制器")
	s.fill("型号 / 名称", "STM32F103")
	s.click("保存到格子")
	s.expect("1 / 48")
	s.click("格子 A1")
	s.click("清空格子")
	s.click("确认清空")
	s.expect("0 / 48")
	s.click("元器件库")
	s.expect("未入盒", "STM32F103")
	s.click("删除")
	s.expect("彻底删除元器件？", "此操作无法撤销")
	s.click("取消")
	s.expect("STM32F103")
	s.click("删除")
	s.click("确认删除")
	s.expect("找到 0 项")
	s.leave("STM32F103")
	s.click("元件盒")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.click("从库中选用")
	s.expect("没有匹配的元器件")
}

func TestLibraryDeletionListsAffectedSlotsAndRefreshesCountsAfterReconfirmation(t *testing.T) {
	s, service, first := searchScreen(t)
	s.click("元器件库")
	s.fill("搜索元器件库", "C14663")
	s.expect("找到 1 项", "常用 · A1", "备用 · AA18")
	s.click("删除")
	s.expect("将清空以下 2 个格子", "常用 · A1", "备用 · AA18  ·  ×12")
	if s.HasText("未计数量") {
		t.Fatal("未记录数量时不应显示「未计数量」")
	}
	if err := service.Place(t.Context(), first, *first.Component, new(9)); err != nil {
		t.Fatal(err)
	}
	s.click("确认删除")
	s.expect("请刷新后重新确认删除")
	s.click("刷新")
	s.expect("×9")
	s.click("删除")
	s.expect("常用 · A1  ·  ×9")
	s.click("确认删除")
	s.expect("找到 0 项")
	s.click("元件盒")
	s.expect("3 / 4", "0 / 486", "格子 A1")
	s.click("格子 A1")
	s.expect("录入元器件")
	if field, ok := s.AccessByRole(ui.RoleTextField, "数量"); !ok || field.Value != "" {
		t.Fatal("原格子仍有库存数量")
	}
	s.Key(0, ui.KeyEscape)
	s.click("检索与筛选")
	s.expect("找到 3 项", "包含未入盒")
	s.click("包含未入盒")
	s.fill("全局搜索", "C14663")
	s.expect("找到 0 项")
}

func TestLCSCCodeOpensTheOfficialLookupFromSlotLibraryAndSearch(t *testing.T) {
	dsn := testdb.New(t)
	a := newApp(t.TempDir())
	a.httpPort = 0
	var opened []string
	a.openURL = func(url string) { opened = append(opened, url) }
	s := screen{ui.NewTester(a.view, 1280, 800), t}
	t.Cleanup(s.Close)
	s.fill("PostgreSQL 连接串", dsn)
	s.click("测试连接")
	s.expect("连接成功")
	s.click("保存并连接")
	s.expect("已连接")
	s.click("元件盒")
	s.expectEmptyBoxes()
	s.newBox("电容", "1", "1")
	s.expect("格子 A1")
	s.click("格子 A1")
	s.tag("电容")
	s.fill("主值", "100nF")
	s.fill("立创编号", " c14663 ")
	s.click("保存到格子")
	s.expect("1 / 1")
	open := func(code, target string) {
		t.Helper()
		link, ok := s.AccessByRole(ui.RoleLink, code)
		if !ok || link.Offscreen {
			t.Fatalf("立创编号 %s 不是可见链接", code)
		}
		opened = nil
		s.click(code)
		if len(opened) != 1 || opened[0] != target {
			t.Fatalf("应准确打开 %q 一次，得到 %q", target, opened)
		}
	}
	const target = "https://so.szlcsc.com/global.html?k=C14663"
	s.click("格子 A1")
	s.expect("格子详情")
	open("C14663", target)
	s.Key(0, ui.KeyEscape)
	s.click("元器件库")
	s.expect("电容 · A1")
	open("C14663", target)
	s.click("检索与筛选")
	s.expect("电容 · A1")
	open("C14663", target)
	s.click("详情")
	s.expect("元器件详情")
	open("C14663", target)
	s.Key(0, ui.KeyEscape)
	s.leave("元器件详情")
	s.click("元器件库")
	s.expect("电容 · A1")
	s.click("编辑")
	s.expect("保存规格")
	s.fill("立创编号", "C1&K=EXTRA#1")
	s.click("保存规格")
	s.leave("保存规格")
	s.expect("C1&K=EXTRA#1")
	open("C1&K=EXTRA#1", "https://so.szlcsc.com/global.html?k=C1%26K%3DEXTRA%231")
}
