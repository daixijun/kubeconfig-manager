package ui

import (
	"fmt"
	"strings"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Edit modal tabs.
const (
	editTabForm = iota
	editTabKubeconfig
)

// editState is the edit dialog's draft, made for the context it edits.
// Fields mirror EditModal.tsx; hidden credential groups stay nil in
// UpdateFields so existing kubeconfig values are preserved.
type editState struct {
	name    string
	loading *ui.Signal[bool]
	busy    *ui.Signal[bool]
	tried   *ui.Signal[bool]
	tab     *ui.Signal[int]

	// detail is the context as loaded; set before loading turns false.
	detail *kube.ContextDetail

	server   *ui.Signal[string]
	nsDraft  *ui.Signal[string]
	token    *ui.Signal[string]
	username *ui.Signal[string]
	password *ui.Signal[string]
	cert     *ui.Signal[string]
	key      *ui.Signal[string]
	caData   *ui.Signal[string]
	insecure *ui.Signal[bool]

	// Direct-entry tab: the editor holds the pasted kubeconfig. The text
	// is parsed again whenever the buffer's version leaves kubeVer
	// behind, and the parse in flight (parseSeq) lands as kubePreview or
	// kubeErr. The outcome is plain fields written on the window's
	// thread; kubeStatus counts the writes, for the view to follow.
	kubeEd      *editor.State
	kubeVer     uint64
	kubeParsing bool
	kubePreview *kube.KubeconfigSummary
	kubeErr     string
	parseSeq    uint64
	kubeStatus  *ui.Signal[uint64]
}

func newEditState(name string) *editState {
	return &editState{
		name:       name,
		loading:    ui.NewSignal(true),
		busy:       ui.NewSignal(false),
		tried:      ui.NewSignal(false),
		tab:        ui.NewSignal(editTabForm),
		server:     ui.NewSignal(""),
		nsDraft:    ui.NewSignal(""),
		token:      ui.NewSignal(""),
		username:   ui.NewSignal(""),
		password:   ui.NewSignal(""),
		cert:       ui.NewSignal(""),
		key:        ui.NewSignal(""),
		caData:     ui.NewSignal(""),
		insecure:   ui.NewSignal(false),
		kubeEd:     newYamlEditor("在此粘贴 kubeconfig 内容"),
		kubeStatus: ui.NewSignal(uint64(0)),
	}
}

// changed tells the view the parse outcome moved.
func (st *editState) changed() {
	if st.kubeStatus != nil {
		st.kubeStatus.Update(func(v uint64) uint64 { return v + 1 })
	}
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
	st := newEditState(name)
	a.editing.Set(st)
	go func() {
		d, err := a.svc.GetContextDetail(name)
		a.post(func() {
			if err != nil {
				a.toastError("读取 context 失败：" + errText(err))
				a.editing.Set(nil)
				return
			}
			st.server.Set(d.Server)
			st.nsDraft.Set(d.Namespace)
			st.token.Set(d.Token)
			st.username.Set(d.Username)
			st.password.Set(d.Password)
			st.cert.Set(d.ClientCert)
			st.key.Set(d.ClientKey)
			st.caData.Set(d.CertificateAuthorityData)
			st.insecure.Set(d.InsecureSkipTLSVerify)
			st.detail = d
			st.loading.Set(false)
		})
	}()
}

// editModal renders the edit context dialog: the field-by-field form (with
// the CA / insecure-skip-tls-verify mutual exclusion and the cert pair
// validation) or the direct-entry tab, over one row of buttons.
func (a *App) editModal() {
	ui.DialogFor(a.editing, func(st *editState, panel ui.Element) {
		panel.Style(s.Width(560))
		c := ui.Current()
		t := ui.Untrack(func() *ui.Theme { return c.Theme() })
		ui.Show(st.loading, func() {
			ui.Spinner()
		}, func() {
			// detail is set by the time loading turns false.
			d := st.detail
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Text("编辑 context："+st.name).Style(s.FontWeight(s.Bold), s.FontSize(15))
				ui.Tabs(st.tab, "表单编辑", "Kubeconfig 录入")
				ui.Show(func() bool { return st.tab.Get() == editTabForm }, func() {
					a.editForm(st, d)
				}, func() {
					a.editKubeconfig(st, t)
				})
				a.editActions(st, d)
			})
		})
	})
}

