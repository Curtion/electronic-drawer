package localapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/localapi"
	"github.com/Curtion/electronic-drawer/internal/testdb"
)

// Keep the wire contract independent of the service's JSON field definitions.
type tagJSON struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	ComponentCount int    `json:"component_count"`
}

type boxJSON struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Rows     int    `json:"rows"`
	Cols     int    `json:"cols"`
	Occupied int    `json:"occupied"`
}

type componentJSON struct {
	ID               int64             `json:"id"`
	Tags             []string          `json:"tags"`
	Model            string            `json:"model"`
	Package          string            `json:"package"`
	LCSCCode         string            `json:"lcsc_code"`
	PrimaryValueRaw  string            `json:"primary_value_raw"`
	PrimaryValueKind string            `json:"primary_value_kind"`
	PrimaryValueSI   *float64          `json:"primary_value_si"`
	Attributes       map[string]string `json:"attributes"`
	Notes            string            `json:"notes"`
}

type grid struct {
	boxJSON
	Slots []struct {
		Row       int            `json:"row"`
		Col       int            `json:"col"`
		Coord     string         `json:"coord"`
		Occupied  bool           `json:"occupied"`
		Quantity  *int           `json:"quantity"`
		Component *componentJSON `json:"component"`
	} `json:"slots"`
}

func serve(t *testing.T, service *drawer.Service) string {
	t.Helper()
	srv := httptest.NewServer(localapi.NewHandler(service))
	t.Cleanup(srv.Close)
	return srv.URL
}

func openDrawer(t *testing.T) *drawer.Service {
	t.Helper()
	service, err := drawer.Open(t.Context(), testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	return service
}

func get(t *testing.T, url string, status int, dest any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("GET %s: %s %s %v", url, resp.Status, body, err)
	}
	if err := json.Unmarshal(body, dest); err != nil {
		t.Fatal(err)
	}
}

func TestHealthReportsListeningAddressAndConnectionState(t *testing.T) {
	for _, service := range []*drawer.Service{nil, openDrawer(t)} {
		base := serve(t, service)
		var health struct {
			Address   string
			Connected *bool `json:"database_connected"`
		}
		get(t, base+"/api/health", 200, &health)
		if health.Address != base || health.Connected == nil || *health.Connected != (service != nil) {
			t.Fatalf("监听地址或连接状态错误 %v", health)
		}
	}
}

func TestOnlyLoopbackHostsAndOriginsAreAcceptedWithoutCORS(t *testing.T) {
	base := serve(t, openDrawer(t))
	for _, tc := range []struct {
		host    string
		origins []string
		status  int
	}{
		{"example.org:17654", nil, 403},
		{"127.0.0.1.example.org", nil, 403},
		{"127.0.0.1", []string{"https://example.org"}, 403},
		{"localhost", []string{"https://localhost@example.org"}, 403},
		{"localhost", []string{"https://example.org@localhost"}, 403},
		{"localhost", []string{"http://localhost", "http://example.org"}, 403},
		{"localhost", []string{"null"}, 403},
		{"localhost", []string{""}, 403},
		{"LOCALHOST:17654", []string{"http://127.0.0.1:9000"}, 200},
		{"[::1]", []string{"https://[::1]"}, 200},
		{"[::1]:17654", nil, 200},
	} {
		req, err := http.NewRequest("GET", base+"/api/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = tc.host
		req.Header["Origin"] = tc.origins
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.status || resp.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("Host=%q Origin=%q，得到 %s %v", tc.host, tc.origins, resp.Status, resp.Header)
		}
	}
}

func TestDisconnectedDataRequestsExplainHowToConnect(t *testing.T) {
	base := serve(t, nil)
	for _, route := range []string{"meta", "tags", "boxes", "boxes/1", "components"} {
		var problem struct{ Error string }
		get(t, base+"/api/"+route, 503, &problem)
		if !strings.Contains(problem.Error, "数据库设置") {
			t.Fatalf("请求 %s 时缺少连接指引 %q", route, problem.Error)
		}
	}
}

