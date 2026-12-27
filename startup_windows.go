//go:build windows && mygo_updates

package main

import (
	"os"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func allowStartup() bool {
	exe, err := os.Executable()
	if err == nil && safePortableStart(exe, mygo.App.Version()) {
		return true
	}
	// MyGo's own dialogs require a running event loop, which is too late.
	message, _ := windows.UTF16PtrFromString(sharedDirectory.Error())
	title, _ := windows.UTF16PtrFromString("电子元件盒")
	windows.MessageBox(0, message, title, windows.MB_ICONWARNING)
	return false
}
