package localapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type response struct {
	ID        int64           `json:"id"`
	Error     string          `json:"error"`
	Coords    []string        `json:"coords"`
	Matches   []componentJSON `json:"matches"`
	Conflicts []struct {
		Coord     string          `json:"coord"`
		Reason    string          `json:"reason"`
		Matches   []componentJSON `json:"matches"`
		Component *componentJSON  `json:"component"`
		Quantity  *int            `json:"quantity"`
	} `json:"conflicts"`
	DryRun bool `json:"dry_run"`
	Count  int  `json:"count"`
}

func write(t *testing.T, method, url, body string, status int) response {
	t.Helper()
	return send(t, method, url, body, "application/json; charset=utf-8", status)
}

func send(t *testing.T, method, url, body, mediaType string, status int) response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mediaType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	var result response
	if err != nil || resp.StatusCode != status || resp.Header.Get("Content-Type") != "application/json" || json.Unmarshal(data, &result) != nil || (status >= 400 && result.Error == "") {
		t.Fatalf("%s %s 期望 %d，得到 %s %s %v", method, url, status, resp.Status, data, err)
	}
	return result
}

func TestBoxWritesRequireSingleJSONObjectAndPreserveOmittedFields(t *testing.T) {
	boxes := serve(t, openDrawer(t)) + "/api/boxes"
	body := `{"name":"测试盒","rows":2,"cols":3}`
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data", "application/jsoninvalid"} {
		send(t, "POST", boxes, body, contentType, 415)
	}
	for _, invalid := range []string{"null", body + body, body + "x", "", `{"name":"多余字段","rows":1,"cols":1,"id":1}`, `{"rows":1,"cols":1}`} {
		write(t, "POST", boxes, invalid, 400)
	}
	write(t, "POST", serve(t, nil)+"/api/boxes", body, 503)
	id := write(t, "POST", boxes, body, 201).ID
	url := fmt.Sprintf("%s/%d", boxes, id)
	write(t, "PATCH", url, `{"name":"贴片盒"}`, 200)
	write(t, "PATCH", url, `{"rows":3}`, 200)
	write(t, "PATCH", url, `{"cols":0}`, 400)
	var got []boxJSON
	get(t, boxes, 200, &got)
	if id < 1 || len(got) != 1 || got[0] != (boxJSON{ID: id, Name: "贴片盒", Rows: 3, Cols: 3}) {
		t.Fatalf("无效请求产生变更，或漏掉未指定字段 %+v", got)
	}
}

func TestTagWritesCreateRenameAndMergeByID(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api/tags"
	a := write(t, "POST", base, `{"name":" 信号 "}`, 201).ID
	b := write(t, "POST", base, `{"name":"信号元器件"}`, 201).ID
	write(t, "PATCH", fmt.Sprintf("%s/%d", base, b), `{"name":"信号处理"}`, 200)
	write(t, "POST", base+"/merge", fmt.Sprintf(`{"source_id":%d,"target_id":%d}`, a, b), 200)
	var tags []tagJSON
	get(t, base, 200, &tags)
	found := false
	for _, tag := range tags {
		if tag.ID == a {
			t.Fatal("保留了源标签")
		}
		if tag.ID == b && tag.Name == "信号处理" {
			found = true
		}
	}
	if !found {
		t.Fatal("未保留新名称")
	}
}

func TestComponentWritesReturnCandidatesAndKeepUnspecifiedSpecifications(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api/components"
	body := `{"model":"旧型号","tags":["直插"],"package":"测试封装","lcsc_code":"c321","primary_value_raw":"10k","attributes":{"精度":"1%"},"notes":"备注"}`
	id := write(t, "POST", base, body, 201).ID
	conflict := write(t, "POST", base, `{"model":"不同","lcsc_code":"C321"}`, 409)
	if len(conflict.Matches) != 1 || conflict.Matches[0].ID != id || conflict.Matches[0].Model != "旧型号" {
		t.Fatalf("缺少候选 %+v", conflict)
	}
	forced := write(t, "POST", base, `{"model":"不同","lcsc_code":"C321","force":true}`, 201).ID
	url := fmt.Sprintf("%s/%d", base, id)
	write(t, "PATCH", url, `{"model":"新型号","notes":""}`, 200)
	write(t, "PATCH", url, `{"model":"","primary_value_raw":""}`, 400)
	var result struct{ Components []componentJSON }
	get(t, base+"?q=10k", 200, &result)
	if forced == id || len(result.Components) != 1 {
		t.Fatalf("写入数量不对 %+v", result)
	}
	c := result.Components[0]
	if c.ID != id || c.Model != "新型号" || c.Notes != "" || c.LCSCCode != "C321" || len(c.Tags) != 1 || c.Tags[0] != "直插" || c.Package != "测试封装" || c.Attributes["精度"] != "1%" || c.PrimaryValueRaw != "10k" {
		t.Fatalf("PATCH 覆盖了未修改字段 %+v", c)
	}
	write(t, "PATCH", url, `{"tags":[],"attributes":{}}`, 200)
	result.Components = nil
	get(t, base+"?q=10k", 200, &result)
	if len(result.Components) != 1 || len(result.Components[0].Tags) != 0 || len(result.Components[0].Attributes) != 0 {
		t.Fatalf("明确清空应生效 %+v", result)
	}
}

