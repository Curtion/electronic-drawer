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

type deleteBoxTarget struct {
	box   drawer.Box
	slots []drawer.Slot
}

type boxPage struct {
	target boxTarget

	service    *drawer.Service
	openURL    func(string)
	job        *task
	view       *ui.Signal[*boxView]
	edit       *ui.Signal[*drawer.Box]
	deleting   *ui.Signal[*deleteBoxTarget]
	clearing   *ui.Signal[*drawer.Slot]
	moving     *ui.Signal[*drawer.Slot]
	message    *ui.Signal[string]
	selected   *ui.Signal[*drawer.Slot]
	inspecting *ui.Signal[slotEntry]
}

var boxGlyph = icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 12h18M9 4v16m6-16v16"/>`)

func (a *app) boxes() {
	p := &boxPage{
		service: a.service, openURL: a.openURL, job: newTask(),
		view:       ui.NewSignal[*boxView](nil),
		edit:       ui.NewSignal[*drawer.Box](nil),
		deleting:   ui.NewSignal[*deleteBoxTarget](nil),
		clearing:   ui.NewSignal[*drawer.Slot](nil),
		moving:     ui.NewSignal[*drawer.Slot](nil),
		message:    ui.NewSignal(""),
		selected:   ui.NewSignal[*drawer.Slot](nil),
		inspecting: ui.NewSignal(slotEntry{}),
	}
	refreshCurrent := func() {
		if p.target.componentID != 0 {
			p.load(p.target.boxID, p.target.slotID)
			return
		}
		var id int64
		if v := p.view.Peek(); v != nil {
			id = v.current.ID
		}
		p.load(id, p.selectedID())
	}
	ui.Column().Style(pageStyle).Children(func() {
		ui.Show(func() bool { return p.message.Get() != "" }, func() {
			ui.Text(p.message).Style(s.TextColor(s.Palette.Danger), s.FontSize(13))
		})
		ui.DynamicOn(p.view.Get, func(v *boxView) {
			switch {
			case v == nil:
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text("元件盒").Style(heading)
					ui.Spacer()
					p.refreshButton(refreshCurrent)
					p.newBoxButton()
				})
				ui.Show(p.job.busy, func() { ui.Text("正在读取元件盒…").Style(muted) })
			case len(v.list) == 0:
				ui.Column().Style(panel, s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(14)).Children(func() {
					ui.Icon(boxGlyph).Style(s.Width(40), s.Height(40), s.TextColor(accent))
					ui.Text("还没有元件盒").Style(subheading)
					p.newBoxButton()
				})
			default:
				p.boxStrip(v, refreshCurrent)
				p.grid(v)
			}
		})
	})

	// Refuse dismissing dialogs while a database mutation is in flight.
	ui.Watch(p.inspecting.Get, func(cur, prev slotEntry) {
		if cur.slot == nil && prev.slot != nil && p.job.busy.Peek() {
			p.inspecting.Set(prev)
		}
	})
	ui.Watch(p.edit.Get, func(cur, prev *drawer.Box) {
		if cur == nil && prev != nil && p.job.busy.Peek() {
			p.edit.Set(prev)
		}
	})
	ui.Watch(p.moving.Get, func(cur, prev *drawer.Slot) {
		if cur == nil && prev != nil && p.job.busy.Peek() {
			p.moving.Set(prev)
		}
	})

	ui.DialogFor(p.edit, p.editor)
	ui.DialogFor(p.deleting, p.confirmDeleteBox)
	ui.DialogFor(p.inspecting, p.slotDialog)
	ui.DialogFor(p.moving, p.moveDialog)
	ui.DialogFor(p.clearing, p.confirmClearSlot)

	background := newTask()
	refresh := func() { p.refresh(background) }
	autoRefresh(p.canRefresh, refresh)
	a.onHTTPWrite(func() bool { return p.canRefresh() && !p.job.busy.Get() && !background.busy.Get() }, refresh)
	p.target = a.target
	a.target = boxTarget{}
	ui.Current().Post(func() { p.load(p.target.boxID, p.target.slotID) })
}

