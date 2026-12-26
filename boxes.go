package main

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type boxView struct {
	list    []drawer.Box
	current drawer.Box
	slots   []drawer.Slot
	catalog componentCatalog
}

// Pass one location to the next mount of the grid, including the binding
// that was visible when the user chose the location.
type boxTarget struct{ boxID, slotID, componentID int64 }

type boxPage struct {
	target boxTarget

	service    *drawer.Service
	openURL    func(string)
	job        *task
	view       *ui.Signal[*boxView]
	edit       *ui.Signal[*drawer.Box]
	confirm    *ui.Signal[bool]
	message    *ui.Signal[string]
	selected   *ui.Signal[*drawer.Slot]
	inspecting *ui.Signal[slotEntry]
}

var boxGlyph = icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 12h18M9 4v16m6-16v16"/>`)

func (a *app) boxes() {
	p := &boxPage{service: a.service, openURL: a.openURL, job: newTask(), view: ui.NewSignal[*boxView](nil), inspecting: ui.NewSignal(slotEntry{}),
		confirm: ui.NewSignal(false),
		edit:    ui.NewSignal[*drawer.Box](nil), message: ui.NewSignal(""), selected: ui.NewSignal[*drawer.Slot](nil)}
	ui.Column().Style(pageStyle).Children(func() {
		pageHeader("元件盒", func() {
			ui.Button("刷新").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() {
				if p.target.componentID != 0 {
					p.load(p.target.boxID, p.target.slotID)
					return
				}
				var id int64
				if v := p.view.Peek(); v != nil {
					id = v.current.ID
				}
				p.load(id, p.selectedID())
			})
			ui.PrimaryButton("新建元件盒").Style(primary).Disabled(p.job.busy).OnClick(func() {
				p.edit.Set(&drawer.Box{Rows: 6, Cols: 8})
			})
		})
		ui.Show(func() bool { return p.message.Get() != "" }, func() {
			ui.Text(p.message).Style(s.TextColor(s.Palette.Danger))
		})
		ui.DynamicOn(p.view.Get, func(v *boxView) {
			switch {
			case v == nil:
				ui.Show(p.job.busy, func() { ui.Text("正在读取元件盒…").Style(muted) })
			case len(v.list) == 0:
				ui.Column().Style(panel, s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Icon(boxGlyph).Style(s.Width(42), s.Height(42), s.TextColor(accent))
					ui.Text("还没有元件盒").Style(subheading)
					ui.Text("点击「新建元件盒」，按实物上的行数和列数创建格子。").Style(muted)
				})
			default:
				ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Gap(16)).Children(func() {
					ui.DynamicOn(p.inspecting.Get, func(entry slotEntry) {
						if entry.slot == nil {
							p.list(v)
							return
						}
						p.slotPanel(entry, &v.catalog)
					})
					p.grid(v)
				})
			}
		})
	})
	ui.DialogFor(p.edit, p.editor)
	background := newTask()
	refresh := func() { p.refresh(background) }
	autoRefresh(p.canRefresh, refresh)
	a.onHTTPWrite(func() bool { return p.canRefresh() && !p.job.busy.Get() && !background.busy.Get() }, refresh)
	p.target = a.target
	a.target = boxTarget{}
	ui.Current().Post(func() { p.load(p.target.boxID, p.target.slotID) })
}

func (p *boxPage) selectedID() int64 {
	if slot := p.selected.Peek(); slot != nil {
		return slot.ID
	}
	return 0
}

func (p *boxPage) load(id, slotID int64) {
	p.reload(id, slotID, false)
}

// Slots are already in row order. Wrap once to include gaps before the start.
func (v *boxView) nextEmpty(after int) *drawer.Slot {
	for offset := 1; offset < len(v.slots); offset++ {
		slot := &v.slots[(after+offset)%len(v.slots)]
		if slot.Component == nil {
			return slot
		}
	}
	return nil
}