func loadGrid(t *testing.T, url string) grid {
	t.Helper()
	var got grid
	get(t, url, 200, &got)
	return got
}

func TestSingleSlotRejectsOccupiedTargetAndShrinkThenClearsOnlyBinding(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api"
	boxID := write(t, "POST", base+"/boxes", `{"name":"常用","rows":1,"cols":2}`, 201).ID
	id := write(t, "POST", base+"/components", `{"model":"现有"}`, 201).ID
	box := fmt.Sprintf("%s/boxes/%d", base, boxID)
	slot := box + "/slots/A2"
	write(t, "PUT", slot, fmt.Sprintf(`{"component_id":%d,"quantity":0}`, id), 200)
	p := write(t, "PUT", slot, `{"component":{"model":"错误"}}`, 409)
	if len(p.Conflicts) != 1 || p.Conflicts[0].Coord != "A2" || p.Conflicts[0].Component == nil || p.Conflicts[0].Component.ID != id || p.Conflicts[0].Quantity == nil || *p.Conflicts[0].Quantity != 0 {
		t.Fatalf("缺少占用详情 %+v", p)
	}
	p = write(t, "PATCH", box, `{"name":"缩格","cols":1}`, 409)
	if !slices.Equal(p.Coords, []string{"A2"}) || !strings.Contains(p.Error, "A2") {
		t.Fatalf("缩格应返回冲突坐标 %+v", p)
	}
	write(t, "PUT", slot, `{"component":{"model":"内联"},"overwrite":true,"quantity":3}`, 200)
	g := loadGrid(t, box)
	if g.Name != "常用" || g.Occupied != 1 || g.Slots[1].Component.Model != "内联" || *g.Slots[1].Quantity != 3 {
		t.Fatalf("未正确覆盖 %+v", g)
	}
	write(t, "POST", slot+"/clear", "{}", 200)
	if g := loadGrid(t, box); g.Occupied != 0 || g.Slots[1].Quantity != nil {
		t.Fatalf("未清空数量与绑定 %+v", g)
	}
	var library struct{ Components []componentJSON }
	get(t, base+"/components", 200, &library)
	if len(library.Components) != 2 {
		t.Fatalf("清空后应保留目录 %+v", library)
	}
}

func TestBatchReportsMalformedItemsAlongsideOtherConflicts(t *testing.T) {
	boxes := serve(t, openDrawer(t)) + "/api/boxes"
	id := write(t, "POST", boxes, `{"name":"校验","rows":1,"cols":4}`, 201).ID
	box := fmt.Sprintf("%s/%d", boxes, id)
	write(t, "PUT", box+"/slots/A1", `{"component":{"model":"原件"}}`, 200)
	const body = `{"dry_run":%t,"items":[
		{"coord":"A1","component":{"model":"覆盖"}},
		{"quantity":"12","coord":"A2","component":{"model":"错误数量"}},
		{"coord":"Z8","component":{"model":"越界"}},
		{"coord":"A3","component":{"model":"未知字段","typo":1}},
		{"coord":"A4","component":{"model":"有效"}}
	]}`
	for _, preview := range []bool{true, false} {
		got := write(t, "POST", box+"/slots/batch", fmt.Sprintf(body, preview), 409)
		issues := got.Conflicts
		if len(issues) != 4 || issues[0].Coord != "A1" || issues[0].Component == nil || issues[0].Component.Model != "原件" ||
			issues[1].Coord != "A2" || !strings.Contains(issues[1].Reason, "quantity") ||
			issues[2].Coord != "Z8" || issues[3].Coord != "A3" || issues[3].Reason == "" {
			t.Fatalf("应逐格报告占用、字段与越界问题 %+v", got)
		}
		if loadGrid(t, box).Occupied != 1 {
			t.Fatal("即使只有一条格式不正确，也不得提交")
		}
	}
	write(t, "POST", box+"/slots/batch", `{"items":[{"coord":"A2","quantity":"12","component":{"model":"错误数量"}}]}`, 409)
	write(t, "POST", box+"/slots/batch", `{"items":[`, 400)
}

