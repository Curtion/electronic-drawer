package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type searchForm struct {
	history                 *ui.Signal[bool]
	words, family, child    *ui.Signal[string]
	minimum, maximum, order *ui.Signal[string]
	choices                 *ui.Signal[map[string][]string]
}

func (f searchForm) clearCategoryFilters() {
	f.choices.Set(map[string][]string{})
	f.minimum.Set("")
	f.maximum.Set("")
	f.order.Set("默认排序")
}

func (f searchForm) categoryID() int64 {
	key := f.child.Get()
	if key == "" {
		key = f.family.Get()
	}
	id, _ := strconv.ParseInt(key, 10, 64)
	return id
}

func (f searchForm) query() drawer.SearchQuery {
	attrs := maps.Clone(f.choices.Get())
	packages := attrs[""]
	delete(attrs, "")
	q := drawer.SearchQuery{CategoryID: f.categoryID(), Keywords: f.words.Get(), Packages: packages, Attributes: attrs, InBoxOnly: !f.history.Get(),
		Minimum: f.minimum.Get(), Maximum: f.maximum.Get()}
	switch f.order.Get() {
	case "主值升序":
		q.Order = drawer.Ascending
	case "主值降序":
		q.Order = drawer.Descending
	}
	return q
}

func (a *app) lookup(query func() drawer.SearchQuery) (*ui.Async[[]drawer.Category], *ui.Async[[]drawer.SearchResult]) {
	service := a.service
	categories := ui.NewAsync[bool](nil, func(ctx context.Context, _ bool) ([]drawer.Category, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return service.Categories(ctx)
	})
	return categories, searchComponents(service, query)
}

func searchComponents(service *drawer.Service, query func() drawer.SearchQuery) *ui.Async[[]drawer.SearchResult] {
	return ui.NewAsyncFunc(query, func(ctx context.Context, q drawer.SearchQuery) ([]drawer.SearchResult, error) {
		if q.Keywords != "" || q.Minimum != "" || q.Maximum != "" {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return service.Search(ctx, q)
	}, nil)
}

func (a *app) search() {
	f := searchForm{words: ui.NewSignal(""), family: ui.NewSignal(""), child: ui.NewSignal(""), choices: ui.NewSignalFunc(map[string][]string{}, nil),
		minimum: ui.NewSignal(""), maximum: ui.NewSignal(""), order: ui.NewSignal("默认排序"), history: ui.NewSignal(false)}
	categories, results := a.lookup(f.query)
	catRows := liveData(categories)
	service := a.service
	opts := ui.NewAsync(f.categoryID, func(ctx context.Context, id int64) (drawer.FilterOptions, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return service.FilterOptions(ctx, id)
	})
	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(s.Gap(16)).Children(func() {
			ui.Text("检索与筛选").Style(heading)
			ui.SearchField(f.words).Placeholder("搜索型号、封装、主值或立创编号，多个词用空格分隔").Label("全局搜索").Style(s.Grow(1), s.MinWidth(0), s.Height(36))
			ui.Button("刷新").Style(s.Height(34)).OnClick(func() { ui.Refresh(categories); ui.Refresh(results); ui.Refresh(opts) })
		})
		ui.Dynamic(func() {
			if categories.Err() != nil {
				ui.Text("无法读取分类，请检查网络后刷新").Style(s.TextColor(s.Palette.Danger))
				return
			}
			cats := catRows.Get()
			byID := map[int64]drawer.Category{}
			for _, c := range cats {
				byID[c.ID] = c
			}
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Gap(16)).Children(func() {
				f.filters(opts, cats, byID)
				a.searchResults(f, results, byID)
			})
		})
	})
}