func (p *boxPage) read(ctx context.Context, id int64) (*boxView, error) {
	list, err := p.service.Boxes(ctx)
	v := &boxView{list: list}
	if err != nil || len(list) == 0 {
		return v, err
	}
	index := 0
	for i, b := range list {
		if b.ID == id {
			index = i
			break
		}
	}
	grid, err := p.service.Grid(ctx, list[index].ID)
	if err != nil {
		return nil, err
	}
	if grid.ID == 0 {
		return nil, fmt.Errorf("元件盒已删除，请刷新")
	}
	v.current, v.slots, list[index] = grid.Box, grid.Slots, grid.Box
	v.catalog, err = loadComponentCatalog(ctx, p.service)
	return v, err
}

func (p *boxPage) canRefresh() bool {
	return p.edit.Get() == nil && !p.confirm.Get() && p.inspecting.Get().slot == nil
}

func (p *boxPage) refresh(background *task) {
	before := p.view.Peek()
	if before == nil || p.job.busy.Peek() {
		return
	}
	run(background, func(ctx context.Context) (*boxView, error) {
		return p.read(ctx, before.current.ID)
	}, func(v *boxView, err error) {
		if before != p.view.Peek() || p.job.busy.Peek() || !p.canRefresh() {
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
		if reflect.DeepEqual(before, v) {
			return
		}
		var selected *drawer.Slot
		for i := range v.slots {
			if v.slots[i].ID == p.selectedID() {
				selected = &v.slots[i]
				break
			}
		}
		p.selected.Set(selected)
		p.view.Set(v)
	})
}

func (p *boxPage) reload(id, slotID int64, continuous bool) {
	p.message.Set("")
	run(p.job, func(ctx context.Context) (*boxView, error) {
		return p.read(ctx, id)
	}, func(v *boxView, err error) {
		if err != nil {
			p.message.Set("无法读取元件盒，请检查网络后刷新")
			return
		}
		var selected *drawer.Slot
		var entry slotEntry
		for i := range v.slots {
			if v.slots[i].ID != slotID {
				continue
			}
			selected = &v.slots[i]
			if continuous && selected.Component != nil {
				if next := v.nextEmpty(i); next != nil {
					entry = slotEntry{slot: next, previous: selected.Component}
					selected = next
				} else {
					ui.Current().Toast("本盒已录满")
				}
			}
			break
		}
		if p.target.componentID != 0 {
			if selected == nil || selected.Component == nil || selected.Component.ID != p.target.componentID {
				selected = nil
				p.message.Set("存放位置已变更，请重新检索")
			}
			p.target = boxTarget{}
		}
		p.selected.Set(selected)
		p.inspecting.Set(entry)
		p.view.Set(v)
	})
}

func (p *boxPage) list(v *boxView) {
	ui.Column().Style(panel, s.Width(218), s.Padding(8), s.Gap(6)).Children(func() {
		ui.Text(fmt.Sprintf("全部元件盒  ·  %d", len(v.list))).Style(muted, s.Margin(8, 10))
		ui.ScrollView().Style(s.Gap(6), s.MinHeight(0)).Children(func() {
			for _, b := range v.list {
				selected := b.ID == v.current.ID
				item := ui.ButtonBase().Label(b.Name).Selected(selected).Disabled(p.job.busy).Style(
					s.Direction(s.Vertical), s.Align(s.Stretch), s.Radius(7), s.Padding(12), s.Gap(8),
					s.Hover(s.Background(canvas)), s.Checked(s.Background(tint), s.TextColor(accent)),
				).OnClick(func() { p.load(b.ID, 0) }).Children(func() {
					ui.Text(b.Name).Style(s.FontWeight(s.Bold), s.SingleLine(true))
					ui.Row().Style(muted).Children(func() {
						ui.Text(fmt.Sprintf("%d×%d", b.Rows, b.Cols))
						ui.Spacer()
						ui.Text(fmt.Sprintf("已占  %d / %d", b.Occupied, b.Rows*b.Cols))
					})
				})
				if selected {
					item.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
			}
		})
	})
}

func (p *boxPage) editor(b *drawer.Box, panel ui.Element) {
	panel.Style(s.Width(392), s.Padding(22), s.Gap(16), s.Background(surface))
	name := ui.NewSignal(b.Name)
	rows, cols := ui.NewSignal(strconv.Itoa(b.Rows)), ui.NewSignal(strconv.Itoa(b.Cols))
	message := ui.NewSignal("")
	save := func() {
		message.Set("")
		row, _ := strconv.Atoi(strings.TrimSpace(rows.Peek()))
		col, _ := strconv.Atoi(strings.TrimSpace(cols.Peek()))
		draft := drawer.Box{ID: b.ID, Name: name.Peek(), Rows: row, Cols: col}
		run(p.job, func(ctx context.Context) (int64, error) {
			return p.service.SaveBox(ctx, draft)
		}, func(id int64, err error) {
			if err != nil {
				message.Set(err.Error())
				return
			}
			p.edit.Set(nil)
			p.load(id, p.selectedID())
		})
	}
	title, submit := "新建元件盒", "创建"
	if b.ID != 0 {
		title, submit = "编辑元件盒", "保存修改"
	}
	ui.Text(title).Style(heading)
	field("元件盒名称", name, "例如  贴片电阻 01")
	ui.Row().Style(s.Gap(12)).Children(func() {
		field("行数", rows, "6")
		field("列数", cols, "8")
	})
	ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message).Style(s.TextColor(s.Palette.Danger)) })
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Disabled(p.job.busy).Style(s.Height(34)).OnClick(func() { p.edit.Set(nil) })
		ui.PrimaryButton(submit).Disabled(p.job.busy).Style(primary).OnClick(save)
	})
}