func (p *boxPage) refreshButton(onClick func()) {
	ui.ButtonBase().Label("刷新").Tooltip("刷新").Disabled(p.job.busy).Style(
		s.Height(34), s.Width(34), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(surface), s.BorderWidth(1), s.BorderColor(line), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(recessed), s.TextColor(s.Palette.Text)),
	).OnClick(onClick).Children(func() {
		ui.Icon(refreshGlyph).Style(s.Width(16), s.Height(16))
	})
}

func (p *boxPage) newBoxButton() {
	ui.ButtonBase().Label("新建元件盒").Disabled(p.job.busy).Style(
		primary, s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
	).OnClick(func() {
		p.edit.Set(&drawer.Box{Rows: 6, Cols: 8})
	}).Children(func() {
		ui.Icon(plusGlyph).Style(s.Width(15), s.Height(15))
		ui.Text("新建元件盒").Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true))
	})
}

func (p *boxPage) selectedID() int64 {
	if slot := p.selected.Peek(); slot != nil {
		return slot.ID
	}
	return 0
}

func (p *boxPage) inspect(slot *drawer.Slot, mode string) {
	p.selected.Set(slot)
	p.inspecting.Set(slotEntry{slot: slot, mode: mode})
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
	return p.edit.Get() == nil && p.deleting.Get() == nil && p.clearing.Get() == nil &&
		p.moving.Get() == nil && p.inspecting.Get().slot == nil && !ui.Current().PopoverMenuOpen()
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
	ui.Flush()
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

func (p *boxPage) boxStrip(v *boxView, refreshCurrent func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.ScrollView().Label("元件盒列表").Style(
			s.Overflow(s.ScrollX), s.Direction(s.Horizontal), s.Gap(6), s.Grow(1), s.MinWidth(0), s.Align(s.Center),
		).Children(func() {
			for _, b := range v.list {
				box := b
				selected := box.ID == v.current.ID
				tab := ui.ButtonBase().Label(box.Name).Selected(selected).Disabled(p.job.busy).Style(
					s.Height(36), s.Padding(0, 12), s.Radius(8), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
					s.Background(surface), s.BorderWidth(1), s.BorderColor(line),
					s.Hover(s.BorderColor(tintBorder), s.Background(recessed)),
					s.Checked(s.Background(tint), s.BorderColor(accent), s.TextColor(accent)),
				).OnClick(func() {
					if !selected {
						p.load(box.ID, 0)
					}
				}).ContextMenu(func(m *ui.Menu) {
					busy := p.job.busy.Peek()
					m.Item("编辑元件盒").Disabled(busy).OnClick(func() {
						draft := box
						p.edit.Set(&draft)
					})
					m.Separator()
					m.Item("删除元件盒").Danger().Disabled(busy).OnClick(func() {
						p.requestDeleteBox(v, box)
					})
				}).Children(func() {
					ui.Text(box.Name).Style(s.FontSize(13.5), s.FontWeight(s.Bold), s.SingleLine(true))
					ui.Text(fmt.Sprintf("%d / %d", box.Occupied, box.Rows*box.Cols)).Style(
						s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted),
						s.When(selected, s.TextColor(accent)),
					)
				})
				if selected {
					tab.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
			}
		})
		ui.Text(fmt.Sprintf("%d×%d", v.current.Rows, v.current.Cols)).Style(tagChip, muted, s.NoShrink(true))
		p.refreshButton(refreshCurrent)
		p.newBoxButton()
	})
}

func (p *boxPage) requestDeleteBox(v *boxView, b drawer.Box) {
	p.message.Set("")
	if b.ID == v.current.ID {
		p.deleting.Set(&deleteBoxTarget{box: v.current, slots: v.slots})
		return
	}
	run(p.job, func(ctx context.Context) (drawer.BoxGrid, error) {
		return p.service.Grid(ctx, b.ID)
	}, func(grid drawer.BoxGrid, err error) {
		if err != nil {
			p.message.Set("无法读取元件盒，请检查网络后刷新")
			return
		}
		if grid.ID == 0 {
			p.message.Set("元件盒已删除，请刷新")
			return
		}
		p.deleting.Set(&deleteBoxTarget{box: grid.Box, slots: grid.Slots})
	})
}

