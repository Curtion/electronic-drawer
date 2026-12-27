package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const github = "https://github.com/Curtion/electronic-drawer"

func launchUpdater(t *testing.T, a *app) screen {
	t.Helper()
	return launchView(t, a.view, 1000, 920)
}

func TestUpdateDevelopmentBuildShowsRepositoryWithoutEnablingUpdates(t *testing.T) {
	a := newTestApp(t.TempDir())
	var opened string
	a.openURL = func(url string) { opened = url }
	s := launchUpdater(t, a)
	if !s.HasText("关于") || !s.HasText("开发构建不支持自动更新") {
		t.Fatalf("缺少开发构建信息，界面为 %q", s.Texts())
	}
	if check, ok := s.AccessByRole(ui.RoleButton, "检查更新"); !ok || !check.Disabled {
		t.Fatal("开发构建应禁用检查更新")
	}
	s.click(github)
	if opened != github {
		t.Fatalf("实际打开 %q", opened)
	}
}

func portableApp(t *testing.T, filename string) *app {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, filename)
	if err := os.WriteFile(exe, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(dir)
	a.updates.onResume = func(func()) func() { return func() {} }
	a.updates.host = updateHost{
		version:    " v1.2.3 ",
		executable: func() (string, error) { return exe, nil },
		enabled:    func() bool { return true },
	}
	return a
}

func TestUpdateAvailabilityForPortableBuilds(t *testing.T) {
	for _, tc := range []struct {
		exe      string
		writable bool
		reason   string
	}{
		{"Electronic-Drawer.EXE", true, ""},
		{"electronic-drawer (1).exe", true, "请改回 electronic-drawer.exe"},
		{"electronic-drawer.exe", false, "当前目录不可写，无法原地更新"},
	} {
		t.Run(tc.exe, func(t *testing.T) {
			a := portableApp(t, tc.exe)
			a.updates.host.enabled = func() bool { return tc.writable }
			subscribed := false
			a.updates.onResume = func(func()) func() { subscribed = true; return func() {} }
			s := launchUpdater(t, a)
			check, ok := s.AccessByRole(ui.RoleButton, "检查更新")
			if !s.HasText("v1.2.3") || s.HasText("vv1.2.3") {
				t.Fatalf("版本号显示错误，界面为 %q", s.Texts())
			}
			if !ok || subscribed != (tc.reason == "") || check.Disabled != (tc.reason != "") || tc.reason != "" && !s.HasText(tc.reason) {
				t.Fatalf("正式版更新可用性不符，界面为 %q", s.Texts())
			}
		})
	}
}

func TestPortableUpdateRespectsExistingFiles(t *testing.T) {
	for _, tc := range []struct {
		name, list string
		allowed    bool
	}{
		{"首次下载", "", true},
		{"本程序", "Electronic-Drawer.EXE\r\n", true},
		{"其他程序", "other.exe\n", false},
		{"混合清单", "electronic-drawer.exe\nother.exe\n", false},
		{"旧版程序", "Electronic Drawer.exe\nicon.png\n", false},
		{"空白清单", " \n", false},
		{"无法读取", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := portableApp(t, "electronic-drawer.exe")
			dir := a.store.Dir
			other := filepath.Join(dir, "other.exe")
			if err := os.WriteFile(other, []byte("保留"), 0600); err != nil {
				t.Fatal(err)
			}
			list := filepath.Join(dir, ".mygo-files")
			if tc.list != "" {
				if err := os.WriteFile(list, []byte(tc.list), 0600); err != nil {
					t.Fatal(err)
				}
			} else if !tc.allowed {
				if err := os.Mkdir(list, 0700); err != nil {
					t.Fatal(err)
				}
			}
			offerUpdate(a, func(context.Context, func(int64, int64)) error { return nil })
			a.relaunch = func() {}
			s := launchUpdater(t, a)
			updateButtons(s, "检查更新", 1, !tc.allowed)
			if tc.allowed {
				s.click("检查更新")
				s.expect("更新并重启")
				s.click("更新并重启")
				s.expect("已就绪")
			} else if !s.HasText("单独移到") {
				t.Fatal("目录冲突时应提示将程序移到独立目录")
			}
			if got, err := os.ReadFile(other); err != nil || string(got) != "保留" {
				t.Fatal("不应改动其他程序")
			}
		})
	}
}

