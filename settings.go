package main

import (
	"cmp"
	"context"

	"github.com/Curtion/electronic-drawer/internal/config"
	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) settings() {
	ui.Column().Style(pageStyle).Children(func() {
		pageHeader("设置", nil)
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Align(s.Center)).Children(func() {
			settingsCard("数据库连接", a.connectionSettings)
			settingsCard("主题", a.themeSettings)
			settingsCard("关于", a.aboutSettings)
		})
	})
}

func settingsCard(title string, body func()) {
	ui.Column().Style(panel, s.Width(680), s.Padding(20), s.Gap(14), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(subheading)
		body()
	})
}

var themeOptions = []struct {
	label  string
	source mygo.ThemeSource
}{
	{"跟随系统", mygo.ThemeSystem},
	{"浅色", mygo.ThemeLight},
	{"深色", mygo.ThemeDark},
}

func themeIndex(source mygo.ThemeSource) int {
	var system int
	for i, option := range themeOptions {
		if option.source == source {
			return i
		}
		if option.source == mygo.ThemeSystem {
			system = i
		}
	}
	return system
}

// Set the title bar appearance before the native window is created.
func (a *app) bindThemeSource(set func(mygo.ThemeSource)) {
	a.setThemeSource = set
	set(themeOptions[a.theme.Peek()].source)
}

func (a *app) themeSettings() {
	labels := make([]string, len(themeOptions))
	for i, option := range themeOptions {
		labels[i] = option.label
	}
	ui.Segmented(a.theme, labels...).FillEqually().Label("主题").OnChange(func() {
		source := themeOptions[a.theme.Peek()].source
		if a.setThemeSource != nil {
			a.setThemeSource(source)
		}
		if err := a.store.SaveTheme(string(source)); err != nil {
			a.themeError.Set("无法保存主题，仅本次生效")
		} else {
			a.themeError.Set("")
		}
	})
	ui.Show(func() bool { return a.themeError.Get() != "" }, func() {
		ui.Text(a.themeError).Style(s.TextColor(s.Palette.Danger))
	})
}

func (a *app) connectionSettings() {
	initial := 0
	if a.saved.Host != "" {
		initial = 1
	}
	mode := ui.NewSignal(initial)
	dsn, host, port := ui.NewSignal(a.saved.DSN), ui.NewSignal(a.saved.Host), ui.NewSignal(cmp.Or(a.saved.Port, "5432"))
	db, user, password := ui.NewSignal(a.saved.Database), ui.NewSignal(a.saved.User), ui.NewSignal(a.saved.Password)
	ssl := ui.NewSignal(cmp.Or(a.saved.SSLMode, "verify-full"))
	reveal := ui.NewSignal(false)
	job := a.connection
	message := a.message
	current := func() config.Connection {
		if mode.Get() == 0 {
			return config.Connection{DSN: dsn.Get()}
		}
		return config.Connection{Host: host.Get(), Port: port.Get(), Database: db.Get(), User: user.Get(), Password: password.Get(), SSLMode: ssl.Get()}
	}
	tested := ui.NewSignal(config.Connection{})
	test := func() {
		draft := current()
		message.Set("")
		tested.Set(config.Connection{})
		run(job, func(ctx context.Context) (config.Connection, error) {
			raw, err := draft.StringForDriver()
			if err == nil {
				err = drawer.TestConnection(ctx, raw)
			}
			return draft, err
		}, func(c config.Connection, err error) {
			if err != nil {
				message.Set("连接失败 · " + err.Error())
				return
			}
			tested.Set(c)
		})
	}
	success := func() bool { return tested.Get() != (config.Connection{}) && tested.Get() == current() }
	plaintextWarning := func() bool {
		if mode.Get() == 1 {
			return drawer.AllowsRemotePlaintextHost(host.Get(), ssl.Get())
		}
		raw, err := (config.Connection{DSN: dsn.Get()}).StringForDriver()
		return err == nil && drawer.AllowsRemotePlaintext(raw)
	}

	ui.Segmented(mode, "粘贴连接串", "分项填写").FillEqually().Label("连接方式")
	ui.Show(func() bool { return mode.Get() == 0 }, func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text("PostgreSQL 连接串")
			ui.TextInput(dsn).Password(func() bool { return !reveal.Get() }).Placeholder("postgresql://user:password@host:5432/database").Label("PostgreSQL 连接串").Style(inputStyle)
		})
	}, func() {
		ui.Row().Style(s.Gap(12)).Children(func() {
			field("主机", host, "db.example.com")
			field("端口", port, "5432").Style(s.Grow(0), s.Width(104))
		})
		ui.Row().Style(s.Gap(12)).Children(func() {
			field("数据库名", db, "postgres")
			field("用户名", user, "postgres")
		})
		ui.Row().Style(s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text("密码")
				ui.TextInput(password).Password(func() bool { return !reveal.Get() }).Label("密码").Style(inputStyle)
			})
			ui.Column().Style(s.Width(160), s.Gap(6)).Children(func() {
				ui.Text("SSL 模式")
				ui.Select(ssl, []string{"verify-full", "verify-ca", "require", "prefer", "allow", "disable"}).Label("SSL 模式").Style(inputStyle)
			})
		})
	})
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Checkbox(reveal, "显示凭据")
		ui.Spacer()
		ui.Text("连接信息仅保存在本机").Style(muted)
	})
	ui.Show(plaintextWarning, func() {
		ui.Text("当前 SSL 模式允许明文传输凭据与数据，建议仅在可信内网或加密隧道中使用").Style(s.TextColor(s.Palette.Warning), s.FontSize(13))
	})
	ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message).Style(s.TextColor(s.Palette.Danger)) })
	ui.Show(success, func() { ui.Text("连接成功").Style(s.TextColor(accent)) })
	ui.Show(job.busy, func() { ui.Text("正在连接…").Style(muted) })
	ui.Divider()
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		ui.Show(func() bool {
			return a.service == nil && a.saved != (config.Connection{}) && message.Get() != "" && current() == a.saved
		}, func() {
			controlButton("重试连接", nil, secondaryBtn).Disabled(job.busy).OnClick(func() { a.open(a.saved, false) })
		})
		controlButton("测试连接", nil, accentBtn).Disabled(job.busy).OnClick(test)
		controlButton("保存并连接", nil, primary).Disabled(func() bool { return !success() || job.busy.Get() }).OnClick(func() { a.open(current(), true) })
	})
}