func (p *boxPage) confirmDeleteBox(target *deleteBoxTarget, dialog ui.Element) {
	b := target.box
	var occupied int
	for _, slot := range target.slots {
		if slot.Component != nil {
			occupied++
		}
	}
	message := fmt.Sprintf("将删除「%s」（%d 个格子），此操作无法撤销。", b.Name, b.Rows*b.Cols)
	if occupied > 0 {
		message = fmt.Sprintf("「%s」中有 %d 个已占格子。删除后仅解除绑定并保留元器件库记录，此操作无法撤销。", b.Name, occupied)
	}
	dialog.Label("删除元件盒？").Style(s.Width(420), s.Padding(20), s.Gap(14), s.Background(surface))
	ui.Text("删除元件盒？").Style(heading)
	ui.Text(message).Style(s.FontSize(13.5), s.BreakAll(true))
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() { p.deleting.Set(nil) })
		ui.Button("确认删除").Style(s.Height(34), s.TextColor(s.Palette.Danger)).Disabled(p.job.busy).OnClick(func() {
			p.deleting.Set(nil)
			p.remove(target)
		})
	})
}

func (p *boxPage) confirmClearSlot(slot *drawer.Slot, dialog ui.Element) {
	dialog.Label("清空格子 "+slot.Coordinate()+"？").Style(s.Width(400), s.Padding(20), s.Gap(14), s.Background(surface))
	ui.Text("清空格子 " + slot.Coordinate() + "？").Style(heading)
	ui.Text("将移除本格子中的元器件与数量，元器件库中仍保留该规格。").Style(s.FontSize(13.5))
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Button("取消").Style(s.Height(34)).Disabled(p.job.busy).OnClick(func() { p.clearing.Set(nil) })
		ui.Button("确认清空").Style(s.Height(34), s.TextColor(s.Palette.Danger)).Disabled(p.job.busy).OnClick(func() {
			target := *slot
			p.clearing.Set(nil)
			p.message.Set("")
			run(p.job, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, p.service.ClearSlot(ctx, target)
			}, func(_ struct{}, err error) {
				if err != nil {
					p.message.Set(err.Error())
					return
				}
				p.load(target.BoxID, target.ID)
			})
		})
	})
}

func (p *boxPage) editor(b *drawer.Box, dialog ui.Element) {
	dialog.Style(s.Width(392), s.Padding(20), s.Gap(14), s.Background(surface))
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
			var keepSlot int64
			if v := p.view.Peek(); v != nil && v.current.ID == id {
				keepSlot = p.selectedID()
			}
			p.edit.Set(nil)
			p.load(id, keepSlot)
		})
	}
	title, submit := "新建元件盒", "创建"
	if b.ID != 0 {
		title, submit = "编辑元件盒", "保存修改"
	}
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(heading)
		ui.Spacer()
		closeButton(p.job.busy.Get, func() { p.edit.Set(nil) })
	})
	field("元件盒名称", name, "如 贴片电阻 01")
	ui.Row().Style(s.Gap(12)).Children(func() {
		field("行数", rows, "6")
		field("列数", cols, "8")
	})
	ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message).Style(s.TextColor(s.Palette.Danger), s.FontSize(13)) })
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
	ui.Column().Style(panel, s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(14), s.Gap(10)).Children(func() {
		p.slotGrid(v, "", func(slot *drawer.Slot) {
			p.inspect(slot, "")
		})
		ui.DynamicOn(p.selected.Get, func(slot *drawer.Slot) {
			if slot == nil {
				return
			}
			ui.Divider()
			ui.Row().Style(s.Gap(10), s.Height(28), s.Align(s.Center)).Children(func() {
				ui.Text("已选格子 "+slot.Coordinate()).Style(coordBadge)
				if c := slot.Component; c != nil {
					ui.Text(componentPreview(*c)).Style(muted, s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TooltipTruncated()
				} else {
					ui.Text("空格子").Style(muted, s.Grow(1))
				}
				action := "录入"
				if slot.Component != nil {
					action = "查看详情"
				}
				ui.ButtonBase().Label(action).Disabled(p.job.busy).Style(
					s.Height(26), s.Padding(0, 10), s.Radius(5), s.TextColor(accent), s.NoShrink(true),
					s.Hover(s.Background(tint)),
				).OnClick(func() { p.inspect(slot, "") }).Children(func() {
					ui.Text(action).Style(s.FontSize(12.5), s.FontWeight(s.Bold))
				})
			})
		})
	})
}