func componentPreview(c drawer.Component) string {
	summary := componentSummary(c)
	if details := componentDetails(c); details != "" {
		return summary + "  ·  " + details
	}
	return summary
}

func (p *boxPage) grid(v *boxView) {
	b := v.current
	message := fmt.Sprintf("将删除「%s」及其中的 %d 个格子。此操作无法撤销。", b.Name, b.Rows*b.Cols)
	var occupied int
	for _, slot := range v.slots {
		if slot.Component != nil {
			occupied++
		}
	}
	if occupied > 0 {
		message = fmt.Sprintf("「%s」中有 %d 个已占格子。删除后将解除所有绑定、移除数量并保留元器件库记录。此操作无法撤销。", b.Name, occupied)
	}
	ui.AlertDialog(p.confirm, "删除元件盒？", message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认删除", Destructive: true, OnClick: func() { p.remove(v) }},
	)
	ui.Column().Style(panel, s.Grow(1), s.MinWidth(0), s.Padding(16), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Gap(12)).Children(func() {
			ui.Text(b.Name).Style(subheading, s.SingleLine(true), s.MinWidth(0))
			ui.Text(fmt.Sprintf("%d 行 × %d 列", b.Rows, b.Cols)).Style(muted, s.NoShrink(true))
			ui.Spacer()
			ui.Button("编辑元件盒").Disabled(p.job.busy).OnClick(func() { p.edit.Set(&b) })
			ui.Button("删除元件盒").Disabled(p.job.busy).Style(s.TextColor(s.Palette.Danger)).OnClick(func() { p.confirm.Set(true) })
		})
		ui.Divider()
		p.slotGrid(v, "", func(slot *drawer.Slot) {
			p.selected.Set(slot)
			p.inspecting.Set(slotEntry{slot: slot})
		})
		ui.Divider()
		ui.Row().Style(s.Gap(14), s.Height(28)).Children(func() {
			ui.DynamicOn(p.selected.Get, func(slot *drawer.Slot) {
				if slot == nil {
					ui.Text("点击空格子录入元器件，点击已占格子查看详情").Style(muted)
					return
				}
				ui.Text("已选格子 "+slot.Coordinate()).Style(subheading, s.TextColor(accent), s.SingleLine(true), s.NoShrink(true))
				if c := slot.Component; c != nil {
					ui.Text(componentPreview(*c)).Style(muted, s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
				} else {
					ui.Text("空格子").Style(muted)
				}
			})
		})
	})
}