// formErrs are the form tab's validation messages.
type formErrs struct{ server, pair, ca, insecure string }

// formErrors validates the form tab's draft, as antd's rules did; they are
// shown once the user tried to save. It reads the draft's signals, so in
// a memo or binding it follows them.
func formErrors(st *editState, mode string) formErrs {
	var e formErrs
	if st.tried.Get() && strings.TrimSpace(st.server.Get()) == "" {
		e.server = "API Server 不能为空"
	}
	certFilled := strings.TrimSpace(st.cert.Get()) != ""
	keyFilled := strings.TrimSpace(st.key.Get()) != ""
	if mode == "cert" && certFilled != keyFilled {
		e.pair = "证书与私钥需成对填写（或同时留空）"
	}
	if strings.TrimSpace(st.caData.Get()) != "" && st.insecure.Get() {
		e.ca = "已启用「跳过 TLS 校验」，不能同时配置 CA 证书"
		e.insecure = "已配置 CA 证书，不能同时跳过 TLS 校验"
	}
	return e
}

// editForm draws the field-by-field form tab.
func (a *App) editForm(st *editState, d *kube.ContextDetail) {
	mode := credentialMode(d.AuthType)
	showToken := mode == "token" || mode == "both"
	showBasic := mode == "basic" || mode == "both"
	errs := ui.NewMemoFunc(func() formErrs { return formErrors(st, mode) }, nil)
	err := func(pick func(formErrs) string) func() string {
		return func() string { return pick(errs.Get()) }
	}
	muted := s.TextColor(s.Palette.TextMuted)

	ui.Form(func() {
		ui.Field("API Server", func() {
			ui.TextInput(st.server).Placeholder("https://kubernetes.default.svc:6443")
		}).Error(err(func(e formErrs) string { return e.server }))
		ui.Field("Namespace", func() {
			ui.TextInput(st.nsDraft).Placeholder("留空表示 default")
		})
		ui.Field("凭证类型", func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Badge(authLabel(d.AuthType))
				if mode == "both" {
					ui.Text("当前未配置凭证，可填写 Token 或用户名/密码").Style(s.FontSize(12), muted)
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
			ui.Field("凭证", func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(text).Style(s.FontSize(12), muted)
					ui.Text("该类型凭证不支持在表单中修改，请切换到「Kubeconfig 录入」粘贴完整配置").Style(s.FontSize(12), muted)
				})
			})
		} else {
			if mode == "cert" {
				if d.ClientCertificate != "" && d.ClientCert == "" {
					ui.Field("证书文件", func() {
						ui.Textf("当前使用证书文件：%s", d.ClientCertificate).Style(s.FontSize(12), muted)
					}).Description("在下方粘贴证书与私钥内容并保存，凭证将改为内联保存在 kubeconfig 中；两者留空则保持现有配置不变。")
				}
				ui.Field("客户端证书", func() {
					ui.TextArea(st.cert).Placeholder("-----BEGIN CERTIFICATE-----\n…").Style(s.Height(90))
				}).Description("PEM 文本（-----BEGIN CERTIFICATE----- 开头）或 kubeconfig 中的 base64 字符串均可").Error(err(func(e formErrs) string { return e.pair }))
				ui.Field("客户端私钥", func() {
					ui.TextArea(st.key).Placeholder("-----BEGIN PRIVATE KEY-----\n…").Style(s.Height(90))
				}).Error(err(func(e formErrs) string { return e.pair }))
			}
			if showToken {
				ui.Field("Token", func() {
					ui.TextArea(st.token).Style(s.Height(48))
				})
			}
			if showBasic {
				ui.Field("用户名", func() {
					ui.TextInput(st.username)
				})
				ui.Field("密码", func() {
					ui.TextInput(st.password).Password(true)
				})
			}
		}
		if d.CertificateAuthority != "" && d.CertificateAuthorityData == "" {
			ui.Field("CA 证书文件", func() {
				ui.Textf("当前使用 CA 证书文件：%s，留空保持不变；粘贴内容后将改为内联保存。", d.CertificateAuthority).Style(s.FontSize(12), muted)
			})
		}
		ui.Field("CA 证书", func() {
			ui.TextArea(st.caData).Placeholder("-----BEGIN CERTIFICATE-----\n…").Style(s.Height(70))
		}).Description("校验 API Server 的根证书；PEM 文本或 base64 均可，与「跳过 TLS 校验」互斥").Error(err(func(e formErrs) string { return e.ca }))
		ui.Field("跳过 TLS 校验", func() {
			ui.Switch(st.insecure, "") // the field is already named
		}).Error(err(func(e formErrs) string { return e.insecure }))
	})
}

