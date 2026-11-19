// Package ui implements the application's native interface with MyGo's
// package ui: the window content is rebuilt from the App state on every
// frame, so all mutable data lives here and only ever changes on the main
// thread (view actions run in place, service results arrive through
// Window.Update).
package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/services"
)

// App holds every piece of UI state: the context list, the table's
// selection/sort/search and the draft state of each modal.
type App struct {
	svc *services.Services
	win *mygo.Window

	// onChange is invoked after a UI-initiated kubeconfig mutation so the
	// main package can rebuild the tray menu.
	onChange func()

	// Data.
	configPath string
	contexts   []kube.ContextInfo
	loading    bool
	loadErr    string

	// Theme: 0 = system, 1 = light, 2 = dark.
	themeMode int

	// Table state. The selection is keyed by context name, so it follows
	// rows across sorting and filtering.
	list     ui.ListState
	sel      ui.Selection[string]
	sort     ui.SortOrder
	tableSel int
	query    string

	// Modal switches.
	showImport bool
	showRaw    bool
	showRbac   bool
	editName   string // "" when closed
	editOpen   bool
	renameName string // "" when closed
	renameOpen bool

	importDraft importState
	raw         rawState
	renameNew   string
	edit        editState

	// Toasts queued by goroutines (win.Update) are drained into the
	// viewport by the view on the next frame.
	pendingToasts []ui.Toast

	rbac rbacModal

	// Tracks in-flight single-context operations to disable their buttons.
	busySwitch map[string]bool
	busyCopy   map[string]bool
	busyDelete map[string]bool
}

// NewApp creates the application state around the given services.
func NewApp(svc *services.Services) *App {
	a := &App{
		svc:        svc,
		busySwitch: map[string]bool{},
		busyCopy:   map[string]bool{},
		busyDelete: map[string]bool{},
	}
	a.list.RoundRows = true
	return a
}

// Attach wires the main window: service results are applied with
// win.Update, and dialogs attach to it as sheets.
func (a *App) Attach(win *mygo.Window) { a.win = win }

// SetOnChange registers the callback fired after UI-initiated kubeconfig
// mutations (the main package uses it to rebuild the tray menu).
func (a *App) SetOnChange(fn func()) { a.onChange = fn }

