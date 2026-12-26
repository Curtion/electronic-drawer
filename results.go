package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func lcscLink(code string, openURL func(string)) {
	ui.Link(code, "").Style(s.TextColor(accent), s.Underline(true), s.MinWidth(0), s.BreakAll(true)).OnClick(func() {
		openURL("https://so.szlcsc.com/global.html?k=" + url.QueryEscape(code))
	})
}

func (a *app) resultCard(row drawer.SearchResult, category drawer.Category, actions func()) {
	ui.Column().Style(panel, s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Gap(10)).Children(func() {
			if row.PrimaryValueRaw != "" {
				ui.Text(row.PrimaryValueRaw).Style(heading, s.BreakAll(true))
			}
			if row.Model != "" {
				ui.Text(row.Model).Style(subheading, s.BreakAll(true), s.MinWidth(0))
			}
			if row.Package != "" {
				ui.Text(row.Package).Style(s.Background(canvas), s.FontSize(13), s.Radius(4), s.Padding(4, 8), s.BreakAll(true))
			}
			ui.Spacer()
			if row.LCSCCode != "" {
				lcscLink(row.LCSCCode, a.openURL)
			}
			if actions != nil {
				actions()
			}
		})
		detail := []string{category.Name}
		for _, attr := range category.Attributes {
			if v := row.Attributes[attr.Key]; v != "" {
				detail = append(detail, attr.Label+" "+v)
			}
		}
		if row.Notes != "" {
			detail = append(detail, row.Notes)
		}
		ui.Text(strings.Join(detail, "  ·  ")).Style(muted, s.BreakAll(true))
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			if len(row.Locations) == 0 {
				ui.Text("0 格在盒").Style(muted, s.Background(canvas), s.Radius(6), s.Padding(6, 10))
			}
			for _, loc := range row.Locations {
				label := loc.BoxName + " · " + loc.Coordinate()
				ui.ButtonBase().Label(label).Style(s.Background(tint), s.TextColor(accent), s.Radius(6), s.Padding(6, 10), s.Gap(7),
					s.Hover(s.Background(s.Hex("#00736a")), s.TextColor(s.Hex("#ffffff")))).OnClick(func() {
					a.target = boxTarget{loc.BoxID, loc.ID, row.ID}
					a.page.Set("元件盒")
				}).Children(func() {
					ui.Icon(boxGlyph).Style(s.Width(15), s.Height(15))
					ui.Text(label).Style(s.FontWeight(s.Bold), s.BreakAll(true))
					if loc.Quantity != nil {
						ui.Text(fmt.Sprintf("×%d", *loc.Quantity)).Style(s.FontSize(13))
					}
				})
			}
		})
	})
}