func TestPortableUpdateWaitsForStartupBackupConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, mark string
		allowed    bool
	}{
		{"旧备份", "1.2.0\nfrom 1.1.0\n", false},
		{"本次升级", "1.2.3\nfrom 1.2.0\nstarted\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := portableApp(t, "electronic-drawer.exe")
			a.updates.host.version = "1.2.3"
			dir := a.store.Dir
			prev := filepath.Join(dir, ".mygo-previous")
			if err := os.Mkdir(prev, 0700); err != nil {
				t.Fatal(err)
			}
			for path, value := range map[string]string{
				".mygo-files":                          "electronic-drawer.exe\n",
				".mygo-previous/update":                tc.mark,
				".mygo-previous/electronic-drawer.exe": "旧程序",
			} {
				if err := os.WriteFile(filepath.Join(dir, path), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			offerUpdate(a, func(context.Context, func(int64, int64)) error {
				t.Error("不能替换未确认的备份")
				return errors.New("备份冲突")
			})
			s := launchUpdater(t, a)
			updateButtons(s, "检查更新", 1, !tc.allowed)
			if tc.allowed {
				// MyGo moves the backup aside when the first window appears.
				if err := os.Rename(prev, filepath.Join(dir, "confirmed")); err != nil {
					t.Fatal(err)
				}
				s.click("检查更新")
				s.expect("更新并重启")
				if err := os.Rename(filepath.Join(dir, "confirmed"), prev); err != nil {
					t.Fatal(err)
				}
				s.click("更新并重启")
				s.expect("单独移到")
			}
			if got, err := os.ReadFile(filepath.Join(prev, "update")); err != nil || string(got) != tc.mark {
				t.Fatal("不应改动未确认的备份")
			}
		})
	}
}

func TestPortableUpdateLeavesOtherApplicationsBackupsAlone(t *testing.T) {
	for _, name := range []string{".notes.old-1234", ".mygo-previous.old-other"} {
		t.Run(name, func(t *testing.T) {
			a := portableApp(t, "electronic-drawer.exe")
			path := filepath.Join(a.store.Dir, name)
			if err := os.WriteFile(path, []byte("保留"), 0600); err != nil {
				t.Fatal(err)
			}
			s := launchUpdater(t, a)
			updateButtons(s, "检查更新", 1, true)
			if got, err := os.ReadFile(path); err != nil || string(got) != "保留" {
				t.Fatal("不应删除其他程序的备份")
			}
		})
	}
}