// editActions draws the dialog's buttons. On the direct-entry tab the
// editor's tools sit on the left: "载入当前配置" fills it with the context's
// standalone kubeconfig and "清空" empties it, as one undoable edit each.
// Which save runs on the right depends on the tab. The direct-entry tab
// saves the text the last parse accepted: a parse still running or a
// rejected text keeps the button off, with the reason on show under the
// editor.
func (a *App) editActions(st *editState, d *kube.ContextDetail) {
	mode := credentialMode(d.AuthType)
	ready := ui.NewMemo(func() bool {
		if st.tab.Get() == editTabKubeconfig {
			st.kubeStatus.Get()
			return st.kubePreview != nil && st.kubeErr == "" && !st.kubeParsing
		}
		e := formErrors(st, mode)
		return e.server == "" && e.pair == "" && e.ca == ""
	})
	ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return st.tab.Get() == editTabKubeconfig }, func() {
			ui.Button("载入当前配置").Disabled(st.busy).OnClick(func() {
				go a.loadKubeDraft(st.name)
			})
			ui.Button("清空").Disabled(func() bool {
				st.kubeEd.Version()
				return st.busy.Get() || st.kubeEd.Buffer.Len() == 0
			}).OnClick(func() {
				// Set rather than Reset: one undoable edit, so a slip
				// costs Cmd+Z.
				st.kubeEd.Buffer.Set("")
				st.invalidateKubeDraft()
				a.syncKubeDraft(st)
			})
			ui.Spacer()
		})
		ui.Button("取消").OnClick(func() {
			a.editing.Set(nil)
		})
		ui.PrimaryButton("保存").Disabled(func() bool { return st.busy.Get() || !ready.Get() }).OnClick(func() {
			switch st.tab.Peek() {
			case editTabForm:
				st.tried.Set(true)
				go a.runEdit(st, d, mode)
			case editTabKubeconfig:
				go a.runEditFromKubeconfig(st.name, strings.TrimSpace(st.kubeEd.Buffer.String()))
			}
		})
	})
}

// editKubeconfig draws the direct-entry tab: a YAML editor for a whole
// kubeconfig, and under it what saving the text would do. How the tab
// works is told in that box while the editor is empty (see
// kubeDraftStatus), and its tools are on the dialog's button row
// (editActions): both keep the modal within the height a window of the
// minimum size leaves a dialog.
func (a *App) editKubeconfig(st *editState, t *ui.Theme) {
	// Parse the text whenever the editor changes it.
	ui.Watch(st.kubeEd.Version, func(_, _ uint64) { a.syncKubeDraft(st) })
	// The editor paints no frame of its own and its own painting would
	// cover one set on it, so a container around it draws the frame the
	// form's text areas have, in the accent color while the editor has
	// the keyboard. Its height is a whole number of lines (see
	// editorLineDPs), so the last line in view is not cut through; the
	// frame adds its 1pt on either side.
	ui.Column().Style(s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(t.Radius), s.Overflow(s.Clip),
		s.FocusWithin(s.BorderColor(s.Palette.Accent))).
		Children(func() {
			editor.View(st.kubeEd).Style(s.Width(s.Fill), s.Height(editorLineCount*editorLineDPs))
		})
	a.kubeDraftStatus(st, t)
}

