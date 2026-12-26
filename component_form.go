package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type componentCatalog struct {
	tags, packages []string
	attributes     map[string][]string
}

func loadComponentCatalog(ctx context.Context, service *drawer.Service) (componentCatalog, error) {
	var cat componentCatalog
	options, err := service.FilterOptions(ctx, nil)
	if err != nil {
		return cat, err
	}
	for _, tag := range options.Tags {
		cat.tags = append(cat.tags, tag.Name)
	}
	cat.attributes = options.Attributes
	seen := map[string]bool{}
	add := func(pkg string) {
		key := strings.ToUpper(pkg)
		if pkg != "" && !seen[key] {
			cat.packages = append(cat.packages, pkg)
			seen[key] = true
		}
	}
	for _, pkg := range []string{"0402", "0603", "0805", "1206", "SOT-23", "SOP-8", "LQFP-48", "QFN", "DIP-8", "TO-92"} {
		add(pkg)
	}
	for _, pkg := range options.Packages {
		add(pkg)
	}
	return cat, nil
}

func componentSummary(c drawer.Component) string {
	var parts []string
	for _, v := range []string{c.PrimaryValueRaw, c.Model, c.Package, c.LCSCCode} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "  ·  ")
}

func componentDetails(c drawer.Component) string {
	var parts []string
	if len(c.Tags) > 0 {
		parts = append(parts, strings.Join(c.Tags, " · "))
	}
	for _, key := range slices.Sorted(maps.Keys(c.Attributes)) {
		parts = append(parts, key+" "+c.Attributes[key])
	}
	if c.Notes != "" {
		parts = append(parts, c.Notes)
	}
	return strings.Join(parts, "  ·  ")
}

func sharedNotice(c drawer.Component) {
	ui.Text(fmt.Sprintf("共用于 %d 个格子，保存将同步更新", len(c.SlotIDs))).
		Style(s.TextColor(accent), s.Background(tint), s.FontSize(13), s.Padding(8, 12), s.Radius(7), s.NoShrink(true))
}

func componentDetailsContent(c drawer.Component, openURL func(string)) {
	ui.Column().Style(s.Background(recessed), s.BorderWidth(1), s.BorderColor(line), s.Radius(8), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			if c.PrimaryValueRaw != "" {
				ui.Text(c.PrimaryValueRaw).Style(s.FontSize(20), s.FontWeight(s.Bold), s.BreakAll(true))
			}
			if c.Model != "" {
				ui.Text(c.Model).Style(subheading, s.BreakAll(true), s.MinWidth(0), s.Grow(1))
			} else {
				ui.Spacer()
			}
			if c.LCSCCode != "" {
				lcscLink(c.LCSCCode, openURL)
			}
		})
		if c.Package != "" || len(c.Tags) > 0 {
			ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
				if c.Package != "" {
					ui.Text(c.Package).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Background(tint), s.TextColor(accent), s.Radius(5), s.Padding(2, 8))
				}
				for _, tag := range c.Tags {
					ui.Text(tag).Style(tagChip, s.Background(surface))
				}
			})
		}
	})
	if len(c.Attributes) > 0 || c.Notes != "" {
		ui.Column().Style(s.Gap(8)).Children(func() {
			property := func(label, v string) {
				if v == "" {
					return
				}
				ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
					ui.Text(label).Style(muted, s.Width(96), s.BreakAll(true))
					ui.Text(v).Style(s.FontSize(13.5), s.MinWidth(0), s.Grow(1), s.BreakAll(true))
				})
			}
			for _, key := range slices.Sorted(maps.Keys(c.Attributes)) {
				property(key, c.Attributes[key])
			}
			property("备注", c.Notes)
		})
	}
}

type attributeRow struct {
	id         int
	key, value *ui.Signal[string]
}

type componentForm struct {
	attrs                                 *ui.Signal[[]attributeRow]
	nextID                                int
	catalog                               *componentCatalog
	original                              drawer.Component
	tags                                  *ui.Signal[[]string]
	tagInput                              *ui.Signal[string]
	primaryValue, model, pkg, lcsc, notes *ui.Signal[string]
}

func newComponentForm(catalog *componentCatalog, c drawer.Component) *componentForm {
	var rows []attributeRow
	for _, key := range slices.Sorted(maps.Keys(c.Attributes)) {
		rows = append(rows, attributeRow{len(rows) + 1, ui.NewSignal(key), ui.NewSignal(c.Attributes[key])})
	}
	return &componentForm{
		attrs: ui.NewSignalFunc(rows, slices.Equal[[]attributeRow]), nextID: len(rows) + 1,
		catalog: catalog, original: c,
		tags: ui.NewSignalFunc(c.Tags, slices.Equal[[]string]), tagInput: ui.NewSignal(""), primaryValue: ui.NewSignal(c.PrimaryValueRaw),
		model: ui.NewSignal(c.Model), pkg: ui.NewSignal(c.Package), lcsc: ui.NewSignal(c.LCSCCode), notes: ui.NewSignal(c.Notes),
	}
}

