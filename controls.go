package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	canvas     = s.LightDark(s.Hex("#f1f4f3"), s.Hex("#121617"))
	surface    = s.LightDark(s.Hex("#ffffff"), s.Hex("#1b2123"))
	recessed   = s.LightDark(s.Hex("#f6f8f7"), s.Hex("#161b1d"))
	line       = s.LightDark(s.Hex("#d6dfdc"), s.Hex("#2c3638"))
	accent     = s.LightDark(s.Hex("#0a6e62"), s.Hex("#5ed4be"))
	tint       = s.LightDark(s.Hex("#e0f2ee"), s.Hex("#173733"))
	tintBorder = s.LightDark(s.Hex("#8bc9be"), s.Hex("#2a6860"))
	heading    = s.Of(s.FontWeight(s.Bold), s.FontSize(19))
	subheading = s.Of(s.FontWeight(s.Bold), s.FontSize(15))
	muted      = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(13))
	panel      = s.Of(s.Background(surface), s.Radius(10), s.BorderWidth(1), s.BorderColor(line))
	scrollbar  = ui.ScrollbarStyle{ThumbWidth: 4, TrackWidth: 10}
	inputStyle = s.Of(s.Height(34), s.Width(s.Fill), s.MinWidth(0), s.Radius(6))
	primary    = s.Of(s.Background(s.Hex("#0a6e62")), s.TextColor(s.Hex("#ffffff")), s.Radius(6), s.Height(34),
		s.Hover(s.Background(s.Hex("#0d8072"))), s.Pressed(s.Background(s.Hex("#07574d"))))
	coordBadge = s.Of(s.FontWeight(s.Bold), s.FontSize(13), s.Background(tint), s.TextColor(accent), s.Radius(5), s.Padding(3, 8), s.SingleLine(true), s.NoShrink(true))
	tagChip    = s.Of(s.FontSize(12), s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(5), s.Padding(2, 8), s.SingleLine(true))
)

var (
	plusGlyph    = icon(`<path d="M12 5v14M5 12h14"/>`)
	refreshGlyph = icon(`<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/>`)
	closeGlyph   = icon(`<path d="M18 6 6 18M6 6l12 12"/>`)
)

func field(label string, value *ui.Signal[string], placeholder string) ui.Element {
	return ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(13))
		ui.TextInput(value).Placeholder(placeholder).Label(label).Style(inputStyle)
	})
}

func closeButton(disabled func() bool, onClick func()) ui.Element {
	return ui.ButtonBase().Label("关闭").Disabled(disabled).Style(
		s.Width(30), s.Height(30), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(recessed), s.TextColor(s.Palette.Text)),
	).OnClick(onClick).Children(func() {
		ui.Icon(closeGlyph).Style(s.Width(16), s.Height(16))
	})
}

var logo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 32 32" xmlns="http://www.w3.org/2000/svg"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><rect x="6" y="6" width="20" height="20" rx="4"/><path d="M11 2v4m5-4v4m5-4v4M11 26v4m5-4v4m5-4v4M2 11h4m-4 5h4m-4 5h4M26 11h4m-4 5h4m-4 5h4M12 12h8m-8 4h8m-8 4h8"/></g></svg>`))

func brand() {
	ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Background(s.Hex("#0a6e62")), s.Radius(8), s.Padding(5)).Children(func() {
			ui.Icon(logo).Style(s.Width(22), s.Height(22), s.TextColor(s.Hex("#ffffff")))
		})
		ui.Column().Style(s.Gap(1)).Children(func() {
			ui.Text("电子元件盒").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text("Electronic Drawer").Style(muted, s.FontSize(11))
		})
	})
}