// ShowWindow reveals and focuses the main window (tray menu, Dock reopen).
func (a *App) ShowWindow() {
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

// Refresh reloads the context list and config path off the UI thread.
// Safe to call from any goroutine, any number of times.
func (a *App) Refresh() {
	a.win.Update(func() { a.loading = true })
	go func() {
		list, err := a.svc.ListContexts()
		path := a.svc.GetConfigPath()
		a.win.Update(func() {
			a.loading = false
			if err != nil {
				a.loadErr = errText(err)
			} else {
				a.loadErr = ""
				a.contexts = list
				a.configPath = path
				// Drop selection entries whose context vanished.
				live := map[string]bool{}
				for _, c := range list {
					live[c.Name] = true
				}
				for name := range a.sel.All() {
					if !live[name] {
						a.sel.Remove(name)
					}
				}
			}
		})
	}()
}

// notifyChange fires the tray-rebuild callback (UI-initiated mutations).
func (a *App) notifyChange() {
	if a.onChange != nil {
		a.onChange()
	}
}

// queueToast records a toast for the next frame; called on the main thread
// from win.Update closures.
func (a *App) queueToast(t ui.Toast) { a.pendingToasts = append(a.pendingToasts, t) }

func (a *App) toastSuccess(title, desc string) {
	a.queueToast(ui.Toast{Title: title, Description: desc, Type: "success"})
}

func (a *App) toastError(title string) {
	a.queueToast(ui.Toast{Title: title, Type: "error", Timeout: -1})
}

// errText renders an error for display, trimming wrapper noise.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}

// current returns the current context, or nil.
func (a *App) current() *kube.ContextInfo {
	for i := range a.contexts {
		if a.contexts[i].Current {
			return &a.contexts[i]
		}
	}
	return nil
}

// visibleRows applies the search filter and sort; called from the view.
func (a *App) visibleRows() []kube.ContextInfo {
	q := strings.ToLower(strings.TrimSpace(a.query))
	rows := make([]kube.ContextInfo, len(a.contexts))
	copy(rows, a.contexts)
	if q != "" {
		kept := rows[:0]
		for _, c := range rows {
			hay := strings.ToLower(c.Name + " " + c.Cluster + " " + c.Server + " " + c.User + " " + c.Namespace)
			if strings.Contains(hay, q) {
				kept = append(kept, c)
			}
		}
		rows = kept
	}
	asc := !a.sort.Descending
	less := func(x, y string) bool {
		if asc {
			return x < y
		}
		return x > y
	}
	switch a.sort.Column {
	case "server":
		sort.SliceStable(rows, func(i, j int) bool { return less(rows[i].Server, rows[j].Server) })
	default: // "name" or unset: keep the kubeconfig's order when unsorted
		if a.sort.Column != "" {
			sort.SliceStable(rows, func(i, j int) bool { return less(rows[i].Name, rows[j].Name) })
		}
	}
	return rows
}

// selectedNames returns the chosen context names in a stable order.
func (a *App) selectedNames() []string {
	names := make([]string, 0, a.sel.Len())
	for n := range a.sel.All() {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// View is the window's root view.
func (a *App) View(c *ui.Context) {
	t := c.Theme()

	// Toasts queued since the last frame.
	for _, ts := range a.pendingToasts {
		c.AddToast(ts)
	}
	a.pendingToasts = nil

	ui.Column(c).Fill().Children(func() {
		a.header(c, t)
		ui.Column(c).Fill().Padding(16, 24).Gap(12).Children(func() {
			a.toolbar(c, t)
			a.table(c, t)
		})
		a.modals(c)
	})
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Bottom(12).Right(12).ZIndex(100)
		for _, ts := range toasts {
			ui.ToastBase(c, ts)
		}
	})
}

// header draws the top bar: title, current-context badge, config path and
// the theme switcher.
func (a *App) header(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Fill().Padding(12, 24).Gap(12).AlignItems(ui.Center).Background(t.Inverse).Children(func() {
		ui.Text(c, "Kubeconfig Manager").Bold().FontSize(15).TextColor(t.InverseText).Shrink(0)
		if cur := a.current(); cur != nil {
			ui.Badge(c, "当前："+cur.Name).TextColor(t.InverseText)
		} else {
			ui.Badge(c, "未设置当前 context").TextColor(t.InverseText)
		}
		ui.Spacer(c)
		if a.configPath != "" {
			ui.Text(c, shortenPath(a.configPath)).FontSize(12).TextColor(t.InverseText).
				Opacity(0.65).SingleLine().Tooltip(a.configPath).
				OnClick(func() { mygo.Clipboard.WriteText(a.configPath) })
		}
		if ui.Segmented(c, &a.themeMode, "跟随系统", "浅色", "深色").Changed() {
			a.applyTheme()
		}
	})
}

// shortenPath folds the home directory to ~, eliding the middle of very
// long paths.
func shortenPath(path string) string {
	const max = 44
	s := path
	if i := strings.Index(s, "/Users/"); i == 0 {
		if j := strings.Index(s[1:], "/"); j >= 0 {
			s = "~" + s[1+j:]
		}
	}
	if len(s) <= max {
		return s
	}
	return s[:14] + "…" + s[len(s)-24:]
}

// toolbar draws the action bar: import/export/raw/rbac on the left, search
// and refresh on the right.
func (a *App) toolbar(c *ui.Context, t *ui.Theme) {
	selected := a.selectedNames()
	ui.Row(c).Fill().Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.PrimaryButton(c, "导入配置").Clicked() {
			a.openImport()
		}
		if ui.Button(c, fmt.Sprintf("导出选中（%d）", len(selected))).Disabled(len(selected) == 0).Clicked() {
			go a.exportContexts(selected)
		}
		if ui.Button(c, "查看原文").Clicked() {
			a.openRaw()
		}
		if ui.Button(c, "用户授权").Disabled(len(a.contexts) == 0).Clicked() {
			a.openRbac()
		}
		ui.Spacer(c)
		ui.SearchField(c, &a.query).Width(260).Placeholder("搜索名称 / 集群 / 服务器 / 用户")
		if a.query != "" {
			ui.Textf(c, "匹配 %d / %d", len(a.visibleRows()), len(a.contexts)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		}
		if ui.Button(c, "刷新").Disabled(a.loading).Clicked() {
			a.Refresh()
		}
	})
}

// applyTheme switches the whole app appearance; native UI follows it
// automatically, like the antd build's ThemeProvider did.
func (a *App) applyTheme() {
	switch a.themeMode {
	case 1:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case 2:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