func (f *componentForm) draft(warning *ui.Signal[string]) (drawer.Component, bool) {
	c := f.original
	c.Tags = f.tags.Peek()
	if tag := strings.TrimSpace(f.tagInput.Peek()); tag != "" {
		c.Tags = append(slices.Clip(c.Tags), tag)
	}
	c.PrimaryValueRaw = f.primaryValue.Peek()
	c.Model = f.model.Peek()
	c.Package = f.pkg.Peek()
	c.LCSCCode = f.lcsc.Peek()
	c.Notes = f.notes.Peek()
	c.Attributes = map[string]string{}
	for _, row := range f.attrs.Peek() {
		if err := c.AddAttribute(row.key.Peek(), row.value.Peek()); err != nil {
			warning.Set(err.Error())
			return drawer.Component{}, false
		}
	}
	return c, true
}

func specInput(label string, value *ui.Signal[string], options []string, placeholder string) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.SingleLine(true))
		ui.Autocomplete(value, options, ui.AutocompleteOptions{OpenOnClick: true}).Placeholder(placeholder).Label(label).Style(inputStyle)
	})
}

func (f *componentForm) fields(save func()) ui.Element {
	return f.fieldsWithQuantity(save, nil)
}

func (f *componentForm) fieldsWithQuantity(save func(), quantity *ui.Signal[string]) ui.Element {
	var primaryValue ui.Element
	ui.Column().Style(s.Gap(5)).Children(func() {
		ui.Text("标签").Style(s.FontSize(13))
		ui.TokenField(f.tags, func() []string {
			query := strings.ToLower(strings.TrimSpace(f.tagInput.Get()))
			var matches []string
			for _, tag := range f.catalog.tags {
				if strings.Contains(strings.ToLower(tag), query) {
					matches = append(matches, tag)
				}
			}
			return matches
		}).Query(f.tagInput).Label("标签").Placeholder("输入后回车添加").Style(s.MinHeight(34), s.MinWidth(0))
	})
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text("主值").Style(s.FontSize(13))
			primaryValue = ui.TextInput(f.primaryValue).Placeholder("如 4k7、100nF").OnSubmit(save).Label("主值").Style(inputStyle)
		})
		if quantity != nil {
			ui.Column().Style(s.Width(148), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Text("封装").Style(s.FontSize(13), s.SingleLine(true))
				ui.Autocomplete(f.pkg, f.catalog.packages, ui.AutocompleteOptions{OpenOnClick: true}).Placeholder("如 0603").Label("封装").Style(inputStyle)
			})
			ui.Column().Style(s.Width(96), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Text("数量").Style(s.FontSize(13), s.SingleLine(true))
				ui.TextInput(quantity).OnSubmit(save).Label("数量").Style(inputStyle)
			})
		} else {
			specInput("封装", f.pkg, f.catalog.packages, "如 0603")
		}
	})
	ui.Row().Style(s.Gap(10)).Children(func() {
		field("型号 / 名称", f.model, "如 STM32F103C8T6、蓝光 LED")
		ui.Column().Style(s.Width(156), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text("立创编号").Style(s.FontSize(13), s.SingleLine(true))
			ui.TextInput(f.lcsc).Placeholder("如 C14663").Label("立创编号").Style(inputStyle)
		})
	})
	field("备注", f.notes, "")
	f.attributeEditor()
	return primaryValue
}

func (f *componentForm) attributeEditor() {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text("扩展参数").Style(s.FontSize(13))
		ui.Spacer()
		actionButton("添加参数", plusGlyph, accentBtn).OnClick(func() {
			row := attributeRow{f.nextID, ui.NewSignal(""), ui.NewSignal("")}
			f.nextID++
			f.attrs.Set(append(slices.Clip(f.attrs.Peek()), row))
		})
	})
	keys := slices.Sorted(maps.Keys(f.catalog.attributes))
	ui.For(f.attrs, func(row attributeRow) int { return row.id }, func(row attributeRow) {
		n := strconv.Itoa(row.id)
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.Autocomplete(row.key, keys, ui.AutocompleteOptions{OpenOnClick: true}).Placeholder("参数名").Label("参数名 "+n).Style(s.MinWidth(0), s.Grow(1), s.Height(34))
			ui.Autocomplete(row.value, func() []string {
				return f.catalog.attributes[strings.TrimSpace(row.key.Get())]
			}, ui.AutocompleteOptions{OpenOnClick: true}).Placeholder("参数值").Label("参数值 "+n).Style(s.MinWidth(0), s.Grow(1), s.Height(34))
			controlButton("移除", trashGlyph, dangerBtn).Label("移除参数 " + n).OnClick(func() {
				f.attrs.Set(slices.DeleteFunc(slices.Clone(f.attrs.Peek()), func(r attributeRow) bool { return r.id == row.id }))
			})
		})
	})
}
