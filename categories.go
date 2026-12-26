package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var kindLabels = map[string]string{
	"": "无", "resistance": "阻值", "capacitance": "容值", "inductance": "感值",
	"frequency": "频率", "voltage": "电压", "current": "电流",
}

var (
	familyIcon = icon(`<path d="M3 5h7l2 3h9v11H3z"/>`)
	branchIcon = icon(`<path d="M7 2v9q0 3 3 3h8"/>`)
)

type categoryPage struct {
	service    *drawer.Service
	job        *task
	cats       *ui.Signal[[]drawer.Category]
	selected   *ui.Signal[*drawer.Category]
	message    *ui.Signal[string]
	editing    *ui.Signal[*drawer.Category]
	parameter  *ui.Signal[*drawer.Attribute]
	confirming *ui.Signal[bool]
}

func (a *app) categories() {
	p := &categoryPage{
		service:    a.service,
		job:        newTask(),
		cats:       ui.NewSignalFunc([]drawer.Category(nil), nil),
		selected:   ui.NewSignal[*drawer.Category](nil),
		message:    ui.NewSignal(""),
		editing:    ui.NewSignal[*drawer.Category](nil),
		parameter:  ui.NewSignal[*drawer.Attribute](nil),
		confirming: ui.NewSignal(false),
	}
	ui.Column().Style(pageStyle).Children(func() {
		pageHeader("分类管理", func() {
			ui.Button("刷新").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() {
				var id int64
				if c := p.selected.Peek(); c != nil {
					id = c.ID
				}
				p.load(id)
			})
			ui.PrimaryButton("新增大类").Style(primary).Disabled(p.job.busy).OnClick(func() {
				p.editing.Set(&drawer.Category{})
			})
		})
		ui.Show(func() bool { return p.message.Get() != "" }, func() {
			ui.Text(p.message).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Gap(16)).Children(func() {
			p.tree()
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(16)).Children(func() {
				ui.DynamicOn(p.selected.Get, p.details)
			})
		})
	})
	ui.DialogFor(p.editing, p.categoryEditor)
	ui.DialogFor(p.parameter, p.attributeEditor)
	background := newTask()
	ready := func() bool { return p.editing.Get() == nil && p.parameter.Get() == nil && !p.confirming.Get() }
	autoRefresh(ready, func() {
		if p.job.busy.Peek() {
			return
		}
		before := p.selected.Peek()
		run(background, p.service.Categories, func(rows []drawer.Category, err error) {
			if before != p.selected.Peek() || p.job.busy.Peek() || !ready() {
				return
			}
			const warning = "自动刷新失败，请检查网络后刷新"
			if err != nil {
				p.message.Set(warning)
				return
			}
			if p.message.Peek() == warning {
				p.message.Set("")
			}
			if !reflect.DeepEqual(rows, p.cats.Peek()) {
				var id int64
				if before != nil {
					id = before.ID
				}
				p.show(rows, id)
			}
		})
	})
	ui.Current().Post(func() { p.load(0) })
}

func (p *categoryPage) load(id int64) {
	run(p.job, p.service.Categories, func(rows []drawer.Category, err error) {
		if err != nil {
			p.message.Set("无法读取分类，请检查网络后刷新")
			return
		}
		p.message.Set("")
		p.show(rows, id)
	})
}

func (p *categoryPage) show(rows []drawer.Category, id int64) {
	var next *drawer.Category
	for i := range rows {
		if next == nil || rows[i].ID == id {
			next = &rows[i]
		}
	}
	p.selected.Set(next)
	p.cats.Set(rows)
}

func (p *categoryPage) confirmation() *ui.Signal[bool] {
	open := ui.NewSignal(false)
	ui.Watch(open.Get, func(visible, _ bool) { p.confirming.Set(visible) })
	return open
}

func (p *categoryPage) change(warning *ui.Signal[string], write func(context.Context) (int64, error)) {
	warning.Set("")
	run(p.job, write, func(id int64, err error) {
		if err != nil {
			warning.Set(err.Error())
			return
		}
		p.dismiss()
		p.load(id)
	})
}

func (p *categoryPage) dismiss() {
	p.editing.Set(nil)
	p.parameter.Set(nil)
}

