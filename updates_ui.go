package main

import (
	"fmt"
	"net/url"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const repositoryURL = "https://github.com/Curtion/electronic-drawer"

func (a *app) aboutSettings() {
	u := a.updates
	phase := func() updatePhase { return u.state.Get().phase }
	ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text("电子元件盒 · Electronic Drawer").Style(subheading)
		version := normalizeVersion(u.host.version)
		if version == "" {
			ui.Text("开发构建").Style(muted)
		} else {
			ui.Text("v" + version).Style(muted)
		}
		ui.Spacer()
		ui.DynamicOn(phase, func(p updatePhase) {
			switch p {
			case updateChecking:
				actionButton("检查中…", nil, secondaryBtn).Disabled(true)
			case updateInstalling, updateReady:
				return
			default:
				actionButton("检查更新", refreshGlyph, secondaryBtn).Disabled(p == updateUnavailable).OnClick(func() { u.check(manualCheck) })
			}
		})
	})
	ui.DynamicOn(func() updatePhase { return u.state.Get().detailsPhase() }, func(p updatePhase) {
		switch p {
		case updateUnavailable, updateCurrent:
			ui.Text(func() string { return u.state.Get().message }).Style(muted)
		case updateAvailable, updateInstalling, updateFailed, updateReady:
			a.updateDetails(p, false)
		}
	})
	ui.Link(repositoryURL, "").Style(s.TextColor(accent), s.Underline(true), s.FontSize(13)).OnClick(func() { a.openURL(repositoryURL) })
}

// Keep the previous offer in place while a background check is in flight.
func (st updateState) detailsPhase() updatePhase {
	if st.phase == updateChecking && st.pending != nil {
		if st.message != "" {
			return updateFailed
		}
		return updateAvailable
	}
	return st.phase
}

func (a *app) updateBanner() {
	ui.DynamicOn(func() updatePhase {
		state := a.updates.state.Get()
		if state.hidden || state.pending == nil {
			return updateIdle
		}
		return state.detailsPhase()
	}, func(phase updatePhase) {
		if phase == updateIdle {
			return
		}
		ui.Column().Style(s.Background(tint), s.BorderColor(tintBorder), s.BorderWidth(0, 0, 1, 0), s.Padding(6, 16), s.Gap(5), s.NoShrink(true)).Children(func() {
			a.updateDetails(phase, true)
		})
	})
}

func (a *app) updateDetails(phase updatePhase, banner bool) {
	u := a.updates
	checking := func() bool { return u.state.Get().phase == updateChecking }
	disabled := func() bool { return checking() || a.connection.busy.Get() }
	version := func() string {
		if rel := u.state.Get().pending; rel != nil {
			return "v" + normalizeVersion(rel.version)
		}
		return ""
	}
	install := func() {
		if !a.connection.busy.Peek() {
			u.install()
		}
	}
	status := s.Of(s.TextColor(accent), s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(s.Semibold))
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		switch phase {
		case updateAvailable:
			ui.Text(func() string { return "新版本 " + version() }).Style(status)
			ui.Link("更新说明", "").Style(s.TextColor(accent), s.Underline(true), s.FontSize(13)).OnClick(func() {
				a.openURL(repositoryURL + "/releases/tag/" + url.PathEscape(version()))
			})
			actionButton("更新并重启", nil, primary).Disabled(disabled).OnClick(install)
		case updateInstalling:
			ui.Text(func() string { return "更新至 " + version() }).Style(status)
			ui.Text(func() string { return u.state.Get().progressText() }).Style(muted)
		case updateReady:
			ui.Text(func() string { return "新版本 " + version() + " 已就绪" }).Style(status)
			actionButton("立即重启", nil, primary).Disabled(a.connection.busy).OnClick(a.restartForUpdate)
		case updateFailed, updateUnavailable:
			message := func() string { return u.state.Get().message }
			ui.Text(message).Role(ui.RoleAlert).Style(s.Grow(1), s.MinWidth(0), s.TextColor(dangerText), s.FontSize(13), s.MaxLines(2), s.BreakAll(true)).Tooltip(message)
			ui.Show(func() bool { return phase == updateFailed && u.state.Get().pending != nil }, func() {
				actionButton("重试", refreshGlyph, accentBtn).Disabled(disabled).OnClick(install)
			})
		}
		if banner && (phase == updateAvailable || phase == updateFailed || phase == updateUnavailable) {
			actionButton("收起", closeGlyph, secondaryBtn).Disabled(checking).OnClick(u.dismiss)
		}
	})
	if phase == updateInstalling {
		ui.ProgressBar(func() float64 {
			st := u.state.Get()
			if st.total <= 0 {
				return -1
			}
			return min(1, float64(st.downloaded)/float64(st.total))
		}).Style(s.Width(s.Fill), s.Height(4), s.TextColor(accent)).Label("更新进度")
	}
}

func (st updateState) progressText() string {
	switch {
	case st.total > 0 && st.downloaded >= st.total:
		return "正在替换…"
	case st.total > 0:
		return fmt.Sprintf("%d%%", st.downloaded*100/st.total)
	case st.downloaded > 0:
		return fmt.Sprintf("%d 字节", st.downloaded)
	default:
		return "准备下载…"
	}
}

func (a *app) restartForUpdate() {
	if a.updates.ctx.Err() != nil || a.connection.busy.Peek() {
		return
	}
	// Relaunch can start the replacement before App.Run returns.
	a.updates.stop()
	a.api.Close()
	a.relaunch()
}
