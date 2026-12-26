package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type slotEntry struct {
	slot     *drawer.Slot
	previous *drawer.Component
	mode     string
}

type slotModal struct {
	page              *boxPage
	slot              drawer.Slot
	catalog           *componentCatalog
	canReturnDetails  bool
	quantity, warning *ui.Signal[string]
	view              *ui.Signal[string]
	similar           *ui.Signal[*drawer.SimilarComponents]
	continuous        *ui.Signal[bool]
}

func (p *boxPage) slotDialog(entry slotEntry, dialog ui.Element) {
	v := p.view.Peek()
	if v == nil || entry.slot == nil {
		return
	}
	slot := entry.slot
	initialView := entry.mode
	if initialView == "" {
		if slot.Component != nil {
			initialView = "details"
		} else {
			initialView = "create"
		}
	}
	quantity := ""
	if slot.Quantity != nil {
		quantity = strconv.Itoa(*slot.Quantity)
	}
	e := &slotModal{
		page: p, slot: *slot, catalog: &v.catalog,
		canReturnDetails: slot.Component != nil && (entry.mode == "" || entry.mode == "details"),
		view:             ui.NewSignal(initialView),
		continuous:       ui.NewSignal(entry.previous != nil),
		quantity:         ui.NewSignal(quantity),
		warning:          ui.NewSignal(""),
		similar:          ui.NewSignal[*drawer.SimilarComponents](nil),
	}
	titleText := func() string {
		switch e.view.Get() {
		case "details":
			return "格子详情"
		case "edit":
			return "编辑规格"
		case "replace":
			return "更换元器件"
		default:
			return "录入元器件"
		}
	}
	dialog.Style(s.Width(540), s.MaxHeight(680), s.Padding(18), s.Gap(12), s.Background(surface))
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(slot.Coordinate()).Style(coordBadge)
		ui.Text(titleText).Style(heading)
		ui.Spacer()
		closeButton(p.job.busy.Get, func() { p.inspecting.Set(slotEntry{}) })
	})
	ui.Divider()
	ui.DynamicOn(e.view.Get, func(mode string) {
		switch mode {
		case "details":
			e.details()
		case "edit":
			e.edit()
		default:
			e.create(entry.previous, mode == "replace")
		}
	})
}

func (e *slotModal) switchTo(view string) func() {
	return func() {
		e.warning.Set("")
		e.view.Set(view)
	}
}

func (e *slotModal) details() {
	c := *e.slot.Component
	busy := e.page.job.busy
	clear := ui.NewSignal(false)
	ui.AlertDialog(clear, "清空格子 "+e.slot.Coordinate()+"？", "元器件库中仍保留该规格",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认清空", Destructive: true, OnClick: func() {
			e.save(func(ctx context.Context) error { return e.page.service.ClearSlot(ctx, e.slot) })
		}})

	updateQty := func() {
		e.place(func(ctx context.Context, n *int) error { return e.page.service.Place(ctx, e.slot, c, n) })
	}

	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(14)).Children(func() {
		// Identity block: value / model + package / tags + LCSC code
		ui.Column().Style(s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(8), s.Padding(14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				if c.PrimaryValueRaw != "" {
					ui.Text(c.PrimaryValueRaw).Style(s.FontSize(20), s.FontWeight(s.Bold), s.BreakAll(true))
				}
				if c.Model != "" {
					ui.Text(c.Model).Style(subheading, s.BreakAll(true), s.MinWidth(0), s.Grow(1))
				} else {
					ui.Spacer()
				}
				if c.LCSCCode != "" {
					lcscLink(c.LCSCCode, e.page.openURL)
				}
			})
			if c.Package != "" || len(c.Tags) > 0 {
				ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					if c.Package != "" {
						ui.Text(c.Package).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Background(tint), s.TextColor(accent), s.Radius(5), s.Padding(2, 8))
					}
					for _, tag := range c.Tags {
						ui.Text(tag).Style(tagChip, s.Background(surface))
					}
				})
			}
		})

		// Extended attributes & notes
		if len(c.Attributes) > 0 || c.Notes != "" {
			ui.Column().Style(s.Gap(8)).Children(func() {
				property := func(label, v string) {
					if v == "" {
						return
					}
					ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
						ui.Text(label).Style(muted, s.Width(96), s.BreakAll(true))
						ui.Text(v).Style(s.FontSize(13.5), s.MinWidth(0), s.Grow(1), s.BreakAll(true))
					})
				}
				for _, key := range slices.Sorted(maps.Keys(c.Attributes)) {
					property(key, c.Attributes[key])
				}
				property("备注", c.Notes)
			})
		}

		ui.Divider()

		// Quantity editor + shared slot count (only when shared across > 1 slots)
		ui.Row().Style(s.Gap(10), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text("数量").Style(s.FontSize(13))
				ui.TextInput(e.quantity).OnSubmit(updateQty).Label("数量").Style(inputStyle)
			})
			ui.Button("更新数量").Style(s.Height(34)).Disabled(busy).OnClick(updateQty)
		})
		if len(c.SlotIDs) > 1 {
			ui.Text(fmt.Sprintf("同时存放于 %d 个格子", len(c.SlotIDs))).Style(s.FontSize(12.5), s.TextColor(accent))
		}
	})

	e.notice()
	ui.Divider()
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Button("移动 / 互换").Style(s.Height(34)).Disabled(busy).OnClick(func() {
			slotCopy := e.slot
			e.page.inspecting.Set(slotEntry{})
			e.page.moving.Set(&slotCopy)
		})
		ui.Button("清空格子").Style(s.TextColor(s.Palette.Danger), s.Height(34)).Disabled(busy).OnClick(func() { clear.Set(true) })
		ui.Spacer()
		ui.Button("更换元器件").Style(s.Height(34)).Disabled(busy).OnClick(e.switchTo("replace"))
		ui.PrimaryButton("编辑规格").Style(primary).Disabled(busy).OnClick(e.switchTo("edit"))
	})
}

