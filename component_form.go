package main

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type componentCatalog struct {
	categories        map[int64]drawer.Category
	names             map[int64]string
	options, packages []string
}

func loadComponentCatalog(ctx context.Context, service *drawer.Service) (componentCatalog, error) {
	cat := componentCatalog{categories: map[int64]drawer.Category{}, names: map[int64]string{}}
	rows, err := service.Categories(ctx)
	if err != nil {
		return cat, err
	}
	for _, c := range rows {
		name := c.Name
		// Quote literal path separators (and quotes) in a single category.
		if strings.ContainsAny(name, `/"`) {
			name = strconv.Quote(name)
		}
		if c.ParentID != 0 {
			name = cat.names[c.ParentID] + " / " + name
		}
		cat.names[c.ID] = name
		cat.options = append(cat.options, name)
		cat.categories[c.ID] = c
	}
	options, err := service.FilterOptions(ctx, 0)
	if err != nil {
		return cat, err
	}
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

func sharedNotice(c drawer.Component) {
	ui.Text(fmt.Sprintf("当前共用于 %d 个格子，修改将同步影响所有位置", len(c.SlotIDs))).
		Style(s.TextColor(accent), s.Background(tint), s.FontSize(13), s.Padding(10), s.Radius(6))
}

type componentForm struct {
	catalog                               *componentCatalog
	original                              drawer.Component
	category                              *ui.Signal[int64]
	primaryValue, model, pkg, lcsc, notes *ui.Signal[string]
	attrs                                 map[int64]map[string]*ui.Signal[string]
}

func newComponentForm(catalog *componentCatalog, c drawer.Component) *componentForm {
	return &componentForm{
		catalog: catalog, original: c,
		category: ui.NewSignal(c.CategoryID), primaryValue: ui.NewSignal(c.PrimaryValueRaw),
		model: ui.NewSignal(c.Model), pkg: ui.NewSignal(c.Package), lcsc: ui.NewSignal(c.LCSCCode), notes: ui.NewSignal(c.Notes),
		attrs: map[int64]map[string]*ui.Signal[string]{},
	}
}

func (f *componentForm) draft() drawer.Component {
	c := f.original
	c.CategoryID = f.category.Peek()
	c.PrimaryValueRaw = f.primaryValue.Peek()
	c.Model = f.model.Peek()
	c.Package = f.pkg.Peek()
	c.LCSCCode = f.lcsc.Peek()
	c.Notes = f.notes.Peek()
	c.Attributes = map[string]string{}
	if c.ID != 0 && c.CategoryID == f.original.CategoryID {
		// A removed template field stays in history when editing visible fields.
		maps.Copy(c.Attributes, f.original.Attributes)
	}
	for k, v := range f.attrs[c.CategoryID] {
		c.Attributes[k] = v.Peek()
	}
	return c
}

func specInput(label string, value *ui.Signal[string], options []string, placeholder string) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.SingleLine(true))
		ui.Autocomplete(value, options, ui.AutocompleteOptions{OpenOnClick: true}).Placeholder(placeholder).Label(label).Style(inputStyle)
	})
}

func (f *componentForm) fields(save func()) ui.Element {
	var primaryValue ui.Element
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("分类 · 必填")
		choice := ui.NewSignal(f.catalog.names[f.category.Peek()])
		ui.Combobox(choice, f.catalog.options).Placeholder("输入或选择分类").Label("分类").Style(inputStyle).OnChange(func() {
			for id, name := range f.catalog.names {
				if name == choice.Peek() {
					f.category.Set(id)
					return
				}
			}
		})
	})
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			ui.Text("主值")
			primaryValue = ui.TextInput(f.primaryValue).Placeholder("如 4k7").OnSubmit(save).Label("主值").Style(inputStyle)
		})
		specInput("封装", f.pkg, f.catalog.packages, "如 0603")
	})
	field("型号", f.model, "与主值至少填写一项")
	ui.DynamicOn(f.category.Get, func(id int64) {
		cat := f.catalog.categories[id]
		if f.attrs[cat.ID] == nil {
			f.attrs[cat.ID] = map[string]*ui.Signal[string]{}
			for _, a := range cat.Attributes {
				initial := ""
				if cat.ID == f.original.CategoryID {
					initial = f.original.Attributes[a.Key]
				}
				f.attrs[cat.ID][a.Key] = ui.NewSignal(initial)
			}
		}
		for i := 0; i < len(cat.Attributes); i += 2 {
			ui.Row().Style(s.Gap(10)).Children(func() {
				for _, a := range cat.Attributes[i:min(i+2, len(cat.Attributes))] {
					specInput(a.Label, f.attrs[cat.ID][a.Key], a.Presets, "选填")
				}
			})
		}
	})
	field("立创编号", f.lcsc, "如 C14663")
	field("备注", f.notes, "选填")
	return primaryValue
}