func createSlots(t *testing.T, service *drawer.Service, rows, cols int) []drawer.Slot {
	t.Helper()
	id, err := service.SaveBox(t.Context(), drawer.Box{Name: "常用", Rows: rows, Cols: cols})
	if err != nil {
		t.Fatal(err)
	}
	slots, err := service.Slots(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return slots
}

func TestMetaAndTagListIncludeUsageAndReusableNamesAcrossInventory(t *testing.T) {
	service := openDrawer(t)
	slots := createSlots(t, service, 1, 2)
	for i, color := range []string{"蓝", "红"} {
		c := drawer.Component{Model: color + "光 LED", Package: "0603", Tags: []string{"指示灯"}, Attributes: map[string]string{"颜色": color}}
		if err := service.CreateAndPlace(t.Context(), slots[i], c, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	base := serve(t, service)
	var meta struct {
		Tags       []tagJSON
		Packages   []string
		Attributes map[string][]string
	}
	get(t, base+"/api/meta", 200, &meta)
	colors := meta.Attributes["颜色"]
	if !slices.Equal(meta.Packages, []string{"0603"}) || len(colors) != 2 || !slices.Contains(colors, "红") || !slices.Contains(colors, "蓝") {
		t.Fatalf("未聚合封装与扩展参数 %+v", meta)
	}
	var tags []tagJSON
	get(t, base+"/api/tags", 200, &tags)
	hasTag := func(name string, count int) bool {
		return slices.ContainsFunc(tags, func(tag tagJSON) bool {
			return tag.ID > 0 && tag.Name == name && tag.ComponentCount == count
		})
	}
	if !slices.Equal(tags, meta.Tags) || !hasTag("指示灯", 2) || !hasTag("电阻", 0) {
		t.Fatalf("预置与新增标签及其计数应一致 %v %v", tags, meta.Tags)
	}
}

func TestBoxesExposeCompleteGridWithCoordinatesAndComponentDetails(t *testing.T) {
	service := openDrawer(t)
	slots := createSlots(t, service, 2, 3)
	c := drawer.Component{Model: "磁珠", Tags: []string{"磁珠", "滤波"}, Package: "0603", LCSCCode: "C1234", PrimaryValueRaw: "600Ω", Attributes: map[string]string{"测试频率": "100MHz"}, Notes: "电源"}
	if err := service.CreateAndPlace(t.Context(), slots[5], c, new(0), false); err != nil {
		t.Fatal(err)
	}
	base := serve(t, service)
	var boxes []boxJSON
	get(t, base+"/api/boxes", 200, &boxes)
	if len(boxes) != 1 || boxes[0] != (boxJSON{ID: slots[0].BoxID, Name: "常用", Rows: 2, Cols: 3, Occupied: 1}) {
		t.Fatalf("元件盒概览错误 %+v", boxes)
	}
	grid := loadGrid(t, fmt.Sprintf("%s/api/boxes/%d", base, boxes[0].ID))
	if grid.boxJSON != boxes[0] || len(grid.Slots) != 6 {
		t.Fatalf("网格不完整 %+v", grid)
	}
	first, last := grid.Slots[0], grid.Slots[5]
	if first.Coord != "A1" || first.Occupied || first.Quantity != nil || first.Component != nil ||
		last.Coord != "B3" || last.Row != 2 || last.Col != 3 || !last.Occupied || last.Quantity == nil || *last.Quantity != 0 {
		t.Fatalf("格子状态错误 %+v", grid)
	}
	item := last.Component
	if item == nil || item.ID <= 0 || !slices.Equal(item.Tags, c.Tags) || item.LCSCCode != "C1234" || item.Model != "磁珠" || item.Package != "0603" ||
		item.Attributes["测试频率"] != "100MHz" || item.PrimaryValueRaw != "600Ω" || item.PrimaryValueKind != "resistance" ||
		item.PrimaryValueSI == nil || *item.PrimaryValueSI != 600 || item.Notes != "电源" {
		t.Fatalf("格子元器件规格不全 %+v", item)
	}
	var problem map[string]string
	get(t, base+"/api/boxes/not-an-id", 400, &problem)
	get(t, base+"/api/boxes/999", 404, &problem)
}

func TestComponentSearchFiltersAndSortsTheInventoryAndReturnsLocations(t *testing.T) {
	service := openDrawer(t)
	slots := createSlots(t, service, 1, 9)
	for i, raw := range []string{"10nF", "100nF", "200nF", "1uF", "110nF", "120nF", "130nF", "140nF", "150nF"} {
		c := drawer.Component{Model: "电容器", PrimaryValueRaw: raw, Package: "0603", Tags: []string{"电容", "贴片"}, Attributes: map[string]string{"耐压": "50V"}}
		switch i {
		case 4:
			c.Tags = []string{"电容"}
		case 5:
			c.Model = "滤波器"
		case 6:
			c.Package = "0805"
		case 7:
			c.Attributes["耐压"] = "16V"
		}
		if err := service.CreateAndPlace(t.Context(), slots[i], c, new(5), true); err != nil {
			t.Fatal(err)
		}
	}
	filled, err := service.Slots(t.Context(), slots[0].BoxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ClearSlot(t.Context(), filled[8]); err != nil {
		t.Fatal(err)
	}
	base := serve(t, service) + "/api/components"
	var results struct {
		Dimension  string
		Components []struct {
			componentJSON
			Locations []struct {
				BoxID    int64  `json:"box_id"`
				BoxName  string `json:"box_name"`
				Coord    string
				Quantity int
			}
		}
	}
	params := url.Values{
		"q": {"电容器"}, "tag": {"电容", "贴片"}, "package": {"0402", "0603"},
		"attr.耐压": {"25V", "50V"}, "dimension": {"capacitance"},
		"min": {"0.1uF"}, "max": {"200nF"}, "order": {"asc"}, "in_box_only": {"true"},
	}
	get(t, base+"?"+params.Encode(), 200, &results)
	rows := results.Components
	if results.Dimension != "capacitance" || len(rows) != 2 || rows[0].PrimaryValueRaw != "100nF" || rows[1].PrimaryValueRaw != "200nF" || len(rows[0].Locations) != 1 {
		t.Fatalf("检索结果错误 %+v", results)
	}
	if p := rows[0].Locations[0]; p.BoxID != slots[0].BoxID || p.BoxName != "常用" || p.Coord != "A2" || p.Quantity != 5 {
		t.Fatalf("位置错误 %+v", p)
	}
	get(t, base, 200, &results)
	if len(results.Components) != 9 || len(results.Components[0].Locations) != 0 || results.Components[0].Locations == nil {
		t.Fatalf("全库应含未入盒元器件，位置应为空数组 %+v", results)
	}
}

func TestInvalidFiltersAreRejectedInsteadOfBroadeningSearch(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api/components?"
	for _, params := range []string{"order=typo", "in_box_only=maybe", "dimension=typo", "dimension=frequency&min=50V", "order=asc", "attr.=blue", "tags=ignored", "tag=%z"} {
		var problem map[string]string
		get(t, base+params, 400, &problem)
		if problem["error"] == "" {
			t.Fatalf("缺少参数错误提示 %s", params)
		}
	}
}

func TestDatabaseErrorsNeverExposeDriverDetails(t *testing.T) {
	var service *drawer.Service
	t.Run("连接随后被移除的临时 Schema", func(t *testing.T) {
		var err error
		service, err = drawer.Open(t.Context(), testdb.New(t))
		if err != nil {
			t.Fatal(err)
		}
	})
	if service == nil {
		t.Skip("没有测试数据库")
	}
	t.Cleanup(service.Close)
	base := serve(t, service)
	problem := write(t, "POST", base+"/api/components", `{"model":"写入测试"}`, 500)
	if problem.Error != "保存库存失败，请检查数据库连接后重试" {
		t.Fatalf("写入未返回脱敏提示 %q", problem.Error)
	}
	for _, route := range []string{"meta", "tags", "boxes", "boxes/1", "components"} {
		var problem map[string]string
		get(t, base+"/api/"+route, 500, &problem)
		if len(problem) != 1 || problem["error"] != "读取库存失败，请检查数据库连接后重试" {
			t.Fatalf("请求 %s 未返回脱敏提示", route)
		}
	}
}

func TestDestructiveOperationsAreNotRoutesEvenWhenDisconnected(t *testing.T) {
	for _, service := range []*drawer.Service{nil, openDrawer(t)} {
		base := serve(t, service)
		for _, action := range []struct{ method, path string }{
			{"DELETE", "/api/boxes/1"},
			{"DELETE", "/api/components/1"},
			{"POST", "/api/boxes/1/clear"},
			{"POST", "/api/boxes/1/slots/clear"},
		} {
			req, err := http.NewRequest(action.method, base+action.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 404 && resp.StatusCode != 405 {
				t.Errorf("%s %s 得到 %s", action.method, action.path, resp.Status)
			}
		}
	}
}
