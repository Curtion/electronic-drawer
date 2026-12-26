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
	store      config.Store
	api        localapi.Server
	changes    *ui.Signal[int]
	httpPort   uint16
	httpError  string
	saved      config.Connection
	service    *drawer.Service
	page       *ui.Signal[string]
	message    *ui.Signal[string]
	connection *task
	openURL    func(string)
	copyText   func(string, func(error))
	target     boxTarget
}

func newApp(dir string) *app {
	config.IgnorePostgresEnvironment()
	store := config.Store{Dir: dir}
	saved, err := store.Load()
	first, message := "数据库连接", ""
	if err != nil {
		message = "无法读取已保存的连接，请重新填写"
	} else if saved != (config.Connection{}) {
		first = ""
	}
	return &app{
		httpPort: config.DefaultHTTPPort, store: store, saved: saved, page: ui.NewSignal(first), message: ui.NewSignal(message),
		openURL:  func(url string) { ui.Current().OpenURL(url) },
		copyText: func(text string, done func(error)) { ui.Current().WriteClipboardThen(text, done) },
	}
}

func (a *app) view() {
	a.connection = newTask()
	a.changes = ui.NewSignal(0)
	window := ui.Current()
	window.SetMenuPresentation(ui.PopoverMenus)
	light, dark := ui.LightTheme(), ui.DarkTheme()
	light.ScrollbarStyle, dark.ScrollbarStyle = scrollbar, scrollbar
	ui.Watch(window.Preferences, func(prefs, _ ui.Preferences) {
		window.SetThemes(light.WithPreferences(prefs), dark.WithPreferences(prefs))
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
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas), s.Align(s.Stretch)).Children(func() {
		ui.DynamicOn(a.page.Get, func(page string) {
			a.sidebar(page)
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				switch page {
				case "":
					ui.Spacer()
					ui.Text("正在连接数据库…").Style(muted, s.TextAlign(s.Center))
					ui.Spacer()
				case "AI 接入":
					a.aiAccess()
				case "数据库连接":
					a.settings()
				case "元件盒":
					a.boxes()
				case "标签":
					a.tags()
				case "元器件库":
					a.library()
				case "检索与筛选":
					a.search()
				}
			})
		})
	})
	if a.page.Peek() == "" {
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
			a.page.Set("检索与筛选")
		}, nil
	}, func(accept func(), err error) {
		if err != nil {
			a.message.Set("连接失败 · " + err.Error())
			a.page.Set("数据库连接")
			return
		}
		accept()
	})
}

func main() {
	mygo.App.SetLanguages("zh-Hans")
	mygo.App.WhenReady(func() {
		a := newApp("")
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
