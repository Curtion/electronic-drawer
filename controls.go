package main

import (
	_ "embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	canvas       = s.LightDark(s.Hex("#f1f4f3"), s.Hex("#121617"))
	surface      = s.LightDark(s.Hex("#ffffff"), s.Hex("#1b2123"))
	recessed     = s.LightDark(s.Hex("#f6f8f7"), s.Hex("#161b1d"))
	line         = s.LightDark(s.Hex("#d6dfdc"), s.Hex("#2c3638"))
	accent       = s.LightDark(s.Hex("#0a6e62"), s.Hex("#5ed4be"))
	tint         = s.LightDark(s.Hex("#e0f2ee"), s.Hex("#173733"))
	tintBorder   = s.LightDark(s.Hex("#8bc9be"), s.Hex("#2a6860"))
	btnBg        = s.LightDark(s.Hex("#f3f6f5"), s.Hex("#222a2d"))
	btnBorder    = s.LightDark(s.Hex("#c6d3cf"), s.Hex("#364448"))
	btnText      = s.LightDark(s.Hex("#1f2c2a"), s.Hex("#dde7e4"))
	btnHoverBg   = s.LightDark(s.Hex("#e5f0ed"), s.Hex("#1e3633"))
	btnHoverLine = s.LightDark(s.Hex("#8bc9be"), s.Hex("#2e6a62"))
	btnPressBg   = s.LightDark(s.Hex("#d6e8e3"), s.Hex("#172c2a"))
	dangerText   = s.LightDark(s.Hex("#b92b27"), s.Hex("#f48784"))
	dangerTint   = s.LightDark(s.Hex("#fdf0ef"), s.Hex("#311b1d"))
	dangerBorder = s.LightDark(s.Hex("#eab7b3"), s.Hex("#663236"))
	heading      = s.Of(s.FontWeight(s.Bold), s.FontSize(19))
	subheading   = s.Of(s.FontWeight(s.Bold), s.FontSize(15))
	muted        = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(13))
	panel        = s.Of(s.Background(surface), s.Radius(10), s.BorderWidth(1), s.BorderColor(line))
	scrollbar    = ui.ScrollbarStyle{ThumbWidth: 4, TrackWidth: 10}
	inputStyle   = s.Of(s.Height(34), s.Width(s.Fill), s.MinWidth(0), s.Radius(6))
	primary      = s.Of(
		s.Background(s.Hex("#0a6e62")), s.TextColor(s.Hex("#ffffff")),
		s.BorderWidth(1), s.BorderColor(s.Hex("#0a6e62")),
		s.Radius(6), s.Height(34), s.Padding(0, 14), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Hex("#0d8072")), s.BorderColor(s.Hex("#0d8072"))),
		s.Pressed(s.Background(s.Hex("#07574d")), s.BorderColor(s.Hex("#07574d"))),
	)
	accentBtn = s.Of(
		s.Background(tint), s.TextColor(accent),
		s.BorderWidth(1), s.BorderColor(tintBorder),
		s.Radius(6), s.Height(34), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Hex("#0a6e62")), s.BorderColor(s.Hex("#0a6e62")), s.TextColor(s.Hex("#ffffff"))),
		s.Pressed(s.Background(s.Hex("#07574d")), s.BorderColor(s.Hex("#07574d")), s.TextColor(s.Hex("#ffffff"))),
	)
	secondaryBtn = s.Of(
		s.Background(btnBg), s.TextColor(btnText),
		s.BorderWidth(1), s.BorderColor(btnBorder),
		s.Radius(6), s.Height(34), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(btnHoverBg), s.BorderColor(btnHoverLine), s.TextColor(accent)),
		s.Pressed(s.Background(btnPressBg), s.BorderColor(btnHoverLine), s.TextColor(accent)),
	)
	dangerBtn = s.Of(
		s.Background(dangerTint), s.TextColor(dangerText),
		s.BorderWidth(1), s.BorderColor(dangerBorder),
		s.Radius(6), s.Height(34), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Hex("#c93632")), s.BorderColor(s.Hex("#c93632")), s.TextColor(s.Hex("#ffffff"))),
		s.Pressed(s.Background(s.Hex("#a82824")), s.BorderColor(s.Hex("#a82824")), s.TextColor(s.Hex("#ffffff"))),
	)
	dangerSolid = s.Of(
		s.Background(s.Hex("#c93632")), s.TextColor(s.Hex("#ffffff")),
		s.BorderWidth(1), s.BorderColor(s.Hex("#c93632")),
		s.Radius(6), s.Height(34), s.Padding(0, 14), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Hex("#db4440")), s.BorderColor(s.Hex("#db4440"))),
		s.Pressed(s.Background(s.Hex("#a82824")), s.BorderColor(s.Hex("#a82824"))),
	)
	compactBtn = s.Of(s.Height(30), s.Padding(0, 10), s.Gap(5))
	coordBadge = s.Of(s.FontWeight(s.Bold), s.FontSize(13), s.Background(tint), s.TextColor(accent), s.Radius(5), s.Padding(3, 8), s.SingleLine(true), s.NoShrink(true))
	tagChip    = s.Of(s.FontSize(12), s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(5), s.Padding(2, 8), s.SingleLine(true))
)

