package main

import (
	"fmt"
	"net/url"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func lcscLink(code string, openURL func(string)) {
	ui.Link(code, "").Style(s.TextColor(accent), s.Underline(true), s.FontSize(13), s.MinWidth(0), s.BreakAll(true)).OnClick(func() {
		openURL("https://so.szlcsc.com/global.html?k=" + url.QueryEscape(code))
	})
}

func (a *app) locationChips(row drawer.SearchResult, disabled *ui.Signal[bool], onNavigate func()) {
	ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
		if len(row.Locations) == 0 {
			ui.Text("未入盒").Style(muted, s.FontSize(12.5), s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(6), s.Padding(4, 10))
		}
		for _, loc := range row.Locations {
			label := loc.BoxName + " · " + loc.Coordinate()
			btn := ui.ButtonBase().Label(label).Style(s.Background(tint), s.TextColor(accent), s.BorderWidth(1), s.BorderColor(tintBorder), s.Radius(6), s.Padding(5, 10), s.Gap(6), s.Align(s.Center),
				s.Hover(s.Background(s.Hex("#0a6e62")), s.BorderColor(s.Hex("#0a6e62")), s.TextColor(s.Hex("#ffffff"))),
				s.Pressed(s.Background(s.Hex("#07574d")), s.BorderColor(s.Hex("#07574d")), s.TextColor(s.Hex("#ffffff"))))
			if disabled != nil {
				btn.Disabled(disabled)
			}
			btn.OnClick(func() {
				if onNavigate != nil {
					onNavigate()
				}
				a.target = boxTarget{loc.BoxID, loc.ID, row.ID}
				a.page.Set(pageBoxes)
			}).Children(func() {
				ui.Icon(boxGlyph).Style(s.Width(14), s.Height(14))
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Bold), s.BreakAll(true))
				if loc.Quantity != nil {
					ui.Text(fmt.Sprintf("×%d", *loc.Quantity)).Style(s.FontSize(12.5))
				}
			})
		}
	})
}

func (a *app) resultCard(row drawer.SearchResult, actions func()) {
	ui.Column().Style(panel, s.Padding(12, 16), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				if row.PrimaryValueRaw != "" {
					ui.Text(row.PrimaryValueRaw).Style(heading, s.BreakAll(true))
				}
				if row.Model != "" {
					ui.Text(row.Model).Style(subheading, s.BreakAll(true), s.MinWidth(0))
				}
				if row.Package != "" {
					ui.Text(row.Package).Style(tagChip, s.BreakAll(true))
				}
			})
			if row.LCSCCode != "" {
				lcscLink(row.LCSCCode, a.openURL)
			}
			if actions != nil {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(actions)
			}
		})
		if details := componentDetails(row.Component); details != "" {
			ui.Text(details).Style(muted, s.BreakAll(true))
		}
		a.locationChips(row, nil, nil)
	})
}
