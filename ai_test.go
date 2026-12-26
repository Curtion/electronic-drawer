package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Curtion/electronic-drawer/internal/testdb"
	"github.com/egoist/mygo/ui"
)

func (s screen) apiAddress() string {
	s.t.Helper()
	s.expect("本地服务运行中")
	for _, text := range s.Texts() {
		if strings.HasPrefix(text, "http://127.0.0.1:") {
			return text
		}
	}
	s.t.Fatal("未显示回环地址")
	return ""
}

func readAPI(t *testing.T, url string, status int, dest any) {
	t.Helper()
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("GET %s：%s", url, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(dest); err != nil {
		t.Fatal(err)
	}
}

func TestLocalAPIStaysAvailableAcrossDesktopConnectionAndStopsOnExit(t *testing.T) {
	dsn := testdb.New(t)
	var base string
	t.Run("启动并连接", func(t *testing.T) {
		s := launch(t, t.TempDir())
		s.click("AI 接入")
		s.expect("未连接")
		base = s.apiAddress()
		var health struct {
			Connected bool `json:"database_connected"`
			Address   string
		}
		readAPI(t, base+"/api/health", 200, &health)
		if health.Connected || health.Address != base {
			t.Fatalf("连接前健康状态不符 %+v", health)
		}
		var problem map[string]string
		readAPI(t, base+"/api/meta", 503, &problem)
		if !strings.Contains(problem["error"], "数据库连接") {
			t.Fatalf("未看到连接指引 %v", problem)
		}
		s.click("数据库连接")
		s.fill("PostgreSQL 连接串", dsn)
		s.click("测试连接")
		s.expect("连接成功")
		s.click("保存并连接")
		s.expect("已连接")
		readAPI(t, base+"/api/health", 200, &health)
		if !health.Connected || health.Address != base {
			t.Fatalf("连接后健康状态不符 %+v", health)
		}
		var meta struct{ Tags []struct{ Name string } }
		readAPI(t, base+"/api/meta", 200, &meta)
		if len(meta.Tags) < 23 {
			t.Fatal("连接后未获取预置标签")
		}
	})
	if base != "" {
		client := http.Client{Timeout: time.Second}
		if resp, err := client.Get(base + "/api/health"); err == nil {
			resp.Body.Close()
			t.Fatal("退出应用后仍在监听")
		}
	}
}

func TestLocalAPICopiesTheInventorySkillWithTheLiveAddress(t *testing.T) {
	s := workspace(t)
	s.click("AI 接入")
	base := s.apiAddress()
	field, ok := s.AccessByRole(ui.RoleTextField, "Skill 预览")
	if !ok || field.Offscreen {
		t.Fatal("缺少可见的 Skill 预览")
	}
	for _, entry := range []string{base, "GET /api/health", "GET /api/meta", "GET /api/boxes", "GET /api/boxes/{id}", "GET /api/tags", "GET /api/components", "A1", "扩展参数", "确认", "覆盖",
		"POST /api/boxes", "PATCH /api/boxes/{id}", "POST /api/tags", "PATCH /api/tags/{id}", "POST /api/tags/merge",
		"POST /api/components", "PATCH /api/components/{id}", "PUT /api/boxes/{id}/slots/{coord}", "POST /api/boxes/{id}/slots/{coord}/clear",
		"POST /api/slots/move-or-swap", "POST /api/boxes/{id}/slots/batch", "application/json", "dry_run", "on_similar", "allow_swap", "overwrite", "force", "笔误", "删除元件盒", "彻底删除元器件"} {
		if !strings.Contains(field.Value, entry) {
			t.Fatalf("Skill 中缺少 %s", entry)
		}
	}
	s.fill("Skill 预览", "覆盖原文")
	s.click("复制 Skill")
	s.expect("已复制")
	if text := s.Clipboard(); text != field.Value || strings.Contains(text, "postgres://") {
		t.Fatal("剪贴板应与只读预览完全一致，不含数据库连接串")
	}
}

func TestLocalAPICopyFeedbackTracksClipboardErrorsAndRetries(t *testing.T) {
	s := workspace(t)
	s.click("AI 接入")
	address := s.apiAddress()
	s.click("复制 Skill")
	s.expect("已复制")
	s.SetClipboard("保留原文")
	s.FailClipboard(errors.New("clipboard busy"))
	s.click("复制 Skill")
	s.Frame()
	if s.Clipboard() != "保留原文" || s.HasText("已复制") {
		t.Fatal("剪贴板拒绝写入后不应保留成功提示")
	}
	s.expect("复制失败")
	s.FailClipboard(nil)
	s.click("复制 Skill")
	s.expect("已复制")
	if !strings.Contains(s.Clipboard(), address) || s.HasText("复制失败") {
		t.Fatal("重试应复制当前地址并清除错误提示")
	}
}

func testPort(t *testing.T) (string, net.Listener) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), ln
}

