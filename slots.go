package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type slotEntry struct {
	slot     *drawer.Slot
	previous *drawer.Component
}

type slotPanel struct {
	page              *boxPage
	slot              drawer.Slot
	catalog           *componentCatalog
	quantity, warning *ui.Signal[string]
	view              *ui.Signal[string]
	similar           *ui.Signal[*drawer.SimilarComponents]
	continuous        *ui.Signal[bool]
}

func (p *boxPage) slotPanel(entry slotEntry, catalog *componentCatalog) {
	slot := entry.slot
	title, quantity := "录入元器件", ""
	if slot.Component != nil {
		title = "格子详情"
	}
	if slot.Quantity != nil {
		quantity = strconv.Itoa(*slot.Quantity)
	}
	e := &slotPanel{page: p, slot: *slot, catalog: catalog, view: ui.NewSignal(title),
		continuous: ui.NewSignal(entry.previous != nil),
		quantity:   ui.NewSignal(quantity), warning: ui.NewSignal(""), similar: ui.NewSignal[*drawer.SimilarComponents](nil)}
	ui.Column().Style(panel, s.Width(344), s.Padding(16), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text(slot.Coordinate()).Style(subheading, s.Background(tint), s.TextColor(accent), s.Radius(5), s.Padding(4, 8))
			ui.Text(e.view).Style(subheading)
			ui.Spacer()
			ui.Button("返回列表").Disabled(p.job.busy).OnClick(func() { p.inspecting.Set(slotEntry{}) })
		})
		ui.Divider()
		ui.DynamicOn(e.view.Get, func(mode string) {
			switch mode {
			case "格子详情":
				e.details()
			case "编辑元器件":
				e.edit()
			default:
				e.create(entry.previous)
			}
		})
	})
}

func (e *slotPanel) switchTo(view string) func() {
	return func() {
		e.warning.Set("")
		e.view.Set(view)
	}
}

func (e *slotPanel) details() {
	c := *e.slot.Component
	busy := e.page.job.busy
	clear := ui.NewSignal(false)
	ui.AlertDialog(clear, "清空格子 "+e.slot.Coordinate()+"？", "将移除本格子中的元器件和数量，元器件库中仍会保留完整规格。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认清空", Destructive: true, OnClick: func() {
			e.save(func(ctx context.Context) error { return e.page.service.ClearSlot(ctx, e.slot) })
		}})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(14)).Children(func() {
		name := e.catalog.names[c.CategoryID]
		ui.Text(name).Style(subheading, s.BreakAll(true))
		property := func(label, v string) {
			if v == "" {
				return
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Text(label).Style(muted, s.Width(92), s.BreakAll(true))
				ui.Text(v).Style(s.MinWidth(0), s.BreakAll(true))
			})
		}
		property("主值", c.PrimaryValueRaw)
		property("型号", c.Model)
		property("封装", c.Package)
		for _, attr := range e.catalog.categories[c.CategoryID].Attributes {
			property(attr.Label, c.Attributes[attr.Key])
		}
		if c.LCSCCode != "" {
			ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Text("立创编号").Style(muted, s.Width(92))
				lcscLink(c.LCSCCode, e.page.openURL)
			})
		}
		property("备注", c.Notes)
		ui.Divider()
		ui.Row().Style(s.Gap(10), s.Align(s.End)).Children(func() {
			field("数量", e.quantity, "未记录")
			ui.Button("更新数量").Style(s.Height(34)).Disabled(busy).OnClick(func() {
				e.place(func(ctx context.Context, n *int) error { return e.page.service.Place(ctx, e.slot, c, n) })
			})
		})
		ui.Text(fmt.Sprintf("当前共用于 %d 个格子", len(c.SlotIDs))).Style(muted)
		ui.PrimaryButton("编辑元器件").Style(primary).Disabled(busy).OnClick(e.switchTo("编辑元器件"))
		e.replaceButton()
	})
	e.notice()
	move := ui.NewSignal(false)
	ui.Dialog(move, func(panel ui.Element) { e.moveDialog(move, panel) })
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Button("移动 / 互换").Style(s.Grow(1), s.Height(34)).Disabled(busy).OnClick(func() { move.Set(true) })
		ui.Button("清空格子").Style(s.TextColor(s.Palette.Danger), s.Height(34)).Disabled(busy).OnClick(func() { clear.Set(true) })
	})
}

func (e *slotPanel) replaceButton() {
	ui.Button("仅为本格子更换 / 新建元器件").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(e.switchTo("更换元器件"))
}

func (e *slotPanel) edit() {
	c := *e.slot.Component
	f := newComponentForm(e.catalog, c)
	save := func() {
		draft := f.draft()
		e.save(func(ctx context.Context) error { return e.page.service.UpdateComponent(ctx, draft) })
	}
	if len(c.SlotIDs) > 1 {
		sharedNotice(c)
		e.replaceButton()
	}
	ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Gap(10), s.Padding(0, 6, 0, 0)).Children(func() { f.fields(save) })
	e.notice()
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(e.switchTo("格子详情"))
		ui.PrimaryButton("保存规格").Style(primary, s.Grow(1)).Disabled(e.page.job.busy).OnClick(save)
	})
}

