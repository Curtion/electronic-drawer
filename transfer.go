package main

import (
	"context"
	"fmt"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func slotSummary(box string, slot drawer.Slot) string {
	text := fmt.Sprintf("%s · %s    %s", box, slot.Coordinate(), componentSummary(*slot.Component))
	if slot.Quantity != nil {
		text += fmt.Sprintf(" ×%d", *slot.Quantity)
	}
	return text
}

func (e *slotPanel) moveDialog(open *ui.Signal[bool], panel ui.Element) {
	p := e.page
	v := p.view.Peek()
	message := ui.NewSignal("")
	name := ui.NewSignal(v.current.Name)
	target := ui.NewSignal(v)
	var names []string
	boxes := map[string]drawer.Box{}
	for _, b := range v.list {
		names = append(names, b.Name)
		boxes[b.Name] = b
	}
	changeBox := func() {
		b := boxes[name.Peek()]
		message.Set("")
		if b.ID == v.current.ID {
			target.Set(v)
			return
		}
		target.Set(nil)
		run(p.job, func(ctx context.Context) (drawer.BoxGrid, error) {
			return p.service.Grid(ctx, b.ID)
		}, func(grid drawer.BoxGrid, err error) {
			if err != nil {
				message.Set("无法读取目标元件盒，请检查网络后重试")
				return
			}
			if grid.Name != b.Name {
				message.Set("目标元件盒已更改，请刷新后重试")
				return
			}
			target.Set(&boxView{current: grid.Box, slots: grid.Slots})
		})
	}
	commit := func(slot *drawer.Slot) {
		message.Set("")
		run(p.job, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, p.service.MoveOrSwap(ctx, e.slot, *slot)
		}, func(_ struct{}, err error) {
			if err != nil {
				message.Set(err.Error())
				if !open.Peek() {
					e.warning.Set(err.Error())
				}
				return
			}
			open.Set(false)
			p.load(slot.BoxID, slot.ID)
		})
	}
	pending := ui.NewSignal[*drawer.Slot](nil)
	source := slotSummary(v.current.Name, e.slot)
	ui.DialogFor(pending, func(to *drawer.Slot, confirmation ui.Element) {
		confirmation.Style(s.Width(480), s.Gap(16), s.Background(surface))
		ui.Text("互换这两个格子的元器件和数量？").Style(heading)
		ui.ScrollView().Style(s.MaxHeight(320), s.Gap(8)).Children(func() {
			for _, summary := range []string{source, slotSummary(name.Peek(), *to)} {
				ui.Text(summary).Style(s.Background(canvas), s.Radius(6), s.Padding(12), s.BreakAll(true))
			}
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(10)).Children(func() {
			ui.Button("取消互换").Style(s.Height(34)).OnClick(func() { pending.Set(nil) })
			ui.PrimaryButton("确认互换").Style(primary).OnClick(func() { pending.Set(nil); commit(to) })
		})
	})
	choose := func(slot *drawer.Slot) {
		message.Set("")
		switch {
		case slot.ID == e.slot.ID:
			message.Set("目标是同一格子，无需操作")
		case slot.Component != nil:
			pending.Set(slot)
		default:
			commit(slot)
		}
	}
	panel.Style(s.Width(810), s.MaxHeight(620), s.Gap(14), s.Padding(20), s.Background(surface))
	ui.Row().Style(s.Gap(16)).Children(func() {
		ui.Text("移动 / 互换").Style(heading)
		ui.Spacer()
		ui.Text("目标元件盒").Style(muted)
		ui.Select(name, names).Label("目标元件盒").Style(s.Width(270), s.Height(34)).Disabled(p.job.busy).OnChange(changeBox)
	})
	ui.Text(source).Style(subheading, s.TextColor(accent), s.SingleLine(true))
	ui.Divider()
	ui.DynamicOn(target.Get, func(dest *boxView) {
		if dest != nil {
			p.slotGrid(dest, "目标", choose)
		} else {
			ui.Show(p.job.busy, func() { ui.Text("正在读取目标元件盒…").Style(muted) })
		}
	})
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.DynamicOn(message.Get, func(text string) {
			if text == "" {
				ui.Text("点击空格子即可移动，点击已占格子可互换").Style(muted)
			} else {
				ui.Text(text).Style(s.TextColor(s.Palette.Danger))
			}
		})
		ui.Spacer()
		ui.Button("取消").Disabled(p.job.busy).OnClick(func() { open.Set(false) })
	})
}