var (
	plusGlyph    = icon(`<path d="M12 5v14M5 12h14"/>`)
	refreshGlyph = icon(`<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/>`)
	closeGlyph   = icon(`<path d="M18 6 6 18M6 6l12 12"/>`)
	eyeGlyph     = icon(`<path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6z"/><circle cx="12" cy="12" r="2.5"/>`)
	editGlyph    = icon(`<path d="M16.8 3.6a2.1 2.1 0 0 1 3 3L8.5 17.9 4 19l1.1-4.5z"/><path d="M14.5 6l3.5 3.5"/>`)
	mergeGlyph   = icon(`<path d="M5 6h4l4 6-4 6H5"/><path d="M13 12h6m-2.5-3 3 3-3 3"/>`)
	trashGlyph   = icon(`<path d="M4 7h16"/><path d="M10 11v6m4-6v6"/><path d="M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12"/><path d="M9 7V4h6v3"/>`)
	swapGlyph    = icon(`<path d="M7 16 3 12l4-4"/><path d="M3 12h18"/><path d="M17 8l4 4-4 4"/>`)
	replaceGlyph = icon(`<path d="M17 2l4 4-4 4"/><path d="M3 11V9a4 4 0 0 1 4-4h14"/><path d="M7 22l-4-4 4-4"/><path d="M21 13v2a4 4 0 0 1-4 4H3"/>`)
)

func actionButton(text string, glyph *ui.SVG, variant s.Attr) ui.Element {
	return ui.ButtonBase().Label(text).Style(variant, compactBtn).Children(func() {
		if glyph != nil {
			ui.Icon(glyph).Style(s.Width(14), s.Height(14))
		}
		ui.Text(text).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
	})
}

func controlButton(text string, glyph *ui.SVG, variant s.Attr) ui.Element {
	return ui.ButtonBase().Label(text).Style(variant).Children(func() {
		if glyph != nil {
			ui.Icon(glyph).Style(s.Width(15), s.Height(15))
		}
		ui.Text(text).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true))
	})
}

func refreshIconButton(disabled *ui.Signal[bool], onClick func()) ui.Element {
	btn := ui.ButtonBase().Label("刷新").Tooltip("刷新").Style(
		s.Height(34), s.Width(34), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(btnBg), s.BorderWidth(1), s.BorderColor(btnBorder), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(btnHoverBg), s.BorderColor(btnHoverLine), s.TextColor(accent)),
		s.Pressed(s.Background(btnPressBg), s.BorderColor(btnHoverLine), s.TextColor(accent)),
	)
	if disabled != nil {
		btn.Disabled(disabled)
	}
	return btn.OnClick(onClick).Children(func() {
		ui.Icon(refreshGlyph).Style(s.Width(16), s.Height(16))
	})
}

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

//go:embed resources/icon.png
var appIconPNG []byte

const logoSize = 32

var logo = func() *ui.Bitmap {
	bitmap, err := ui.DecodeBitmapScaled(appIconPNG, logoSize*4)
	if err != nil {
		panic(err)
	}
	return bitmap
}()

func brand() {
	ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
		ui.Image(logo).Style(s.Width(logoSize), s.Height(logoSize), s.NoShrink(true))
		ui.Column().Style(s.Gap(1)).Children(func() {
			ui.Text("电子元件盒").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text("Electronic Drawer").Style(muted, s.FontSize(11))
		})
	})
}