func TestPreviewAndCommitReportUnstorableComponentFieldsPerSlot(t *testing.T) {
	boxes := serve(t, openDrawer(t)) + "/api/boxes"
	id := write(t, "POST", boxes, `{"name":"校验","rows":1,"cols":9}`, 201).ID
	box := fmt.Sprintf("%s/%d", boxes, id)
	const body = `{"dry_run":%t,"items":[
		{"coord":"A1","component":{"model":"可保存"}},
		{"coord":"A2","component":{"model":"LED\u0000"}},
		{"coord":"A3","component":{"model":"LED","package":"0603\u0000"}},
		{"coord":"A4","component":{"model":"LED","lcsc_code":"C123\u0000"}},
		{"coord":"A5","component":{"primary_value_raw":"4k7\u0000"}},
		{"coord":"A6","component":{"model":"LED","tags":["蓝\u0000"]}},
		{"coord":"A7","component":{"model":"LED","notes":"蓝\u0000光"}},
		{"coord":"A8","component":{"model":"LED","attributes":{"颜色\u0000":"蓝"}}},
		{"coord":"A9","component":{"model":"LED","attributes":{"颜色":"蓝\u0000光"}}}
	]}`
	for _, preview := range []bool{true, false} {
		got := write(t, "POST", box+"/slots/batch", fmt.Sprintf(body, preview), 409)
		if len(got.Conflicts) != 8 {
			t.Fatalf("应列出全部不可保存的格子 %+v", got)
		}
		for i, issue := range got.Conflicts {
			if issue.Coord != fmt.Sprintf("A%d", i+2) || !strings.Contains(issue.Reason, "空字符") {
				t.Fatalf("应指出含空字符的格子 %+v", issue)
			}
		}
	}
	if loadGrid(t, box).Occupied != 0 {
		t.Fatal("无效批次不应写入")
	}
}

func TestBatchProtectsAllOccupiedSlotsAndSupportsPreviewReuseAndCreate(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api"
	id := write(t, "POST", base+"/boxes", `{"name":"阻容","rows":1,"cols":3}`, 201).ID
	box := fmt.Sprintf("%s/boxes/%d", base, id)
	url := box + "/slots/batch"
	items := `"items":[{"coord":"A1","component":{"primary_value_raw":"4k7","tags":["贴片"]}},{"coord":"A2","component":{"model":"芯片"},"quantity":12}]`
	preview := write(t, "POST", url, `{"dry_run":true,`+items+"}", 200)
	if !preview.DryRun || preview.Count != 2 || loadGrid(t, box).Occupied != 0 {
		t.Fatalf("演练不应写入 %+v", preview)
	}
	write(t, "POST", url, `{"on_similar":"typo",`+items+"}", 400)
	write(t, "POST", url, `{"items":[]}`, 400)
	write(t, "POST", url, "{"+items+"}", 200)
	g := loadGrid(t, box)
	first := g.Slots[0].Component.ID
	extra := `{"items":[{"coord":"A3","component":{"model":"新建"}},{"coord":"A1","component":{"model":"一"}},{"coord":"A2","component":{"model":"二"}}]}`
	bad := write(t, "POST", url, extra, 409)
	if len(bad.Conflicts) != 2 || bad.Conflicts[0].Coord != "A1" || bad.Conflicts[0].Component.ID != first || bad.Conflicts[1].Coord != "A2" || bad.Conflicts[1].Component.Model != "芯片" || *bad.Conflicts[1].Quantity != 12 || loadGrid(t, box).Occupied != 2 {
		t.Fatalf("应一次返回全部占用格子并回滚 %+v", bad)
	}
	similar := `"items":[{"coord":"A3","component":{"primary_value_raw":"4.7kΩ"}}]`
	p := write(t, "POST", url, "{"+similar+"}", 409)
	if len(p.Conflicts) != 1 || len(p.Conflicts[0].Matches) != 1 || p.Conflicts[0].Matches[0].ID != first {
		t.Fatalf("缺少相似候选 %+v", p)
	}
	write(t, "POST", url, `{"on_similar":"reuse",`+similar+"}", 200)
	if loadGrid(t, box).Slots[2].Component.ID != first {
		t.Fatal("未复用已有元器件")
	}
	write(t, "POST", url, `{"overwrite":true,"on_similar":"create",`+similar+"}", 200)
	if loadGrid(t, box).Slots[2].Component.ID == first {
		t.Fatal("未强制创建")
	}
	p = write(t, "POST", url, `{"overwrite":true,"on_similar":"reuse",`+similar+"}", 409)
	if len(p.Conflicts) != 1 || len(p.Conflicts[0].Matches) != 2 {
		t.Fatalf("复用有歧义的候选应先确认 %+v", p)
	}
	var library struct{ Components []componentJSON }
	get(t, base+"/components", 200, &library)
	if len(library.Components) != 3 {
		t.Fatalf("演练或回滚新增了目录记录 %+v", library)
	}
}