func (p *boxPage) remove(target *deleteBoxTarget) {
	run(p.job, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.service.ConfirmDeleteBox(ctx, target.box, target.slots)
	}, func(_ struct{}, err error) {
		if err != nil {
			p.message.Set(err.Error())
			return
		}
		var nextBox, nextSlot int64
		if v := p.view.Peek(); v != nil && v.current.ID != target.box.ID {
			nextBox, nextSlot = v.current.ID, p.selectedID()
		}
		p.load(nextBox, nextSlot)
	})
}

func (p *boxPage) slotGrid(v *boxView, prefix string, choose func(*drawer.Slot)) {
	const gap = 6
	b := v.current
	ui.ScrollView().Label(prefix+"元件盒网格").Style(s.Overflow(s.ScrollBoth), s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		columns := []s.Track{s.Fixed(32)}
		for range b.Cols {
			columns = append(columns, s.Fr(1).Min(72).Max(144))
		}
		ui.Box().Style(s.Columns(s.Tracks(columns...)), s.Gap(gap), s.Width(s.MinContent), s.MinWidth(s.Fill), s.NoShrink(true)).Children(func() {
			// Keep the grid gap with the sticky headers as cells scroll behind them.
			header := s.Of(s.Position(s.Sticky), s.Background(surface), s.BorderColor(surface), s.ZIndex(1),
				s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted), s.FontWeight(s.Bold), s.FontSize(12))
			rowHeader := s.Of(header, s.Left(0), s.MarginRight(-gap), s.BorderWidth(0, gap, 0, 0), s.Radius(4))
			colHeader := s.Of(header, s.Top(0), s.MarginBottom(-gap), s.BorderWidth(0, 0, gap, 0), s.Height(26+gap), s.Radius(4))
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
	isSelected := func() bool { return p.selected.Get() == slot }
	cell := ui.ButtonBase().Label(prefix+"格子 "+coord).Disabled(p.job.busy).Selected(isSelected).Style(
		s.Height(62), s.Padding(4, 6), s.Gap(2), s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center),
		s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(7), s.TextColor(s.Palette.TextMuted),
		s.When(slot.Component != nil, s.Background(tint), s.BorderColor(tintBorder), s.TextColor(accent)),
		s.Hover(s.Background(tint), s.BorderColor(accent), s.TextColor(accent)),
		s.Checked(s.Background(s.Hex("#0a6e62")), s.TextColor(s.Hex("#ffffff")), s.BorderColor(s.Hex("#0a6e62")), s.FontWeight(s.Bold)),
	)
	if slot.Component != nil {
		cell.Tooltip(componentPreview(*slot.Component))
	}
	if prefix == "" {
		cell.ContextMenu(func(m *ui.Menu) {
			busy := p.job.busy.Peek()
			if slot.Component == nil {
				m.Item("录入元器件").Disabled(busy).OnClick(func() { p.inspect(slot, "create") })
				return
			}
			m.Item("查看详情").Disabled(busy).OnClick(func() { p.inspect(slot, "details") })
			m.Item("编辑规格").Disabled(busy).OnClick(func() { p.inspect(slot, "edit") })
			m.Item("更换元器件").Disabled(busy).OnClick(func() { p.inspect(slot, "replace") })
			m.Item("移动 / 互换").Disabled(busy).OnClick(func() {
				p.selected.Set(slot)
				p.moving.Set(slot)
			})
			m.Separator()
			m.Item("清空格子").Danger().Disabled(busy).OnClick(func() {
				p.selected.Set(slot)
				p.clearing.Set(slot)
			})
		})
	}
	cell.OnClick(func() { choose(slot) }).Children(func() {
		c := slot.Component
		if c == nil {
			ui.Text(coord).Style(s.FontSize(12.5))
			return
		}
		ui.Text(cmp.Or(c.PrimaryValueRaw, c.Model)).Style(s.FontSize(13.5), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0))
		detail := c.Package
		if slot.Quantity != nil {
			detail = strings.TrimSpace(fmt.Sprintf("%s ×%d", detail, *slot.Quantity))
		}
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0))
		}
	})
	ui.Watch(p.inspecting.Get, func(_, _ slotEntry) {
		if p.selected.Peek() == slot {
			cell.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
		}
	})
}
