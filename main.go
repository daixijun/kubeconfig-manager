// KubeconfigManager is a MyGo native-UI desktop app managing
// ~/.kube/config: listing, importing/merging, switching, editing, deleting
// and exporting contexts, plus in-cluster user provisioning (RBAC).
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/daixijun/kubeconfig-manager/internal/services"
	appui "github.com/daixijun/kubeconfig-manager/internal/ui"
)

func main() {
	mygo.App.SetName("Kubeconfig Manager")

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
