package ui

import (
	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tableColumns: 名称 has a fixed width on the left and 操作 on the right;
// the columns between flex (Width 0 shares the room they leave), so the
// table always spans the window with 操作 at its end.
//
// The sharing columns leave MinWidth unset on purpose. This MyGo beta
// hands a sharing column its MinWidth again on every pass of the sharing
// loop once its MinWidth is above an equal share (so in a narrow window
// with API Server at MinWidth 180): the column takes the room several
// times over and the others end up with nothing. (Fixed columns among
// sharing ones lay out the same way.)
var tableColumns = []ui.TableColumn{
	{Title: "名称", Width: 260, Sortable: true},
	{Title: "API Server", Width: 0, Sortable: true},
	{Title: "用户", Width: 0},
	{Title: "Namespace", Width: 0},
	{Title: "凭证类型", Width: 0},
	{Title: "操作", Width: 160},
}

// table draws the context table: virtualized rows, keyed by context name so
// the selection and sort follow rows through refreshes.
func (a *App) table(t *ui.Theme) {
	ui.Show(func() bool { return len(a.rows.Get()) == 0 }, a.emptyTable, func() {
		// The chosen rows would otherwise fill with the accent at full
		// strength, drowning the credential badges (token's badge shares
		// the accent blue), so they are painted in a quiet accent tint
		// with the text kept at its normal color. Whole rows are chosen,
		// as in Finder's list: no cell block, whose cursor cell draws a
		// border of its own.
		tbl := ui.Table(a.rows, func(c kube.ContextInfo) string { return c.Name }, tableColumns, func(c kube.ContextInfo, col int) {
			a.tableCell(t, c, col)
		}).
			Sort(a.sort).
			SelectMany(a.sel).
			RoundRows().
			RowLabel(func(c kube.ContextInfo) string { return c.Name }).
			CellMenu(func(m *ui.Menu, c kube.ContextInfo, _ int) { a.contextMenu(m, c) }).
			OnActivate(func(c kube.ContextInfo) { a.openEdit(c.Name) }).
			Style(s.Width(s.Fill), s.Grow(1))
		tbl.Rows.SelectionColor(t.Accent.Alpha(0.12))
		tbl.Rows.SelectionTextColor(t.Text)
	})
}

// emptyTable says why there are no rows.
func (a *App) emptyTable() {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		ui.Text(func() string {
			switch {
			case a.query.Get() != "":
				return "未找到匹配的 context"
			case a.loadErr.Get() != "":
				return a.loadErr.Get()
			}
			return "暂无 context，点击上方「导入配置」添加 kubeconfig"
		}).Style(s.TextColor(s.Palette.TextMuted))
	})
}

// tableCell builds the content of one cell.
func (a *App) tableCell(t *ui.Theme, ctx kube.ContextInfo, col int) {
	name := ctx.Name
	switch col {
	case 0:
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(name).Style(s.FontWeight(s.Bold))
			ui.Show(func() bool { return a.isCurrent(name) }, func() {
				ui.Badge("当前").Style(s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent))
			})
			iconButton(a, t, iconCopy, "复制集群名", false, false, func() { go a.copyCell("集群名", name) })
		})
	case 1:
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Text(ctx.Server).Style(s.SingleLine(true))
			iconButton(a, t, iconCopy, "复制 API Server", false, false, func() { go a.copyCell("API Server", ctx.Server) })
		})
	case 2:
		ui.Text(ctx.User).Style(s.SingleLine(true))
	case 3:
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			txt := ui.Text(ctx.Namespace).Style(s.SingleLine(true))
			if ctx.Namespace == "default" {
				txt.Style(s.TextColor(s.Palette.TextMuted))
			}
			if ctx.Namespace != "" {
				iconButton(a, t, iconCopy, "复制 Namespace", false, false, func() { go a.copyCell("Namespace", ctx.Namespace) })
			}
		})
	case 4:
		authBadge(ctx.AuthType)
	case 5:
		// Flat icon actions for the common operations; the ⋯ button
		// keeps rename/delete one click away.
		ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			iconButton(a, t, iconSwitch, "切换为当前 context",
				func() bool { return a.isCurrent(name) || a.busySwitch.Has(name) }, false,
				func() { go a.switchContext(name) })
			iconButton(a, t, iconEdit, "编辑", false, false, func() { a.openEdit(name) })
			iconButton(a, t, iconCopy, "复制 kubeconfig", func() bool { return a.busyCopy.Has(name) }, false, func() { go a.copyKubeconfig(name) })
			iconButton(a, t, iconExport, "导出 kubeconfig…", false, false, func() { go a.exportContexts([]string{name}) })
			a.iconMenuButton(t, iconMore, "更多操作", func(m *ui.Menu) { a.contextMenu(m, ctx) })
		})
	}
}

