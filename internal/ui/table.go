package ui

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/daixijun/kubeconfig-manager/internal/kube"
)

// tableColumns: 名称 stays fixed on the left and 操作 fixed on the right
// (Fixed pins them in place at their width); the columns between flex
// (Width 0 shares the room they leave), so the table always spans the
// window.
var tableColumns = []ui.TableColumn{
	{Title: "名称", Width: 260, Sortable: true, Fixed: true},
	{Title: "API Server", Width: 0, MinWidth: 180, Sortable: true},
	{Title: "用户", Width: 0, MinWidth: 80},
	{Title: "Namespace", Width: 0, MinWidth: 70},
	{Title: "凭证类型", Width: 0, MinWidth: 80},
	{Title: "操作", Width: 160, Fixed: true},
}

// table draws the context table: virtualized rows, keyed by context name so
// the selection and sort follow rows through refreshes.
func (a *App) table(c *ui.Context, t *ui.Theme) {
	rows := a.visibleRows()
	a.list.Sort = &a.sort
	a.list.Selected = &a.tableSel
	a.list.Key = func(row int) any { return rows[row].Name }
	a.list.Selection = &a.sel
	a.list.Label = func(row int) string { return rows[row].Name }
	// The chosen row otherwise fills with the accent at full strength,
	// drowning the credential badges (token's badge shares the accent
	// blue). CellSelect + CellsStyle repaint the choice in a quiet accent
	// tint instead, with text kept at its normal color.
	selBg := t.Accent.Alpha(0.12)
	if t.Dark {
		selBg = t.Accent.Alpha(0.2)
	}
	a.list.CellSelect = true
	a.list.CellsStyle = ui.CellsStyle{Row: selBg, Cell: selBg, CellText: t.Text}
	// Dragging any header edge freezes the flex columns before it into
	// Columns.Widths (so the dragged edge follows the pointer), which
	// would unpin the fixed 操作 column from the right edge. The layout
	// is app-designed and columns are not resizable: drop any frozen
	// widths on the flex columns every frame. (Fixed columns ignore
	// Widths and have no drag edge.)
	for _, col := range tableColumns {
		if !col.Fixed {
			delete(a.list.Columns.Widths, col.Title) // TableColumn.ID unset, so id() is Title
		}
	}

	if len(rows) == 0 {
		msg := "暂无 context，点击上方「导入配置」添加 kubeconfig"
		if a.query != "" {
			msg = "未找到匹配的 context"
		} else if a.loadErr != "" {
			msg = a.loadErr
		}
		ui.Column(c).FillWidth().Grow(1).Center().Gap(8).Children(func() {
			ui.Text(c, msg).TextColor(t.TextMuted)
		})
		return
	}

	a.list.CellMenu = func(m *ui.Menu, row, col int) {
		if row >= 0 && row < len(rows) {
			a.contextMenu(m, rows[row])
		}
	}
	// clicked is the row whose cell took a plain click this frame
	// (Element.RowClicked); a click that reports no real choice change
	// hit the row already chosen, which toggles it off again.
	clicked := -1
	tbl := ui.Table(c, &a.list, tableColumns, len(rows), func(row, col int) {
		ctx := rows[row]
		switch col {
		case 0:
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				nameTxt := ui.Text(c, ctx.Name).Bold()
				if nameTxt.RowClicked() {
					clicked = row
				}
				if ctx.Current {
					ui.Badge(c, "当前").Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
				}
				if a.iconButton(c, iconCopy, "复制集群名", false, false) {
					go a.copyCell("集群名", ctx.Name)
				}
			})
		case 1:
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				txt := ui.Text(c, ctx.Server).SingleLine().TruncateStart()
				if txt.RowClicked() {
					clicked = row
				}
				if a.iconButton(c, iconCopy, "复制 API Server", false, false) {
					go a.copyCell("API Server", ctx.Server)
				}
			})
		case 2:
			ui.Text(c, ctx.User).SingleLine().TruncateStart()
		case 3:
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				txt := ui.Text(c, ctx.Namespace).SingleLine().TruncateStart()
				if ctx.Namespace == "default" {
					txt.TextColor(t.TextMuted)
				}
				if txt.RowClicked() {
					clicked = row
				}
				if ctx.Namespace != "" && a.iconButton(c, iconCopy, "复制 Namespace", false, false) {
					go a.copyCell("Namespace", ctx.Namespace)
				}
			})
		case 4:
			authBadge(c, t, ctx.AuthType)
		case 5:
			// Flat icon actions for the common operations; the ⋯ button
			// keeps rename/delete one click away.
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
				if a.iconButton(c, iconSwitch, "切换为当前 context", ctx.Current || a.busySwitch[ctx.Name], false) {
					go a.switchContext(ctx.Name)
				}
				if a.iconButton(c, iconEdit, "编辑", false, false) {
					a.openEdit(ctx.Name)
				}
				if a.iconButton(c, iconCopy, "复制 kubeconfig", a.busyCopy[ctx.Name], false) {
					go a.copyKubeconfig(ctx.Name)
				}
				if a.iconButton(c, iconExport, "导出 kubeconfig…", false, false) {
					go a.exportContexts([]string{ctx.Name})
				}
				a.iconMenuButton(c, iconMore, "更多操作", func(m *ui.Menu) {
					a.contextMenu(m, ctx)
				})
			})
		}
	}).Grow(1)
	// A click on the row already chosen (Changed reports no new choice)
	// deselects it; a genuine choice was made by the engine above.
	if clicked >= 0 && clicked == a.tableSel && !tbl.Changed() {
		a.tableSel = -1
		a.sel.Clear()
	}
	if tbl.Submitted() {
		if a.tableSel >= 0 && a.tableSel < len(rows) {
			a.openEdit(rows[a.tableSel].Name)
		}
	}
}

