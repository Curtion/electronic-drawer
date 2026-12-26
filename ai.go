package main

import (
	"errors"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/localapi"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) aiAccess() {
	address := ui.NewSignal(a.api.Address())
	port := ui.NewSignal(strconv.Itoa(int(a.httpPort)))
	problem := ui.NewSignal(a.httpError)
	saved := ui.NewSignal(false)
	savePort := func() {
		saved.Set(false)
		n, err := strconv.ParseUint(strings.TrimSpace(port.Get()), 10, 16)
		if err != nil || n == 0 {
			problem.Set("HTTP 端口应为 1 到 65535 的整数")
			return
		}
		err = a.api.Listen(uint16(n), func(p uint16) error {
			if err := a.store.SaveHTTPPort(p); err != nil {
				return errors.New("无法保存端口，请检查本机配置目录的写入权限")
			}
			return nil
		})
		if err != nil {
			problem.Set(err.Error())
			return
		}
		a.httpPort, a.httpError = uint16(n), ""
		port.Set(strconv.Itoa(int(n)))
		address.Set(a.api.Address())
		problem.Set("")
		saved.Set(true)
	}
	ui.Column().Style(pageStyle).Children(func() {
		pageHeader("AI 接入", nil)
		ui.Column().Style(panel, s.Padding(16), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Show(func() bool { return address.Get() != "" }, func() {
					ui.Text("本地 HTTP 服务运行中").Style(subheading)
					ui.Text(address).Style(s.TextColor(accent))
				}, func() {
					ui.Text("本地 HTTP 服务未启动").Style(subheading)
				})
				ui.Spacer()
				ui.Text("HTTP 端口")
				ui.TextInput(port).OnChange(func() {
					saved.Set(false)
					problem.Set("")
				}).OnSubmit(savePort).Label("HTTP 端口").Style(inputStyle, s.Width(90))
				ui.Button("保存端口").Style(s.Height(34)).OnClick(savePort)
			})
			ui.Show(func() bool { return problem.Get() != "" }, func() {
				ui.Text(problem).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Show(saved, func() { ui.Text("端口已保存").Style(s.TextColor(accent)) })
			ui.Text("仅限受信任的本机环境。本机应用无需令牌即可读写库存。").Style(muted)
		})
		ui.DynamicOn(address.Get, func(url string) {
			if url != "" {
				a.skillPreview(url)
			}
		})
	})
}

func (a *app) skillPreview(address string) {
	skill := ui.NewSignal(localapi.Skill(address))
	copied := ui.NewSignal(false)
	failed := ui.NewSignal(false)
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text("Markdown Skill").Style(subheading)
		ui.Spacer()
		ui.Show(copied, func() { ui.Text("复制成功").Style(s.TextColor(accent)) })
		ui.Show(failed, func() { ui.Text("复制失败，请重试").Style(s.TextColor(s.Palette.Danger)) })
		ui.PrimaryButton("复制 Skill").Style(primary).OnClick(func() {
			copied.Set(false)
			failed.Set(false)
			a.copyText(skill.Get(), func(err error) {
				copied.Set(err == nil)
				failed.Set(err != nil)
			})
		})
	})
	ui.TextArea(skill).ReadOnly(true).Label("Skill 预览").Style(s.Height(0), s.Grow(1), s.MinHeight(100), s.Width(s.Fill))
}
