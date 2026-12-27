package main

import (
	"context"
	"errors"
	"log"

	"github.com/Curtion/electronic-drawer/internal/config"
	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/Curtion/electronic-drawer/internal/localapi"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type app struct {
	store          config.Store
	api            localapi.Server
	changes        *ui.Signal[int]
	httpPort       uint16
	httpError      string
	saved          config.Connection
	service        *drawer.Service
	page           *ui.Signal[pageID]
	message        *ui.Signal[string]
	theme          *ui.Signal[int]
	themeError     *ui.Signal[string]
	setThemeSource func(mygo.ThemeSource)
	connection     *task
	updates        *updater
	relaunch       func()
	openURL        func(string)
	copyText       func(string, func(error))
	target         boxTarget
}

func newApp(dir string) *app {
	config.IgnorePostgresEnvironment()
	store := config.Store{Dir: dir}
	saved, err := store.Load()
	first, message := pageSettings, ""
	if err != nil {
		message = "无法读取已保存的连接，请重新填写"
	} else if saved != (config.Connection{}) {
		first = pageConnecting
	}
	theme, err := store.LoadTheme()
	themeError := ""
	if err != nil {
		themeError = "无法读取已保存的主题，请重新选择"
	}
	return &app{
		httpPort: config.DefaultHTTPPort, store: store, saved: saved, page: ui.NewSignal(first), message: ui.NewSignal(message),
		theme:      ui.NewSignal(themeIndex(mygo.ThemeSource(theme))),
		themeError: ui.NewSignal(themeError),
		updates:    newUpdater(),
		relaunch:   func() { mygo.App.Relaunch() },
		openURL:    func(url string) { ui.Current().OpenURL(url) },
		copyText:   func(text string, done func(error)) { ui.Current().WriteClipboardThen(text, done) },
	}
}

func (a *app) view() {
	a.connection = newTask()
	a.changes = ui.NewSignal(0)
	window := ui.Current()
	window.SetMenuPresentation(ui.PopoverMenus)
	light, dark := ui.LightTheme(), ui.DarkTheme()
	light.ScrollbarStyle, dark.ScrollbarStyle = scrollbar, scrollbar
	type appearance struct {
		source mygo.ThemeSource
		prefs  ui.Preferences
	}
	ui.Watch(func() appearance {
		return appearance{themeOptions[a.theme.Get()].source, window.Preferences()}
	}, func(current, _ appearance) {
		switch current.source {
		case mygo.ThemeLight:
			window.SetTheme(light.WithPreferences(current.prefs))
		case mygo.ThemeDark:
			window.SetTheme(dark.WithPreferences(current.prefs))
		default:
			window.SetThemes(light.WithPreferences(current.prefs), dark.WithPreferences(current.prefs))
		}
	})
	a.api.OnWrite = func() {
		window.Post(func() { a.changes.Set(a.changes.Peek() + 1) })
	}
	port, err := a.store.LoadHTTPPort(a.httpPort)
	a.httpPort = port
	if err != nil {
		a.httpError = "无法读取已保存的端口，请重新保存"
	} else if err := a.api.Listen(port, nil); err != nil {
		a.httpError = err.Error()
	} else {
		a.httpPort = a.api.Port()
	}
	ui.OnCleanup(a.api.Close)
	a.updates.start(a.restartForUpdate)
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas), s.Align(s.Stretch)).Children(func() {
		ui.DynamicOn(a.page.Get, func(page pageID) {
			a.sidebar(page)
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				a.updateBanner()
				switch page {
				case pageConnecting:
					ui.Spacer()
					ui.Text("正在连接数据库…").Style(muted, s.TextAlign(s.Center))
					ui.Spacer()
				case pageAI:
					a.aiAccess()
				case pageSettings:
					a.settings()
				case pageBoxes:
					a.boxes()
				case pageTags:
					a.tags()
				case pageLibrary:
					a.library()
				case pageSearch:
					a.search()
				}
			})
		})
	})
	if a.page.Peek() == pageConnecting {
		window.Post(func() { a.open(a.saved, false) })
	}
}

// Only publish a new session once the schema and local settings are ready.
// On failure the old connection and the user's form are both retained.
func (a *app) open(c config.Connection, save bool) {
	a.message.Set("")
	run(a.connection, func(ctx context.Context) (func(), error) {
		raw, err := c.StringForDriver()
		if err != nil {
			return nil, err
		}
		service, err := drawer.Open(ctx, raw)
		if err != nil {
			return nil, err
		}
		if save {
			if err = a.store.Save(c); err != nil {
				service.Close()
				return nil, errors.New("无法保存连接，请检查配置目录写入权限")
			}
		}
		// The window may close before a posted completion is delivered.
		closeIfAbandoned := context.AfterFunc(a.connection.ctx, service.Close)
		return func() {
			if !closeIfAbandoned() {
				return
			}
			a.api.SetService(service)
			a.service, a.saved = service, c
			a.page.Set(pageSearch)
		}, nil
	}, func(accept func(), err error) {
		if err != nil {
			a.message.Set("连接失败 · " + err.Error())
			a.page.Set(pageSettings)
			return
		}
		accept()
	})
}

func main() {
	if !allowStartup() {
		return
	}
	mygo.App.SetLanguages("zh-Hans")
	mygo.App.WhenReady(func() {
		a := newApp("")
		a.bindThemeSource(mygo.Theme.SetSource)
		window := mygo.NewWindow(mygo.WindowOptions{
			Title: "电子元件盒 · Electronic Drawer",
			Width: 1320, Height: 840, MinWidth: 1000, MinHeight: 660,
			StateKey: "main", Content: ui.View(a.view),
		})
		if err := window.SetIcon(appIconPNG); err != nil {
			log.Printf("设置窗口图标失败：%v", err)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
