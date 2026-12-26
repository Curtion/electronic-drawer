package drawer_test

import (
	"slices"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func TestSearchReturnsAllLocationsAndCanExcludeUnplacedComponents(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	first := testSlots(t, s, drawer.Box{Name: "常用", Rows: 1, Cols: 2})
	spare := testSlots(t, s, drawer.Box{Name: "备用", Rows: 2, Cols: 3})
	cat, err := s.CreateCategory(ctx, 0, "备件", "")
	if err != nil {
		t.Fatal(err)
	}
	for i, model := range []string{"OPA2340", "LM358"} {
		if err := s.CreateAndPlace(ctx, first[i], drawer.Component{CategoryID: cat, Model: model}, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	bound, err := s.Slots(ctx, first[0].BoxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Place(ctx, spare[5], *bound[0].Component, new(0)); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSlot(ctx, bound[1]); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, drawer.SearchQuery{InBoxOnly: true})
	if err != nil || len(got) != 1 || got[0].Model != "OPA2340" || len(got[0].Locations) != 2 || len(got[0].SlotIDs) != 2 {
		t.Fatalf("在盒检索应返回一项及其两个位置，得到 %+v %v", got, err)
	}
	a, b := got[0].Locations[0], got[0].Locations[1]
	if a.BoxName != "常用" || a.Coordinate() != "A1" || a.Quantity != nil || b.BoxID != spare[5].BoxID || b.BoxName != "备用" || b.ID != spare[5].ID || b.Coordinate() != "B3" || b.Quantity == nil || *b.Quantity != 0 {
		t.Fatalf("位置和数量不正确 %+v", got)
	}
	all, err := s.Search(ctx, drawer.SearchQuery{})
	if err != nil || len(all) != 2 || all[0].Model != "LM358" || len(all[0].Locations) != 0 {
		t.Fatalf("应包含未入盒的历史元器件 %+v %v", all, err)
	}
}

func TestRemovedChildAttributeIsInvisibleToKeywordsAndParentFilters(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	cats, err := s.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ceramic drawer.Category
	for _, cat := range cats {
		if cat.Name == "贴片陶瓷电容" {
			ceramic = cat
		}
	}
	slot := testSlots(t, s, drawer.Box{Name: "常用", Rows: 1, Cols: 1})[0]
	c := drawer.Component{CategoryID: ceramic.ID, PrimaryValueRaw: "100nF", Attributes: map[string]string{"dielectric": "X7R"}}
	if err := s.CreateAndPlace(ctx, slot, c, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveAttribute(ctx, ceramic.ID, "dielectric"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []drawer.SearchQuery{
		{Keywords: "X7R"},
		{CategoryID: ceramic.ParentID, Attributes: map[string][]string{"dielectric": {"X7R"}}},
	} {
		if rows, err := s.Search(ctx, q); err != nil || len(rows) != 0 {
			t.Errorf("检索不应命中已移除的参数，得到 %v %v", rows, err)
		}
	}
	opts, err := s.FilterOptions(ctx, ceramic.ParentID)
	if err != nil || len(opts.Attributes["dielectric"]) != 0 {
		t.Errorf("大类筛选不应展示子类已移除的参数值，得到 %v %v", opts, err)
	}
}

func TestSearchCombinesKeywordFragmentsAndLiteralAttributeTextWithEquivalentValues(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	cats, err := s.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cat int64
	for _, c := range cats {
		if c.Name == "贴片电阻" {
			cat = c.ID
		}
	}
	values := []string{"10kΩ", "110kΩ", "4.7kΩ", "4.7Ω", "1mΩ", "1MΩ", "4.7uF", "4.7uH", "100nF", "双联可调"}
	slots := testSlots(t, s, drawer.Box{Name: "测试", Rows: 1, Cols: len(values)})
	for i, raw := range values {
		c := drawer.Component{CategoryID: cat, PrimaryValueRaw: raw}
		if i == 0 {
			c.Package = "0603"
			c.Model = "RC0603FR"
			c.LCSCCode = "C14663"
			c.Notes = "时钟上拉"
			c.Attributes = map[string]string{"tolerance": "±1%"}
		}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ query, want string }{
		{"0603  10k", "10kΩ"}, {"rc06 c14663 上拉 1% 10000Ω", "10kΩ"}, {"10k", "10kΩ"},
		{"1%", "10kΩ"}, {"1_", ""}, {"tolerance", ""}, {"上拉 1MΩ", ""},
		{"4k7", "4.7kΩ"}, {"4.7k", "4.7kΩ"}, {"4R7", "4.7Ω"}, {"1MΩ", "1MΩ"},
		{"4u7", "4.7uH,4.7uF"}, {"4u7H", "4.7uH"}, {"0.1μF", "100nF"}, {"可调", "双联可调"},
	} {
		rows, err := s.Search(ctx, drawer.SearchQuery{Keywords: tc.query})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, row := range rows {
			if got != "" {
				got += ","
			}
			got += row.PrimaryValueRaw
		}
		if got != tc.want {
			t.Errorf("检索 %q 应为 %q，得到 %q", tc.query, tc.want, got)
		}
	}
}

func TestSearchFiltersUseActualValuesAndCombineAlternativesAcrossCategoryPackageAndAttributes(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	categories, err := s.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, cat := range categories {
		ids[cat.Name] = cat.ID
	}
	cap, ceramic := ids["电容"], ids["贴片陶瓷电容"]
	parts := []struct {
		category                 int64
		pkg, voltage, dielectric string
	}{
		{ceramic, "0603", "50V", "X7R"}, {ceramic, "0805", "25V", "X7R"}, {ceramic, "0805", "25V", "X5R"},
		{ceramic, "0603", "150V", "X7R"}, {ceramic, "0402", "50V", "X7R"}, {ceramic, "", "", ""},
		{ids["薄膜电容"], "1812", "63V", "聚酯"}, {ids["二极管"], "SOD-123", "50V", ""},
	}
	slots := testSlots(t, s, drawer.Box{Name: "器件", Rows: 1, Cols: len(parts)})
	for i, p := range parts {
		c := drawer.Component{CategoryID: p.category, Package: p.pkg, PrimaryValueRaw: "1nF",
			Attributes: map[string]string{"voltage": p.voltage, "dielectric": p.dielectric}}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	family, err := s.FilterOptions(ctx, cap)
	if err != nil || !slices.Equal(family.Packages, []string{"0402", "0603", "0805", "1812"}) || !slices.Contains(family.Attributes["dielectric"], "聚酯") {
		t.Fatalf("大类筛选项应包含所有子类中用过的封装和介质 %+v %v", family, err)
	}
	opts, err := s.FilterOptions(ctx, ceramic)
	if err != nil || !slices.Equal(opts.Packages, []string{"0402", "0603", "0805"}) || !slices.Equal(opts.Attributes["voltage"], []string{"150V", "25V", "50V"}) {
		t.Fatalf("子类筛选项不可混入空值、预设值或其他分类的取值 %+v %v", opts, err)
	}
	q := drawer.SearchQuery{CategoryID: cap, Packages: []string{"0603", "0805", "SOD-123"}, Attributes: map[string][]string{"voltage": {"25V", "50V"}, "dielectric": {"X7R"}}}
	got, err := s.Search(ctx, q)
	if err != nil || len(got) != 2 || got[0].Locations[0].Coordinate() != "A2" || got[1].Locations[0].Coordinate() != "A1" {
		t.Fatalf("多选组合匹配错误 %+v %v", got, err)
	}
	q = drawer.SearchQuery{CategoryID: ceramic}
	got, err = s.Search(ctx, q)
	if err != nil || len(got) != 6 {
		t.Fatalf("子类范围应只包含 6 项，实际 %d %v", len(got), err)
	}
}

func TestSearchPrimaryValueOrderAndClosedRangeOnlyCompareLikeDimensions(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	cat, err := s.CreateCategory(ctx, 0, "电阻组", "resistance")
	if err != nil {
		t.Fatal(err)
	}
	values := []string{"10kΩ", "2kΩ", "1MΩ", "100Ω", "4k7", "非常规", "4kHz"}
	slots := testSlots(t, s, drawer.Box{Name: "排序", Rows: 1, Cols: len(values)})
	for i, raw := range values {
		if err := s.CreateAndPlace(ctx, slots[i], drawer.Component{CategoryID: cat, PrimaryValueRaw: raw}, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		q    drawer.SearchQuery
		want []string
	}{
		{drawer.SearchQuery{Order: drawer.Ascending}, []string{"100Ω", "2kΩ", "4k7", "10kΩ", "1MΩ", "4kHz", "非常规"}},
		{drawer.SearchQuery{Order: drawer.Descending, Minimum: "2k", Maximum: "10000Ω"}, []string{"10kΩ", "4k7", "2kΩ"}},
		{drawer.SearchQuery{Minimum: "4700", Maximum: "4.7kΩ"}, []string{"4k7"}},
		{drawer.SearchQuery{Keywords: "4700"}, []string{"4k7"}},
		{drawer.SearchQuery{Maximum: "1k"}, []string{"100Ω"}},
	} {
		tc.q.CategoryID = cat
		rows, err := s.Search(ctx, tc.q)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range rows {
			got = append(got, row.PrimaryValueRaw)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("检索 %+v 应为 %v，得到 %v", tc.q, tc.want, got)
		}
	}
	for _, q := range []drawer.SearchQuery{{CategoryID: cat, Minimum: "1k", Maximum: "100Ω"}, {CategoryID: cat, Maximum: "1V"}, {CategoryID: cat, Minimum: "无限"}} {
		if _, err := s.Search(ctx, q); err == nil {
			t.Errorf("无效区间应提示错误 %+v", q)
		}
	}
}
