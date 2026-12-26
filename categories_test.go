package main

import "testing"

func TestForegroundCategoryTreeRefreshesWhenAParameterIsRemovedElsewhere(t *testing.T) {
	s, db, first := searchScreen(t)
	s.click("分类管理")
	s.expect("贴片陶瓷电容")
	s.click("贴片陶瓷电容")
	s.expect("介质", "耐压", "X7R")
	s.SetWindowActive(false)
	if err := db.RemoveAttribute(t.Context(), first.Component.CategoryID, "dielectric"); err != nil {
		t.Fatal(err)
	}
	s.SetWindowActive(true)
	s.leave("介质")
	s.expect("耐压", "二级子类")
	if !s.Checked("贴片陶瓷电容") {
		t.Fatal("刷新改变了分类选择")
	}
}

func TestCategoryTreeShowsEachSelectedTemplate(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("电阻", "贴片电阻", "电容", "贴片陶瓷电容")
	s.click("贴片陶瓷电容")
	s.expect("默认主值量纲", "容值", "耐压", "50V", "介质", "X7R")
	s.click("电阻")
	s.expect("阻值", "精度", "1%", "功率", "1/4W")
}
func TestCreateFamilyAndChildCanCorrectBlankAndDuplicateNames(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("贴片电阻")
	s.click("新增大类")
	s.click("保存分类")
	s.expect("分类名称不能为空")
	s.fill("分类名称", "电容")
	s.click("保存分类")
	s.expect("同级分类名称已存在")
	s.fill("分类名称", " 传感器 ")
	s.click("默认主值量纲")
	s.click("电压")
	s.click("保存分类")
	s.leave("保存分类")
	s.expect("传感器", "电压", "一级大类")
	s.click("新增子类")
	s.fill("分类名称", "温度")
	s.click("保存分类")
	s.leave("保存分类")
	s.expect("温度", "电压", "二级子类")
	if s.HasText("新增子类") {
		t.Fatal("二级子类不应再提供新增子类入口")
	}
}
func TestRenamedCategoryKeepsTemplateAndNewKindAfterReload(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("贴片电阻")
	s.click("贴片电阻")
	s.click("编辑分类")
	s.fill("分类名称", "直插电阻")
	s.click("保存分类")
	s.expect("同级分类名称已存在")
	s.fill("分类名称", "贴片分流器")
	s.click("默认主值量纲")
	s.click("电流")
	if !s.HasText("仅重新解析本分类") || !s.HasText("显式单位") {
		t.Fatal("保存前应说明调整默认量纲的影响")
	}
	s.click("保存分类")
	s.leave("保存分类")
	s.expect("贴片分流器", "电流", "1/4W")
	s.click("元件盒")
	s.click("分类管理")
	s.expect("贴片分流器")
	s.click("贴片分流器")
	s.expect("电流", "精度", "1/4W")
}
func TestCategoryDeletionRequiresAnEmptyFamily(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("贴片电阻")
	s.click("电阻")
	s.click("删除分类")
	s.click("确认删除")
	s.expect("仍有子类")
	s.click("贴片电阻")
	s.click("删除分类")
	s.click("取消")
	s.expect("贴片电阻")
	s.click("删除分类")
	s.click("确认删除")
	s.leave("贴片电阻")
	s.click("元器件库")
	s.click("分类管理")
	s.expect("直插电阻")
	if s.HasText("贴片电阻") {
		t.Fatal("重新加载后仍显示已删除的子类")
	}
}

func TestCanAddAttributeWithRecommendedValuesAndCorrectInvalidLabels(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("贴片电阻")
	s.click("贴片电阻")
	s.click("新增参数")
	s.click("保存参数")
	s.expect("参数标签不能为空")
	s.fill("参数标签", " 精度 ")
	s.click("保存参数")
	s.expect("参数标签已存在")
	s.fill("参数标签", "温度系数")
	s.fill("推荐候选项", "10ppm，25ppm, 50ppm")
	s.click("保存参数")
	s.leave("保存参数")
	s.expect("温度系数", "10ppm", "25ppm", "50ppm")
}

func TestEditedAttributeAndCandidatesReloadTogether(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("贴片陶瓷电容")
	s.click("贴片陶瓷电容")
	s.click("编辑参数 介质")
	s.fill("参数标签", "介质类型")
	s.fill("推荐候选项", "NP0，X7R")
	s.click("保存参数")
	s.leave("保存参数")
	s.expect("介质类型", "NP0")
	s.click("元器件库")
	s.click("分类管理")
	s.expect("贴片陶瓷电容")
	s.click("贴片陶瓷电容")
	s.expect("介质类型", "NP0", "X7R")
	if s.HasText("Y5V") {
		t.Fatal("编辑后仍显示已删除的候选项")
	}
}

func TestRemovingAttributeOnlyChangesSelectedTemplate(t *testing.T) {
	s := workspace(t)
	s.click("分类管理")
	s.expect("贴片电阻")
	s.click("贴片电阻")
	s.click("移除参数 功率")
	s.click("确认移除")
	s.leave("1/4W")
	s.expect("精度")
	s.click("元器件库")
	s.click("分类管理")
	s.expect("电阻", "贴片电阻", "1/4W")
	s.click("贴片电阻")
	s.expect("精度", "1 项")
	if s.HasText("1/4W") {
		t.Fatal("重新进入页面后仍显示已移除的扩展参数")
	}
}
