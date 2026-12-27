package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/value"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var kindLabels = map[string]string{
	"": "自动", value.Resistance: "阻值", value.Capacitance: "容值", value.Inductance: "感值",
	value.Frequency: "频率", value.Voltage: "电压", value.Current: "电流",
}

type searchForm struct {
	dimension, active       *ui.Signal[string]
	history                 *ui.Signal[bool]
	words                   *ui.Signal[string]
	tags                    *ui.Signal[[]string]
	minimum, maximum, order *ui.Signal[string]
	editingRange            *ui.Signal[bool]
	choices                 *ui.Signal[map[string][]string]
}

func (f searchForm) clearAll() {
	f.words.Set("")
	f.history.Set(false)
	f.tags.Set(nil)
	f.choices.Set(map[string][]string{})
	f.dimension.Set("")
	f.clearRange()
}

func (f searchForm) clearRange() {
	f.minimum.Set("")
	f.maximum.Set("")
	f.order.Set("默认排序")
}

func (f searchForm) query() drawer.SearchQuery {
	attrs := maps.Clone(f.choices.Get())
	packages := attrs[""]
	delete(attrs, "")
	q := drawer.SearchQuery{Dimension: f.dimension.Get(), Tags: f.tags.Get(), Keywords: f.words.Get(), Packages: packages, Attributes: attrs, InBoxOnly: !f.history.Get(),
		Minimum: f.minimum.Get(), Maximum: f.maximum.Get()}
	switch f.order.Get() {
	case "主值升序":
		q.Order = drawer.Ascending
	case "主值降序":
		q.Order = drawer.Descending
	}
	return q
}

// Async keeps only the error on rejection. Preserve the dimension of the
// new matches even when the old range has units that no longer apply.
type rangeError struct {
	error
	dimension string
}

func searchComponents(service *drawer.Service, query func() drawer.SearchQuery) *ui.Async[drawer.SearchResults] {
	return ui.NewAsyncFunc(query, func(ctx context.Context, q drawer.SearchQuery) (drawer.SearchResults, error) {
		if q.Keywords != "" || q.Minimum != "" || q.Maximum != "" {
			select {
			case <-ctx.Done():
				return drawer.SearchResults{}, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		results, err := service.Search(ctx, q)
		if err != nil && (results.Dimension != "" || err == drawer.ErrDimensionRequired) {
			err = rangeError{err, results.Dimension}
		}
		return results, err
	}, nil)
}

type searchModal struct {
	row              drawer.SearchResult
	canReturnDetails bool
	form             *ui.Signal[*componentForm]
	warning          *ui.Signal[string]
}

type searchPage struct {
	app     *app
	service *drawer.Service
	results *ui.Async[drawer.SearchResults]
	opts    *ui.Async[drawer.FilterOptions]
	job     *task
	modal   *ui.Signal[*searchModal]
	message *ui.Signal[string]
}

func (a *app) search() {
	f := searchForm{
		dimension: ui.NewSignal(""), active: ui.NewSignal(""),
		history: ui.NewSignal(false), words: ui.NewSignal(""),
		tags:    ui.NewSignalFunc([]string{}, slices.Equal[[]string]),
		choices: ui.NewSignalFunc(map[string][]string{}, nil),
		minimum: ui.NewSignal(""), maximum: ui.NewSignal(""), order: ui.NewSignal("默认排序"),
		editingRange: ui.NewSignal(false),
	}
	service := a.service
	results := searchComponents(service, f.query)
	// Keep the last valid dimension visible while the user corrects a range.
	ui.Watch(func() string {
		// A refresh can change the inferred dimension. Keep the focused
		// input mounted until the user leaves the range editor.
		if f.editingRange.Get() {
			return f.active.Peek()
		}
		if err := results.Err(); err != nil {
			if invalid, ok := err.(rangeError); ok {
				return invalid.dimension
			}
			return f.active.Peek()
		}
		return results.Get().Dimension
	}, func(kind, previous string) {
		if previous != "" && kind != previous {
			f.clearRange()
		}
		f.active.Set(kind)
	})
	opts := ui.NewAsyncFunc(f.tags.Get, func(ctx context.Context, selected []string) (drawer.FilterOptions, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return service.FilterOptions(ctx, selected)
	}, slices.Equal[[]string])
	p := &searchPage{
		app:     a,
		service: service,
		results: results,
		opts:    opts,
		job:     newTask(),
		modal:   ui.NewSignal[*searchModal](nil),
		message: ui.NewSignal(""),
	}
	ready := func() bool { return p.modal.Get() == nil && !p.job.busy.Get() }
	a.onHTTPWrite(ready, func() { ui.RefreshCoalesced(results); ui.RefreshCoalesced(opts) })
	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text("检索与筛选").Style(heading)
			ui.SearchField(f.words).Placeholder("搜索型号、主值、封装或标签…").Label("全局搜索").Style(s.Grow(1), s.MinWidth(0), s.Height(36))
			refreshIconButton(p.job.busy, func() { p.message.Set(""); ui.Refresh(results); ui.Refresh(opts) })
		})
		ui.Show(func() bool { return p.message.Get() != "" }, func() {
			ui.Text(p.message).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
		})
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Gap(14)).Children(func() {
			f.filters(opts, ready)
			p.searchResults(f, ready)
		})
	})

	// Refuse dismissing dialogs while a database mutation or catalog read is in flight.
	ui.Watch(p.modal.Get, func(cur, prev *searchModal) {
		if cur == nil && prev != nil && p.job.busy.Peek() {
			p.modal.Set(prev)
		}
	})
	ui.DialogFor(p.modal, p.dialog)
}

