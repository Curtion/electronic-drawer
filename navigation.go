package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func icon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><g stroke="currentColor" stroke-width="1.8" fill="none" stroke-linecap="round" stroke-linejoin="round">` + paths + `</g></svg>`))
}

var navigation = []struct {
	label string
	glyph *ui.SVG
}{
	{"检索与筛选", icon(`<circle cx="10" cy="10" r="6.5"/><path d="M15 15l6 6"/>`)},
	{"元件盒", icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 12h18M9 4v16m6-16v16"/>`)},
	{"元器件库", icon(`<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9 3v3m6-3v3M9 18v3m6-3v3M3 9h3m-3 6h3M18 9h3m-3 6h3M10 10h4v4h-4z"/>`)},
	{"标签管理", icon(`<path d="M3 3h9l9 9-9 9-9-9z"/><circle cx="8" cy="8" r="1.5"/>`)},
	{"AI 接入", icon(`<path d="M9 7l-5 5 5 5m6-10 5 5-5 5M14 4l-4 16"/>`)},
	{"数据库设置", icon(`<ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0"/>`)},
}

func (a *app) sidebar(page string) {
	ui.Column().Style(s.Width(168), s.Background(surface), s.Gap(4), s.Padding(18, 12, 14, 12)).Children(func() {
		brand()
		ui.Box().Style(s.Height(16))
		for _, item := range navigation {
			if a.service == nil && item.label != "数据库设置" && item.label != "AI 接入" {
				continue
			}
			if item.label == "数据库设置" {
				ui.Spacer()
				ui.Row().Style(s.Padding(6, 10), s.Gap(7), s.Align(s.Center)).Children(func() {
					status, color := "未连接 PostgreSQL", line
					if a.service != nil {
						status, color = "已连接 PostgreSQL", accent
					}
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(color), s.NoShrink(true))
					ui.Text(status).Style(muted, s.FontSize(12), s.SingleLine(true))
				})
				ui.Divider()
			}
			ui.ButtonBase().Label(item.label).Style(
				s.Height(38), s.Padding(0, 10), s.Radius(7), s.Gap(9), s.Justify(s.Start), s.Align(s.Center),
				s.Hover(s.Background(recessed)),
				s.When(item.label == page, s.Background(tint), s.TextColor(accent), s.FontWeight(s.Bold)),
			).Disabled(a.connection.busy).OnClick(func() { a.page.Set(item.label) }).Children(func() {
				ui.Icon(item.glyph).Style(s.Width(17), s.Height(17))
				ui.Text(item.label).Style(s.FontSize(13.5))
			})
		}
	})
	ui.Box().Style(s.Width(1), s.Background(line))
}

func pageHeader(label string, actions func()) {
	ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(heading)
		ui.Spacer()
		if actions != nil {
			actions()
		}
	})
}

var pageStyle = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(18, 20), s.Gap(14))