func (e *slotPanel) create(previous *drawer.Component) {
	var initial drawer.Component
	if previous != nil {
		initial = drawer.Component{CategoryID: previous.CategoryID, Package: previous.Package, Attributes: previous.Attributes}
	}
	f := newComponentForm(e.catalog, initial)
	create := func(force bool) {
		c := f.draft()
		e.place(func(ctx context.Context, n *int) error {
			return e.page.service.CreateAndPlace(ctx, e.slot, c, n, force)
		})
	}
	save := func() { create(false) }
	ui.DialogFor(e.similar, func(warning *drawer.SimilarComponents, panel ui.Element) {
		panel.Style(s.Width(476), s.Gap(14), s.Background(surface))
		ui.Text("已有相似元器件").Style(heading)
		ui.Text("可以直接复用已有规格，或将当前填写的内容另存为新元器件。").Style(muted)
		ui.ScrollView().Style(s.MaxHeight(300), s.Gap(10)).Children(func() {
			for _, c := range warning.Matches {
				e.candidate(c)
			}
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(10)).Children(func() {
			ui.Button("返回修改").OnClick(func() { e.similar.Set(nil) })
			ui.Button("仍然新建").OnClick(func() { e.similar.Set(nil); create(true) })
		})
	})
	mode := ui.NewSignal(0)
	ui.Segmented(mode, "新建元器件", "从库中复用").FillEqually().Label("录入方式").Disabled(e.page.job.busy)
	ui.DynamicOn(mode.Get, func(index int) {
		if index == 1 {
			e.reuse()
			return
		}
		ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Gap(10), s.Padding(0, 6, 0, 0)).Children(func() {
			value := f.fields(save)
			if previous != nil {
				value.AutoFocus()
			}
			field("数量", e.quantity, "选填，留空表示不计数量")
		})
		e.notice()
		ui.Row().Style(s.Gap(12)).Children(func() {
			e.continueToggle()
			ui.PrimaryButton("保存到格子").Style(primary, s.Grow(1)).Disabled(e.page.job.busy).OnClick(save)
		})
	})
}

func (e *slotPanel) continueToggle() {
	if e.slot.Component == nil {
		ui.Checkbox(e.continuous, "保存并继续录下一格").Disabled(e.page.job.busy)
	}
}

func (e *slotPanel) reuse() {
	q := ui.NewSignal("")
	ui.SearchField(q).Placeholder("搜索主值、型号、封装或立创编号").Label("搜索元器件").Style(inputStyle)
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("数量")
		ui.TextInput(e.quantity).Placeholder("选填").Label("数量").Style(inputStyle)
	})
	e.continueToggle()
	e.notice()
	results := searchComponents(e.page.service, func() drawer.SearchQuery { return drawer.SearchQuery{Keywords: q.Get()} })
	ui.Dynamic(func() {
		if err := results.Err(); err != nil {
			ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger))
			ui.Button("重试检索").OnClick(func() { ui.Refresh(results) })
			return
		}
		if ui.IsPending(func() { results.Get() }) {
			ui.Text("正在检索…").Style(muted)
			return
		}
		rows := results.Get()
		if len(rows) == 0 {
			ui.Text("没有匹配的元器件").Style(muted)
			return
		}
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() {
			for _, row := range rows {
				e.candidate(row.Component)
			}
		})
	})
}

func (e *slotPanel) candidate(c drawer.Component) {
	name := e.catalog.names[c.CategoryID]
	summary := componentSummary(c)
	details := []string{fmt.Sprintf("%d 格在盒", len(c.SlotIDs)), name}
	for _, a := range e.catalog.categories[c.CategoryID].Attributes {
		if v := c.Attributes[a.Key]; v != "" {
			details = append(details, v)
		}
	}
	if c.Notes != "" {
		details = append(details, c.Notes)
	}
	text := strings.Join(details, "  ·  ")
	ui.Column().Style(s.Background(canvas), s.Radius(7), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Text(summary).Style(subheading, s.BreakAll(true))
		ui.Text(text).Style(muted, s.BreakAll(true))
		ui.PrimaryButton("复用此项").Style(primary, s.AlignSelf(s.End)).Disabled(e.page.job.busy).OnClick(func() {
			e.similar.Set(nil)
			e.place(func(ctx context.Context, n *int) error { return e.page.service.Place(ctx, e.slot, c, n) })
		})
	})
}

func (e *slotPanel) notice() {
	ui.Show(func() bool { return e.warning.Get() != "" }, func() { ui.Text(e.warning).Style(s.TextColor(s.Palette.Danger)) })
}

func (e *slotPanel) place(action func(context.Context, *int) error) {
	var quantity *int
	if raw := strings.TrimSpace(e.quantity.Peek()); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n < 0 {
			e.warning.Set("数量须为非负整数或留空")
			return
		}
		quantity = new(int(n))
	}
	e.save(func(ctx context.Context) error { return action(ctx, quantity) })
}

func (e *slotPanel) save(action func(context.Context) error) {
	e.warning.Set("")
	run(e.page.job, func(ctx context.Context) (struct{}, error) { return struct{}{}, action(ctx) }, func(_ struct{}, err error) {
		if err != nil {
			var similar *drawer.SimilarComponents
			if errors.As(err, &similar) {
				e.similar.Set(similar)
				return
			}
			e.warning.Set(err.Error())
			return
		}
		e.page.reload(e.slot.BoxID, e.slot.ID, e.continuous.Peek())
	})
}
