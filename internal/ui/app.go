// Package ui implements the application's native interface with MyGo's
// package ui. Since MyGo 1.0 the view is retained and signal-driven: View
// runs once, and the elements follow the signals kept on App. Those are
// written on the window's thread only (handlers run there, service
// results arrive through App.post).
package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/services"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// App holds every piece of UI state as signals: the context list, the
// table's selection/sort/search and the open dialog of each modal.
type App struct {
	svc *services.Services
	win *mygo.Window
	// ctx is the window's ui context, taken as the view is first made;
	// post uses it when no window is attached (tests).
	ctx *ui.Context

	// onChange is invoked after a UI-initiated kubeconfig mutation so the
	// main package can rebuild the tray menu.
	onChange func()

	// Data.
	configPath *ui.Signal[string]
	contexts   *ui.Signal[[]kube.ContextInfo]
	loading    *ui.Signal[bool]
	loadErr    *ui.Signal[string]

	// Theme: 0 = system, 1 = light, 2 = dark.
	themeMode *ui.Signal[int]

	// Table state. The selection is a set of context names, so it follows
	// rows across sorting and filtering.
	query *ui.Signal[string]
	sort  *ui.Signal[ui.SortOrder]
	sel   *ui.Set[string]
	// rows applies query and sort to contexts.
	rows *ui.Memo[[]kube.ContextInfo]

	// Open dialogs: each holds its session while it shows, nil when
	// closed (ui.DialogFor).
	importing *ui.Signal[*importSession]
	rawView   *ui.Signal[*rawSession]
	renaming  *ui.Signal[*renameSession]
	editing   *ui.Signal[*editState]
	rbac      *ui.Signal[*rbacModal]

	// In-flight single-context operations, by context name.
	busySwitch *ui.Set[string]
	busyCopy   *ui.Set[string]
	busyDelete *ui.Set[string]
}

// NewApp creates the application state around the given services.
func NewApp(svc *services.Services) *App {
	a := &App{
		svc:        svc,
		configPath: ui.NewSignal(""),
		contexts:   ui.NewSignalFunc([]kube.ContextInfo(nil), slices.Equal[[]kube.ContextInfo]),
		loading:    ui.NewSignal(false),
		loadErr:    ui.NewSignal(""),
		themeMode:  ui.NewSignal(0),
		query:      ui.NewSignal(""),
		sort:       ui.NewSignal(ui.SortOrder{}),
		sel:        ui.NewSet[string](),
		importing:  ui.NewSignal[*importSession](nil),
		rawView:    ui.NewSignal[*rawSession](nil),
		renaming:   ui.NewSignal[*renameSession](nil),
		editing:    ui.NewSignal[*editState](nil),
		rbac:       ui.NewSignal[*rbacModal](nil),
		busySwitch: ui.NewSet[string](),
		busyCopy:   ui.NewSet[string](),
		busyDelete: ui.NewSet[string](),
	}
	a.rows = ui.NewMemoFunc(func() []kube.ContextInfo { return filterSort(a.contexts.Get(), a.query.Get(), a.sort.Get()) }, slices.Equal[[]kube.ContextInfo])
	return a
}

// Attach wires the main window: service results are applied with
// Window.Update, and dialogs attach to it as sheets.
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

// post runs fn on the window's thread, where signals are written. Safe
// to call from any goroutine.
func (a *App) post(fn func()) {
	switch {
	case a.win != nil:
		a.win.Update(fn)
	case a.ctx != nil:
		a.ctx.Post(fn)
	default:
		fn()
	}
}

// Refresh reloads the context list and config path off the UI thread.
// Safe to call from any goroutine, any number of times.
func (a *App) Refresh() {
	a.post(func() { a.loading.Set(true) })
	go func() {
		list, err := a.svc.ListContexts()
		path := a.svc.GetConfigPath()
		a.post(func() {
			a.loading.Set(false)
			if err != nil {
				a.loadErr.Set(errText(err))
				return
			}
			a.loadErr.Set("")
			a.contexts.Set(list)
			a.configPath.Set(path)
			// Drop selection entries whose context vanished.
			live := map[string]bool{}
			for _, c := range list {
				live[c.Name] = true
			}
			for _, name := range a.sel.PeekKeys() {
				if !live[name] {
					a.sel.Delete(name)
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

// toast shows a toast; called on the window's thread.
func (a *App) toast(t ui.Toast) { ui.Current().AddToast(t) }

func (a *App) toastSuccess(title, desc string) {
	a.toast(ui.Toast{Title: title, Description: desc, Type: "success"})
}

func (a *App) toastError(title string) {
	a.toast(ui.Toast{Title: title, Type: "error", Timeout: -1})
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
	for _, c := range a.contexts.Peek() {
		if c.Current {
			return &c
		}
	}
	return nil
}

// isCurrent reports whether name is the current-context; for bindings.
func (a *App) isCurrent(name string) bool {
	for _, c := range a.contexts.Get() {
		if c.Name == name {
			return c.Current
		}
	}
	return false
}

// currentName returns the current context's name, "" when unset.
func (a *App) currentName() string {
	for _, c := range a.contexts.Get() {
		if c.Current {
			return c.Name
		}
	}
	return ""
}

// filterSort applies the search filter and sort to the contexts.
func filterSort(all []kube.ContextInfo, query string, order ui.SortOrder) []kube.ContextInfo {
	q := strings.ToLower(strings.TrimSpace(query))
	rows := slices.Clone(all)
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
	asc := !order.Descending
	less := func(x, y string) bool {
		if asc {
			return x < y
		}
		return x > y
	}
	switch order.Column {
	case "server":
		sort.SliceStable(rows, func(i, j int) bool { return less(rows[i].Server, rows[j].Server) })
	default: // "name" or unset: keep the kubeconfig's order when unsorted
		if order.Column != "" {
			sort.SliceStable(rows, func(i, j int) bool { return less(rows[i].Name, rows[j].Name) })
		}
	}
	return rows
}

// selectedNames returns the chosen context names in a stable order.
func (a *App) selectedNames() []string {
	names := slices.Clone(a.sel.PeekKeys())
	sort.Strings(names)
	return names
}

// View is the window's root view. It runs once; what changes is bound to
// the signals above.
func (a *App) View() {
	c := ui.Current()
	a.ctx = c
	accent := ui.Untrack(func() s.Color { return c.Preferences().Accent })
	c.SetThemes(appTheme(false).WithAccent(accent), appTheme(true).WithAccent(accent))
	// The app's own light/dark switch sits on top of the engine's theme;
	// it is applied as the user moves it (a native call, which waits for
	// the app in a test).
	ui.Watch(a.themeMode.Get, func(mode, prev int) {
		if mode != prev {
			a.applyTheme(mode)
		}
	})

	// Radius and the like never change with the switch; read them once.
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.header(t)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24), s.Gap(12)).Children(func() {
			a.toolbar(t)
			a.table(t)
		})
		a.modals()
	})
}

// header draws the top bar: title, current-context badge, config path and
// the theme switcher, as a plain surface strip with a hairline separator.
func (a *App) header(t *ui.Theme) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 24), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text("Kubeconfig Manager").Style(s.FontWeight(s.Bold), s.FontSize(15), s.NoShrink(true))
			ui.Show(func() bool { return a.currentName() != "" }, func() {
				ui.Badge(func() string { return "当前：" + a.currentName() }).
					Style(s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent))
			}, func() {
				ui.Badge("未设置当前 context")
			})
			ui.Spacer()
			ui.Show(func() bool { return a.configPath.Get() != "" }, func() {
				ui.Text(func() string { return shortenPath(a.configPath.Get()) }).
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).
					Tooltip(func() string { return a.configPath.Get() }).
					OnClick(func() { mygo.Clipboard.WriteText(a.configPath.Peek()) })
			})
			a.themeSwitcher(t)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
	})
}