func (e *slotModal) cancelSubView() func() {
	if e.canReturnDetails {
		return e.switchTo("details")
	}
	return func() { e.page.inspecting.Set(slotEntry{}) }
}

func (e *slotModal) edit() {
	c := *e.slot.Component
	f := newComponentForm(e.catalog, c)
	save := func() {
		draft, ok := f.draft(e.warning)
		if !ok {
			return
		}
		e.save(func(ctx context.Context) error { return e.page.service.UpdateComponent(ctx, draft) })
	}
	if len(c.SlotIDs) > 1 {
		ui.Row().Style(s.Background(tint), s.Radius(7), s.Padding(8, 12), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(fmt.Sprintf("共用于 %d 个格子，保存将同步更新", len(c.SlotIDs))).Style(
				s.TextColor(accent), s.FontSize(13), s.Grow(1), s.MinWidth(0),
			)
			ui.Button("改为更换本格").Style(s.Height(28), s.Padding(0, 10), s.NoShrink(true)).Disabled(e.page.job.busy).OnClick(e.switchTo("replace"))
		})
	}
	ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Gap(10), s.Padding(0, 6, 0, 0)).Children(func() { f.fields(save) })
	e.notice()
	ui.Divider()
	ui.Row().Style(s.Gap(10), s.Justify(s.End), s.NoShrink(true)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(e.cancelSubView())
		ui.PrimaryButton("保存规格").Style(primary).Disabled(e.page.job.busy).OnClick(save)
	})
}

func (e *slotModal) create(previous *drawer.Component, replacing bool) {
	var initial drawer.Component
	if previous != nil {
		initial = drawer.Component{Tags: previous.Tags, Package: previous.Package, Attributes: previous.Attributes}
	}
	f := newComponentForm(e.catalog, initial)
	create := func(force bool) {
		c, ok := f.draft(e.warning)
		if !ok {
			return
		}
		e.place(func(ctx context.Context, n *int) error {
			return e.page.service.CreateAndPlace(ctx, e.slot, c, n, force)
		})
	}
	save := func() { create(false) }
	ui.DialogFor(e.similar, func(warning *drawer.SimilarComponents, panel ui.Element) {
		panel.Style(s.Width(476), s.Padding(20), s.Gap(14), s.Background(surface))
		ui.Text("已有相似元器件").Style(heading)
		ui.ScrollView().Style(s.MaxHeight(300), s.Gap(8)).Children(func() {
			for _, c := range warning.Matches {
				e.candidate(c)
			}
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(10)).Children(func() {
			ui.Button("返回修改").Style(s.Height(34)).OnClick(func() { e.similar.Set(nil) })
			ui.Button("仍然新建").Style(s.Height(34)).OnClick(func() { e.similar.Set(nil); create(true) })
		})
	})

	mode := ui.NewSignal(0)
	ui.Segmented(mode, "新建元器件", "从库中选用").FillEqually().Label("录入方式").Disabled(e.page.job.busy)
	ui.DynamicOn(mode.Get, func(index int) {
		if index == 1 {
			e.reuse(replacing)
			return
		}
		ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Gap(10), s.Padding(0, 6, 0, 0)).Children(func() {
			value := f.fieldsWithQuantity(save, e.quantity)
			if previous != nil {
				value.AutoFocus()
			}
		})
		e.notice()
		ui.Divider()
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			e.continueToggle()
			ui.Spacer()
			if replacing {
				ui.Button("取消").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(e.cancelSubView())
			} else {
				ui.Button("取消").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(func() { e.page.inspecting.Set(slotEntry{}) })
			}
			ui.PrimaryButton("保存到格子").Style(primary).Disabled(e.page.job.busy).OnClick(save)
		})
	})
}

