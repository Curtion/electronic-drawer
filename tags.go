package main

import (
	"context"
	"fmt"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type tagPage struct {
	service *drawer.Service
	rows    *ui.Async[[]drawer.Tag]
	job     *task
	edit    *ui.Signal[*tagDialog]
}

type tagAction int

const (
	createTag tagAction = iota
	renameTag
	mergeTags
	deleteTag
)

type tagDialog struct {
	tag    drawer.Tag
	action tagAction
}

func (a *app) tags() {
	p := &tagPage{service: a.service, job: newTask(), edit: ui.NewSignal[*tagDialog](nil)}
	p.rows = ui.NewAsync[bool](nil, func(ctx context.Context, _ bool) ([]drawer.Tag, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return p.service.Tags(ctx)
	})
	ready := func() bool { return p.edit.Get() == nil && !p.job.busy.Get() }
	tags := liveData(p.rows, ready)
	a.onHTTPWrite(ready, func() { ui.RefreshCoalesced(p.rows) })
	ui.Column().Style(pageStyle).Children(func() {
		pageHeader("标签", func() {
			ui.ButtonBase().Label("刷新").Tooltip("刷新").Style(
				s.Height(34), s.Width(34), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.Background(surface), s.BorderWidth(1), s.BorderColor(line), s.TextColor(s.Palette.TextMuted),
				s.Hover(s.Background(recessed), s.TextColor(s.Palette.Text)),
			).OnClick(func() { ui.Refresh(p.rows) }).Children(func() {
				ui.Icon(refreshGlyph).Style(s.Width(16), s.Height(16))
			})
			ui.PrimaryButton("新建标签").Style(primary).Disabled(p.job.busy).OnClick(func() { p.edit.Set(&tagDialog{action: createTag}) })
		})
		ui.Column().Style(panel, s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Row().Style(s.Padding(12, 20), s.Gap(12)).Children(func() {
				ui.Text("名称").Style(subheading, s.Grow(1))
				ui.Text("关联元器件").Style(muted, s.Width(160))
				ui.Text("操作").Style(muted, s.Width(220), s.TextAlign(s.End))
			})
			ui.Divider()
			ui.ScrollView().Style(s.MinHeight(0), s.Padding(0, 20)).Children(func() {
				ui.Dynamic(func() {
					if p.rows.Err() != nil {
						ui.Text("无法读取标签").Style(s.TextColor(s.Palette.Danger), s.Padding(16, 0))
						return
					}
					rows := tags.Get()
					for i := len(rows) - 1; i >= 0; i-- {
						p.row(rows[i], len(rows) > 1)
						if i > 0 {
							ui.Divider()
						}
					}
				})
			})
		})
	})
	ui.DialogFor(p.edit, p.editor)
}

func (p *tagPage) row(tag drawer.Tag, canMerge bool) {
	ui.Row().Style(s.Padding(10, 0), s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(tag.Name).Style(subheading, s.FontSize(14.5), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
		ui.Text(fmt.Sprintf("%d 个元器件", tag.ComponentCount)).Style(muted, s.Width(160))
		ui.Row().Style(s.Width(220), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("重命名").Label("重命名 " + tag.Name).Disabled(p.job.busy).OnClick(func() { p.edit.Set(&tagDialog{tag, renameTag}) })
			ui.Button("合并").Label("合并 " + tag.Name).Disabled(func() bool { return !canMerge || p.job.busy.Get() }).OnClick(func() { p.edit.Set(&tagDialog{tag, mergeTags}) })
			ui.Button("删除").Label("删除 " + tag.Name).Style(s.TextColor(s.Palette.Danger)).Disabled(p.job.busy).OnClick(func() { p.edit.Set(&tagDialog{tag, deleteTag}) })
		})
	})
}

func (p *tagPage) editor(d *tagDialog, box ui.Element) {
	title := [...]string{createTag: "新建标签", renameTag: "重命名标签", mergeTags: "合并标签", deleteTag: "删除标签"}[d.action]
	box.Label(title).Style(s.Width(420), s.Padding(20), s.Gap(14), s.Background(surface))
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(heading)
		ui.Spacer()
		closeButton(p.job.busy.Get, func() { p.edit.Set(nil) })
	})
	tag := d.tag
	warning := ui.NewSignal("")
	submit := func(write func(context.Context) error) {
		warning.Set("")
		run(p.job, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, write(ctx)
		}, func(_ struct{}, err error) {
			if err == drawer.ErrTagMergeChanged {
				ui.Current().Toast(err.Error())
			} else if err != nil {
				warning.Set(err.Error())
				return
			}
			p.edit.Set(nil)
			ui.Refresh(p.rows)
		})
	}
	var save func()
	action := "保存标签"
	switch d.action {
	case deleteTag:
		action = "确认删除"
		if tag.ComponentCount > 0 {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(fmt.Sprintf("将从 %d 个元器件移除「%s」", tag.ComponentCount, tag.Name)).Style(s.FontSize(13.5), s.BreakAll(true))
				ui.Text("元器件本身会保留").Style(muted)
			})
		} else {
			ui.Text(fmt.Sprintf("将删除「%s」", tag.Name)).Style(s.FontSize(13.5), s.BreakAll(true))
		}
		save = func() {
			submit(func(ctx context.Context) error { return p.service.ConfirmDeleteTag(ctx, tag) })
		}
	case mergeTags:
		action = "确认合并"
		notice := fmt.Sprintf("合并后将删除「%s」", tag.Name)
		if tag.ComponentCount > 0 {
			notice = fmt.Sprintf("合并后将删除「%s」（%d 个元器件）", tag.Name, tag.ComponentCount)
		}
		ui.Text(notice).Style(muted, s.BreakAll(true))
		var names []string
		targets := map[string]drawer.Tag{}
		for _, other := range p.rows.Peek() {
			if other.ID != tag.ID {
				names = append(names, other.Name)
				targets[other.Name] = other
			}
		}
		target := ui.NewSignal("")
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text("目标标签").Style(s.FontSize(13))
			ui.Combobox(target, names).Placeholder("输入或选择").Label("目标标签").Style(inputStyle).Disabled(p.job.busy)
		})
		save = func() {
			selected, ok := targets[target.Peek()]
			if !ok {
				warning.Set("请选择目标标签")
				return
			}
			submit(func(ctx context.Context) error { return p.service.ConfirmMergeTags(ctx, tag, selected) })
		}
	default:
		name := ui.NewSignal(tag.Name)
		save = func() {
			input := name.Peek()
			submit(func(ctx context.Context) error {
				if d.action == renameTag {
					return p.service.RenameTag(ctx, tag.ID, input)
				}
				_, err := p.service.CreateTag(ctx, input)
				return err
			})
		}
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text("名称").Style(s.FontSize(13))
			ui.TextInput(name).OnSubmit(save).Label("名称").Style(inputStyle).Disabled(p.job.busy)
		})
	}
	ui.Show(func() bool { return warning.Get() != "" }, func() { ui.Text(warning).Style(s.TextColor(s.Palette.Danger), s.FontSize(13)) })
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() { p.edit.Set(nil) })
		if d.action == deleteTag {
			ui.Button(action).Style(s.Height(34), s.TextColor(s.Palette.Danger)).Disabled(p.job.busy).OnClick(save)
		} else {
			ui.PrimaryButton(action).Style(primary).Disabled(p.job.busy).OnClick(save)
		}
	})
}
