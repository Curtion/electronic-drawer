package drawer_test

import (
	"strings"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func TestChangingDefaultKindReinterpretsBareMarkingsButKeepsExplicitUnits(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	id, err := s.CreateCategory(ctx, 0, "贴片", "capacitance")
	if err != nil {
		t.Fatal(err)
	}
	slots := testSlots(t, s, drawer.Box{Name: "常用", Rows: 1, Cols: 2})
	for i, raw := range []string{"4u7", "4.7uF"} {
		if err := s.CreateAndPlace(ctx, slots[i], drawer.Component{CategoryID: id, PrimaryValueRaw: raw}, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.UpdateCategory(ctx, id, "贴片电感组", "inductance"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Search(ctx, drawer.SearchQuery{CategoryID: id, Keywords: "4u7", Minimum: "4uH", Maximum: "5uH"})
	if err != nil || len(rows) != 1 || rows[0].PrimaryValueRaw != "4u7" {
		t.Fatalf("原文与电感区间组合检索应只命中 4u7，得到 %+v %v", rows, err)
	}
	rows, err = s.Search(ctx, drawer.SearchQuery{CategoryID: id, Keywords: "4700nF"})
	if err != nil || len(rows) != 1 || rows[0].PrimaryValueRaw != "4.7uF" {
		t.Fatalf("明确写出单位的容值不应改变，得到 %+v %v", rows, err)
	}
}

func TestParentAndGlobalSearchStillFindAnExactMarkingAfterAChildChangesKind(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	parent, err := s.CreateCategory(ctx, 0, "传感器", "capacitance")
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateCategory(ctx, parent, "电流传感器", "capacitance")
	if err != nil {
		t.Fatal(err)
	}
	slot := testSlots(t, s, drawer.Box{Name: "常用", Rows: 1, Cols: 1})[0]
	if err := s.CreateAndPlace(ctx, slot, drawer.Component{CategoryID: child, PrimaryValueRaw: "4m7"}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateCategory(ctx, child, "电流传感器", "current"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{0, parent} {
		rows, err := s.Search(ctx, drawer.SearchQuery{CategoryID: id, Keywords: "4m7"})
		if err != nil || len(rows) != 1 || rows[0].PrimaryValueKind != "current" {
			t.Errorf("按主值原文检索应找到子类中的电流，得到 %v %v", rows, err)
		}
	}
}

func TestCategoryNamesAreUniquePerParentAndDepthIsLimitedToTwo(t *testing.T) {
	ctx := t.Context()
	service, err := drawer.Open(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()

	root, err := service.CreateCategory(ctx, 0, " 传感器 ", "voltage")
	if err != nil {
		t.Fatal(err)
	}
	child, err := service.CreateCategory(ctx, root, "温度", "current")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateCategory(ctx, 0, "温度", ""); err != nil {
		t.Fatalf("不同父级应允许同名：%v", err)
	}
	for _, tc := range []struct {
		parent       int64
		name, reason string
	}{
		{0, "传感器", "同级"},
		{root, " 温度 ", "同级"},
		{child, "热电偶", "两级"},
		{root, "   ", "不能为空"},
	} {
		if _, err := service.CreateCategory(ctx, tc.parent, tc.name, ""); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%q 应提示 %q，得到 %v", tc.name, tc.reason, err)
		}
	}
}

func TestAttributeKeySurvivesRenamingAndChildTemplateIsIndependent(t *testing.T) {
	ctx := t.Context()
	s, err := drawer.Open(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	root, err := s.CreateCategory(ctx, 0, "传感器", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAttribute(ctx, root, drawer.Attribute{Label: " 温度 ", Presets: []string{" 室温 ", "低温", "室温"}}); err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateCategory(ctx, root, "探头", "")
	if err != nil {
		t.Fatal(err)
	}
	attr := func(id int64) drawer.Attribute {
		t.Helper()
		rows, err := s.Categories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == id && len(row.Attributes) == 1 {
				return row.Attributes[0]
			}
		}
		t.Fatalf("分类 %d 应有一项扩展参数", id)
		return drawer.Attribute{}
	}
	original := attr(child)
	if original.Key == "" || original.Label != "温度" || strings.Join(original.Presets, ",") != "室温,低温" {
		t.Fatalf("子类未复制去重后的模板：%+v", original)
	}
	if err := s.SaveAttribute(ctx, child, drawer.Attribute{Key: original.Key, Label: "工作温度"}); err != nil {
		t.Fatal(err)
	}
	edited := attr(child)
	if edited.Key != original.Key || edited.Label != "工作温度" || len(edited.Presets) != 0 || attr(root).Label != "温度" {
		t.Fatalf("修改子类参数应保留键且不影响大类：%+v", edited)
	}
}
