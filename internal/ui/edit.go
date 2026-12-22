package ui

import (
	"fmt"
	"strings"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Edit modal tabs.
const (
	editTabForm = iota
	editTabKubeconfig
)

// editState is the edit modal's draft. Fields mirror EditModal.tsx; hidden
// credential groups stay nil in UpdateFields so existing kubeconfig values
// are preserved.
type editState struct {
	name    string
	loading bool
	busy    bool
	tried   bool
	tab     int

	detail *kube.ContextDetail

	server   string
	nsDraft  string
	token    string
	username string
	password string
	cert     string
	key      string
	caData   string
	insecure bool

	// Direct-entry tab: the editor holds the pasted kubeconfig. The text is
	// parsed again whenever the buffer's version leaves kubeVer behind, and
	// the parse in flight (parseSeq) lands as kubePreview or kubeErr.
	kubeEd      *editor.State
	kubeVer     uint64
	kubeParsing bool
	kubePreview *kube.KubeconfigSummary
	kubeErr     string
	parseSeq    uint64
}

// credentialMode decides which credential fields the form offers, as
// EditModal.tsx's credentialMode did. Types it cannot edit (exec /
// auth-provider) only show a note.
func credentialMode(authType string) string {
	switch authType {
	case "token":
		return "token"
	case "basic":
		return "basic"
	case "client-cert":
		return "cert"
	case "none", "":
		return "both"
	default:
		return "readonly"
	}
}

func (a *App) openEdit(name string) {
	a.editName = name
	a.editOpen = true
	a.edit = editState{name: name, loading: true}
	go func() {
		d, err := a.svc.GetContextDetail(name)
		a.win.Update(func() {
			if err != nil {
				a.toastError("读取 context 失败：" + errText(err))
				a.editOpen = false
				return
			}
			a.edit = editState{
				name:     name,
				server:   d.Server,
				nsDraft:  d.Namespace,
				token:    d.Token,
				username: d.Username,
				password: d.Password,
				cert:     d.ClientCert,
				key:      d.ClientKey,
				caData:   d.CertificateAuthorityData,
				insecure: d.InsecureSkipTLSVerify,
				detail:   d,
				kubeEd:   newYamlEditor("在此粘贴 kubeconfig 内容"),
			}
		})
	}()
}

// editModal renders the edit context dialog: the field-by-field form (with
// the CA / insecure-skip-tls-verify mutual exclusion and the cert pair
// validation) or the direct-entry tab, over one row of buttons.
func (a *App) editModal(c *ui.Context) {
	ui.Modal(c, &a.editOpen, func() {
		st := &a.edit
		t := c.Theme()
		if st.loading || st.detail == nil {
			ui.Spinner(c)
			return
		}
		d := st.detail
		ui.Column(c).Width(560).Gap(12).Children(func() {
			ui.Text(c, "编辑 context："+st.name).Bold().FontSize(15)
			ui.Tabs(c, &st.tab, "表单编辑", "Kubeconfig 录入")
			if st.tab == editTabForm {
				a.editForm(c, st, d, t)
			} else {
				a.editKubeconfig(c, st, t)
			}
			a.editActions(c, st, d)
		})
	})
}

// formErrors validates the form tab's draft, as antd's rules did; they are
// shown once the user tried to save.
func formErrors(st *editState, mode string) (serverErr, pairErr, caErr, insecureErr string) {
	if st.tried && strings.TrimSpace(st.server) == "" {
		serverErr = "API Server 不能为空"
	}
	certFilled := strings.TrimSpace(st.cert) != ""
	keyFilled := strings.TrimSpace(st.key) != ""
	if mode == "cert" && certFilled != keyFilled {
		pairErr = "证书与私钥需成对填写（或同时留空）"
	}
	if strings.TrimSpace(st.caData) != "" && st.insecure {
		caErr = "已启用「跳过 TLS 校验」，不能同时配置 CA 证书"
		insecureErr = "已配置 CA 证书，不能同时跳过 TLS 校验"
	}
	return serverErr, pairErr, caErr, insecureErr
}

// editForm draws the field-by-field form tab.
func (a *App) editForm(c *ui.Context, st *editState, d *kube.ContextDetail, t *ui.Theme) {
	mode := credentialMode(d.AuthType)
	showToken := mode == "token" || mode == "both"
	showBasic := mode == "basic" || mode == "both"
	serverErr, pairErr, caErr, insecureErr := formErrors(st, mode)

	ui.Form(c, func() {
		ui.Field(c, "API Server", func() {
			ui.TextInput(c, &st.server).Placeholder("https://kubernetes.default.svc:6443")
		}).Error(serverErr)
		ui.Field(c, "Namespace", func() {
			ui.TextInput(c, &st.nsDraft).Placeholder("留空表示 default")
		})
		ui.Field(c, "凭证类型", func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Badge(c, authLabel(d.AuthType))
				if mode == "both" {
					ui.Text(c, "当前未配置凭证，可填写 Token 或用户名/密码").FontSize(12).TextColor(t.TextMuted)
				}
			})
		})
		if mode == "readonly" {
			var text string
			if d.AuthType == "exec" && d.ExecCommand != "" {
				text = "Exec 认证：" + d.ExecCommand
			} else {
				text = "由认证插件（" + d.AuthType + "）提供"
			}
			ui.Field(c, "凭证", func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, text).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, "该类型凭证不支持在表单中修改，请切换到「Kubeconfig 录入」粘贴完整配置").FontSize(12).TextColor(t.TextMuted)
				})
			})
		} else {
			if mode == "cert" {
				if d.ClientCertificate != "" && d.ClientCert == "" {
					ui.Field(c, "证书文件", func() {
						ui.Textf(c, "当前使用证书文件：%s", d.ClientCertificate).FontSize(12).TextColor(t.TextMuted)
					}).Description("在下方粘贴证书与私钥内容并保存，凭证将改为内联保存在 kubeconfig 中；两者留空则保持现有配置不变。")
				}
				ui.Field(c, "客户端证书", func() {
					ui.TextArea(c, &st.cert).Height(90).Placeholder("-----BEGIN CERTIFICATE-----\n…")
				}).Description("PEM 文本（-----BEGIN CERTIFICATE----- 开头）或 kubeconfig 中的 base64 字符串均可").Error(pairErr)
				ui.Field(c, "客户端私钥", func() {
					ui.TextArea(c, &st.key).Height(90).Placeholder("-----BEGIN PRIVATE KEY-----\n…")
				}).Error(pairErr)
			}
			if showToken {
				ui.Field(c, "Token", func() {
					ui.TextArea(c, &st.token).Height(48)
				})
			}
			if showBasic {
				ui.Field(c, "用户名", func() {
					ui.TextInput(c, &st.username)
				})
				ui.Field(c, "密码", func() {
					ui.TextInput(c, &st.password).Password()
				})
			}
		}
		if d.CertificateAuthority != "" && d.CertificateAuthorityData == "" {
			ui.Field(c, "CA 证书文件", func() {
				ui.Textf(c, "当前使用 CA 证书文件：%s，留空保持不变；粘贴内容后将改为内联保存。", d.CertificateAuthority).FontSize(12).TextColor(t.TextMuted)
			})
		}
		ui.Field(c, "CA 证书", func() {
			ui.TextArea(c, &st.caData).Height(70).Placeholder("-----BEGIN CERTIFICATE-----\n…")
		}).Description("校验 API Server 的根证书；PEM 文本或 base64 均可，与「跳过 TLS 校验」互斥").Error(caErr)
		ui.Field(c, "跳过 TLS 校验", func() {
			ui.Switch(c, &st.insecure)
		}).Error(insecureErr)
	})
}