// contextMenu fills a row's overflow menu (the ⋯ button and the
// right-click cell menu share it): only the operations not already
// flattened into the action row.
func (a *App) contextMenu(m *ui.Menu, ctx kube.ContextInfo) {
	name := ctx.Name
	if m.Item("重命名").Chosen() {
		a.openRename(name)
	}
	m.Separator()
	if m.Item("删除…").Danger().Chosen() {
		go a.confirmDelete(name)
	}
}

// switchContext writes the current-context line and refreshes UI + tray.
func (a *App) switchContext(name string) {
	a.win.Update(func() { a.busySwitch[name] = true })
	err := a.svc.SwitchContext(name)
	a.win.Update(func() {
		delete(a.busySwitch, name)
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
	a.win.Update(func() { a.busyCopy[name] = true })
	yaml, err := a.svc.ContextKubeconfig(name)
	if err == nil {
		mygo.Clipboard.WriteText(yaml)
	}
	a.win.Update(func() {
		delete(a.busyCopy, name)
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
	a.win.Update(func() {
		a.queueToast(ui.Toast{Title: "已复制 " + label, Description: text, Type: "success"})
	})
}

// confirmDelete asks with the purge checkbox baked into the native dialog,
// then deletes.
func (a *App) confirmDelete(name string) {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  a.win,
		Type:    mygo.MessageWarning,
		Title:   "确认删除？此操作不可撤销",
		Message: "删除 context " + name + "？",
		Detail:  "删除前会自动备份当前配置，但请谨慎操作。",
		Buttons:            []string{"再想想", "确认删除"},
		DestructiveButtons: []int{1},
		CheckboxLabel:      "同时清理不再被引用的 cluster / user",
		CheckboxChecked:    true,
	})
	if err != nil || res.Button != 1 {
		return
	}
	a.win.Update(func() { a.busyDelete[name] = true })
	derr := a.svc.DeleteContext(name, res.CheckboxChecked)
	a.win.Update(func() {
		delete(a.busyDelete, name)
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
		a.win.Update(func() { a.toastError("导出失败：" + errText(err)) })
		return
	}
	if path == "" {
		a.win.Update(func() { a.queueToast(ui.Toast{Title: "已取消导出", Type: "info"}) })
		return
	}
	a.win.Update(func() {
		a.queueToast(ui.Toast{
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
