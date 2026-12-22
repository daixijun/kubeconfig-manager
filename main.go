// KubeconfigManager is a MyGo native-UI desktop app managing
// ~/.kube/config: listing, importing/merging, switching, editing, deleting
// and exporting contexts, plus in-cluster user provisioning (RBAC).
package main

import (
	"errors"
	"log"
	"net"
	"net/url"

	"github.com/daixijun/kubeconfig-manager/internal/services"
	appui "github.com/daixijun/kubeconfig-manager/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

// appMenu is the menu bar: the application menu carries "检查更新" right
// after About; the edit menu keeps copy/paste, the window menu Cmd+M & co.
func appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Kubeconfig Manager", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
}

// updateErrorDetail is the line the update window shows under its message
// when a check or an install fails: the framework's own error names Go
// types, so the usual cases are said in the app's words.
func updateErrorDetail(err error) string {
	var dns *net.DNSError
	var urlErr *url.Error
	var netErr net.Error
	switch {
	case errors.As(err, &dns):
		return "无法解析更新服务器的域名，请检查网络连接后重试。"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "连接更新服务器超时，请检查网络连接后重试。"
	case errors.As(err, &urlErr):
		if host := hostOf(urlErr.URL); host != "" {
			return "无法连接更新服务器 " + host + "，请检查网络连接后重试。"
		}
	}
	return err.Error()
}

// hostOf returns the host of rawURL, or "" when it does not parse.
func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Host
}

func main() {
	mygo.App.SetName("Kubeconfig Manager")

	// 在线更新：启动 10 秒后及此后每天在后台检查，有新版本时弹出带
	// Release Notes（Markdown 渲染）的更新窗口；安装完成后询问是否立即
	// 重启（OfferRelaunch 让后台静默装好的更新也这样询问）。原生 UI
	// 应用没有声明支持的语言，窗口会落到英语；本应用界面是简体中文，
	// 更新窗口与「检查更新…」菜单项因此固定用它。
	mygo.Use(updater.New(updater.Options{
		OfferRelaunch: true,
		Language:      "zh-Hans",
		ErrorDetail:   updateErrorDetail,
	}))
	mygo.App.SetMenu(appMenu())

	svc := &services.Services{}
	app := appui.NewApp(svc)

	// The tray owns the menu-bar icon and the external-change watcher.
	tray := newTrayController(app)
	app.SetOnChange(tray.rebuild)

	var quitting bool
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		quitting = true
		tray.quitting = true
	})
	// Keep the process (and its tray) alive even if the window somehow
	// closes; quitting happens via the tray menu.
	mygo.App.OnWindowAllClosed(func() {})

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "Kubeconfig Manager",
			Width:           1100,
			Height:          720,
			MinWidth:        880,
			MinHeight:       560,
			BackgroundColor: "light-dark(#f5f6f8, #1a1b1e)",
			Content:         ui.View(app.View),
		})
		svc.AttachWindow(win)
		app.Attach(win)

		// Closing the window hides it; the app stays in the tray until the
		// user quits from the tray menu.
		win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting {
				e.PreventDefault()
				win.Hide()
			}
		})
		// Clicking the Dock icon reopens the window after it was closed.
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				win.Show()
				win.Focus()
			}
		})

		tray.start()
		app.Refresh()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
