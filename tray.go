package main

import (
	_ "embed"
	"os"
	"sync"
	"time"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	appui "github.com/daixijun/kubeconfig-manager/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

//go:embed resources/trayicon.png
var trayIcon []byte

// trayController owns the system tray: a radio list of contexts that
// switches the current context directly from the menu bar.
//
// The menu is rebuilt as a whole (mygo.NewMenu + tray.SetMenu), serialized
// by mu so a rebuild cannot interleave with another. mygo marshals the
// native calls to the main thread internally, so rebuilds may run from any
// goroutine.
type trayController struct {
	app *appui.App

	mu       sync.Mutex
	tray     *mygo.Tray
	path     string
	lastMod  time.Time
	lastSize int64
	quitting bool
}

func newTrayController(app *appui.App) *trayController {
	return &trayController{app: app}
}

// start creates the tray icon and starts the file watcher; call from
// App.WhenReady.
func (t *trayController) start() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "kubeconfig-manager",
		Icon:           trayIcon,
		IconIsTemplate: true, // macOS tints it to match the menu bar
	})
	if err != nil {
		return // keep the app usable without a tray
	}
	t.mu.Lock()
	t.tray = tray
	t.mu.Unlock()
	t.rebuild() // initial menu

	// Pick up external edits (kubectl config use-context & co.).
	go t.watchFile()
}

// rebuild recreates the tray menu from the managed kubeconfig.
func (t *trayController) rebuild() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tray == nil {
		return
	}

	mgr := kube.NewManager()
	t.path = mgr.Path
	contexts, err := mgr.ListContexts()
	if err != nil {
		return // keep the previous menu on read errors
	}

	current := ""
	items := []*mygo.MenuItem{
		{Label: "Kubeconfig Manager", Disabled: true},
	}
	if current == "" {
		for _, ctx := range contexts {
			if ctx.Current {
				current = ctx.Name
				break
			}
		}
	}
	if current != "" {
		items = append(items, &mygo.MenuItem{Label: "当前 context：" + current, Disabled: true})
	} else {
		items = append(items, &mygo.MenuItem{Label: "当前 context：（未设置）", Disabled: true})
	}
	items = append(items, mygo.Separator())

	if len(contexts) == 0 {
		items = append(items, &mygo.MenuItem{Label: "（无 context，请打开主窗口导入）", Disabled: true})
	}
	for _, ctx := range contexts {
		// Radio 项贴合“单选 current-context”的语义：相邻 radio 互斥，点击
		// 非当前项会先取消旧项的勾选，菜单打开时也不会出现两个勾。
		name, isCurrent := ctx.Name, ctx.Current
		items = append(items, &mygo.MenuItem{
			Label:   name,
			Type:    mygo.MenuItemRadio,
			Checked: ctx.Current,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if isCurrent {
					return // 点击当前项：无需重写 kubeconfig，也无需重建菜单
				}
				go t.switchContext(name)
			},
		})
	}

	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: "打开主窗口", Click: func(*mygo.MenuItem, *mygo.Window) {
			t.app.ShowWindow()
		}},
		&mygo.MenuItem{Label: "刷新列表", Click: func(*mygo.MenuItem, *mygo.Window) {
			go t.rebuild()
		}},
		mygo.Separator(),
		// 托盘也放一个入口：主窗口关着时同样能手动检查更新。
		updater.MenuItem(),
		mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleQuit},
	)

	t.tray.SetMenu(mygo.NewMenu(items))

	if st, err := os.Stat(t.path); err == nil {
		t.lastMod, t.lastSize = st.ModTime(), st.Size()
	}
}

func (t *trayController) switchContext(name string) {
	if err := kube.NewManager().SwitchContext(name); err != nil {
		mygo.Dialog.Error("切换 context 失败", err.Error())
		return
	}
	// The switch is external from the window's point of view: refresh the
	// table, and rebuild this menu.
	t.app.Refresh()
	t.rebuild()
}

// watchFile polls the kubeconfig so changes made outside this app (kubectl,
// editors) reach the tray menu within a few seconds.
func (t *trayController) watchFile() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		// Snapshot under the lock so a concurrent rebuild cannot change the
		// path between the stat and the comparison.
		t.mu.Lock()
		path, lastMod, lastSize := t.path, t.lastMod, t.lastSize
		t.mu.Unlock()

		st, err := os.Stat(path)
		if err != nil {
			continue // file removed or unreadable: keep the last menu
		}
		if !st.ModTime().Equal(lastMod) || st.Size() != lastSize {
			t.rebuild()
			// The change came from outside the window; refresh the table.
			t.app.Refresh()
		}
	}
}