func TestUpdateManualCheckCanRetryAfterAnError(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	results := make(chan error, 2)
	a.updates.host.check = func(ctx context.Context) (*release, error) {
		select {
		case err := <-results:
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s := launchUpdater(t, a)
	s.click("检查更新")
	s.expect("检查中…")
	if b, ok := s.AccessByRole(ui.RoleButton, "检查中…"); !ok || !b.Disabled {
		t.Fatal("检查中不应允许重复检查")
	}
	results <- &net.DNSError{Name: "github.com", IsNotFound: true}
	s.expect("检查更新失败", "请检查网络")
	s.click("检查更新")
	results <- nil
	s.expect("已是最新版本")
	if s.HasText("请检查网络") {
		t.Fatal("成功检查后仍显示先前错误")
	}
}

func TestUpdateOnlyOffersNewerStableVersions(t *testing.T) {
	for _, tc := range []struct{ version, want string }{
		{"1.9.0-beta.1", "更新信息无效"},
		{"invalid", "更新信息无效"},
		{"1.09.0", "更新信息无效"},
		{"1.9.0+build..1", "更新信息无效"},
		{"1.2.3+build.2", "已是最新版本"},
		{"1.9.0+build.1-x", "新版本 v1.9.0+build.1-x"},
	} {
		t.Run(tc.version, func(t *testing.T) {
			a := portableApp(t, "electronic-drawer.exe")
			a.updates.host.check = func(context.Context) (*release, error) {
				return &release{version: tc.version}, nil
			}
			s := launchUpdater(t, a)
			s.click("检查更新")
			s.Frame()
			s.leave("检查中…")
			if !s.HasText(tc.want) || s.HasText("更新并重启") != strings.HasPrefix(tc.want, "新版本") {
				t.Fatalf("版本 %q 的处理错误，界面为 %q", tc.version, s.Texts())
			}
		})
	}
}

func updateButtons(s screen, label string, count int, disabled bool) {
	s.t.Helper()
	var got int
	for _, n := range s.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == label {
			got++
			if n.Disabled != disabled {
				s.t.Fatalf("%q 按钮禁用态应为 %t", label, disabled)
			}
		}
	}
	if got != count {
		s.t.Fatalf("应有 %d 个 %q 按钮，实际看到 %d 个，界面为 %q", count, label, got, s.Texts())
	}
}

func TestUpdateAvailableInAboutAndBannerUntilDismissed(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	var opened string
	a.openURL = func(url string) { opened = url }
	a.updates.host.check = func(context.Context) (*release, error) { return &release{version: "v1.9.0"}, nil }
	s := launchUpdater(t, a)
	s.click("分项填写")
	s.fill("主机", "example.org")
	settings, _ := s.AccessByRole(ui.RoleButton, "设置")
	s.click("检查更新")
	s.expect("新版本 v1.9.0")
	updateButtons(s, "更新并重启", 2, false)
	now, _ := s.AccessByRole(ui.RoleButton, "设置")
	note, ok := s.AccessByRole(ui.RoleLink, "更新说明")
	if settings.Bounds != now.Bounds || !ok || note.Bounds.X < settings.Bounds.X+settings.Bounds.W || note.Bounds.Y >= 60 {
		t.Fatal("更新横幅应在右侧内容顶部，侧栏位置不变")
	}
	s.click("更新说明")
	if opened != github+"/releases/tag/v1.9.0" {
		t.Fatalf("横幅更新说明地址错误 %q", opened)
	}
	opened = ""
	s.click("收起")
	s.leave("收起")
	updateButtons(s, "更新并重启", 1, false)
	s.click("更新说明")
	if opened != github+"/releases/tag/v1.9.0" {
		t.Fatalf("关于更新说明地址错误 %q", opened)
	}
	s.click("检查更新")
	s.expect("收起", "example.org")
	s.click("AI 接入")
	s.expect("新版本 v1.9.0", "更新并重启", "本地服务运行中")
}

func TestUpdateScheduledCheckStartsAfterDelayAndRepeats(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	a.updates.delay = 100 * time.Millisecond
	a.updates.interval = 70 * time.Millisecond
	checks := make(chan time.Time, 4)
	a.updates.host.check = func(ctx context.Context) (*release, error) {
		select {
		case checks <- time.Now():
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &release{version: "1.9.0"}, nil
	}
	start := time.Now()
	s := launchUpdater(t, a)
	for i, minimum := range []time.Duration{80 * time.Millisecond, 45 * time.Millisecond} {
		select {
		case observed := <-checks:
			if observed.Sub(start) < minimum {
				t.Fatalf("第 %d 次后台检查过早触发", i+1)
			}
			start = observed
		case <-time.After(3 * time.Second):
			t.Fatalf("未触发第 %d 次后台检查", i+1)
		}
	}
	s.expect("新版本 v1.9.0", "收起")
}

func TestUpdateWakeRespectsIntervalClockRollbackAndDismissedVersion(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	a.updates.delay = 100 * time.Millisecond
	var wake func()
	a.updates.onResume = func(fn func()) func() { wake = fn; return func() {} }
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.updates.now = func() time.Time { return now }
	versions := make(chan string, 1)
	a.updates.host.check = func(ctx context.Context) (*release, error) {
		select {
		case v := <-versions:
			if v == "" {
				return nil, errors.New("暂时离线")
			}
			return &release{version: v}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s := launchUpdater(t, a)
	wake()
	s.Frame()
	if s.HasText("检查中…") {
		t.Fatal("启动检查前唤醒不应提前触发检查")
	}
	s.expect("检查中…")
	versions <- "1.9.0"
	s.expect("新版本 v1.9.0")
	now = now.Add(23 * time.Hour)
	wake()
	s.Frame()
	if s.HasText("检查中…") {
		t.Fatal("未满 24 小时不应补查")
	}
	now = now.Add(time.Hour)
	before, _ := s.AccessByRole(ui.RoleButton, "测试连接")
	wake()
	s.expect("检查中…")
	during, _ := s.AccessByRole(ui.RoleButton, "测试连接")
	if !s.HasText("新版本 v1.9.0") || during.Bounds != before.Bounds {
		t.Fatalf("后台复查不应收起横幅或移动当前页面，测试连接按钮位置 %v → %v", before.Bounds, during.Bounds)
	}
	updateButtons(s, "更新并重启", 2, true)
	wake()
	versions <- ""
	s.leave("检查中…")
	s.expect("新版本 v1.9.0", "收起")
	updateButtons(s, "更新并重启", 2, false)
	if s.HasText("暂时离线") {
		t.Fatal("后台检查失败应静默保留新版")
	}
	now = now.Add(24 * time.Hour)
	wake()
	s.expect("检查中…")
	versions <- "1.10.0-rc.1"
	s.leave("检查中…")
	if !s.HasText("新版本 v1.9.0") || s.HasText("更新信息无效") {
		t.Fatal("后台检查遇到异常版本应静默保留新版")
	}
	s.click("收起")
	s.leave("收起")
	for _, version := range []string{"1.9.0", "1.8.0", "1.9.0+build", "1.10.0"} {
		now = now.Add(-time.Hour)
		wake()
		s.expect("检查中…")
		versions <- version
		s.leave("检查中…")
		s.expect("新版本 v" + version)
		if s.HasText("收起") != (version == "1.10.0") {
			t.Fatalf("收起后仅更高版本应重新展示横幅，当前版本 %s", version)
		}
	}
}

func TestUpdateManualFailureVisibleAtMinimumWindowHeight(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	a.updates.host.check = func(context.Context) (*release, error) {
		return nil, errors.New("Get " + github + "/releases/latest/download/update-windows-amd64.json?x=" + strings.Repeat("w", 180) + ": context deadline exceeded")
	}
	s := launchView(t, a.view, 1000, 660)
	s.click("分项填写")
	s.Scroll(ui.Point{X: 490, Y: 419}, 0, 1800)
	s.Advance(500 * time.Millisecond)
	s.click("检查更新")
	s.expect("检查更新失败")
	s.Advance(500 * time.Millisecond)
	alert, ok := s.AccessByRole(ui.RoleAlert, "")
	if !ok || alert.Offscreen || alert.Bounds.H < alert.UnclippedBounds.H-1 {
		t.Fatalf("手动检查反馈被截断，可见 %v，完整 %v", alert.Bounds, alert.UnclippedBounds)
	}
}

func TestUpdateCoalescedChecksRefreshVersionAndLink(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	a.updates.delay = 0
	var wake func()
	a.updates.onResume = func(fn func()) func() { wake = fn; return func() {} }
	var opened string
	a.openURL = func(url string) { opened = url }
	now := time.Now()
	checked := make(chan struct{})
	a.updates.now = func() time.Time { return now }
	versions := make(chan string, 2)
	versions <- "1.9.0"
	versions <- "1.10.0"
	a.updates.host.check = func(ctx context.Context) (*release, error) {
		select {
		case version := <-versions:
			if version == "1.10.0" {
				close(checked)
			}
			return &release{version: version}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s := launchUpdater(t, a)
	s.expect("新版本 v1.9.0")
	now = now.Add(24 * time.Hour)
	wake()
	select {
	case <-checked:
	case <-time.After(3 * time.Second):
		t.Fatal("未补查")
	}
	s.Frame()
	s.leave("检查中…")
	s.click("更新说明")
	if !s.HasText("新版本 v1.10.0") || opened != github+"/releases/tag/v1.10.0" {
		t.Fatalf("同一帧内完成检查时链接和内容都应更新，打开了 %q，界面为 %q", opened, s.Texts())
	}
}

func offerUpdate(a *app, install func(context.Context, func(int64, int64)) error) {
	a.updates.host.check = func(context.Context) (*release, error) {
		return &release{version: "1.9.0", install: install}, nil
	}
}

func TestUpdateInstallProgressFallbackAndRetryFromAbout(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	type progressStep struct {
		done, total int64
		text        string
		fraction    float64
	}
	steps := make(chan progressStep, 1)
	finish := make(chan error, 1)
	offerUpdate(a, func(ctx context.Context, progress func(int64, int64)) error {
		for {
			select {
			case step := <-steps:
				progress(step.done, step.total)
			case err := <-finish:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})
	s := launchUpdater(t, a)
	s.click("检查更新")
	s.expect("新版本 v1.9.0")
	s.click("收起")
	s.leave("收起")
	s.click("更新并重启")
	s.Frame()
	if !s.HasText("准备下载…") {
		t.Fatalf("未开始下载 %q", s.Texts())
	}
	updateButtons(s, "收起", 0, false)
	updateButtons(s, "检查更新", 0, false)
	for _, step := range []progressStep{
		{1024, -1, "1024 字节", -1},
		{132096, -1, "132096 字节", -1},
		{250, 1000, "25%", 0.25},
		{1000, 1000, "正在替换…", 1},
		{1000, 2000, "50%", 0.5},
	} {
		steps <- step
		s.expect(step.text)
		count := 0
		for _, n := range s.AccessAll() {
			if n.Role == ui.RoleProgress {
				if n.Now != step.fraction {
					t.Fatalf("%s 进度条实际为 %v", step.text, n.Now)
				}
				count++
			}
		}
		if count != 2 || strings.Count(strings.Join(s.Texts(), " "), step.text) != 2 {
			t.Fatalf("横幅和关于应该同步显示进度 %q，界面为 %q", step.text, s.Texts())
		}
	}
	finish <- errors.New("mygo: installing the update: the update is not signed with the app's key as the archive of 1.9.0 for windows-amd64")
	s.expect("更新失败")
	if !s.HasText("更新包校验失败") || s.HasText("mygo:") {
		t.Fatalf("应显示可读的校验错误，界面为 %q", s.Texts())
	}
	s.expect("校验失败", "重试")
	updateButtons(s, "重试", 2, false)
	s.click("收起")
	s.leave("收起")
	s.click("重试")
	s.expect("准备下载…")
	steps <- progressStep{done: 1, total: 10}
	s.expect("10%")
	finish <- errors.New("mygo: installing the update: downloading: the download stalled: the connection sent nothing")
	s.expect("更新失败")
	if !s.HasText("超时") || s.HasText("mygo:") {
		t.Fatal("下载停滞应显示超时提示")
	}
}

func assertPortReleased(t *testing.T, addr string) {
	t.Helper()
	if addr == "" {
		t.Fatal("未启动本机服务")
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatalf("未释放本机端口 %s，重启无法接管：%v", addr, err)
	}
	ln.Close()
}

func TestUpdateAutoRelaunchAfterServiceAndWakeListenerClose(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	subscribed := false
	a.updates.onResume = func(func()) func() {
		subscribed = true
		return func() { subscribed = false }
	}
	offerUpdate(a, func(context.Context, func(int64, int64)) error { return nil })
	restarts := 0
	var addr string
	a.relaunch = func() {
		restarts++
		if subscribed {
			t.Error("重启之前没有注销唤醒监听")
		}
		assertPortReleased(t, addr)
	}
	s := launchUpdater(t, a)
	addr = strings.TrimPrefix(a.api.Address(), "http://")
	s.click("检查更新")
	s.expect("更新并重启")
	s.click("更新并重启")
	s.expect("已就绪")
	s.Frame()
	if restarts != 1 {
		t.Fatalf("空闲时应自动重启一次，实际 %d", restarts)
	}
}

func blockConnectionTest(s screen) func() {
	s.t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { ln.Close() })
	s.fill("PostgreSQL 连接串", "postgresql://user:password@"+ln.Addr().String()+"/test?sslmode=disable")
	s.click("测试连接")
	ln.SetDeadline(time.Now().Add(3 * time.Second))
	c, err := ln.Accept()
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { c.Close() })
	s.expect("正在连接…")
	return func() {
		c.Close()
		ln.Close()
		s.expect("连接失败")
	}
}

func TestUpdateBusyConnectionDefersRelaunchUntilRequested(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	installed := make(chan struct{})
	offerUpdate(a, func(ctx context.Context, progress func(int64, int64)) error {
		progress(3, 4)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-installed:
			return nil
		}
	})
	restarts := 0
	a.relaunch = func() { restarts++ }
	s := launchUpdater(t, a)
	s.click("检查更新")
	s.expect("更新并重启")
	releaseConnection := blockConnectionTest(s)
	updateButtons(s, "更新并重启", 2, true)
	releaseConnection()
	updateButtons(s, "更新并重启", 2, false)
	s.click("更新并重启")
	s.expect("75%")
	releaseConnection = blockConnectionTest(s)
	close(installed)
	s.expect("已就绪")
	updateButtons(s, "立即重启", 2, true)
	releaseConnection()
	updateButtons(s, "立即重启", 2, false)
	if restarts != 0 {
		t.Fatal("安装就绪时连接繁忙，空闲后也需要用户手动重启")
	}
	s.click("立即重启")
	s.Frame()
	if restarts != 1 {
		t.Fatalf("手动重启次数 %d", restarts)
	}
}

func TestUpdateClosingWindowCancelsCheckAndReleasesHTTPPort(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	stopped := make(chan struct{})
	started := make(chan struct{})
	var listening bool
	a.updates.onResume = func(func()) func() {
		listening = true
		return func() { listening = false }
	}
	a.updates.host.check = func(ctx context.Context) (*release, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}
	var addr string
	t.Run("检查时退出", func(t *testing.T) {
		s := launchUpdater(t, a)
		addr = strings.TrimPrefix(a.api.Address(), "http://")
		s.click("检查更新")
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("未开始检查")
		}
	})
	select {
	case <-stopped:
	default:
		t.Fatal("窗口关闭后检查仍在运行")
	}
	if listening {
		t.Fatal("窗口关闭后仍在监听唤醒")
	}
	assertPortReleased(t, addr)
}

func TestUpdateCheckReportsReadableErrorsWithoutImplementationDetails(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "超时"},
		{errors.New("mygo: checking for updates: GET " + github + "/releases/latest/download/update-windows-amd64.json: no response within 30s"), "超时"},
		{errors.New("mygo: checking for updates: the manifest of 1.9.0 has no signature2: build it with this MyGo"), "更新信息无效"},
		{errors.New("mygo: checking for updates: jsontext: invalid character"), "更新信息无效"},
		{errors.New("unexpected internal error"), "稍后重试"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			a := portableApp(t, "electronic-drawer.exe")
			a.updates.host.check = func(context.Context) (*release, error) { return nil, tc.err }
			s := launchUpdater(t, a)
			s.click("检查更新")
			s.expect("检查更新失败")
			if !s.HasText(tc.want) || s.HasText(tc.err.Error()) || s.HasText("mygo:") || s.HasText("signature2") || s.HasText("releases/latest") {
				t.Fatalf("应给出可读提示，界面为 %q", s.Texts())
			}
		})
	}
}

func TestUpdateRechecksDirectoryBeforeCheckAndInstall(t *testing.T) {
	for _, action := range []string{"检查更新", "更新并重启"} {
		t.Run(action, func(t *testing.T) {
			a := portableApp(t, "electronic-drawer.exe")
			var blocked atomic.Bool
			a.updates.host.enabled = func() bool { return !blocked.Load() }
			offerUpdate(a, func(context.Context, func(int64, int64)) error {
				t.Error("目录不可写时不应安装")
				return errors.New("目录不可写")
			})
			s := launchUpdater(t, a)
			if action == "更新并重启" {
				s.click("检查更新")
				s.expect("更新并重启")
				s.click("AI 接入")
			}
			blocked.Store(true)
			s.click(action)
			s.expect("当前目录不可写，无法原地更新")
			if action == "更新并重启" {
				s.click("收起")
				s.click("设置")
			}
			updateButtons(s, "检查更新", 1, true)
			updateButtons(s, "更新并重启", 0, false)
		})
	}
}

func TestUpdateBlockedFromBannerExplainsConflictOnCurrentPage(t *testing.T) {
	a := portableApp(t, "electronic-drawer.exe")
	offerUpdate(a, func(context.Context, func(int64, int64)) error {
		t.Error("目录中已有其他程序的清单，不应安装")
		return errors.New("无法安装")
	})
	a.relaunch = func() { t.Error("不应重启") }
	s := launchUpdater(t, a)
	s.click("检查更新")
	s.expect("更新并重启")
	s.click("AI 接入")
	list := filepath.Join(a.store.Dir, ".mygo-files")
	if err := os.WriteFile(list, []byte("other.exe\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.click("更新并重启")
	s.leave("更新并重启")
	s.leave("准备下载…")
	if !s.HasText("单独移到") || !s.HasText("本地服务运行中") {
		t.Fatal("安装被拦截时应在 AI 接入页面保留提示")
	}
	updateButtons(s, "重试", 0, false)
	s.click("收起")
	s.leave("单独移到")
	s.click("设置")
	s.expect("单独移到")
	updateButtons(s, "检查更新", 1, true)
	if got, err := os.ReadFile(list); err != nil || string(got) != "other.exe\n" {
		t.Fatal("不应修改其他程序的清单")
	}
}
