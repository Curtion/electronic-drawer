// Package localapi serves the desktop application's loopback HTTP API.
package localapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
)

// NewHandler builds a handler for one desktop session. A nil service is
// valid before the user connects to PostgreSQL.
func NewHandler(service *drawer.Service) http.Handler {
	return newHandler(service, nil)
}

func newHandler(service *drawer.Service, onWrite func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		address := r.Host
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			address = addr.String()
		}
		respond(w, 200, map[string]any{"address": "http://" + address, "database_connected": service != nil})
	})
	data := func(pattern string, handler http.HandlerFunc) {
		if service == nil {
			handler = func(w http.ResponseWriter, r *http.Request) {
				fail(w, 503, "请先在桌面端「数据库连接」连接 PostgreSQL")
			}
		}
		mux.HandleFunc(pattern, handler)
	}
	data("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		meta, err := service.FilterOptions(r.Context(), nil)
		if meta.Packages == nil {
			meta.Packages = []string{}
		}
		result(w, map[string]any{"tags": meta.Tags, "packages": meta.Packages, "attributes": meta.Attributes}, err)
	})
	data("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		tags, err := service.Tags(r.Context())
		result(w, tags, err)
	})
	data("GET /api/boxes", func(w http.ResponseWriter, r *http.Request) {
		boxes, err := service.Boxes(r.Context())
		result(w, boxes, err)
	})
	data("GET /api/boxes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			fail(w, 400, "元件盒 ID 应为正整数")
			return
		}
		grid, err := service.Grid(r.Context(), id)
		if err == nil && grid.ID == 0 {
			fail(w, 404, "元件盒不存在")
			return
		}
		slots := make([]gridSlot, 0, len(grid.Slots))
		for _, slot := range grid.Slots {
			slots = append(slots, gridSlot{positionOf(slot), slot.Component != nil, slot.Component})
		}
		result(w, struct {
			drawer.Box
			Slots []gridSlot `json:"slots"`
		}{grid.Box, slots}, err)
	})
	data("GET /api/components", func(w http.ResponseWriter, r *http.Request) {
		search(w, r, service)
	})
	registerWrites(data, service, onWrite)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback.MatchString(r.Host) || !localOrigin(r.Header.Values("Origin")) {
			fail(w, 403, "仅允许本机请求")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

type position struct {
	ID       int64  `json:"id"`
	BoxID    int64  `json:"box_id"`
	Row      int    `json:"row"`
	Col      int    `json:"col"`
	Coord    string `json:"coord"`
	Quantity *int   `json:"quantity"`
}

func positionOf(slot drawer.Slot) position {
	return position{slot.ID, slot.BoxID, slot.Row, slot.Col, slot.Coordinate(), slot.Quantity}
}

type gridSlot struct {
	position
	Occupied  bool              `json:"occupied"`
	Component *drawer.Component `json:"component"`
}

var loopback = regexp.MustCompile(`^(?i:localhost|127\.0\.0\.1|\[::1\])(:[0-9]{1,5})?$`)

func localOrigin(origins []string) bool {
	if len(origins) == 0 {
		return true
	}
	scheme, host, _ := strings.Cut(origins[0], "://")
	return len(origins) == 1 && (scheme == "http" || scheme == "https") && loopback.MatchString(host)
}

func result(w http.ResponseWriter, data any, err error) {
	if err != nil {
		// Driver diagnostics may include connection details.
		fail(w, 500, "读取库存失败，请检查数据库连接后重试")
		return
	}
	respond(w, 200, data)
}

func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
