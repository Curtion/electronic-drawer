package main

import (
	"context"
	"fmt"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type libraryPage struct {
	service *drawer.Service
	results *ui.Async[[]drawer.SearchResult]
	job     *task
	edit    *ui.Signal[*componentForm]
	remove  *ui.Signal[*drawer.SearchResult]
	message *ui.Signal[string]
}

func (a *app) library() {
	words, stock := ui.NewSignal(""), ui.NewSignal(0)
	categories, results := a.lookup(func() drawer.SearchQuery {
		return drawer.SearchQuery{Keywords: words.Get()}
	})
	cats, matches := liveData(categories), liveData(results)
	p := &libraryPage{service: a.service, results: results, job: newTask(), edit: ui.NewSignal[*componentForm](nil),
		remove: ui.NewSignal[*drawer.SearchResult](nil), message: ui.NewSignal("")}
	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(s.Gap(16)).Children(func() {
			ui.Text("元器件库").Style(heading)
			ui.SearchField(words).Placeholder("搜索型号、封装、主值或立创编号，多个词用空格分隔").Label("搜索元器件库").Style(s.Grow(1), s.MinWidth(0), s.Height(36))
			ui.Button("刷新").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() { p.message.Set(""); ui.Refresh(categories); ui.Refresh(results) })
		})
		ui.Row().Children(func() {
			ui.Segmented(stock, "全部", "仅在盒", "仅 0 格未入盒").Label("在盒状态")
		})
		ui.Show(func() bool { return p.message.Get() != "" }, func() { ui.Text(p.message).Style(s.TextColor(s.Palette.Danger)) })
		ui.Dynamic(func() {
			if categories.Err() != nil {
				ui.Text("无法读取分类，请检查网络后刷新").Style(s.TextColor(s.Palette.Danger))
				return
			}
			if err := results.Err(); err != nil {
				ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger))
				return
			}
			byID := map[int64]drawer.Category{}
			for _, c := range cats.Get() {
				byID[c.ID] = c
			}
			scope := stock.Get()
			var rows []drawer.SearchResult
			for _, row := range matches.Get() {
				inBox := len(row.Locations) > 0
				if scope == 0 || (scope == 1) == inBox {
					rows = append(rows, row)
				}
			}
			ui.Text(fmt.Sprintf("找到 %d 项", len(rows))).Style(subheading)
			if len(rows) == 0 {
				ui.Text("没有匹配的元器件").Style(muted)
				return
			}
			ui.ScrollView().Style(s.MinHeight(0), s.Gap(10)).Children(func() {
				for _, row := range rows {
					a.resultCard(row, byID[row.CategoryID], func() {
						ui.Button("编辑").Disabled(p.job.busy).OnClick(func() { p.startEdit(row.Component) })
						ui.Button("删除").Style(s.TextColor(s.Palette.Danger)).Disabled(p.job.busy).OnClick(func() { p.remove.Set(&row) })
					})
				}
			})
		})
	})
	ui.DialogFor(p.edit, p.editor)
	ui.DialogFor(p.remove, p.confirmDelete)
}

func (p *libraryPage) startEdit(c drawer.Component) {
	p.message.Set("")
	run(p.job, func(ctx context.Context) (componentCatalog, error) {
		return loadComponentCatalog(ctx, p.service)
	}, func(catalog componentCatalog, err error) {
		if err != nil {
			p.message.Set("无法读取分类与封装，请检查网络后重试")
			return
		}
		p.edit.Set(newComponentForm(&catalog, c))
	})
}

func (p *libraryPage) editor(f *componentForm, panel ui.Element) {
	panel.Style(s.Width(470), s.MaxHeight(610), s.Background(surface), s.Padding(20), s.Gap(14))
	ui.Text("编辑元器件").Style(heading)
	if len(f.original.SlotIDs) > 1 {
		sharedNotice(f.original)
	}
	warning := ui.NewSignal("")
	save := func() {
		draft := f.draft()
		warning.Set("")
		run(p.job, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, p.service.UpdateComponent(ctx, draft)
		}, func(_ struct{}, err error) {
			if err != nil {
				warning.Set(err.Error())
				return
			}
			p.edit.Set(nil)
			ui.Refresh(p.results)
		})
	}
	ui.ScrollView().Style(s.MinHeight(0), s.Gap(10), s.Padding(0, 6, 0, 0)).Children(func() { f.fields(save) })
	ui.Show(func() bool { return warning.Get() != "" }, func() { ui.Text(warning).Style(s.TextColor(s.Palette.Danger)) })
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() { p.edit.Set(nil) })
		ui.PrimaryButton("保存规格").Style(primary).Disabled(p.job.busy).OnClick(save)
	})
}

func (p *libraryPage) confirmDelete(row *drawer.SearchResult, panel ui.Element) {
	panel.Style(s.Width(460), s.Background(surface), s.Padding(20), s.Gap(14))
	ui.Text("彻底删除元器件？").Style(heading)
	ui.ScrollView().Style(s.MaxHeight(300), s.Gap(10)).Children(func() {
		ui.Text(componentSummary(row.Component)).Style(subheading, s.BreakAll(true))
		if n := len(row.Locations); n > 0 {
			ui.Text(fmt.Sprintf("将清空以下 %d 个格子的元器件和数量", n)).Style(s.TextColor(s.Palette.Danger))
			for _, loc := range row.Locations {
				quantity := "数量未记录"
				if loc.Quantity != nil {
					quantity = fmt.Sprintf("数量 %d", *loc.Quantity)
				}
				ui.Text(loc.BoxName + " · " + loc.Coordinate() + "  ·  " + quantity).Style(s.BreakAll(true))
			}
		}
	})
	ui.Text("此操作无法撤销。").Style(muted)
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).OnClick(func() { p.remove.Set(nil) })
		ui.Button("确认删除").Style(s.Height(34), s.TextColor(s.Palette.Danger)).OnClick(func() {
			p.message.Set("")
			p.remove.Set(nil)
			run(p.job, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, p.service.ConfirmDeleteComponent(ctx, *row)
			}, func(_ struct{}, err error) {
				if err != nil {
					p.message.Set(err.Error())
					return
				}
				ui.Refresh(p.results)
			})
		})
	})
}