func TestLocalAPISwitchesPortsAndRestoresTheSavedPortAndSkill(t *testing.T) {
	dir := t.TempDir()
	dsn := testdb.New(t)
	port, reserved := testPort(t)
	newURL := "http://127.0.0.1:" + port
	t.Run("连接后热切换", func(t *testing.T) {
		s := launch(t, dir)
		s.fill("PostgreSQL 连接串", dsn)
		s.click("测试连接")
		s.expect("连接成功")
		s.click("保存并连接")
		s.expect("已连接")
		s.click("AI 接入")
		old := s.apiAddress()
		s.fill("端口", port)
		s.click("复制 Skill")
		if !strings.Contains(s.Clipboard(), old) {
			t.Fatal("端口草稿提前生效")
		}
		reserved.Close()
		s.click("保存端口")
		s.expect(newURL, "端口已保存")
		s.click("复制 Skill")
		if !strings.Contains(s.Clipboard(), newURL) || strings.Contains(s.Clipboard(), old) {
			t.Fatal("复制内容未使用新地址")
		}
		var tags []map[string]any
		readAPI(t, newURL+"/api/tags", 200, &tags)
		if len(tags) == 0 {
			t.Fatal("切换时丢失数据库连接")
		}
		if resp, err := http.Get(old + "/api/health"); err == nil {
			resp.Body.Close()
			t.Fatal("旧端口仍可访问")
		}
	})
	t.Run("恢复端口和连接", func(t *testing.T) {
		s := launch(t, dir)
		s.expect("已连接")
		s.click("AI 接入")
		if s.apiAddress() != newURL {
			t.Fatal("重启后端口未恢复")
		}
		var tags []map[string]any
		readAPI(t, newURL+"/api/tags", 200, &tags)
	})
}

func TestLocalAPIRejectsUnavailablePortsAndRecoversFromAStartupConflict(t *testing.T) {
	dir := t.TempDir()
	occupied, listener := testPort(t)
	recovered, free := testPort(t)
	t.Run("启动时端口已被占用", func(t *testing.T) {
		a := newApp(dir)
		a.httpPort = uint16(listener.Addr().(*net.TCPAddr).Port)
		s := screen{ui.NewTester(a.view, 1000, 660), t}
		t.Cleanup(s.Close)
		s.click("AI 接入")
		s.expect("本地服务未启动", "已被占用")
		if s.HasText("复制 Skill") {
			t.Fatal("不应引导 AI 访问其他进程")
		}
		free.Close()
		s.fill("端口", recovered)
		s.click("保存端口")
		s.expect("端口已保存", "本地服务运行中")
		if s.apiAddress() != "http://127.0.0.1:"+recovered {
			t.Fatal("未恢复到新端口")
		}
		s.fill("端口", occupied)
		if s.HasText("端口已保存") {
			t.Error("端口输入变化后仍提示已保存")
		}
		s.click("保存端口")
		s.expect("已被占用")
		for _, bad := range []string{"0", "65536", "abc", "-1", ""} {
			s.fill("端口", bad)
			s.click("保存端口")
			s.expect("1 到 65535")
		}
		s.click("复制 Skill")
		if !strings.Contains(s.Clipboard(), s.apiAddress()) || strings.Contains(s.Clipboard(), ":"+occupied) {
			t.Fatal("切换失败后不应复制错误地址")
		}
		readAPI(t, s.apiAddress()+"/api/health", 200, new(map[string]any))
	})
	t.Run("失败的切换未写入偏好", func(t *testing.T) {
		s := launch(t, dir)
		s.click("AI 接入")
		if s.apiAddress() != "http://127.0.0.1:"+recovered {
			t.Fatal("重启后未恢复最近一次成功保存的端口")
		}
		readAPI(t, s.apiAddress()+"/api/health", 200, new(map[string]any))
	})
}

func TestLocalAPIReadsRemainAvailableWhileSwitchingDatabases(t *testing.T) {
	replacement := testdb.New(t)
	s, _, _ := searchScreen(t)
	s.click("AI 接入")
	endpoint := s.apiAddress() + "/api/meta"
	s.click("数据库连接")
	s.fill("PostgreSQL 连接串", replacement)
	s.click("测试连接")
	s.expect("连接成功")
	type options struct{ Packages []string }
	var before options
	readAPI(t, endpoint, 200, &before)
	if len(before.Packages) != 2 {
		t.Fatal("测试连接不应替换原数据库")
	}

	stop := make(chan struct{})
	var requests sync.WaitGroup
	requests.Go(func() {
		client := http.Client{Timeout: 3 * time.Second}
		for {
			select {
			case <-stop:
				return
			default:
			}
			resp, err := client.Get(endpoint)
			if err != nil {
				t.Error(err)
				return
			}
			var meta options
			err = json.NewDecoder(resp.Body).Decode(&meta)
			resp.Body.Close()
			if err != nil || resp.StatusCode != 200 || meta.Packages == nil || (len(meta.Packages) != 2 && len(meta.Packages) != 0) {
				t.Errorf("切换数据库期间检索失败 %s %+v %v", resp.Status, meta, err)
				return
			}
		}
	})
	defer func() { close(stop); requests.Wait() }()
	s.click("保存并连接")
	s.leave("保存并连接")
	var after options
	readAPI(t, endpoint, 200, &after)
	if len(after.Packages) != 0 || after.Packages == nil {
		t.Fatal("未切换至新数据库")
	}
}

