package ui

import (
	"os"
	"strings"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// importState is the import modal's draft and result state.
type importState struct {
	policy   kube.ConflictPolicy
	fileName string
	fileText string
	pasted   string
	busy     bool
	result   *kube.ImportResult
}

// rawState is the raw-kubeconfig viewer's state; the editor holds the
// highlight buffer and must persist across frames.
type rawState struct {
	loading bool
	text    string
	ed      *editor.State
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

// The direct-entry editor's line metrics. At the default line height
// (13pt × 1.5) mygo rounds each line to 20 DIPs on a 1x display but 19.5
// on a 2x one, so a height that is a whole number of lines on the one
// scale cuts through the last line on the other; a fixed line height keeps
// the editor's height whole lines on every scale.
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
	a.importDraft = importState{policy: kube.ConflictRename}
	a.showImport = true
}

func (a *App) openRaw() {
	a.raw = rawState{loading: true}
	a.showRaw = true
	go func() {
		text, err := a.svc.ReadRaw()
		a.win.Update(func() {
			if err != nil {
				a.toastError("读取失败：" + errText(err))
				a.showRaw = false
				return
			}
			a.raw = rawState{text: text, ed: newYamlViewer(text)}
		})
	}()
}

func (a *App) openRename(name string) {
	a.renameName = name
	a.renameNew = name
	a.renameOpen = true
}

// modals renders every modal; closed ones cost one pointer check each.
func (a *App) modals(c *ui.Context) {
	a.importModal(c)
	a.rawModal(c)
	a.renameModal(c)
	a.editModal(c)
	a.rbacModal(c)
}

// importModal: pick a file or paste YAML, choose the conflict policy, then
// merge into the managed kubeconfig.
func (a *App) importModal(c *ui.Context) {
	st := &a.importDraft
	ui.Modal(c, &a.showImport, func() {
		if st.result != nil {
			importResultView(c, st)
			ui.Row(c).Gap(8).Justify(ui.End).Margin(16, 0, 0, 0).Children(func() {
				if ui.Button(c, "继续导入").Clicked() {
					a.openImport()
				}
				if ui.PrimaryButton(c, "完成").Clicked() {
					a.showImport = false
				}
			})
			return
		}

		ui.Column(c).Width(560).Gap(12).Children(func() {
			ui.Text(c, "导入 kubeconfig").Bold().FontSize(15)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "选择文件…").Disabled(st.busy).Clicked() {
					go a.pickImportFile()
				}
				if st.fileName != "" {
					ui.Text(c, st.fileName).TextColor(c.Theme().TextMuted).SingleLine().TruncateStart().Grow(1)
				} else {
					ui.Text(c, "支持 .yaml / .yml / .txt，读取后合并进当前配置").FontSize(12).TextColor(c.Theme().TextMuted).Grow(1)
				}
			})
			ta := ui.TextArea(c, &st.pasted).Height(120).Grow(1).
				Placeholder("或直接粘贴内容：apiVersion: v1\nkind: Config\nclusters: ...")
			ta.Disabled(st.fileText != "")
			ui.RadioGroup(c, func() {
				ui.Text(c, "重名冲突处理：").Bold()
				ui.Radio(c, &st.policy, kube.ConflictRename, "自动重命名（保留原有条目，新条目加后缀，如 ctx-a → ctx-a-1）")
				ui.Radio(c, &st.policy, kube.ConflictOverwrite, "覆盖同名条目")
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.showImport = false
				}
				if ui.PrimaryButton(c, "导入").Disabled(st.busy).Clicked() {
					go a.runImport()
				}
			})
		})
	})
}

// pickImportFile asks for a kubeconfig file and reads it into the draft.
func (a *App) pickImportFile() {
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
	a.win.Update(func() {
		if err != nil {
			a.toastError("读取文件失败：" + errText(err))
			return
		}
		a.importDraft.fileText = string(data)
		a.importDraft.fileName = baseName(paths[0])
		a.importDraft.pasted = ""
	})
}

// runImport merges the draft content and shows the four-way result.
func (a *App) runImport() {
	st := &a.importDraft
	content := strings.TrimSpace(st.fileText)
	if content == "" {
		content = strings.TrimSpace(st.pasted)
	}
	if content == "" {
		a.win.Update(func() { a.queueToast(ui.Toast{Title: "请选择文件或粘贴 kubeconfig 内容", Type: "info"}) })
		return
	}
	a.win.Update(func() { st.busy = true })
	res, err := a.svc.Import(content, st.policy)
	a.win.Update(func() {
		st.busy = false
		if err != nil {
			a.toastError("导入失败：" + errText(err))
			return
		}
		st.result = res
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// importResultView shows the added/renamed/overwritten/unchanged summary.
func importResultView(c *ui.Context, st *importState) {
	t := c.Theme()
	r := st.result
	ui.Column(c).Width(560).Gap(8).Children(func() {
		ui.Text(c, "导入完成").Bold().FontSize(15).TextColor(t.Success)
		line := func(label string, names []string) {
			ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
				ui.Textf(c, "%s（%d 个）：", label, len(names)).Shrink(0)
				ui.Text(c, strings.Join(names, "、")).TextColor(t.TextMuted).Grow(1)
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
func (a *App) rawModal(c *ui.Context) {
	ui.Modal(c, &a.showRaw, func() {
		ui.Column(c).Width(820).Height(560).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "kubeconfig 原文（只读）").Bold().FontSize(15).Grow(1)
				if a.raw.text != "" {
					if ui.Button(c, "复制全文").Clicked() {
						mygo.Clipboard.WriteText(a.raw.text)
						a.queueToast(ui.Toast{Title: "已复制到剪贴板", Type: "success"})
					}
				}
			})
			if a.raw.loading {
				ui.Spinner(c)
			} else if a.raw.text == "" {
				ui.Text(c, "（文件为空或不存在）").TextColor(c.Theme().TextMuted)
			} else {
				// The editor brings its own monospace font, scrolling and
				// a highlight theme that follows light/dark.
				editor.View(c, a.raw.ed).Grow(1).FillWidth()
			}
		})
	})
}

// renameModal: one text field with dedupe validation.
func (a *App) renameModal(c *ui.Context) {
	ui.Modal(c, &a.renameOpen, func() {
		name := a.renameName
		invalid := ""
		trimmed := strings.TrimSpace(a.renameNew)
		if trimmed == "" {
			invalid = "名称不能为空"
		} else if trimmed != name {
			for _, ctx := range a.contexts {
				if ctx.Name == trimmed {
					invalid = "该名称已存在"
					break
				}
			}
		}
		submit := func() {
			if invalid != "" || trimmed == name {
				a.renameOpen = false
				return
			}
			go a.runRename(name, trimmed)
		}
		ui.Column(c).Width(400).Gap(12).Children(func() {
			ui.Text(c, "重命名 context").Bold().FontSize(15)
			ui.Field(c, "新名称", func() {
				if ui.TextInput(c, &a.renameNew).AutoFocus().Placeholder("输入新的 context 名称").Submitted() {
					submit()
				}
			}).Error(invalid)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.renameOpen = false
				}
				if ui.PrimaryButton(c, "确定").Disabled(invalid != "").Clicked() {
					submit()
				}
			})
		})
	})
}

// runRename writes the new name and refreshes UI + tray.
func (a *App) runRename(oldName, newName string) {
	err := a.svc.RenameContext(oldName, newName)
	a.win.Update(func() {
		if err != nil {
			a.toastError("重命名失败：" + errText(err))
			return
		}
		a.renameOpen = false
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
