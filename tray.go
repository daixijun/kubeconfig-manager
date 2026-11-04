package main

import (
	_ "embed"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed build/trayicon.png
var trayIcon []byte

// eventConfigChanged is emitted (Go + JS) after every kubeconfig mutation so
// the tray menu and the frontend table stay in sync.
const eventConfigChanged = "kubeconfig:changed"

func init() {
	// Register the event with its payload type: the binding generator emits a
	// typed constant for the frontend, and Emit validates the payload type.
	application.RegisterEvent[string](eventConfigChanged)
}

// trayController owns the system tray: a radio list of contexts that switches
// the current context directly from the menu bar.
//
// All native calls (SetMenu/dialogs) marshal to the main thread internally.
// Rebuilds are serialized by mu and always run off the main thread, so a
// rebuild waiting for the main thread cannot block a click handler that wants
// the same lock.
type trayController struct {
	app     *application.App
	window  *application.WebviewWindow
	systray *application.SystemTray

	// mu guards the menu build and the cached file state. Rebuilds create a
	// fresh menu (the documented way to replace a whole tray menu) and destroy
	// the previous one, so the build must not interleave.
	mu   sync.Mutex
	menu *application.Menu

	path     string
	lastMod  time.Time
	lastSize int64
}

func setupTray(app *application.App, window *application.WebviewWindow) *trayController {
	t := &trayController{app: app, window: window}
	t.systray = app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		t.systray.SetTemplateIcon(trayIcon)
	} else {
		t.systray.SetIcon(trayIcon)
	}
	t.rebuild() // before Run(): the setters only record state
	// Listeners run on the emitting goroutine, which may be the main thread
	// (e.g. a tray click). Rebuild from a fresh goroutine: it marshals native
	// menu calls back to the main thread, so blocking here could deadlock.
	app.Event.On(eventConfigChanged, func(*application.CustomEvent) {
		go t.rebuild()
	})
	// Pick up external edits (kubectl config use-context & co.).
	go t.watchFile()
	return t
}

// rebuild recreates the tray menu from the managed kubeconfig.
func (t *trayController) rebuild() {
	t.mu.Lock()
	defer t.mu.Unlock()

	mgr := kube.NewManager()
	t.path = mgr.Path
	contexts, err := mgr.ListContexts()
	if err != nil {
		return // keep the previous menu on read errors
	}

	current := ""
	menu := application.NewMenu()
	header := menu.Add("Kubeconfig Manager")
	header.SetEnabled(false)
	currentItem := menu.Add("当前 context：")
	currentItem.SetEnabled(false)
	menu.AddSeparator()

	if len(contexts) == 0 {
		empty := menu.Add("（无 context，请打开主窗口导入）")
		empty.SetEnabled(false)
	}
	for _, ctx := range contexts {
		if ctx.Current {
			current = ctx.Name
		}
		// Radio 项比 checkbox 更贴合“单选 current-context”的语义：
		// v3.1.0 起同组 radio 的勾选状态会互斥，点击非当前项会先
		// 取消旧项的勾选，菜单短暂打开时也不会出现两个勾。
		item := menu.AddRadio(ctx.Name, ctx.Current)
		name, isCurrent := ctx.Name, ctx.Current
		item.OnClick(func(*application.Context) {
			if isCurrent {
				return // 点击当前项：无需重写 kubeconfig，也无需重建菜单
			}
			go t.switchContext(name)
		})
	}

	menu.AddSeparator()
	menu.Add("打开主窗口").OnClick(func(*application.Context) {
		t.window.Show()
		t.window.Focus()
	})
	menu.Add("刷新列表").OnClick(func(*application.Context) {
		go t.rebuild()
	})
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(*application.Context) {
		t.app.Quit()
	})

	if current == "" {
		currentItem.SetLabel("当前 context：（未设置）")
	} else {
		currentItem.SetLabel("当前 context：" + current)
	}

	old := t.menu
	t.systray.SetMenu(menu)
	t.menu = menu
	// 不设置 tooltip：macOS 的系统托盘没有 tooltip（Wails 的 darwin 实现
	// 是空操作），当前 context 已显示在菜单标题里。
	if old != nil {
		application.InvokeSync(old.Destroy)
	}
	if st, err := os.Stat(t.path); err == nil {
		t.lastMod, t.lastSize = st.ModTime(), st.Size()
	}
}

func (t *trayController) switchContext(name string) {
	if err := kube.NewManager().SwitchContext(name); err != nil {
		t.app.Dialog.Error().SetTitle("切换 context 失败").SetMessage(err.Error()).Show()
		return
	}
	// The event listener rebuilds the menu; the same event refreshes the
	// frontend table.
	t.app.Event.Emit(eventConfigChanged, name)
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
		}
	}
}