// contextMenu fills a row's overflow menu (the ⋯ button and the
// right-click cell menu share it): only the operations not already
// flattened into the action row.
func (a *App) contextMenu(m *ui.Menu, ctx kube.ContextInfo) {
	name := ctx.Name
	m.Item("重命名").OnClick(func() {
		a.openRename(name)
	})
	m.Separator()
	m.Item("删除…").Danger().OnClick(func() {
		go a.confirmDelete(name)
	})
}

// switchContext writes the current-context line and refreshes UI + tray.
func (a *App) switchContext(name string) {
	a.post(func() { a.busySwitch.Add(name) })
	err := a.svc.SwitchContext(name)
	a.post(func() {
		a.busySwitch.Delete(name)
		if err != nil {
			a.toastError("切换失败：" + errText(err))
			return
		}
		a.toastSuccess("已切换当前 context："+name, "")
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// copyKubeconfig puts the context's standalone kubeconfig on the clipboard.
func (a *App) copyKubeconfig(name string) {
	a.post(func() { a.busyCopy.Add(name) })
	yaml, err := a.svc.ContextKubeconfig(name)
	if err == nil {
		mygo.Clipboard.WriteText(yaml)
	}
	a.post(func() {
		a.busyCopy.Delete(name)
		if err != nil {
			a.toastError("复制失败：" + errText(err))
			return
		}
		a.toastSuccess("已复制 "+name+" 的 kubeconfig 到剪贴板", "")
	})
}

// copyCell puts a single row field (cluster name, API server, namespace)
// on the clipboard: the copy affordance of those columns' icon buttons.
func (a *App) copyCell(label, text string) {
	mygo.Clipboard.WriteText(text)
	a.post(func() {
		a.toast(ui.Toast{Title: "已复制 " + label, Description: text, Type: "success"})
	})
}

// confirmDelete asks with the purge checkbox baked into the native dialog,
// then deletes.
func (a *App) confirmDelete(name string) {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             a.win,
		Type:               mygo.MessageWarning,
		Title:              "确认删除？此操作不可撤销",
		Message:            "删除 context " + name + "？",
		Detail:             "删除前会自动备份当前配置，但请谨慎操作。",
		Buttons:            []string{"再想想", "确认删除"},
		DestructiveButtons: []int{1},
		CheckboxLabel:      "同时清理不再被引用的 cluster / user",
		CheckboxChecked:    true,
	})
	if err != nil || res.Button != 1 {
		return
	}
	a.post(func() { a.busyDelete.Add(name) })
	derr := a.svc.DeleteContext(name, res.CheckboxChecked)
	a.post(func() {
		a.busyDelete.Delete(name)
		if derr != nil {
			a.toastError("删除失败：" + errText(derr))
			return
		}
		a.toastSuccess("已删除 context："+name, "")
	})
	if derr == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// exportContexts shows the native save dialog and writes the standalone
// kubeconfig for the given contexts.
func (a *App) exportContexts(names []string) {
	path, err := a.svc.ExportContexts(names)
	if err != nil {
		a.post(func() { a.toastError("导出失败：" + errText(err)) })
		return
	}
	if path == "" {
		a.post(func() { a.toast(ui.Toast{Title: "已取消导出", Type: "info"}) })
		return
	}
	a.post(func() {
		a.toast(ui.Toast{
			Title:       "导出成功",
			Description: path,
			Type:        "success",
			Action:      "打开文件夹",
			OnAction:    func() { _ = a.svc.RevealPath(path) },
		})
	})
}

// authLabel maps the kubeconfig auth type to its display name, as the antd
// build's authColors keys did.
func authLabel(authType string) string {
	switch authType {
	case "token", "basic", "client-cert", "exec":
		return authType
	case "none":
		return "none"
	case "":
		return "none"
	default:
		return authType
	}
}