// editActions draws the dialog's buttons. On the direct-entry tab the
// editor's tools sit on the left: "载入当前配置" fills it with the context's
// standalone kubeconfig and "清空" empties it, as one undoable edit each.
// Which save runs on the right depends on the tab. The direct-entry tab
// saves the text the last parse accepted: a parse still running or a
// rejected text keeps the button off, with the reason on show under the
// editor.
func (a *App) editActions(c *ui.Context, st *editState, d *kube.ContextDetail) {
	mode := credentialMode(d.AuthType)
	serverErr, pairErr, caErr, _ := formErrors(st, mode)
	ready := serverErr == "" && pairErr == "" && caErr == ""
	if st.tab == editTabKubeconfig {
		ready = st.kubePreview != nil && st.kubeErr == "" && !st.kubeParsing
	}
	ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
		if st.tab == editTabKubeconfig {
			if ui.Button(c, "载入当前配置").Disabled(st.busy).Clicked() {
				go a.loadKubeDraft(st.name)
			}
			if ui.Button(c, "清空").Disabled(st.busy || st.kubeEd.Buffer.Len() == 0).Clicked() {
				// Set rather than Reset: one undoable edit, so a slip costs Cmd+Z.
				st.kubeEd.Buffer.Set("")
				st.invalidateKubeDraft()
			}
			ui.Spacer(c)
		}
		if ui.Button(c, "取消").Clicked() {
			a.editOpen = false
		}
		if ui.PrimaryButton(c, "保存").Disabled(st.busy || !ready).Clicked() {
			switch st.tab {
			case editTabForm:
				st.tried = true
				go a.runEdit(d, mode)
			case editTabKubeconfig:
				go a.runEditFromKubeconfig(st.name, strings.TrimSpace(st.kubeEd.Buffer.String()))
			}
		}
	})
}

