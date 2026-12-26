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
	for i, model := range []string{"OPA2340", "LM358"} {
		if err := s.CreateAndPlace(ctx, first[i], drawer.Component{Model: model}, nil, false); err != nil {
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
	if err != nil || len(got.Rows) != 1 || got.Rows[0].Model != "OPA2340" || len(got.Rows[0].Locations) != 2 || len(got.Rows[0].SlotIDs) != 2 {
		t.Fatalf("在盒检索应返回一项及其两个位置，得到 %+v %v", got, err)
	}
	a, b := got.Rows[0].Locations[0], got.Rows[0].Locations[1]
	if a.BoxName != "常用" || a.Coordinate() != "A1" || a.Quantity != nil || b.BoxID != spare[5].BoxID || b.BoxName != "备用" || b.ID != spare[5].ID || b.Coordinate() != "B3" || b.Quantity == nil || *b.Quantity != 0 {
		t.Fatalf("位置和数量不正确 %+v", got)
	}
	all, err := s.Search(ctx, drawer.SearchQuery{})
	if err != nil || len(all.Rows) != 2 || all.Rows[0].Model != "LM358" || len(all.Rows[0].Locations) != 0 {
		t.Fatalf("应包含未入盒的历史元器件 %+v %v", all, err)
	}
}

func TestFreeAttributesAreDiscoverableForReuseAndAutocompleteAcrossTheLibrary(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	slots := testSlots(t, s, drawer.Box{Name: "常用", Rows: 1, Cols: 2})
	for i, color := range []string{"蓝光", "红光"} {
		c := drawer.Component{Tags: []string{"LED", "贴片"}, Model: color + " LED", Package: "0603", Attributes: map[string]string{"颜色": color, "亮度": "50mcd"}}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.Search(ctx, drawer.SearchQuery{Keywords: "50mcd", Attributes: map[string][]string{"颜色": {"蓝光"}}})
	if err != nil || len(rows.Rows) != 1 || rows.Rows[0].Model != "蓝光 LED" || !slices.Equal(rows.Rows[0].Tags, []string{"LED", "贴片"}) {
		t.Fatalf("检索未返回带完整标签的蓝光 LED，得到 %v %v", rows, err)
	}
	if err := s.ClearSlot(ctx, readSlot(t, s, slots[0])); err != nil {
		t.Fatal(err)
	}
	opts, err := s.FilterOptions(ctx, nil)
	if err != nil || !slices.Equal(opts.Packages, []string{"0603"}) || !slices.Equal(opts.Attributes["亮度"], []string{"50mcd"}) || !slices.Contains(opts.Attributes["颜色"], "蓝光") || !slices.Contains(opts.Attributes["颜色"], "红光") {
		t.Fatalf("补全选项应来自全库并去重，得到 %v %v", opts, err)
	}
}

func TestSearchCombinesKeywordFragmentsAndLiteralAttributeTextWithEquivalentValues(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	values := []string{"10kΩ", "110kΩ", "4.7kΩ", "4.7Ω", "1mΩ", "1MΩ", "4.7uF", "4.7uH", "100nF", "双联可调", "600Ω", "12MHz"}
	slots := testSlots(t, s, drawer.Box{Name: "测试", Rows: 1, Cols: len(values)})
	for i, raw := range values {
		c := drawer.Component{PrimaryValueRaw: raw}
		switch raw {
		case "600Ω":
			c.Tags = []string{"磁珠", "滤波"}
		case "12MHz":
			c.Tags = []string{"晶振"}
		}
		if i == 0 {
			c.Tags = []string{"电阻", "SMD"}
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
		{"smd  电阻 rc06 c14663 0603 1% 上拉 10k", "10kΩ"},
		{"磁珠 滤波 0.6kΩ", "600Ω"}, {"晶振 12000kHz", "12MHz"}, {"0.1uF", "100nF"},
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
		for _, row := range rows.Rows {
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

func TestNumericPackageCanNarrowTheDimensionForAnotherSearchWord(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	for _, c := range []drawer.Component{
		{Package: "0603", PrimaryValueRaw: "4k7"},
		{Package: "0402", PrimaryValueRaw: "4.7uF", Model: "C4700"},
		{Package: "1206", PrimaryValueRaw: "12MHz"},
		{Package: "0805", PrimaryValueRaw: "200mA"},
	} {
		if _, err := s.CreateComponent(ctx, c, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ keywords, raw, kind string }{
		{"0603 4700", "4k7", "resistance"},
		{"4700 0603", "4k7", "resistance"},
		{"0603 4700Ω", "4k7", "resistance"},
		{"1206 12M", "12MHz", "frequency"},
		{"200m 0805", "200mA", "current"},
		{"4700", "4.7uF", "capacitance"},
	} {
		got, err := s.Search(ctx, drawer.SearchQuery{Keywords: tc.keywords})
		if err != nil || len(got.Rows) != 1 || got.Rows[0].PrimaryValueRaw != tc.raw || got.Dimension != tc.kind {
			t.Errorf("检索 %q 应为 %s %s，得到 %+v %v", tc.keywords, tc.raw, tc.kind, got, err)
		}
	}
}

func TestSearchIntersectsTagsAndCombinesPackageAndAttributeAlternatives(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	parts := []struct {
		tags                     []string
		pkg, voltage, dielectric string
	}{
		{[]string{"电容", "SMD"}, "0603", "50V", "X7R"},
		{[]string{"电容", "SMD"}, "0805", "25V", "X7R"},
		{[]string{"电容", "SMD"}, "0805", "25V", "X5R"},
		{[]string{"电容", "SMD"}, "0603", "150V", "X7R"},
		{[]string{"电容", "SMD"}, "0402", "50V", "X7R"},
		{[]string{"电容", "SMD"}, "", "", ""},
		{[]string{"电容"}, "1812", "63V", "聚酯"},
		{[]string{"SMD"}, "1206", "50V", "X7R"},
	}
	slots := testSlots(t, s, drawer.Box{Name: "器件", Rows: 1, Cols: len(parts)})
	for i, p := range parts {
		c := drawer.Component{Tags: p.tags, Package: p.pkg, PrimaryValueRaw: "1nF",
			Attributes: map[string]string{"耐压": p.voltage, "介质": p.dielectric}}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	caps, err := s.FilterOptions(ctx, []string{"电容"})
	if err != nil || !slices.Equal(caps.Packages, []string{"0402", "0603", "0805", "1812"}) || !slices.Contains(caps.Attributes["介质"], "聚酯") {
		t.Fatalf("电容筛选项应包含使用过的封装和介质 %+v %v", caps, err)
	}
	selected := []string{"电容", " smd ", "SMD"}
	opts, err := s.FilterOptions(ctx, selected)
	if err != nil || !slices.Equal(opts.Packages, []string{"0402", "0603", "0805"}) || !slices.Equal(opts.Attributes["耐压"], []string{"150V", "25V", "50V"}) {
		t.Fatalf("标签交集不应混入空值、预设值或范围外的取值 %+v %v", opts, err)
	}
	if len(opts.Tags) != 24 || !slices.Contains(opts.Tags, findTag(t, s, "SMD")) {
		t.Fatalf("应同时列出全部标签及用量，得到 %+v", opts.Tags)
	}
	q := drawer.SearchQuery{Tags: selected, Packages: []string{"0603", "0805", "1206"}, Attributes: map[string][]string{"耐压": {"25V", "50V"}, "介质": {"X7R"}}}
	got, err := s.Search(ctx, q)
	if err != nil || len(got.Rows) != 2 || got.Rows[0].Locations[0].Coordinate() != "A2" || got.Rows[1].Locations[0].Coordinate() != "A1" {
		t.Fatalf("多选组合匹配错误 %+v %v", got, err)
	}
	got, err = s.Search(ctx, drawer.SearchQuery{Tags: selected})
	if err != nil || len(got.Rows) != 6 {
		t.Fatalf("标签交集应只包含 6 项，实际 %d %v", len(got.Rows), err)
	}
	got, err = s.Search(ctx, drawer.SearchQuery{Tags: []string{"电容", "不存在"}})
	if err != nil || len(got.Rows) != 0 {
		t.Fatalf("标签不存在时不应放宽条件 %+v %v", got, err)
	}
}

func TestSearchPrimaryValueOrderAndClosedRangeOnlyCompareLikeDimensions(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	values := []string{"10kΩ", "2kΩ", "1MΩ", "100Ω", "4k7", "非常规", "4kHz"}
	slots := testSlots(t, s, drawer.Box{Name: "排序", Rows: 1, Cols: len(values)})
	for i, raw := range values {
		c := drawer.Component{PrimaryValueRaw: raw}
		if raw != "4kHz" {
			c.Tags = []string{"电阻"}
		}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.Search(ctx, drawer.SearchQuery{})
	if err != nil || all.Dimension != "" || len(all.Rows) != 7 {
		t.Fatalf("混合量纲不应自动解锁区间与排序 %+v %v", all, err)
	}
	for _, tc := range []struct {
		q    drawer.SearchQuery
		want []string
	}{
		{drawer.SearchQuery{Dimension: "resistance", Order: drawer.Ascending}, []string{"100Ω", "2kΩ", "4k7", "10kΩ", "1MΩ", "4kHz", "非常规"}},
		{drawer.SearchQuery{Tags: []string{"电阻"}, Order: drawer.Ascending}, []string{"100Ω", "2kΩ", "4k7", "10kΩ", "1MΩ", "非常规"}},
		{drawer.SearchQuery{Keywords: "电阻", Order: drawer.Descending, Minimum: "2k", Maximum: "10000Ω"}, []string{"10kΩ", "4k7", "2kΩ"}},
		{drawer.SearchQuery{Dimension: "resistance", Minimum: "4700", Maximum: "4.7kΩ"}, []string{"4k7"}},
		{drawer.SearchQuery{Tags: []string{"电阻"}, Keywords: "4700"}, []string{"4k7"}},
		{drawer.SearchQuery{Keywords: "4700 电阻"}, []string{"4k7"}},
		{drawer.SearchQuery{Keywords: "4.7kΩ"}, []string{"4k7"}},
		{drawer.SearchQuery{Tags: []string{"电阻"}, Maximum: "1k"}, []string{"100Ω"}},
		{drawer.SearchQuery{Tags: []string{"电阻"}, Maximum: "1Ω"}, nil},
	} {
		results, err := s.Search(ctx, tc.q)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range results.Rows {
			got = append(got, row.PrimaryValueRaw)
		}
		if results.Dimension != "resistance" || !slices.Equal(got, tc.want) {
			t.Errorf("检索 %+v 应为阻值 %v，得到 %s %v", tc.q, tc.want, results.Dimension, got)
		}
	}
	for _, q := range []drawer.SearchQuery{
		{Tags: []string{"电阻"}, Minimum: "1k", Maximum: "100Ω"},
		{Dimension: "resistance", Maximum: "1V"},
		{Dimension: "resistance", Minimum: "无限"},
		{Dimension: "power"},
		{Order: drawer.Descending},
		{Minimum: "1k"},
	} {
		if _, err := s.Search(ctx, q); err == nil {
			t.Errorf("无效区间或量纲应提示错误 %+v", q)
		}
	}
}