func (e *slotModal) continueToggle() {
	if e.slot.Component == nil {
		ui.Checkbox(e.continuous, "连续录下一格").Disabled(e.page.job.busy)
	}
}

func (e *slotModal) reuse(replacing bool) {
	q := ui.NewSignal("")
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.SearchField(q).Placeholder("搜索主值、型号、封装或立创编号").Label("搜索元器件").Style(inputStyle, s.Grow(1))
		ui.TextInput(e.quantity).Placeholder("数量").Label("数量").Style(inputStyle, s.Width(116), s.NoShrink(true))
	})
	e.notice()
	results := searchComponents(e.page.service, func() drawer.SearchQuery { return drawer.SearchQuery{Keywords: q.Get()} })
	ui.Dynamic(func() {
		if err := results.Err(); err != nil {
			ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
			ui.Button("重试检索").OnClick(func() { ui.Refresh(results) })
			return
		}
		if ui.IsPending(func() { results.Get() }) {
			ui.Text("正在检索…").Style(muted)
			return
		}
		rows := results.Get().Rows
		if len(rows) == 0 {
			ui.Text("没有匹配的元器件").Style(muted)
			return
		}
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
			for _, row := range rows {
				e.candidate(row.Component)
			}
		})
	})
	ui.Divider()
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		e.continueToggle()
		ui.Spacer()
		if replacing && e.canReturnDetails {
			ui.Button("返回").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(e.switchTo("details"))
		} else {
			ui.Button("取消").Style(s.Height(34)).Disabled(e.page.job.busy).OnClick(func() { e.page.inspecting.Set(slotEntry{}) })
		}
	})
}

func (e *slotModal) candidate(c drawer.Component) {
	summary := componentSummary(c)
	stock := "未入盒"
	if n := len(c.SlotIDs); n > 0 {
		stock = fmt.Sprintf("%d 格在盒", n)
	}
	text := stock
	if details := componentDetails(c); details != "" {
		text += "  ·  " + details
	}
	ui.Row().Style(s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(8), s.Padding(10, 12), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(cmp.Or(summary, c.Model)).Style(subheading, s.FontSize(14), s.BreakAll(true))
			ui.Text(text).Style(muted, s.FontSize(12.5), s.BreakAll(true))
		})
		ui.PrimaryButton("选用").Style(primary, s.Height(30), s.Padding(0, 12), s.NoShrink(true)).Disabled(e.page.job.busy).OnClick(func() {
			e.similar.Set(nil)
			e.place(func(ctx context.Context, n *int) error { return e.page.service.Place(ctx, e.slot, c, n) })
		})
	})
}

func (e *slotModal) notice() {
	ui.Show(func() bool { return e.warning.Get() != "" }, func() { ui.Text(e.warning).Style(s.TextColor(s.Palette.Danger), s.FontSize(13)) })
}

func (e *slotModal) place(action func(context.Context, *int) error) {
	var quantity *int
	if raw := strings.TrimSpace(e.quantity.Peek()); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n < 0 {
			e.warning.Set("数量须为非负整数")
			return
		}
		quantity = new(int(n))
	}
	e.save(func(ctx context.Context) error { return action(ctx, quantity) })
}

func (e *slotModal) save(action func(context.Context) error) {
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
		if e.continuous.Peek() {
			e.page.reload(e.slot.BoxID, e.slot.ID, true)
		} else {
			e.page.load(e.slot.BoxID, 0)
		}
	})
}
