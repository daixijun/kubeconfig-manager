package ui

import (
	"os"
	"strings"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// importSession is the import dialog's draft and result state, made anew
// for each import.
type importSession struct {
	policy   *ui.Signal[kube.ConflictPolicy]
	fileName *ui.Signal[string]
	fileText *ui.Signal[string]
	pasted   *ui.Signal[string]
	busy     *ui.Signal[bool]
	result   *ui.Signal[*kube.ImportResult] // nil until it succeeded
}

func newImportSession() *importSession {
	return &importSession{
		policy:   ui.NewSignal(kube.ConflictRename),
		fileName: ui.NewSignal(""),
		fileText: ui.NewSignal(""),
		pasted:   ui.NewSignal(""),
		busy:     ui.NewSignal(false),
		result:   ui.NewSignal[*kube.ImportResult](nil),
	}
}

// rawSession is the raw-kubeconfig viewer's state; the editor holds the
// highlight buffer and lives as long as the viewer is open.
type rawSession struct {
	loading *ui.Signal[bool]
	text    *ui.Signal[string]
	ed      *editor.State // set once the text arrived
}

// renameSession is the rename dialog's draft.
type renameSession struct {
	name    string // the context being renamed
	newName *ui.Signal[string]
}

// newYamlViewer builds a read-only, YAML-highlighted editor state for a
// kubeconfig text (raw viewer and RBAC result preview share it).
func newYamlViewer(text string) *editor.State {
	st := &editor.State{
		Buffer:   editor.NewBuffer(text),
		ReadOnly: true,
	}
	st.Buffer.SetLanguage(editor.LanguageFor("kubeconfig.yaml"))
	return st
}

// The direct-entry editor's line metrics. The editor's default line
// height rounds to 20 DIPs on a 1x display but 19.5 on a 2x one, so a
// height that is a whole number of lines on the one scale cuts through
// the last line on the other; a fixed line height keeps the editor's
// height whole lines on every scale.
const (
	editorFontSize  = 13
	editorLineDPs   = 20
	editorLineCount = 13
)

// newYamlEditor builds an editable, YAML-highlighted editor state for
// typing or pasting a kubeconfig (the edit modal's direct-entry tab). A
// pasted text is the usual input, so brackets and quotes are not closed
// on typing and no fold markers are shown; long lines (base64 CA data)
// wrap, as the text is read whole rather than scrolled sideways.
func newYamlEditor(placeholder string) *editor.State {
	st := &editor.State{
		Buffer:      editor.NewBuffer(""),
		Placeholder: placeholder,
		NoAutoClose: true,
		NoFolding:   true,
		SoftWrap:    true,
		LineHeight:  float32(editorLineDPs) / editorFontSize,
	}
	st.Buffer.SetLanguage(editor.LanguageFor("kubeconfig.yaml"))
	return st
}

func (a *App) openImport() {
	a.importing.Set(newImportSession())
}

func (a *App) openRaw() {
	st := &rawSession{loading: ui.NewSignal(true), text: ui.NewSignal("")}
	a.rawView.Set(st)
	go func() {
		text, err := a.svc.ReadRaw()
		a.post(func() {
			if err != nil {
				a.toastError("读取失败：" + errText(err))
				a.rawView.Set(nil)
				return
			}
			st.ed = newYamlViewer(text)
			st.text.Set(text)
			st.loading.Set(false)
		})
	}()
}

func (a *App) openRename(name string) {
	a.renaming.Set(&renameSession{name: name, newName: ui.NewSignal(name)})
}

// modals mounts each dialog; a closed one shows nothing until its signal
// holds a session again.
func (a *App) modals() {
	a.importModal()
	a.rawModal()
	a.renameModal()
	a.editModal()
	a.rbacModal()
}

// importModal: pick a file or paste YAML, choose the conflict policy, then
// merge into the managed kubeconfig.
func (a *App) importModal() {
	ui.DialogFor(a.importing, func(st *importSession, panel ui.Element) {
		panel.Style(s.Width(560))
		ui.Show(func() bool { return st.result.Get() != nil }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				importResultView(st.result.Peek())
				ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button("继续导入").OnClick(a.openImport)
					ui.PrimaryButton("完成").OnClick(func() { a.importing.Set(nil) })
				})
			})
		}, func() {
			a.importForm(st)
		})
	})
}

func (a *App) importForm(st *importSession) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("导入 kubeconfig").Style(s.FontWeight(s.Bold), s.FontSize(15))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("选择文件…").Disabled(st.busy).OnClick(func() {
				go a.pickImportFile(st)
			})
			ui.Show(func() bool { return st.fileName.Get() != "" }, func() {
				ui.Text(st.fileName).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1)).TruncateStart()
			}, func() {
				ui.Text("支持 .yaml / .yml / .txt，读取后合并进当前配置").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			})
		})
		ui.TextArea(st.pasted).
			Placeholder("或直接粘贴内容：apiVersion: v1\nkind: Config\nclusters: ...").
			Disabled(func() bool { return st.fileText.Get() != "" }).
			Style(s.Height(120), s.Grow(1))

		ui.RadioGroup(func() {
			ui.Text("重名冲突处理：").Style(s.FontWeight(s.Bold))
			ui.Radio(st.policy, kube.ConflictRename, "自动重命名（保留原有条目，新条目加后缀，如 ctx-a → ctx-a-1）")
			ui.Radio(st.policy, kube.ConflictOverwrite, "覆盖同名条目")
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { a.importing.Set(nil) })
			ui.PrimaryButton("导入").Disabled(st.busy).OnClick(func() {
				go a.runImport(st)
			})
		})
	})
}