func (f searchForm) filters(opts *ui.Async[drawer.FilterOptions], cats []drawer.Category, byID map[int64]drawer.Category) {
	options := liveData(opts)
	ui.Column().Style(panel, s.Width(224), s.Padding(14), s.Gap(12)).Children(func() {
		ui.Row().Children(func() {
			ui.Text("筛选条件").Style(subheading)
			ui.Spacer()
			ui.ButtonBase().Label("清空筛选").Style(s.TextColor(accent), s.Padding(4, 6), s.Radius(4), s.Hover(s.Background(tint))).OnClick(func() {
				f.words.Set("")
				f.history.Set(false)
				f.family.Set("")
				f.child.Set("")
				f.clearCategoryFilters()
			}).Children(func() { ui.Text("清空筛选").Style(s.FontSize(13)) })
		})
		ui.ScrollView().Style(s.Gap(14), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Text("分类").Style(muted)
				selectCategory := func(label string, field *ui.Signal[string], parentID int64) {
					ids := []string{""}
					names := map[string]string{"": "全部" + label}
					for _, cat := range cats {
						if cat.ParentID == parentID {
							id := strconv.FormatInt(cat.ID, 10)
							names[id] = cat.Name
							ids = append(ids, id)
						}
					}
					ui.SelectNamed(field, ids, func(id string) string { return names[id] }).Label(label).Style(inputStyle).OnChange(func() {
						if parentID == 0 {
							f.child.Set("")
						}
						f.clearCategoryFilters()
					})
				}
				selectCategory("大类", f.family, 0)
				ui.DynamicOn(f.family.Get, func(key string) {
					if key != "" {
						id, _ := strconv.ParseInt(key, 10, 64)
						selectCategory("子类", f.child, id)
					}
				})
			})
			ui.DynamicOn(f.categoryID, func(id int64) {
				if kind := byID[id].DefaultKind; kind != "" {
					ui.Column().Style(s.Gap(7)).Children(func() {
						ui.Text("主值区间 · " + kindLabels[kind]).Style(muted)
						ui.Row().Style(s.Gap(6)).Children(func() {
							ui.TextInput(f.minimum).Placeholder("下限").Label("主值下限").Style(s.Width(84), s.MinWidth(0), s.Height(32))
							ui.Text("至").Style(muted)
							ui.TextInput(f.maximum).Placeholder("上限").Label("主值上限").Style(s.Width(84), s.MinWidth(0), s.Height(32))
						})
					})
				}
				ui.Dynamic(func() {
					if opts.Err() != nil {
						ui.Text("无法读取筛选项，请刷新").Style(s.TextColor(s.Palette.Danger))
						return
					}
					data := options.Get()
					f.choicesRow("", "封装", data.Packages)
					for _, attr := range byID[id].Attributes {
						f.choicesRow(attr.Key, attr.Label, data.Attributes[attr.Key])
					}
				})
			})
		})
	})
}

func (f searchForm) choicesRow(key, label string, values []string) {
	if len(values) == 0 {
		return
	}
	ui.Column().Style(s.Gap(7)).Children(func() {
		ui.Text(label).Style(muted, s.BreakAll(true))
		ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
			for _, v := range values {
				ui.ButtonBase().Label(label+" "+v).Selected(func() bool { return slices.Contains(f.choices.Get()[key], v) }).
					Style(s.Radius(5), s.Padding(5, 9), s.Background(canvas), s.BorderWidth(1), s.BorderColor(line),
						s.Hover(s.BorderColor(accent)), s.Checked(s.Background(tint), s.TextColor(accent), s.BorderColor(accent))).
					OnClick(func() {
						selections := maps.Clone(f.choices.Peek())
						selected := slices.Clone(selections[key])
						if i := slices.Index(selected, v); i < 0 {
							selections[key] = append(selected, v)
						} else {
							selections[key] = slices.Delete(selected, i, i+1)
						}
						f.choices.Set(selections)
					}).Children(func() { ui.Text(v).Style(s.FontSize(13), s.BreakAll(true)) })
			}
		})
	})
}

func (a *app) searchResults(f searchForm, results *ui.Async[[]drawer.SearchResult], byID map[int64]drawer.Category) {
	matches := liveData(results)
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Height(32), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				if results.Err() == nil {
					ui.Text(fmt.Sprintf("找到 %d 项", len(matches.Get()))).Style(subheading)
				}
			})
			ui.Spacer()
			ui.Checkbox(f.history, "包含 0 格未入盒")
			ui.Show(func() bool { return byID[f.categoryID()].DefaultKind != "" }, func() {
				ui.Select(f.order, []string{"默认排序", "主值升序", "主值降序"}).Label("主值排序").Style(s.Width(116), s.MinWidth(0), s.Height(32))
			})
		})
		ui.Dynamic(func() {
			if err := results.Err(); err != nil {
				ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger))
				return
			}
			rows := matches.Get()
			if len(rows) == 0 {
				filtered := f.words.Get() != "" || f.categoryID() != 0 || len(f.choices.Get()[""]) > 0
				ui.Column().Style(panel, s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
					ui.Icon(boxGlyph).Style(s.Width(42), s.Height(42), s.TextColor(accent))
					if filtered {
						ui.Text("没有匹配的元器件").Style(subheading)
						ui.Text("试试减少关键词或清空筛选条件。").Style(muted)
						return
					}
					ui.Text("还没有在盒元器件").Style(subheading)
					ui.Text("按实物创建元件盒，点击格子录入第一种元器件。").Style(muted)
					ui.PrimaryButton("前往元件盒").Style(primary).OnClick(func() { a.page.Set("元件盒") })
				})
				return
			}
			ui.ScrollView().Style(s.MinHeight(0), s.Gap(10)).Children(func() {
				for _, row := range rows {
					a.resultCard(row, byID[row.CategoryID], nil)
				}
			})
		})
	})
}