func TestMoveAcrossSlotsAndBoxesPreservesQuantitiesAndRequiresExplicitSwap(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api"
	create := func(name, model string, qty int) (int64, string) {
		t.Helper()
		id := write(t, "POST", base+"/boxes", fmt.Sprintf(`{"name":%q,"rows":1,"cols":2}`, name), 201).ID
		url := fmt.Sprintf("%s/boxes/%d", base, id)
		write(t, "PUT", url+"/slots/A1", fmt.Sprintf(`{"component":{"model":%q},"quantity":%d}`, model, qty), 200)
		return id, url
	}
	a, boxA := create("常用", "红灯", 4)
	b, boxB := create("备用", "蓝灯", 0)
	url := base + "/slots/move-or-swap"
	write(t, "POST", url, fmt.Sprintf(`{"from":{"box_id":%d,"coord":"A1"},"to":{"box_id":%d,"coord":"A2"}}`, a, a), 200)
	move := fmt.Sprintf(`"from":{"box_id":%d,"coord":"A2"},"to":{"box_id":%d,"coord":"A1"}`, a, b)
	bad := write(t, "POST", url, "{"+move+"}", 409)
	if len(bad.Conflicts) != 1 || bad.Conflicts[0].Coord != "A1" || bad.Conflicts[0].Component.Model != "蓝灯" || *bad.Conflicts[0].Quantity != 0 {
		t.Fatalf("未返回目标占用详情 %+v", bad)
	}
	write(t, "POST", url, `{"allow_swap":true,`+move+"}", 200)
	left, right := loadGrid(t, boxA), loadGrid(t, boxB)
	if left.Slots[0].Component != nil || left.Slots[1].Component.Model != "蓝灯" || *left.Slots[1].Quantity != 0 || right.Slots[0].Component.Model != "红灯" || *right.Slots[0].Quantity != 4 {
		t.Fatalf("互换后元器件和数量错误 %+v %+v", left, right)
	}
}

func TestPreviewNeverOffersAnUncommittedComponentIDOrReusesInvalidSpecs(t *testing.T) {
	base := serve(t, openDrawer(t)) + "/api"
	id := write(t, "POST", base+"/boxes", `{"name":"校验","rows":1,"cols":2}`, 201).ID
	box := fmt.Sprintf("%s/boxes/%d", base, id)
	url := box + "/slots/batch"
	bad := write(t, "POST", url, `{"dry_run":true,"items":[{"coord":"A1","component":{"model":"待建"}},{"coord":"A2","component":{"model":"待建"}}]}`, 409)
	if len(bad.Conflicts) != 1 || len(bad.Conflicts[0].Matches) != 1 || bad.Conflicts[0].Matches[0].ID != 0 {
		t.Fatalf("演练中的批内候选不应分配可用 ID %+v", bad.Conflicts)
	}
	write(t, "POST", base+"/components", `{"model":"在库"}`, 201)
	bad = write(t, "POST", url, `{"on_similar":"reuse","items":[{"coord":"A1","component":{"model":"在库","tags":[" "]}},{"coord":"A2","component":{"model":"新建"},"quantity":-1}]}`, 409)
	if len(bad.Conflicts) != 2 || loadGrid(t, box).Occupied != 0 {
		t.Fatalf("复用也应拒绝非法字段 %+v", bad)
	}
}