func (p *boxPage) remove(v *boxView) {
	run(p.job, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.service.ConfirmDeleteBox(ctx, v.current, v.slots)
	}, func(_ struct{}, err error) {
		if err != nil {
			p.message.Set(err.Error())
			return
		}
		p.load(0, 0)
	})
}

func (p *boxPage) slotGrid(v *boxView, prefix string, choose func(*drawer.Slot)) {
	const gap = 6
	b := v.current
	ui.ScrollView().Label(prefix+"元件盒网格").Style(s.Overflow(s.ScrollBoth), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		columns := []s.Track{s.Fixed(32)}
		for range b.Cols {
			columns = append(columns, s.Fr(1).Min(68).Max(120))
		}
		ui.Box().Style(s.Columns(s.Tracks(columns...)), s.Gap(gap), s.Width(s.MinContent), s.MinWidth(s.Fill), s.NoShrink(true)).Children(func() {
			// Keep the grid gap with the sticky headers as cells scroll behind them.
			header := s.Of(s.Position(s.Sticky), s.Background(surface), s.BorderColor(surface), s.ZIndex(1),
				s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted), s.FontWeight(s.Bold))
			rowHeader := s.Of(header, s.Left(0), s.MarginRight(-gap), s.BorderWidth(0, gap, 0, 0))
			colHeader := s.Of(header, s.Top(0), s.MarginBottom(-gap), s.BorderWidth(0, 0, gap, 0), s.Height(28+gap))
			ui.Box().Style(header, s.Top(0), s.Left(0), s.Margin(0, -gap, -gap, 0), s.ZIndex(2))
			for col := 1; col <= b.Cols; col++ {
				ui.Box().Style(colHeader, s.When(func() bool {
					slot := p.selected.Get()
					return slot != nil && slot.BoxID == b.ID && slot.Col == col
				}, s.Background(tint), s.TextColor(accent))).Children(func() {
					ui.Text(strconv.Itoa(col))
				})
			}
			for i := range v.slots {
				slot := &v.slots[i]
				if slot.Col == 1 {
					ui.Box().Style(rowHeader, s.When(func() bool {
						current := p.selected.Get()
						return current != nil && current.BoxID == b.ID && current.Row == slot.Row
					}, s.Background(tint), s.TextColor(accent))).Children(func() {
						ui.Text(drawer.RowLabel(slot.Row))
					})
				}
				p.cell(slot, prefix, choose)
			}
		})
	})
}

func (p *boxPage) cell(slot *drawer.Slot, prefix string, choose func(*drawer.Slot)) {
	coord := slot.Coordinate()
	cell := ui.ButtonBase().Label(prefix+"格子 "+coord).Disabled(p.job.busy).Selected(func() bool { return p.selected.Get() == slot }).Style(
		s.Height(58), s.Direction(s.Vertical), s.Background(canvas), s.BorderWidth(1), s.BorderColor(line), s.Radius(6), s.TextColor(s.Palette.TextMuted),
		s.When(slot.Component != nil, s.Background(tint), s.BorderColor(accent), s.TextColor(accent)),
		s.Hover(s.Background(tint), s.BorderColor(accent), s.TextColor(accent)),
		s.Checked(s.Background(s.Hex("#00736a")), s.TextColor(s.Hex("#ffffff")), s.BorderColor(accent), s.FontWeight(s.Bold)),
	)
	if slot.Component != nil {
		cell.Tooltip(componentPreview(*slot.Component))
	}
	cell.OnClick(func() { choose(slot) }).Children(func() {
		c := slot.Component
		if c == nil {
			ui.Text(coord).Style(s.FontSize(13))
			return
		}
		ui.Text(cmp.Or(c.PrimaryValueRaw, c.Model)).Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0))
		detail := c.Package
		if slot.Quantity != nil {
			detail = strings.TrimSpace(fmt.Sprintf("%s ×%d", detail, *slot.Quantity))
		}
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0))
		}
	})
	ui.Watch(p.inspecting.Get, func(_, _ slotEntry) {
		if p.selected.Peek() == slot {
			cell.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
		}
	})
}
