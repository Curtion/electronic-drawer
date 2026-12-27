package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type themedScreen struct {
	screen
	window *ui.Context
	native mygo.ThemeSource
}

func launchWithTheme(t *testing.T, dir string) *themedScreen {
	t.Helper()
	a := newTestApp(dir)
	s := &themedScreen{}
	a.bindThemeSource(func(source mygo.ThemeSource) { s.native = source })
	s.screen = launchView(t, func() {
		s.window = ui.Current()
		a.view()
	}, 1000, 660)
	return s
}

func (s *themedScreen) checkTheme(label string, source mygo.ThemeSource, dark bool) {
	s.t.Helper()
	if !s.Checked(label) || s.window.Theme().Dark != dark || s.native != source {
		s.t.Fatalf("预期 %s，实际选中 %t，深色界面 %t，原生外观 %q", label, s.Checked(label), s.window.Theme().Dark, s.native)
	}
}

func TestThemeFollowsDesktopUntilLockedEvenWithoutDatabase(t *testing.T) {
	s := launchWithTheme(t, t.TempDir())
	s.SetDark(false)
	s.checkTheme("跟随系统", mygo.ThemeSystem, false)
	s.SetDark(true)
	s.checkTheme("跟随系统", mygo.ThemeSystem, true)
	s.click("浅色")
	s.checkTheme("浅色", mygo.ThemeLight, false)
	s.SetDark(false)
	s.SetDark(true)
	s.checkTheme("浅色", mygo.ThemeLight, false)
	s.click("深色")
	s.SetDark(false)
	s.checkTheme("深色", mygo.ThemeDark, true)
	s.click("跟随系统")
	s.checkTheme("跟随系统", mygo.ThemeSystem, false)
	s.SetDark(true)
	s.checkTheme("跟随系统", mygo.ThemeSystem, true)
}

func TestThemeRestoredOnFirstFrameWithoutConfiguringAPIPort(t *testing.T) {
	dir := t.TempDir()
	t.Run("只保存主题", func(t *testing.T) {
		s := launchWithTheme(t, dir)
		s.click("深色")
		raw, err := os.ReadFile(filepath.Join(dir, "preferences.json"))
		if err != nil {
			t.Fatal(err)
		}
		var prefs map[string]any
		if json.Unmarshal(raw, &prefs) != nil || prefs["theme"] != "dark" || prefs["http_port"] != nil {
			t.Fatalf("仅修改主题时不应写入临时端口，保存结果 %s", raw)
		}
	})
	s := launchWithTheme(t, dir)
	s.checkTheme("深色", mygo.ThemeDark, true)
	s.click("AI 接入")
	s.expect("本地服务运行中")
}

func TestThemeAndHTTPPortSurviveAlternatingChangesFromLegacyPreferences(t *testing.T) {
	dir := t.TempDir()
	oldPort, oldListener := testPort(t)
	newPort, newListener := testPort(t)
	if err := os.WriteFile(filepath.Join(dir, "preferences.json"), []byte(`{"http_port":`+oldPort+`}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("使用旧版端口并保存主题", func(t *testing.T) {
		oldListener.Close()
		s := launchWithTheme(t, dir)
		s.SetDark(true)
		s.checkTheme("跟随系统", mygo.ThemeSystem, true)
		s.click("AI 接入")
		s.expect("http://127.0.0.1:" + oldPort)
		s.click("设置")
		s.click("浅色")
	})
	t.Run("仅切换端口", func(t *testing.T) {
		s := launchWithTheme(t, dir)
		s.checkTheme("浅色", mygo.ThemeLight, false)
		s.click("AI 接入")
		s.expect("http://127.0.0.1:" + oldPort)
		s.fill("端口", newPort)
		newListener.Close()
		s.click("保存端口")
		s.expect("端口已保存")
	})
	s := launchWithTheme(t, dir)
	s.checkTheme("浅色", mygo.ThemeLight, false)
	s.click("AI 接入")
	s.expect("http://127.0.0.1:" + newPort)
}

func TestInvalidThemeFallsBackToSystemWithoutDisablingSavedPort(t *testing.T) {
	for _, value := range []string{`"other"`, "42"} {
		t.Run(value, func(t *testing.T) {
			dir := t.TempDir()
			port, reserved := testPort(t)
			path := filepath.Join(dir, "preferences.json")
			if err := os.WriteFile(path, []byte(`{"theme":`+value+`,"http_port":`+port+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			reserved.Close()
			s := launchWithTheme(t, dir)
			s.SetDark(true)
			s.checkTheme("跟随系统", mygo.ThemeSystem, true)
			s.click("AI 接入")
			if !s.HasText("http://127.0.0.1:" + port) {
				t.Fatal("主题无效时也应按已保存的端口启动本地服务")
			}
			s.click("保存端口")
			s.expect("端口已保存")
			raw, err := os.ReadFile(path)
			var prefs map[string]any
			if err != nil || json.Unmarshal(raw, &prefs) != nil || prefs["theme"] != "system" {
				t.Fatalf("保存时应使用有效主题，得到 %s，%v", raw, err)
			}
		})
	}
}

func TestThemeSaveFailureIsVisibleAndDoesNotBlockSettings(t *testing.T) {
	dir := t.TempDir()
	s := launchWithTheme(t, dir)
	blocked := filepath.Join(dir, "preferences.json")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	s.click("深色")
	s.checkTheme("深色", mygo.ThemeDark, true)
	if !s.HasText("无法保存主题") {
		t.Fatal("无法写入偏好时应提示主题仅本次生效")
	}
	s.click("AI 接入")
	s.expect("本地服务运行中")
	s.click("设置")
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	s.click("浅色")
	s.checkTheme("浅色", mygo.ThemeLight, false)
	s.leave("无法保存主题")
}

func TestCorruptPreferencesReportFailureAndCanBeSavedAgain(t *testing.T) {
	for _, data := range []string{`{"theme":`, "null"} {
		t.Run(data, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "preferences.json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			t.Run("重新选择主题", func(t *testing.T) {
				s := launchWithTheme(t, dir)
				s.SetDark(false)
				s.checkTheme("跟随系统", mygo.ThemeSystem, false)
				if !s.HasText("无法读取") {
					t.Error("设置页应说明无法读取偏好")
				}
				s.click("AI 接入")
				if !s.HasText("本地服务未启动") || !s.HasText("无法读取已保存的端口") {
					t.Error("偏好损坏时应提示端口错误并暂停本地服务")
				}
				s.click("设置")
				s.click("深色")
				if s.HasText("无法读取") || s.HasText("无法保存主题") {
					t.Error("应能重新保存损坏的偏好")
				}
			})
			s := launchWithTheme(t, dir)
			s.checkTheme("深色", mygo.ThemeDark, true)
			s.click("AI 接入")
			s.expect("本地服务运行中")
		})
	}
}
