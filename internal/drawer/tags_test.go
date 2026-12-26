package drawer_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

func tags(t *testing.T, service *drawer.Service) []drawer.Tag {
	t.Helper()
	rows, err := service.Tags(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestReopeningPreservesAll23SeedTags(t *testing.T) {
	dsn := testdb.New(t)
	first := tags(t, openDrawer(t, dsn))
	want := strings.Fields("电阻 排阻 电容 电感 磁珠 滤波 二极管 三极管 MOS管 芯片 电源管理 LDO 接口 逻辑 存储器 光耦 隔离 LED 晶振 开关 连接器 贴片 直插")
	var names []string
	for _, tag := range first {
		if tag.ID == 0 || tag.ComponentCount != 0 {
			t.Fatalf("初始标签应有标识且未被使用，得到 %+v", tag)
		}
		names = append(names, tag.Name)
	}
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("预置标签有误：%v", names)
	}
	if !slices.Equal(tags(t, openDrawer(t, dsn)), first) {
		t.Fatal("重新连接改变了标签或标识")
	}
}

func findTag(t *testing.T, s *drawer.Service, name string) drawer.Tag {
	t.Helper()
	for _, tag := range tags(t, s) {
		if tag.Name == name {
			return tag
		}
	}
	t.Fatalf("找不到标签 %s", name)
	return drawer.Tag{}
}

func TestCreatingTagsTrimsWhitespaceAndRejectsEmptyOrDuplicateNames(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	ctx := t.Context()
	id, err := s.CreateTag(ctx, "　USB 转串口\t")
	if err != nil || findTag(t, s, "USB 转串口").ID != id {
		t.Fatalf("新标签名称未去除空白，得到 %d，%v", id, err)
	}
	for name, reason := range map[string]string{"　\t ": "不能为空", " Ldo ": "已存在", "usb 转串口": "已存在"} {
		if _, err := s.CreateTag(ctx, name); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("标签 %q 应提示 %q，得到 %v", name, reason, err)
		}
	}
}

func TestRenamingTagsKeepsIdentityAndDoesNotReseedTheOldName(t *testing.T) {
	dsn := testdb.New(t)
	s := openDrawer(t, dsn)
	ctx := t.Context()
	id := findTag(t, s, "接口").ID
	for name, reason := range map[string]string{"　 ": "不能为空", " led ": "已存在"} {
		if err := s.RenameTag(ctx, id, name); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("改名为 %q 应提示 %q，得到 %v", name, reason, err)
		}
	}
	if err := s.RenameTag(ctx, id, " 数据接口 "); err != nil {
		t.Fatal(err)
	}
	other := openDrawer(t, dsn)
	if findTag(t, other, "数据接口").ID != id || len(tags(t, other)) != 23 {
		t.Fatal("重命名后重新连接应保留原标识且不重新预置旧名称")
	}
}

func TestTagUsageCountsComponentsOnceAcrossSlotsAndRepeatedNames(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	slots := testSlots(t, s, drawer.Box{Name: "灯珠", Rows: 1, Cols: 2})
	c := drawer.Component{Model: "蓝光 LED", Tags: []string{" led ", "LED", " 蓝色 "}}
	if err := s.CreateAndPlace(ctx, slots[0], c, nil, false); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Components(ctx)
	if err != nil || len(rows) != 1 || !slices.Equal(rows[0].Tags, []string{"LED", "蓝色"}) {
		t.Fatalf("应复用 LED，创建蓝色标签，得到 %+v，%v", rows, err)
	}
	if err := s.Place(ctx, slots[1], rows[0], nil); err != nil {
		t.Fatal(err)
	}
	if findTag(t, s, "LED").ComponentCount != 1 || findTag(t, s, "蓝色").ComponentCount != 1 {
		t.Fatal("同一元器件放入多个格子，每个标签均应只计数一次")
	}
}

