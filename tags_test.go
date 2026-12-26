package main

import (
	"testing"
	"time"
)

func TestTagManagerAllowsCorrectingNamesAndPersistsRenames(t *testing.T) {
	s := workspace(t)
	s.click("标签管理")
	s.expect("电阻", "直插", "0 个元器件")
	s.click("新建标签")
	s.click("保存标签")
	s.expect("标签名称不能为空")
	s.fill("标签名称", " ldo ")
	s.click("保存标签")
	s.expect("标签名称已存在")
	s.fill("标签名称", " 串口 ")
	s.click("保存标签")
	s.leave("保存标签")
	s.expect("串口")
	s.click("重命名 串口")
	s.fill("标签名称", "接口")
	s.click("保存标签")
	s.expect("标签名称已存在")
	s.fill("标签名称", "UART")
	s.click("保存标签")
	s.leave("保存标签")
	s.expect("UART")
	s.click("元器件库")
	s.click("标签管理")
	s.expect("UART")
	if s.HasText("串口") {
		t.Fatal("重开页面仍有旧标签")
	}
}

func TestTagManagerMergesIntoAnExistingTag(t *testing.T) {
	s, db, first := searchScreen(t)
	slots, err := db.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	c := *slots[0].Component
	c.Tags = []string{"陶瓷", "电容"}
	if err := db.UpdateComponent(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	s.click("标签管理")
	s.expect("陶瓷", "1 个元器件")
	s.click("合并 陶瓷")
	s.expect("合并标签", "目标标签")
	s.click("目标标签")
	s.click("电容")
	s.click("确认合并")
	s.leave("确认合并")
	s.leave("陶瓷")
	s.expect("电容", "4 个元器件")
	s.leave("1 个元器件")
}

func TestMergingTagsRequiresBothNamesShownInDialog(t *testing.T) {
	s, db, _ := searchScreen(t)
	ctx := t.Context()
	source, err := db.CreateTag(ctx, "源标签")
	if err != nil {
		t.Fatal(err)
	}
	tags, err := db.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var target int64
	for _, tag := range tags {
		if tag.Name == "电容" {
			target = tag.ID
		}
	}
	s.click("标签管理")
	for _, change := range []struct {
		id            int64
		before, after string
	}{{target, "电容", "目标二"}, {source, "目标二", "旧标签"}} {
		s.expect("源标签", change.before)
		s.click("合并 源标签")
		s.click("目标标签")
		s.click(change.before)
		if err := db.RenameTag(ctx, change.id, change.after); err != nil {
			t.Fatal(err)
		}
		s.click("确认合并")
		s.leave("确认合并")
		s.expect(change.after)
		if !s.HasText("重新确认") {
			t.Fatal("标签已变更，应中止合并并提示重新确认")
		}
	}
	s.expect("旧标签", "目标二")
}

func TestDeletingTagRequiresConfirmationWithComponentCountAndKeepsStock(t *testing.T) {
	s, db, first := searchScreen(t)
	slots, err := db.Slots(t.Context(), first.BoxID)
	if err != nil {
		t.Fatal(err)
	}
	c := *slots[0].Component
	c.Tags = []string{"去耦电容"}
	if err := db.UpdateComponent(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	s.click("标签管理")
	s.expect("去耦电容", "1 个元器件")
	s.click("删除 去耦电容")
	s.expect("解除 1 个元器件", "保留元器件")
	s.click("取消")
	s.expect("去耦电容")
	s.click("删除 去耦电容")
	s.click("确认删除")
	s.leave("确认删除")
	s.leave("去耦电容")
	s.click("元器件库")
	s.expect("C14663", "常用 · A1", "备用 · AA18")
}

func TestTagManagerRefreshesOnFocusAndAfterEditingWithoutLosingDraft(t *testing.T) {
	s, db, _ := searchScreen(t)
	ctx := t.Context()
	s.click("标签管理")
	s.expect("直插")
	s.SetWindowActive(false)
	if _, err := db.CreateTag(ctx, "稳压"); err != nil {
		t.Fatal(err)
	}
	s.SetWindowActive(true)
	s.expect("稳压")
	s.click("重命名 稳压")
	s.fill("标签名称", "线性稳压")
	if _, err := db.CreateTag(ctx, "高压"); err != nil {
		t.Fatal(err)
	}
	s.Advance(5 * time.Second)
	for deadline := time.Now().Add(150 * time.Millisecond); time.Now().Before(deadline); {
		s.Frame()
		if s.HasText("高压") {
			t.Fatal("重命名弹窗关闭前不应刷新标签列表")
		}
		time.Sleep(time.Millisecond)
	}
	s.click("保存标签")
	s.leave("保存标签")
	s.expect("线性稳压", "高压")
	s.click("新建标签")
	if _, err := db.CreateTag(ctx, "低压"); err != nil {
		t.Fatal(err)
	}
	start := s.Now()
	s.click("取消")
	s.beforePoll(start, "低压")
}
