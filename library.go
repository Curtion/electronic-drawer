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
	results *ui.Async[drawer.SearchResults]
	job     *task
	edit    *ui.Signal[*componentForm]
	remove  *ui.Signal[*drawer.SearchResult]
	message *ui.Signal[string]
}

func (a *app) library() {
	words, stock := ui.NewSignal(""), ui.NewSignal(0)
	results := searchComponents(a.service, func() drawer.SearchQuery {
		return drawer.SearchQuery{Keywords: words.Get()}
	})
	p := &libraryPage{service: a.service, results: results, job: newTask(), edit: ui.NewSignal[*componentForm](nil),
		remove: ui.NewSignal[*drawer.SearchResult](nil), message: ui.NewSignal("")}
	ready := func() bool { return p.edit.Get() == nil && p.remove.Get() == nil && !p.job.busy.Get() }
	matches := liveData(results, ready)
	a.onHTTPWrite(ready, func() { ui.RefreshCoalesced(results) })
	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text("元器件库").Style(heading)
			ui.SearchField(words).Placeholder("搜索型号、主值、封装或立创编号…").Label("搜索元器件库").Style(s.Grow(1), s.MinWidth(0), s.Height(36))
			refreshIconButton(p.job.busy, func() { p.message.Set(""); ui.Refresh(results) })
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Segmented(stock, "全部", "在盒", "未入盒").Label("在盒状态")
		})
		ui.Show(func() bool { return p.message.Get() != "" }, func() { ui.Text(p.message).Style(s.TextColor(s.Palette.Danger), s.FontSize(13)) })
		ui.Dynamic(func() {
			if err := results.Err(); err != nil {
				ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
				return
			}
			scope := stock.Get()
			var rows []drawer.SearchResult
			for _, row := range matches.Get().Rows {
				inBox := len(row.Locations) > 0
				if scope == 0 || (scope == 1) == inBox {
					rows = append(rows, row)
				}
			}
			ui.Text(fmt.Sprintf("找到 %d 项", len(rows))).Style(subheading)
			if len(rows) == 0 {
				return
			}
			trackWidth := scrollbar.TrackWidth
			ui.ScrollView().Style(s.MinHeight(0), s.Gap(8), s.MarginRight(-trackWidth), s.PaddingRight(trackWidth)).Children(func() {
				for _, row := range rows {
					item := row
					a.resultCard(item, func() {
						actionButton("编辑", editGlyph, accentBtn).Disabled(p.job.busy).OnClick(func() { p.startEdit(item.Component) })
						actionButton("删除", trashGlyph, dangerBtn).Disabled(p.job.busy).OnClick(func() { p.remove.Set(&item) })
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
			p.message.Set("无法读取标签与参数")
			return
		}
		p.edit.Set(newComponentForm(&catalog, c))
	})
}

func (p *libraryPage) editor(f *componentForm, dialog ui.Element) {
	dialog.Style(s.Width(500), s.MaxHeight(640), s.Background(surface), s.Padding(20), s.Gap(14))
	ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text("编辑规格").Style(heading)
		ui.Spacer()
		closeButton(p.job.busy.Get, func() { p.edit.Set(nil) })
	})
	if len(f.original.SlotIDs) > 1 {
		sharedNotice(f.original)
	}
	warning := ui.NewSignal("")
	save := func() {
		draft, ok := f.draft(warning)
		if !ok {
			return
		}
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
	ui.Show(func() bool { return warning.Get() != "" }, func() { ui.Text(warning).Style(s.TextColor(s.Palette.Danger), s.FontSize(13)) })
	ui.Divider()
	ui.Row().Style(s.Gap(10), s.Justify(s.End), s.NoShrink(true)).Children(func() {
		controlButton("取消", nil, secondaryBtn).Disabled(p.job.busy).OnClick(func() { p.edit.Set(nil) })
		controlButton("保存规格", nil, primary).Disabled(p.job.busy).OnClick(save)
	})
}

func (p *libraryPage) confirmDelete(row *drawer.SearchResult, dialog ui.Element) {
	dialog.Style(s.Width(460), s.Background(surface), s.Padding(20), s.Gap(14))
	ui.Text("彻底删除元器件？").Style(heading)
	ui.ScrollView().Style(s.MaxHeight(300), s.Gap(8)).Children(func() {
		ui.Text(componentSummary(row.Component)).Style(subheading, s.BreakAll(true))
		if n := len(row.Locations); n > 0 {
			ui.Text(fmt.Sprintf("将清空以下 %d 个格子", n)).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
			for _, loc := range row.Locations {
				location := loc.BoxName + " · " + loc.Coordinate()
				if loc.Quantity != nil {
					location += fmt.Sprintf("  ·  ×%d", *loc.Quantity)
				}
				ui.Text(location).Style(s.Background(recessed), s.Radius(5), s.Padding(6, 10), s.FontSize(13), s.BreakAll(true))
			}
		}
	})
	ui.Text("此操作无法撤销").Style(muted)
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		controlButton("取消", nil, secondaryBtn).OnClick(func() { p.remove.Set(nil) })
		controlButton("确认删除", trashGlyph, dangerSolid).OnClick(func() {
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