// shortenPath folds the home directory to ~, eliding the middle of very
// long paths.
func shortenPath(path string) string {
	const max = 44
	p := path
	if i := strings.Index(p, "/Users/"); i == 0 {
		if j := strings.Index(p[1:], "/"); j >= 0 {
			p = "~" + p[1+j:]
		}
	}
	if len(p) <= max {
		return p
	}
	return p[:14] + "…" + p[len(p)-24:]
}

// toolbar draws the action bar: import/export/raw/rbac on the left, search
// and refresh on the right.
func (a *App) toolbar(t *ui.Theme) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		iconButtonLabel("导入配置", iconImport, true).OnClick(a.openImport)
		iconButtonLabel(func() string { return fmt.Sprintf("导出选中（%d）", a.sel.Len()) }, iconExport, false).
			Disabled(func() bool { return a.sel.PeekLen() == 0 }).
			OnClick(func() { go a.exportContexts(a.selectedNames()) })
		iconButtonLabel("查看原文", iconRaw, false).OnClick(a.openRaw)
		iconButtonLabel("用户授权", iconRbac, false).
			Disabled(func() bool { return len(a.contexts.Get()) == 0 }).
			OnClick(a.openRbac)
		ui.Spacer()
		ui.SearchField(a.query).Placeholder("搜索名称 / 集群 / 服务器 / 用户").Style(s.Width(260))
		ui.Show(func() bool { return a.query.Get() != "" }, func() {
			ui.Text(func() string {
				return fmt.Sprintf("匹配 %d / %d", len(a.rows.Get()), len(a.contexts.Get()))
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		iconButtonLabel("刷新", iconRefresh, false).Disabled(a.loading).OnClick(a.Refresh)
	})
}

// themeSwitcher is the segmented control choosing where the app's
// appearance follows: the system, light or dark, each an icon in a
// segment; the chosen one is tinted.
func (a *App) themeSwitcher(t *ui.Theme) {
	ui.Row().Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(t.Radius), s.Overflow(s.Clip)).
		Children(func() {
			for i, choice := range []struct {
				label string
				icon  *ui.SVG
			}{{"跟随系统", iconSystem}, {"浅色", iconSun}, {"深色", iconMoon}} {
				i := i
				ui.ButtonBase().Label(choice.label).Tooltip(choice.label).
					Style(s.Grow(1), s.Padding(t.Space(1.5), t.Space(3)), s.Align(s.Center), s.Justify(s.Center),
						s.TextColor(s.Palette.TextMuted),
						s.When(func() bool { return a.themeMode.Get() == i }, s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
						s.Hover(s.TextColor(s.Palette.Text))).
					OnClick(func() { a.themeMode.Set(i) }).
					Children(func() { ui.Icon(choice.icon).Style(s.FontSize(15)) })
			}
		})
}

// iconButtonLabel is a toolbar button with an icon before its label;
// primary gives it the primary look (导入配置).
func iconButtonLabel[V ui.StringValue](label V, icon *ui.SVG, primary bool) ui.Element {
	// Made once: an element is mounted as it is made, so a Button made
	// and then swapped for a PrimaryButton would stay as an empty button.
	var btn ui.Element
	if primary {
		btn = ui.PrimaryButton("")
	} else {
		btn = ui.Button("")
	}
	return btn.Label(label).Children(func() {
		ui.Icon(icon).Style(s.FontSize(14))
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// applyTheme switches the whole app appearance; native UI follows it
// automatically, like the antd build's ThemeProvider did.
func (a *App) applyTheme(mode int) {
	if a.win == nil {
		return
	}
	switch mode {
	case 1:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case 2:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