func (f searchForm) filters(opts *ui.Async[drawer.FilterOptions], ready func() bool) {
	options := liveData(opts, ready)
	ui.Column().Style(panel, s.Width(216), s.Padding(14), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text("筛选").Style(subheading)
			ui.Spacer()
			ui.ButtonBase().Label("清空筛选").Style(s.TextColor(accent), s.Padding(4, 6), s.Radius(4), s.Hover(s.Background(tint))).OnClick(f.clearAll).Children(func() {
				ui.Text("清空筛选").Style(s.FontSize(12.5))
			})
		})
		// Keep the full drag target in the panel padding, clear of the filters.
		trackWidth := scrollbar.TrackWidth
		ui.ScrollView().Style(s.Gap(14), s.MinHeight(0), s.MarginRight(-trackWidth), s.PaddingRight(trackWidth)).Children(func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("标签").Style(muted)
				ui.MultiSelect(f.tags, func() []string {
					var names []string
					for _, tag := range opts.Peek().Tags {
						if tag.ComponentCount > 0 {
							names = append(names, tag.Name)
						}
					}
					return includeSelected(names, f.tags.Peek())
				}).Label("筛选标签").Placeholder("全部").Style(inputStyle)
			})
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("主值量纲").Style(muted)
				kinds := append([]string{""}, value.Dimensions()...)
				ui.SelectNamed(f.dimension, kinds, func(kind string) string { return kindLabels[kind] }).
					Label("主值量纲").Style(inputStyle).OnChange(f.clearRange)
			})
			ui.DynamicOn(f.active.Get, func(kind string) {
				if kind == "" {
					return
				}
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Text("主值区间 · " + kindLabels[kind]).Style(muted)
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.TextInput(f.minimum).Placeholder("下限").Label("主值下限").OnFocus(f.editingRange.Set).Style(s.Grow(1), s.MinWidth(0), s.Height(32))
						ui.Text("–").Style(muted)
						ui.TextInput(f.maximum).Placeholder("上限").Label("主值上限").OnFocus(f.editingRange.Set).Style(s.Grow(1), s.MinWidth(0), s.Height(32))
					})
				})
			})
			ui.Dynamic(func() {
				if opts.Err() != nil {
					ui.Text("无法读取筛选项").Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
					return
				}
				data := options.Get()
				choices := maps.Clone(data.Attributes)
				choices[""] = data.Packages
				for key, selected := range f.choices.Get() {
					choices[key] = includeSelected(choices[key], selected)
				}
				f.choicesRow("", "封装", choices[""])
				delete(choices, "")
				for _, key := range slices.Sorted(maps.Keys(choices)) {
					f.choicesRow(key, key, choices[key])
				}
			})
		})
	})
}