// pickImportFile asks for a kubeconfig file and reads it into the draft.
func (a *App) pickImportFile(st *importSession) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win,
		Title:  "选择 kubeconfig 文件",
		Filters: []mygo.FileFilter{
			{Name: "kubeconfig", Extensions: []string{"yaml", "yml", "txt"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	a.post(func() {
		if err != nil {
			a.toastError("读取文件失败：" + errText(err))
			return
		}
		st.fileText.Set(string(data))
		st.fileName.Set(baseName(paths[0]))
		st.pasted.Set("")
	})
}

// runImport merges the draft content and shows the four-way result.
func (a *App) runImport(st *importSession) {
	content := strings.TrimSpace(st.fileText.Peek())
	if content == "" {
		content = strings.TrimSpace(st.pasted.Peek())
	}
	if content == "" {
		a.post(func() { a.toast(ui.Toast{Title: "请选择文件或粘贴 kubeconfig 内容", Type: "info"}) })
		return
	}
	policy := st.policy.Peek()
	a.post(func() { st.busy.Set(true) })
	res, err := a.svc.Import(content, policy)
	a.post(func() {
		st.busy.Set(false)
		if err != nil {
			a.toastError("导入失败：" + errText(err))
			return
		}
		st.result.Set(res)
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// importResultView shows the added/renamed/overwritten/unchanged summary.
func importResultView(r *kube.ImportResult) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text("导入完成").Style(s.FontWeight(s.Bold), s.FontSize(15), s.TextColor(s.Palette.Success))
		line := func(label string, names []string) {
			ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				ui.Textf("%s（%d 个）：", label, len(names)).Style(s.NoShrink(true))
				ui.Text(strings.Join(names, "、")).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1))
			})
		}
		line("新增", r.Added)
		if len(r.Renamed) > 0 {
			line("重命名", r.Renamed)
		}
		if len(r.Overwritten) > 0 {
			line("覆盖同名", r.Overwritten)
		}
		if len(r.Unchanged) > 0 {
			line("内容相同已跳过", r.Unchanged)
		}
	})
}

// rawModal: the read-only kubeconfig with YAML highlighting and copy-all.
func (a *App) rawModal() {
	ui.DialogFor(a.rawView, func(st *rawSession, panel ui.Element) {
		// The dialog's default look caps the panel at 560 wide; the
		// viewer outgrows that. Its height stays within what a window of
		// the minimum size leaves a dialog.
		panel.Style(s.Width(820), s.MaxWidth(820))
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text("kubeconfig 原文（只读）").Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
				ui.Show(func() bool { return st.text.Get() != "" }, func() {
					ui.Button("复制全文").OnClick(func() {
						mygo.Clipboard.WriteText(st.text.Peek())
						a.toast(ui.Toast{Title: "已复制到剪贴板", Type: "success"})
					})
				})
			})
			ui.Show(st.loading, func() {
				ui.Spinner()
			}, func() {
				ui.Show(func() bool { return st.text.Get() == "" }, func() {
					ui.Text("（文件为空或不存在）").Style(s.TextColor(s.Palette.TextMuted))
				}, func() {
					// The editor brings its own monospace font, scrolling
					// and a highlight theme that follows light/dark.
					editor.View(st.ed).Style(s.Width(s.Fill), s.Height(460))
				})
			})
		})
	})
}

// renameModal: one text field with dedupe validation.
func (a *App) renameModal() {
	ui.DialogFor(a.renaming, func(st *renameSession, panel ui.Element) {
		panel.Style(s.Width(400))
		name := st.name
		// invalid is the reason the new name cannot be saved, "" once it
		// can; it follows the draft and the context list.
		invalid := ui.NewMemoFunc(func() string {
			trimmed := strings.TrimSpace(st.newName.Get())
			switch {
			case trimmed == "":
				return "名称不能为空"
			case trimmed == name:
				return ""
			}
			for _, ctx := range a.contexts.Get() {
				if ctx.Name == trimmed {
					return "该名称已存在"
				}
			}
			return ""
		}, nil)
		submit := func() {
			if invalid.Peek() != "" || strings.TrimSpace(st.newName.Peek()) == name {
				a.renaming.Set(nil)
				return
			}
			go a.runRename(name, strings.TrimSpace(st.newName.Peek()))
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Text("重命名 context").Style(s.FontWeight(s.Bold), s.FontSize(15))
			ui.Field("新名称", func() {
				ui.TextInput(st.newName).Placeholder("输入新的 context 名称").OnSubmit(submit).AutoFocus()
			}).Error(invalid)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("取消").OnClick(func() { a.renaming.Set(nil) })
				ui.PrimaryButton("确定").Disabled(func() bool { return invalid.Get() != "" }).OnClick(submit)
			})
		})
	})
}

// runRename writes the new name and refreshes UI + tray.
func (a *App) runRename(oldName, newName string) {
	err := a.svc.RenameContext(oldName, newName)
	a.post(func() {
		if err != nil {
			a.toastError("重命名失败：" + errText(err))
			return
		}
		a.renaming.Set(nil)
		a.toastSuccess("已重命名："+oldName+" → "+newName, "")
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// baseName returns the final path element.
func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
