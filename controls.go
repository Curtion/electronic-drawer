package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	canvas     = s.LightDark(s.Hex("#f4f6f8"), s.Hex("#15191e"))
	surface    = s.LightDark(s.Hex("#ffffff"), s.Hex("#1f252c"))
	line       = s.LightDark(s.Hex("#dce2e8"), s.Hex("#333c46"))
	accent     = s.LightDark(s.Hex("#006c65"), s.Hex("#68ddc7"))
	tint       = s.LightDark(s.Hex("#def3ee"), s.Hex("#183e3a"))
	heading    = s.Of(s.FontWeight(s.Bold), s.FontSize(21))
	subheading = s.Of(s.FontWeight(s.Bold), s.FontSize(15))
	muted      = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(13))
	panel      = s.Of(s.Background(surface), s.Radius(10), s.BorderWidth(1), s.BorderColor(line))
	scrollbar  = ui.ScrollbarStyle{ThumbWidth: 3, TrackWidth: 12}
	inputStyle = s.Of(s.Height(34), s.Width(s.Fill), s.MinWidth(0), s.Radius(6))
	primary    = s.Of(s.Background(s.Hex("#00736a")), s.TextColor(s.Hex("#ffffff")), s.Radius(6), s.Height(34),
		s.Hover(s.Background(s.Hex("#008377"))), s.Pressed(s.Background(s.Hex("#00574f"))))
)

func field(label string, value *ui.Signal[string], placeholder string) ui.Element {
	return ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
		ui.Text(label)
		ui.TextInput(value).Placeholder(placeholder).Label(label).Style(inputStyle)
	})
}

var logo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 32 32" xmlns="http://www.w3.org/2000/svg"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><rect x="6" y="6" width="20" height="20" rx="4"/><path d="M11 2v4m5-4v4m5-4v4M11 26v4m5-4v4m5-4v4M2 11h4m-4 5h4m-4 5h4M26 11h4m-4 5h4m-4 5h4M12 12h8m-8 4h8m-8 4h8"/></g></svg>`))

func brand() {
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Box().Style(s.Background(s.Hex("#006c65")), s.Radius(9), s.Padding(6)).Children(func() {
			ui.Icon(logo).Style(s.Width(24), s.Height(24), s.TextColor(s.Hex("#ffffff")))
		})
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("电子元件盒").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text("Electronic Drawer").Style(muted, s.FontSize(11))
		})
	})
}