// editKubeconfig draws the direct-entry tab: a YAML editor for a whole
// kubeconfig, and under it what saving the text would do. How the tab
// works is told in that box while the editor is empty (see
// kubeDraftStatus), and its tools are on the dialog's button row
// (editActions): both keep the modal within the height a window of the
// minimum size leaves a dialog.
func (a *App) editKubeconfig(c *ui.Context, st *editState, t *ui.Theme) {
	a.syncKubeDraft(st)
	// The editor paints no frame of its own and its own painting would cover
	// one set on it, so a container around it draws the frame the form's
	// text areas have, in the accent color while the editor has the
	// keyboard. Its height is a whole number of lines (see editorLineDPs),
	// so the last line in view is not cut through; the frame adds its 1pt
	// on either side.
	frame := ui.Column(c).FillWidth().Border(1, t.Border).Radius(t.Radius).Clip()
	var ed ui.Element
	frame.Children(func() {
		ed = editor.View(c, st.kubeEd).FillWidth().Height(editorLineCount * editorLineDPs)
	})
	if ed.Focused() {
		frame.BorderColor(t.Accent)
	}
	a.kubeDraftStatus(c, st, t)
}

// kubeDraftStatus shows the outcome of parsing the pasted kubeconfig in a
// box of a fixed height, so the modal does not jump as the text changes.
func (a *App) kubeDraftStatus(c *ui.Context, st *editState, t *ui.Theme) {
	ui.Column(c).FillWidth().Height(76).Padding(10, 12).Gap(2).Justify(ui.Center).Clip().
		Background(t.Surface).Border(1, t.Border).Radius(t.Radius).Children(func() {
		switch {
		case st.kubeParsing:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, "正在解析…").FontSize(12).TextColor(t.TextMuted)
			})
		case st.kubeErr != "":
			ui.Text(c, st.kubeErr).FontSize(12).TextColor(t.Danger)
		case st.kubePreview != nil:
			s := st.kubePreview
			user := "user " + s.AuthInfo + " · " + authLabel(s.AuthType)
			if s.Namespace != "" {
				user += " · namespace " + s.Namespace
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Badge(c, "可录入").Background(t.Success.Alpha(0.14)).TextColor(t.Success)
				ui.Textf(c, "将录入 context「%s」", s.Source).FontSize(12)
				if note := pickedNote(s); note != "" {
					ui.Text(c, note).FontSize(12).TextColor(t.TextMuted)
				}
			})
			ui.Textf(c, "cluster %s · %s", s.Cluster, s.Server).FontSize(12).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, user).FontSize(12).TextColor(t.TextMuted).SingleLine()
		default:
			// Nothing pasted yet: say what the tab does, in the room the
			// parse outcome takes over later.
			ui.Text(c, "粘贴完整的 kubeconfig，或点「载入当前配置」在其基础上修改；保存后将用其中的 cluster 与 user 配置替换「"+
				st.name+"」当前引用的条目（context 名称不变，exec、auth-provider 等凭证一并写入）。粘贴后自动解析校验，通过后即可保存。").
				FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// pickedNote explains a pick that the edited context's own name did not
// decide (a single context of another name, or the current-context).
func pickedNote(s *kube.KubeconfigSummary) string {
	switch s.Picked {
	case "only":
		return "（内容仅含这一个 context）"
	case "current":
		return fmt.Sprintf("（内容含 %d 个 context，按 current-context 选取）", s.Contexts)
	}
	return ""
}

// invalidateKubeDraft makes the next frame parse the editor's text again.
func (st *editState) invalidateKubeDraft() {
	st.kubeVer = st.kubeEd.Buffer.Version() - 1
}

// syncKubeDraft parses the pasted kubeconfig whenever its text changed
// since the last parse, off the UI thread; the result comes back through
// parseKubeDraft.
func (a *App) syncKubeDraft(st *editState) {
	ver := st.kubeEd.Buffer.Version()
	if ver == st.kubeVer {
		return
	}
	st.kubeVer = ver
	st.kubePreview, st.kubeErr = nil, ""
	st.kubeParsing = false
	text := strings.TrimSpace(st.kubeEd.Buffer.String())
	if text == "" {
		return
	}
	st.kubeParsing = true
	st.parseSeq++
	go a.parseKubeDraft(st.parseSeq, st.name, text)
}