func TestLocalAPIPreservesTheLiveAddressWhenSavingPreferencesFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	s := launch(t, dir)
	s.click("AI 接入")
	before := s.apiAddress()
	if err := os.WriteFile(dir, []byte("配置目录不可用"), 0600); err != nil {
		t.Fatal(err)
	}
	port, reserved := testPort(t)
	reserved.Close()
	s.fill("端口", port)
	s.click("保存端口")
	s.expect("无法保存端口")
	if s.apiAddress() != before {
		t.Fatal("保存失败后不应切换监听地址")
	}
	readAPI(t, before+"/api/health", 200, new(map[string]any))
	other, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal("保存失败后没有释放新端口")
	}
	other.Close()
}

func postInventory(t *testing.T, url, body string) int64 {
	t.Helper()
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct {
		ID    int64
		Error string
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || resp.StatusCode/100 != 2 {
		t.Fatalf("POST %s %s %s %v", url, resp.Status, result.Error, err)
	}
	return result.ID
}

// Advancing a frame for every wait iteration would trigger the 3s fallback poll.
func (s screen) beforePoll(start time.Time, texts ...string) {
	s.t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for _, text := range texts {
		for !s.HasText(text) && time.Now().Before(deadline) && s.Now().Sub(start) < 3*time.Second {
			if s.FrameRequested() {
				s.Frame()
			} else {
				time.Sleep(time.Millisecond)
			}
		}
		if !s.HasText(text) || s.Now().Sub(start) >= 3*time.Second {
			s.t.Fatalf("首轮轮询前未显示 %q，已过 %s，界面为 %q", text, s.Now().Sub(start), s.Texts())
		}
	}
}

func (s screen) beforePollEmptyBoxes(start time.Time) {
	s.t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for (!s.HasText("新建元件盒") || s.HasText("刷新")) && time.Now().Before(deadline) && s.Now().Sub(start) < 3*time.Second {
		if s.FrameRequested() {
			s.Frame()
		} else {
			time.Sleep(time.Millisecond)
		}
	}
	if !s.HasText("新建元件盒") || s.HasText("刷新") || s.Now().Sub(start) >= 3*time.Second {
		s.t.Fatalf("首轮轮询前未进入空元件盒视图，已过 %s，界面为 %q", s.Now().Sub(start), s.Texts())
	}
}

func TestExternalBatchRefreshesGridAndSearchBeforeFirstPoll(t *testing.T) {
	s := workspace(t)
	s.click("AI 接入")
	base := s.apiAddress() + "/api"
	start := s.Now()
	s.click("元件盒")
	s.beforePollEmptyBoxes(start)
	// The AI tool can have focus while the user watches the desktop grid.
	s.SetWindowActive(false)
	s.Frame()
	id := postInventory(t, base+"/boxes", `{"name":"外部入库","rows":2,"cols":2}`)
	s.beforePoll(start, "外部入库", "0 / 4")
	url := fmt.Sprintf("%s/boxes/%d/slots/batch", base, id)
	postInventory(t, url, `{"items":[{"coord":"A1","component":{"model":"稳压器"}},{"coord":"B2","component":{"model":"蓝灯"},"quantity":3}]}`)
	s.beforePoll(start, "2 / 4", "稳压器", "蓝灯", "×3")

	s.SetWindowActive(true)
	start = s.Now()
	s.click("检索与筛选")
	s.beforePoll(start, "找到 2 项", "外部入库 · B2")
	postInventory(t, url, `{"items":[{"coord":"B1","component":{"model":"开关","package":"轻触式"}}]}`)
	s.beforePoll(start, "找到 3 项", "外部入库 · B1", "封装 轻触式")
}

func TestExternalWritesRefreshLibraryAndTagsAndLeaveBoxDraftUntouched(t *testing.T) {
	s := workspace(t)
	s.click("AI 接入")
	base := s.apiAddress() + "/api"
	start := s.Now()
	s.click("元器件库")
	s.beforePoll(start, "找到 0 项")
	postInventory(t, base+"/components", `{"model":"外部元器件"}`)
	s.beforePoll(start, "外部元器件", "未入盒")

	start = s.Now()
	s.click("标签")
	s.beforePoll(start, "直插")
	postInventory(t, base+"/tags", `{"name":"外部标签"}`)
	s.beforePoll(start, "外部标签")

	start = s.Now()
	s.click("元件盒")
	s.beforePollEmptyBoxes(start)
	s.click("新建元件盒")
	s.fill("名称", "桌面草稿")
	postInventory(t, base+"/boxes", `{"name":"外部元件盒","rows":1,"cols":1}`)
	s.Frame()
	if field, ok := s.AccessByRole(ui.RoleTextField, "名称"); !ok || field.Value != "桌面草稿" {
		t.Fatal("外部写入打断元件盒编辑")
	}
	s.click("取消")
	s.beforePoll(start, "外部元件盒", "0 / 1")
}