// Keep filters removable even when the new tag scope has no matching values.
func includeSelected(values, selected []string) []string {
	values = slices.Clip(values)
	for _, v := range selected {
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	return values
}

func (f searchForm) choicesRow(key, label string, values []string) {
	if len(values) == 0 {
		return
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(muted, s.BreakAll(true))
		ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
			for _, v := range values {
				ui.ButtonBase().Label(label+" "+v).Selected(func() bool { return slices.Contains(f.choices.Get()[key], v) }).
					Style(s.Radius(5), s.Padding(4, 9), s.Background(recessed), s.BorderWidth(1), s.BorderColor(line),
						s.Hover(s.BorderColor(tintBorder)), s.Checked(s.Background(tint), s.TextColor(accent), s.BorderColor(accent))).
					OnClick(func() {
						selections := maps.Clone(f.choices.Peek())
						selected := slices.Clone(selections[key])
						if i := slices.Index(selected, v); i < 0 {
							selections[key] = append(selected, v)
						} else {
							selections[key] = slices.Delete(selected, i, i+1)
							if len(selections[key]) == 0 {
								delete(selections, key)
							}
						}
						f.choices.Set(selections)
					}).Children(func() { ui.Text(v).Style(s.FontSize(12.5), s.BreakAll(true)) })
			}
		})
	})
}

func (p *searchPage) searchResults(f searchForm, ready func() bool) {
	matches := liveData(p.results, ready)
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Height(32), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				if p.results.Err() == nil {
					ui.Text(fmt.Sprintf("找到 %d 项", len(matches.Get().Rows))).Style(subheading)
				}
			})
			ui.Spacer()
			ui.Checkbox(f.history, "包含未入盒")
			ui.Show(func() bool { return f.active.Get() != "" }, func() {
				ui.Select(f.order, []string{"默认排序", "主值升序", "主值降序"}).Label("主值排序").Style(s.Width(116), s.MinWidth(0), s.Height(32))
			})
		})
		ui.Dynamic(func() {
			if err := p.results.Err(); err != nil {
				ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
				return
			}
			rows := matches.Get().Rows
			if len(rows) == 0 {
				filtered := f.words.Get() != "" || f.dimension.Get() != "" || f.minimum.Get() != "" || f.maximum.Get() != "" || len(f.tags.Get()) > 0 || len(f.choices.Get()) > 0
				ui.Column().Style(panel, s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
					ui.Icon(boxGlyph).Style(s.Width(40), s.Height(40), s.TextColor(accent))
					if filtered {
						controlButton("清空筛选", nil, secondaryBtn).OnClick(f.clearAll)
						return
					}
					controlButton("前往元件盒", boxGlyph, primary).OnClick(func() { p.app.page.Set(pageBoxes) })
				})
				return
			}
			trackWidth := scrollbar.TrackWidth
			ui.ScrollView().Style(s.MinHeight(0), s.Gap(8), s.MarginRight(-trackWidth), s.PaddingRight(trackWidth)).Children(func() {
				for _, row := range rows {
					item := row
					p.app.resultCard(item, func() {
						actionButton("详情", eyeGlyph, secondaryBtn).Disabled(p.job.busy).OnClick(func() { p.inspect(item) })
						actionButton("编辑", editGlyph, accentBtn).Disabled(p.job.busy).OnClick(func() { p.startEdit(item) })
					})
				}
			})
		})
	})
}

func (p *searchPage) inspect(row drawer.SearchResult) {
	p.message.Set("")
	p.modal.Set(&searchModal{
		row:              row,
		canReturnDetails: true,
		form:             ui.NewSignal[*componentForm](nil),
		warning:          ui.NewSignal(""),
	})
}