func taggedSlots(t *testing.T, s *drawer.Service, names ...[]string) []drawer.Slot {
	t.Helper()
	ctx := t.Context()
	slots := testSlots(t, s, drawer.Box{Name: "芯片", Rows: 1, Cols: len(names)})
	for i, tags := range names {
		c := drawer.Component{Model: slots[i].Coordinate(), Tags: tags}
		if err := s.CreateAndPlace(ctx, slots[i], c, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.Slots(ctx, slots[0].BoxID)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestEditingComponentReplacesItsTagsAndUpdatesUsageCounts(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	c := *taggedSlots(t, s, []string{"芯片", "逻辑"})[0].Component
	c.Tags = []string{"芯片", "电平转换"}
	if err := s.UpdateComponent(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if findTag(t, s, "芯片").ComponentCount != 1 || findTag(t, s, "逻辑").ComponentCount != 0 || findTag(t, s, "电平转换").ComponentCount != 1 {
		t.Fatal("编辑后应替换元器件的标签并保留未使用的标签")
	}
}

func TestMergingTagsTransfersAllComponentsWithoutDuplicatingOverlaps(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	rows := taggedSlots(t, s, []string{"场效应管"}, []string{"场效应管", "MOS管", "贴片"}, []string{"MOS管"})
	from, to := findTag(t, s, "场效应管"), findTag(t, s, "MOS管")
	if err := s.MergeTags(ctx, from.ID, to.ID); err != nil {
		t.Fatal(err)
	}
	if findTag(t, s, "MOS管").ComponentCount != 3 || len(tags(t, s)) != 23 {
		t.Fatal("合并应移除源标签，目标标签应有三个元器件")
	}
	got, err := s.Slots(ctx, rows[0].BoxID)
	if err != nil || len(got) != 3 {
		t.Fatalf("合并后格子有误：%v，%v", got, err)
	}
	for i, want := range [][]string{{"MOS管"}, {"MOS管", "贴片"}, {"MOS管"}} {
		if got[i].Component == nil || got[i].Component.ID != rows[i].Component.ID || !slices.Equal(got[i].Component.Tags, want) {
			t.Errorf("%s 合并后元器件有误：%+v", got[i].Coordinate(), got[i].Component)
		}
	}
}

func TestMergeRequiresTwoDifferentExistingTagsEvenWhenUnused(t *testing.T) {
	s := openDrawer(t, testdb.New(t))
	before := tags(t, s)
	id := findTag(t, s, "芯片").ID
	for _, pair := range [][2]int64{{id, id}, {0, id}, {id, 0}} {
		if err := s.MergeTags(t.Context(), pair[0], pair[1]); err == nil {
			t.Errorf("应拒绝合并 %v", pair)
		}
	}
	if !slices.Equal(tags(t, s), before) {
		t.Fatal("无效合并改变了已有标签")
	}
}

func TestConfirmDeleteTagKeepsComponentsAndRejectsChangedUsage(t *testing.T) {
	ctx := t.Context()
	s := openDrawer(t, testdb.New(t))
	stale := findTag(t, s, "贴片")
	rows := taggedSlots(t, s, []string{"贴片", "芯片"}, []string{"贴片"})
	if err := s.ConfirmDeleteTag(ctx, stale); err == nil || !strings.Contains(err.Error(), "重新确认") {
		t.Fatalf("关联数量变化后应要求重新确认，得到 %v", err)
	}
	shown := findTag(t, s, "贴片")
	if shown.ComponentCount != 2 {
		t.Fatalf("删除确认数量有误：%+v", shown)
	}
	if err := s.ConfirmDeleteTag(ctx, shown); err != nil {
		t.Fatal(err)
	}
	got, err := s.Slots(ctx, rows[0].BoxID)
	if err != nil || len(got) != 2 || len(tags(t, s)) != 22 {
		t.Fatalf("删除后格子或标签数量有误：%+v，%v", got, err)
	}
	for i, want := range [][]string{{"芯片"}, {}} {
		if got[i].Component == nil || got[i].Component.ID != rows[i].Component.ID || !slices.Equal(got[i].Component.Tags, want) {
			t.Errorf("删除标签不应移除元器件或其他标签，得到 %+v", got[i].Component)
		}
	}
}

func TestStaleComponentEditsCannotRecreateRenamedMergedOrDeletedTags(t *testing.T) {
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	ctx := t.Context()
	old := taggedSlots(t, a, []string{"隔离"}, []string{"LDO"}, []string{"贴片"})
	if err := b.RenameTag(ctx, findTag(t, b, "隔离").ID, "电气隔离"); err != nil {
		t.Fatal(err)
	}
	if err := b.MergeTags(ctx, findTag(t, b, "LDO").ID, findTag(t, b, "电源管理").ID); err != nil {
		t.Fatal(err)
	}
	if err := b.ConfirmDeleteTag(ctx, findTag(t, b, "贴片")); err != nil {
		t.Fatal(err)
	}
	for _, slot := range old {
		c := *slot.Component
		c.Model = "新型号"
		if err := a.UpdateComponent(ctx, c); err == nil || !strings.Contains(err.Error(), "已更改") {
			t.Errorf("其他设备更改 %v 后应拒绝旧表单，得到 %v", c.Tags, err)
		}
	}
	if len(tags(t, a)) != 21 {
		t.Fatal("旧表单恢复了已重命名、合并或删除的标签")
	}
}

func TestConcurrentMergesOnlyTransferSourceComponentsOnce(t *testing.T) {
	dsn := testdb.New(t)
	a, b := openDrawer(t, dsn), openDrawer(t, dsn)
	ctx := t.Context()
	taggedSlots(t, a, []string{"LDO"}, []string{"LDO"})
	source, power, chip := findTag(t, a, "LDO"), findTag(t, a, "电源管理"), findTag(t, a, "芯片")
	done := make(chan error, 1)
	go func() { done <- a.MergeTags(ctx, source.ID, power.ID) }()
	chipErr := b.MergeTags(ctx, source.ID, chip.ID)
	powerErr := <-done
	if (chipErr == nil) == (powerErr == nil) {
		t.Fatalf("同一源标签只能合并一次：%v，%v", chipErr, powerErr)
	}
	winner := power.Name
	if chipErr == nil {
		winner = chip.Name
	}
	got, err := a.Components(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("合并后元器件数量有误：%+v，%v", got, err)
	}
	for _, c := range got {
		if !slices.Equal(c.Tags, []string{winner}) {
			t.Errorf("应只转移到 %s，得到 %v", winner, c.Tags)
		}
	}
}
