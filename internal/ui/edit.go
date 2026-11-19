package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/daixijun/kubeconfig-manager/internal/kube"
)

// editState is the edit modal's draft. Fields mirror EditModal.tsx; hidden
// credential groups stay nil in UpdateFields so existing kubeconfig values
// are preserved.
type editState struct {
	name    string
	loading bool
	busy    bool
	tried   bool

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
			}
		})
	}()
}

// editModal renders the edit form with the CA / insecure-skip-tls-verify
// mutual exclusion and the cert pair validation.
func (a *App) editModal(c *ui.Context) {
	ui.Modal(c, &a.editOpen, func() {
		st := &a.edit
		t := c.Theme()
		if st.loading || st.detail == nil {
			ui.Spinner(c)
			return
		}
		d := st.detail
		mode := credentialMode(d.AuthType)
		showToken := mode == "token" || mode == "both"
		showBasic := mode == "basic" || mode == "both"

		// Validation (shown once the user tried to save, as antd did).
		serverErr, pairErr, caErr, insecureErr := "", "", "", ""
		if st.tried && strings.TrimSpace(st.server) == "" {
			serverErr = "API Server 不能为空"
		}
		certFilled := strings.TrimSpace(st.cert) != ""
		keyFilled := strings.TrimSpace(st.key) != ""
		if mode == "cert" && certFilled != keyFilled {
			pairErr = "证书与私钥需成对填写（或同时留空）"
		}
		caFilled := strings.TrimSpace(st.caData) != ""
		if caFilled && st.insecure {
			caErr = "已启用「跳过 TLS 校验」，不能同时配置 CA 证书"
			insecureErr = "已配置 CA 证书，不能同时跳过 TLS 校验"
		}

		ui.Column(c).Width(560).Gap(12).Children(func() {
			ui.Text(c, "编辑 context："+st.name).Bold().FontSize(15)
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
							ui.Text(c, "该类型凭证不支持在表单中修改，如需变更请在「查看原文」中编辑").FontSize(12).TextColor(t.TextMuted)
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
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.editOpen = false
				}
				if ui.PrimaryButton(c, "保存").Disabled(st.busy || serverErr != "" || pairErr != "" || caErr != "").Clicked() {
					st.tried = true
					if serverErr == "" && pairErr == "" && caErr == "" {
						go a.runEdit(d, mode, showToken, showBasic)
					}
				}
			})
		})
	})
}

// runEdit applies the form, mirroring EditModal.tsx's UpdateFields rules:
// hidden credential groups stay nil; path-based certs and CAs only switch
// to inline data when the user typed content.
func (a *App) runEdit(d *kube.ContextDetail, mode string, showToken, showBasic bool) {
	st := &a.edit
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
