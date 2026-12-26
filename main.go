package main

import (
	"context"
	"errors"
	"log"

	"github.com/Curtion/electronic-drawer/internal/config"
	"github.com/Curtion/electronic-drawer/internal/drawer"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type app struct {
	store      config.Store
	saved      config.Connection
	service    *drawer.Service
	page       *ui.Signal[string]
	message    *ui.Signal[string]
	connection *task
	openURL    func(string)
	target     boxTarget
}

func newApp(dir string) *app {
	config.IgnorePostgresEnvironment()
	store := config.Store{Dir: dir}
	saved, err := store.Load()
	first, message := "数据库设置", ""
	if err != nil {
		message = "读取本机连接配置失败，请检查文件或重新配置"
	} else if saved != (config.Connection{}) {
		first = ""
	}
	return &app{
		store: store, saved: saved, page: ui.NewSignal(first), message: ui.NewSignal(message),
		openURL: func(url string) { ui.Current().OpenURL(url) },
	}
}

func (a *app) view() {
	a.connection = newTask()
	ui.OnCleanup(func() {
		if a.service != nil {
			a.service.Close()
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas), s.Align(s.Stretch)).Children(func() {
		ui.DynamicOn(a.page.Get, func(page string) {
			if a.service != nil {
				a.sidebar(page)
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				switch page {
				case "":
					ui.Spacer()
					ui.Text("正在连接数据库…").Style(muted, s.TextAlign(s.Center))
					ui.Spacer()
				case "数据库设置":
					a.settings()
				case "元件盒":
					a.boxes()
				case "分类管理":
					a.categories()
				case "元器件库":
					a.library()
				case "检索与筛选":
					a.search()
				}
			})
		})
	})
	if a.page.Peek() == "" {
		a.open(a.saved, false)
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
				return nil, errors.New("无法保存连接，请检查本机用户配置目录的写入权限")
			}
		}
		// The window may close before a posted completion is delivered.
		closeIfAbandoned := context.AfterFunc(a.connection.ctx, service.Close)
		return func() {
			if !closeIfAbandoned() {
				return
			}
			if a.service != nil {
				go a.service.Close()
			}
			a.service, a.saved = service, c
			a.page.Set("检索与筛选")
		}, nil
	}, func(accept func(), err error) {
		if err != nil {
			a.message.Set("连接失败 · " + err.Error() + "，请重试")
			a.page.Set("数据库设置")
			return
		}
		accept()
	})
}

func main() {
	mygo.App.SetLanguages("zh-Hans")
	mygo.App.WhenReady(func() {
		a := newApp("")
		mygo.NewWindow(mygo.WindowOptions{
			Title: "电子元件盒 · Electronic Drawer",
			Width: 1320, Height: 840, MinWidth: 1000, MinHeight: 660,
			StateKey: "main", Content: ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