func (p *categoryPage) tree() {
	ui.Column().Style(panel, s.Width(248)).Children(func() {
		ui.Text("全部分类").Style(subheading, s.Padding(16))
		ui.Divider()
		ui.ScrollView().Style(s.Padding(8), s.Gap(2)).Children(func() {
			ui.Dynamic(func() {
				rows := p.cats.Get()
				for i := range rows {
					c := &rows[i]
					root := c.ParentID == 0
					glyph := branchIcon
					if root {
						glyph = familyIcon
					}
					row := ui.ButtonBase().Label(c.Name).Disabled(p.job.busy).Selected(func() bool { return p.selected.Get() == c }).
						Style(s.Height(34), s.NoShrink(true), s.Justify(s.Start), s.Radius(6), s.Padding(0, 10), s.Gap(8),
							s.When(root, s.FontWeight(s.Bold)), s.When(!root, s.Padding(0, 26)),
							s.Hover(s.Background(canvas)), s.Checked(s.Background(tint), s.TextColor(accent))).
						OnClick(func() { p.message.Set(""); p.selected.Set(c) }).Children(func() {
						ui.Icon(glyph).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.When(root, s.TextColor(accent)))
						ui.Text(c.Name).Style(s.SingleLine(true), s.MinWidth(0))
					})
					if c == p.selected.Peek() {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{})
					}
				}
			})
		})
	})
}

func (p *categoryPage) details(c *drawer.Category) {
	if c == nil {
		ui.Show(func() bool { return !p.job.busy.Get() && p.message.Get() == "" }, func() { ui.Text("还没有分类，点击「新增大类」开始。").Style(muted) })
		return
	}
	deleting := p.confirmation()
	ui.AlertDialog(deleting, "删除分类？", "删除「"+c.Name+"」后无法恢复，其扩展参数模板也会一并删除。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认删除", Destructive: true, OnClick: func() {
			p.change(p.message, func(ctx context.Context) (int64, error) {
				return c.ParentID, p.service.DeleteCategory(ctx, c.ID)
			})
		}},
	)
	ui.Column().Style(panel, s.Padding(20), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Gap(10)).Children(func() {
			level := "一级大类"
			if c.ParentID != 0 {
				level = "二级子类"
			}
			ui.Text(c.Name).Style(heading, s.BreakAll(true), s.MinWidth(0))
			ui.Text(level).Style(s.Background(tint), s.TextColor(accent), s.Radius(4), s.Padding(3, 8), s.FontSize(12), s.NoShrink(true))
		})
		ui.Row().Style(s.Gap(12)).Children(func() {
			ui.Text("默认主值量纲").Style(muted)
			ui.Text(kindLabels[c.DefaultKind])
			ui.Spacer()
			ui.Button("删除分类").Style(s.TextColor(s.Palette.Danger)).Disabled(p.job.busy).OnClick(func() { deleting.Set(true) })
			ui.Button("编辑分类").Disabled(p.job.busy).OnClick(func() { p.editing.Set(c) })
			if c.ParentID == 0 {
				ui.Button("新增子类").Disabled(p.job.busy).OnClick(func() {
					p.editing.Set(&drawer.Category{ParentID: c.ID, DefaultKind: c.DefaultKind})
				})
			}
		})
	})
	ui.Column().Style(panel, s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Padding(16, 20), s.Gap(10)).Children(func() {
			ui.Text("扩展参数").Style(subheading)
			ui.Text(fmt.Sprintf("%d 项", len(c.Attributes))).Style(muted)
			ui.Spacer()
			ui.Button("新增参数").Disabled(p.job.busy).OnClick(func() { p.parameter.Set(&drawer.Attribute{}) })
		})
		ui.Divider()
		ui.ScrollView().Style(s.Padding(0, 20)).Children(func() {
			if len(c.Attributes) == 0 {
				ui.Text("还没有扩展参数").Style(muted, s.Padding(24, 0))
			}
			for i, attr := range c.Attributes {
				if i > 0 {
					ui.Divider()
				}
				p.attribute(c, attr)
			}
		})
	})
}