// kubeDraftStatus shows the outcome of parsing the pasted kubeconfig in a
// box of a fixed height, so the modal does not jump as the text changes.
func (a *App) kubeDraftStatus(st *editState, t *ui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Height(76), s.Padding(10, 12), s.Gap(2), s.Justify(s.Center), s.Overflow(s.Clip),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(t.Radius)).
		Children(func() {
			muted := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Dynamic(func() {
				st.kubeStatus.Get()
				switch {
				case st.kubeParsing:
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Spinner()
						ui.Text("正在解析…").Style(muted)
					})
				case st.kubeErr != "":
					ui.Text(st.kubeErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				case st.kubePreview != nil:
					sum := st.kubePreview
					user := "user " + sum.AuthInfo + " · " + authLabel(sum.AuthType)
					if sum.Namespace != "" {
						user += " · namespace " + sum.Namespace
					}
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Badge("可录入").Style(s.Background(s.Palette.Success.Alpha(0.14)), s.TextColor(s.Palette.Success))
						ui.Textf("将录入 context「%s」", sum.Source).Style(s.FontSize(12))
						if note := pickedNote(sum); note != "" {
							ui.Text(note).Style(muted)
						}
					})
					ui.Textf("cluster %s · %s", sum.Cluster, sum.Server).Style(muted, s.SingleLine(true))
					ui.Text(user).Style(muted, s.SingleLine(true))
				default:
					// Nothing pasted yet: say what the tab does, in the
					// room the parse outcome takes over later.
					ui.Text("粘贴完整的 kubeconfig，或点「载入当前配置」在其基础上修改；保存后将用其中的 cluster 与 user 配置替换「" +
						st.name + "」当前引用的条目（context 名称不变，exec、auth-provider 等凭证一并写入）。粘贴后自动解析校验，通过后即可保存。").
						Style(muted)
				}
			})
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

// invalidateKubeDraft makes the next syncKubeDraft parse the editor's text
// again.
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
		st.changed()
		return
	}
	st.kubeParsing = true
	st.parseSeq++
	st.changed()
	go a.parseKubeDraft(st, st.parseSeq, st.name, text)
}

// parseKubeDraft is the background half of syncKubeDraft: its outcome is
// landed on the window's thread by applyKubeParse.
func (a *App) parseKubeDraft(st *editState, seq uint64, name, text string) {
	summary, err := a.svc.SummarizeKubeconfig(text, name)
	a.post(func() {
		applyKubeParse(st, seq, name, summary, err)
		st.changed()
	})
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
	a.post(func() {
		st := a.editing.Peek()
		if st == nil || st.name != name {
			return
		}
		if err != nil {
			a.toastError("读取当前配置失败：" + errText(err))
			return
		}
		// Set keeps the previous text within undo's reach, Reset would
		// not. The edit moves the buffer's version, which the tab's watch
		// parses.
		st.kubeEd.Buffer.Set(text)
	})
}

// runEditFromKubeconfig saves the pasted kubeconfig through ReplaceContext
// and refreshes UI + tray.
func (a *App) runEditFromKubeconfig(name, text string) {
	a.post(func() {
		if st := a.editing.Peek(); st != nil {
			st.busy.Set(true)
		}
	})
	res, err := a.svc.ReplaceContext(name, text)
	a.post(func() {
		if st := a.editing.Peek(); st != nil {
			st.busy.Set(false)
		}
		if err != nil {
			a.toastError("保存失败：" + errText(err))
			return
		}
		a.editing.Set(nil)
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
func (a *App) runEdit(st *editState, d *kube.ContextDetail, mode string) {
	showToken := mode == "token" || mode == "both"
	showBasic := mode == "basic" || mode == "both"
	server := strings.TrimSpace(st.server.Peek())
	ns := strings.TrimSpace(st.nsDraft.Peek())
	insecure := st.insecure.Peek()
	token, username, password := st.token.Peek(), st.username.Peek(), st.password.Peek()
	cert, key, caData := st.cert.Peek(), st.key.Peek(), st.caData.Peek()

	fields := kube.UpdateFields{
		Server:                &server,
		Namespace:             &ns,
		InsecureSkipTLSVerify: &insecure,
	}
	if showToken {
		fields.Token = &token
	}
	if showBasic {
		fields.Username = &username
		fields.Password = &password
	}
	if mode == "cert" {
		hadInlineCert := d.ClientCert != "" || d.ClientKey != ""
		certEntered := strings.TrimSpace(cert) != "" || strings.TrimSpace(key) != ""
		if hadInlineCert || certEntered {
			fields.ClientCertData = &cert
			fields.ClientKeyData = &key
		}
	}
	if d.CertificateAuthorityData != "" || strings.TrimSpace(caData) != "" {
		fields.CertificateAuthorityData = &caData
	}

	a.post(func() { st.busy.Set(true) })
	err := a.svc.UpdateContext(st.name, fields)
	a.post(func() {
		st.busy.Set(false)
		if err != nil {
			a.toastError("保存失败：" + errText(err))
			return
		}
		a.editing.Set(nil)
		a.toastSuccess("已保存对 "+st.name+" 的修改", "")
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}