// parseKubeDraft is the background half of syncKubeDraft: its outcome is
// landed on the main thread by applyKubeParse.
func (a *App) parseKubeDraft(seq uint64, name, text string) {
	summary, err := a.svc.SummarizeKubeconfig(text, name)
	a.win.Update(func() { applyKubeParse(&a.edit, seq, name, summary, err) })
}

// applyKubeParse lands a parse's outcome on the draft, unless a newer
// parse or another context took over since it started.
func applyKubeParse(st *editState, seq uint64, name string, summary *kube.KubeconfigSummary, err error) {
	if st.parseSeq != seq || st.name != name {
		return
	}
	st.kubeParsing = false
	if err != nil {
		st.kubeErr = errText(err)
		return
	}
	st.kubePreview = summary
}

// loadKubeDraft fills the editor with the context's standalone kubeconfig,
// to be edited and saved back.
func (a *App) loadKubeDraft(name string) {
	text, err := a.svc.ContextKubeconfig(name)
	a.win.Update(func() {
		st := &a.edit
		if st.name != name {
			return
		}
		if err != nil {
			a.toastError("读取当前配置失败：" + errText(err))
			return
		}
		// Set keeps the previous text within undo's reach, Reset would not.
		st.kubeEd.Buffer.Set(text)
		st.invalidateKubeDraft()
	})
}

// runEditFromKubeconfig saves the pasted kubeconfig through ReplaceContext
// and refreshes UI + tray.
func (a *App) runEditFromKubeconfig(name, text string) {
	a.win.Update(func() { a.edit.busy = true })
	res, err := a.svc.ReplaceContext(name, text)
	a.win.Update(func() {
		a.edit.busy = false
		if err != nil {
			a.toastError("保存失败：" + errText(err))
			return
		}
		a.editOpen = false
		a.toastSuccess("已保存对 "+name+" 的修改", describeReplace(res))
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// describeReplace words what ReplaceContext wrote, for the success toast.
func describeReplace(res *kube.ReplaceResult) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "已按 kubeconfig 中的 context「%s」更新（cluster %s，user %s）", res.Source, res.Cluster, res.AuthInfo)
	if res.RenamedCluster != "" {
		fmt.Fprintf(&b, "；cluster「%s」被其他 context 共享，已另存为「%s」", res.RenamedCluster, res.Cluster)
	}
	if res.RenamedAuth != "" {
		fmt.Fprintf(&b, "；user「%s」被其他 context 共享，已另存为「%s」", res.RenamedAuth, res.AuthInfo)
	}
	if n := len(res.RemovedClusters) + len(res.RemovedAuths); n > 0 {
		fmt.Fprintf(&b, "；已清理 %d 个不再被引用的条目", n)
	}
	return b.String()
}

// runEdit applies the form, mirroring EditModal.tsx's UpdateFields rules:
// hidden credential groups stay nil; path-based certs and CAs only switch
// to inline data when the user typed content.
func (a *App) runEdit(d *kube.ContextDetail, mode string) {
	st := &a.edit
	showToken := mode == "token" || mode == "both"
	showBasic := mode == "basic" || mode == "both"
	server := strings.TrimSpace(st.server)
	ns := strings.TrimSpace(st.nsDraft)

	fields := kube.UpdateFields{
		Server:                &server,
		Namespace:             &ns,
		InsecureSkipTLSVerify: &st.insecure,
	}
	if showToken {
		fields.Token = &st.token
	}
	if showBasic {
		fields.Username = &st.username
		fields.Password = &st.password
	}
	if mode == "cert" {
		hadInlineCert := d.ClientCert != "" || d.ClientKey != ""
		certEntered := strings.TrimSpace(st.cert) != "" || strings.TrimSpace(st.key) != ""
		if hadInlineCert || certEntered {
			fields.ClientCertData = &st.cert
			fields.ClientKeyData = &st.key
		}
	}
	if d.CertificateAuthorityData != "" || strings.TrimSpace(st.caData) != "" {
		fields.CertificateAuthorityData = &st.caData
	}

	a.win.Update(func() { st.busy = true })
	err := a.svc.UpdateContext(st.name, fields)
	a.win.Update(func() {
		st.busy = false
		if err != nil {
			a.toastError("保存失败：" + errText(err))
			return
		}
		a.editOpen = false
		a.toastSuccess("已保存对 "+st.name+" 的修改", "")
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}