func (p *searchPage) startEdit(row drawer.SearchResult) {
	p.message.Set("")
	run(p.job, func(ctx context.Context) (componentCatalog, error) {
		return loadComponentCatalog(ctx, p.service)
	}, func(catalog componentCatalog, err error) {
		if err != nil {
			p.message.Set("无法读取标签与参数")
			return
		}
		p.modal.Set(&searchModal{
			row:     row,
			form:    ui.NewSignal(newComponentForm(&catalog, row.Component)),
			warning: ui.NewSignal(""),
		})
	})
}

func (p *searchPage) editFromDetails(m *searchModal) {
	m.warning.Set("")
	run(p.job, func(ctx context.Context) (componentCatalog, error) {
		return loadComponentCatalog(ctx, p.service)
	}, func(catalog componentCatalog, err error) {
		if err != nil {
			m.warning.Set("无法读取标签与参数")
			return
		}
		if p.modal.Peek() == m {
			m.form.Set(newComponentForm(&catalog, m.row.Component))
		}
	})
}

func (p *searchPage) dialog(m *searchModal, dialog ui.Element) {
	title := func() string {
		if m.form.Get() != nil {
			return "编辑规格"
		}
		return "元器件详情"
	}
	dialog.Style(s.Width(540), s.MaxHeight(680), s.Padding(18), s.Gap(12), s.Background(surface))
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(heading)
		ui.Spacer()
		closeButton(p.job.busy.Get, func() { p.modal.Set(nil) })
	})
	ui.Divider()
	ui.DynamicOn(m.form.Get, func(f *componentForm) {
		if f == nil {
			p.detailBody(m)
			return
		}
		p.editBody(m, f)
	})
}

func (p *searchPage) detailBody(m *searchModal) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(14)).Children(func() {
		componentDetailsContent(m.row.Component, p.app.openURL)
		ui.Divider()
		p.app.locationChips(m.row, p.job.busy, func() { p.modal.Set(nil) })
	})
	ui.Show(func() bool { return m.warning.Get() != "" }, func() {
		ui.Text(m.warning).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
	})
	ui.Divider()
	ui.Row().Style(s.Gap(10), s.Justify(s.End), s.NoShrink(true)).Children(func() {
		controlButton("关闭", nil, secondaryBtn).Disabled(p.job.busy).OnClick(func() { p.modal.Set(nil) })
		controlButton("编辑规格", editGlyph, primary).Disabled(p.job.busy).OnClick(func() { p.editFromDetails(m) })
	})
}

func (p *searchPage) editBody(m *searchModal, f *componentForm) {
	if len(f.original.SlotIDs) > 1 {
		sharedNotice(f.original)
	}
	save := func() {
		draft, ok := f.draft(m.warning)
		if !ok {
			return
		}
		m.warning.Set("")
		run(p.job, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, p.service.UpdateComponent(ctx, draft)
		}, func(_ struct{}, err error) {
			if err != nil {
				m.warning.Set(err.Error())
				return
			}
			p.modal.Set(nil)
			ui.Refresh(p.results)
			ui.Refresh(p.opts)
		})
	}
	cancel := func() {
		if m.canReturnDetails {
			m.warning.Set("")
			m.form.Set(nil)
			return
		}
		p.modal.Set(nil)
	}
	ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Gap(10), s.Padding(0, 6, 0, 0)).Children(func() { f.fields(save) })
	ui.Show(func() bool { return m.warning.Get() != "" }, func() {
		ui.Text(m.warning).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
	})
	ui.Divider()
	ui.Row().Style(s.Gap(10), s.Justify(s.End), s.NoShrink(true)).Children(func() {
		controlButton("取消", nil, secondaryBtn).Disabled(p.job.busy).OnClick(cancel)
		controlButton("保存规格", nil, primary).Disabled(p.job.busy).OnClick(save)
	})
}