func (p *categoryPage) attribute(c *drawer.Category, attr drawer.Attribute) {
	removing := p.confirmation()
	ui.AlertDialog(removing, "移除扩展参数？", "从「"+c.Name+"」的模板移除「"+attr.Label+"」及其推荐候选项。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认移除", Destructive: true, OnClick: func() {
			p.change(p.message, func(ctx context.Context) (int64, error) {
				return c.ID, p.service.RemoveAttribute(ctx, c.ID, attr.Key)
			})
		}},
	)
	ui.Column().Style(s.Gap(10), s.Padding(16, 0)).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text(attr.Label).Style(subheading, s.BreakAll(true), s.MinWidth(0))
			ui.Spacer()
			ui.ButtonBase().Label("编辑参数 "+attr.Label).
				Style(s.TextColor(accent), s.Padding(4, 8), s.Radius(5), s.Hover(s.Background(tint))).
				Disabled(p.job.busy).OnClick(func() { p.parameter.Set(&attr) }).
				Children(func() { ui.Text("编辑") })
			ui.ButtonBase().Label("移除参数 "+attr.Label).
				Style(s.TextColor(s.Palette.Danger), s.Padding(4, 8), s.Radius(5), s.Hover(s.Background(canvas))).
				Disabled(p.job.busy).OnClick(func() { removing.Set(true) }).
				Children(func() { ui.Text("移除") })
		})
		if len(attr.Presets) == 0 {
			ui.Text("自由填写").Style(muted)
			return
		}
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			for _, v := range attr.Presets {
				ui.Text(v).Style(s.Padding(5, 10), s.Background(canvas), s.Radius(5), s.BreakAll(true))
			}
		})
	})
}

func (p *categoryPage) categoryEditor(draft *drawer.Category, box ui.Element) {
	title := "新增大类"
	if draft.ID != 0 {
		title = "编辑分类"
	} else if draft.ParentID != 0 {
		title = "新增子类"
	}
	box.Label(title).Style(s.Width(420), s.Gap(16), s.Background(surface))
	ui.Text(title).Style(heading)
	if draft.ID == 0 && draft.ParentID != 0 {
		ui.Text("沿用「" + p.selected.Peek().Name + "」的扩展参数，保存后可单独修改。").Style(muted)
	}
	name, kind := ui.NewSignal(draft.Name), ui.NewSignal(draft.DefaultKind)
	warning := ui.NewSignal("")
	save := func() {
		n, k := name.Peek(), kind.Peek()
		p.change(warning, func(ctx context.Context) (int64, error) {
			if draft.ID != 0 {
				return draft.ID, p.service.UpdateCategory(ctx, draft.ID, n, k)
			}
			return p.service.CreateCategory(ctx, draft.ParentID, n, k)
		})
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("分类名称")
		ui.TextInput(name).OnSubmit(save).Label("分类名称").Style(inputStyle).Disabled(p.job.busy)
	})
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("默认主值量纲")
		kinds := []string{"", "resistance", "capacitance", "inductance", "frequency", "voltage", "current"}
		ui.SelectNamed(kind, kinds, func(k string) string { return kindLabels[k] }).
			Label("默认主值量纲").Style(inputStyle).Disabled(p.job.busy)
	})
	ui.Show(func() bool { return draft.ID != 0 && kind.Get() != draft.DefaultKind }, func() {
		ui.Text("保存后仅重新解析本分类下的元器件主值。显式单位、原文和子类不变。").Style(muted, s.BreakAll(true))
	})
	p.editorActions("保存分类", warning, save)
}

func (p *categoryPage) attributeEditor(attr *drawer.Attribute, box ui.Element) {
	id := p.selected.Peek().ID
	title := "新增参数"
	if attr.Key != "" {
		title = "编辑参数"
	}
	box.Label(title).Style(s.Width(460), s.Gap(16), s.Background(surface))
	ui.Text(title).Style(heading)
	label, values := ui.NewSignal(attr.Label), ui.NewSignal(strings.Join(attr.Presets, "，"))
	warning := ui.NewSignal("")
	save := func() {
		input := drawer.Attribute{
			Key:     attr.Key,
			Label:   label.Peek(),
			Presets: strings.Split(strings.ReplaceAll(values.Peek(), "，", ","), ","),
		}
		p.change(warning, func(ctx context.Context) (int64, error) {
			return id, p.service.SaveAttribute(ctx, id, input)
		})
	}
	field("参数标签", label, "例如 温度系数").Disabled(p.job.busy)
	field("推荐候选项", values, "选填，多个候选项用逗号分隔").Disabled(p.job.busy)
	p.editorActions("保存参数", warning, save)
}

func (p *categoryPage) editorActions(action string, warning *ui.Signal[string], save func()) {
	ui.Show(func() bool { return warning.Get() != "" }, func() { ui.Text(warning).Style(s.TextColor(s.Palette.Danger)) })
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(p.job.busy).OnClick(p.dismiss)
		ui.PrimaryButton(action).Style(primary).Disabled(p.job.busy).OnClick(save)
	})
}
