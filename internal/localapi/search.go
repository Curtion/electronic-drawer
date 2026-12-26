package localapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/drawer"
)

type location struct {
	position
	BoxName string `json:"box_name"`
}

type match struct {
	drawer.Component
	Locations []location `json:"locations"`
}

func search(w http.ResponseWriter, r *http.Request, service *drawer.Service) {
	p, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		fail(w, 400, "检索参数编码错误")
		return
	}
	query := drawer.SearchQuery{
		Keywords: p.Get("q"), Tags: p["tag"], Packages: p["package"], Attributes: map[string][]string{},
		Dimension: p.Get("dimension"), Minimum: p.Get("min"), Maximum: p.Get("max"), InBoxOnly: p.Get("in_box_only") == "true",
	}
	for key, values := range p {
		switch key {
		case "tag", "package":
		case "q", "dimension", "min", "max", "in_box_only", "order":
			if len(values) > 1 {
				fail(w, 400, "重复的检索参数")
				return
			}
		default:
			name, ok := strings.CutPrefix(key, "attr.")
			if !ok || strings.TrimSpace(name) == "" {
				fail(w, 400, "无效的检索参数，请核对扩展参数名")
				return
			}
			query.Attributes[name] = values
		}
	}
	switch p.Get("in_box_only") {
	case "", "true", "false":
	default:
		fail(w, 400, "in_box_only 应为 true 或 false")
		return
	}
	switch p.Get("order") {
	case "":
	case "asc":
		query.Order = drawer.Ascending
	case "desc":
		query.Order = drawer.Descending
	default:
		fail(w, 400, "order 应为 asc 或 desc")
		return
	}
	results, err := service.Search(r.Context(), query)
	if drawer.IsConflict(err) {
		fail(w, 400, err.Error())
		return
	}
	components := make([]match, 0, len(results.Rows))
	for _, row := range results.Rows {
		places := make([]location, 0, len(row.Locations))
		for _, l := range row.Locations {
			places = append(places, location{positionOf(l.Slot), l.BoxName})
		}
		components = append(components, match{row.Component, places})
	}
	result(w, map[string]any{"components": components, "dimension": results.Dimension}, err)
}
