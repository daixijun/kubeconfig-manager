package ui

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/rbac"
)

const (
	daySeconds  = 86400
	yearSeconds = 365 * daySeconds
)

// builtinRole / expiry / api-group / resource / verb option lists, ported
// from RbacModal.tsx. Select binds plain strings, so each entry is "label"
// and expirySeconds maps labels back to seconds.
var builtinRoles = []string{
	"view — 只读，可查看大部分资源",
	"edit — 读写命名空间内资源（不含 RBAC）",
	"admin — 命名空间管理员（可管理 RBAC）",
	"cluster-admin — 集群超级管理员（慎选）",
}

var builtinRoleNames = []string{"view", "edit", "admin", "cluster-admin"}

var expiryOptions = []string{"永不过期（长期 Secret 令牌）", "30 天", "1 年", "10 年", "自定义（天）…"}
var expiryOptionsCert = []string{"30 天", "1 年", "10 年", "自定义（天）…"}

var apiGroupOptions = []string{
	"core（核心 API 组：pods/services 等）", "apps（deployments 等）", "batch（jobs/cronjobs）",
	"networking.k8s.io（ingresses 等）", "rbac.authorization.k8s.io（roles 等）",
	"storage.k8s.io（storageclasses 等）", "policy（poddisruptionbudgets）", "*（全部 API 组）",
}

var resourceOptions = []string{
	"pods", "deployments", "statefulsets", "daemonsets", "replicasets", "services",
	"endpoints", "configmaps", "secrets", "persistentvolumeclaims", "ingresses",
	"networkpolicies", "jobs", "cronjobs", "horizontalpodautoscalers", "serviceaccounts",
	"roles", "rolebindings", "namespaces", "nodes", "persistentvolumes", "storageclasses",
	"*（全部资源）",
}

var verbOptions = []string{
	"get", "list", "watch", "create", "update", "patch", "delete", "deletecollection", "*（全部操作）",
}

var (
	saNamePattern    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	roleNamePattern  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	roleLabelRe      = regexp.MustCompile(`^([a-z0-9.-]+) — `)
	clusterRoleMark  = "（ClusterRole）"
)

// rbacRuleDraft is one editable permission rule row.
type rbacRuleDraft struct {
	apiGroup string
	resource string
	verb     string
}

// rbacModal is the RBAC dialog's full state: header pickers, the create
// form, its result and the users table.
type rbacModal struct {
	open        bool
	tab         int // 0 = 创建用户, 1 = 已有用户
	contextName string
	namespace   string
	nsOptions   []string

	testing       bool
	serverVersion string

	busy     bool
	result   *rbac.CreateResult
	resultEd *editor.State // highlighted preview of result.Kubeconfig

	// Create form drafts.
	credential string // serviceaccount | certificate
	username   string
	expiry     string
	customDays float64
	scope      string // namespace | cluster
	roleMode   string // builtin | existing | custom
	roleModeIdx int   // Segmented index over builtin | existing | custom
	builtin    string
	existing   string
	existingOptions []string
	customName string
	rules      []rbacRuleDraft
	caCertPath string
	caCertPEM  string
	caKeyPath  string
	caKeyPEM   string
	tried      bool

	// Users panel.
	users        []rbac.UserSummary
	usersLoading bool
	usersLoaded  bool
	usersKey     string
	deleting     string
}

func (m *rbacModal) reset(defaultContext string) {
	m.tab = 0
	m.contextName = defaultContext
	m.namespace = "default"
	m.nsOptions = []string{"default"}
	m.testing = false
	m.serverVersion = ""
		m.busy = false
		m.result = nil
		m.resultEd = nil
	m.credential = rbac.CredentialServiceAccount
	m.username = ""
	m.expiry = "1 年"
	m.customDays = 365
	m.scope = rbac.ScopeNamespace
	m.roleModeIdx = 0
	m.builtin = builtinRoles[0]
	m.existing = ""
	m.existingOptions = nil
	m.customName = ""
	m.rules = []rbacRuleDraft{{apiGroup: apiGroupOptions[0], resource: "pods", verb: "list"}}
	m.caCertPath, m.caCertPEM = "", ""
	m.caKeyPath, m.caKeyPEM = "", ""
	m.tried = false
	m.users = nil
	m.usersLoading = false
	m.usersLoaded = false
	m.usersKey = ""
	m.deleting = ""
}

func (a *App) openRbac() {
	def := ""
	if sel := a.selectedNames(); len(sel) == 1 {
		def = sel[0]
	} else if cur := a.current(); cur != nil {
		def = cur.Name
	}
	a.rbac.reset(def)
	a.showRbac = true
	if def != "" {
		go a.loadRbacMeta()
	}
}

// loadRbacMeta fetches namespaces and role names for the chosen context.
func (a *App) loadRbacMeta() {
	m := &a.rbac
	ctxName := rbacContextName(m.contextName)
	ns := m.namespace
	nsList, err := a.svc.RbacListNamespaces(ctxName)
	roles, _ := a.svc.RbacListRoles(ctxName, ns)
	a.win.Update(func() {
		if rbacContextName(m.contextName) != ctxName {
			return // the user switched context meanwhile
		}
		if err == nil && len(nsList) > 0 {
			m.nsOptions = nsList
		} else {
			m.nsOptions = []string{"default"}
		}
		if roles != nil {
			opts := make([]string, 0, len(roles.Roles)+len(roles.ClusterRoles))
			for _, r := range roles.Roles {
				opts = append(opts, r)
			}
			for _, r := range roles.ClusterRoles {
				opts = append(opts, r+clusterRoleMark)
			}
			m.existingOptions = opts
		} else {
			m.existingOptions = nil
		}
	})
}

// rbacModal renders the whole RBAC dialog.
func (a *App) rbacModal(c *ui.Context) {
	ui.Modal(c, &a.showRbac, func() {
		m := &a.rbac
		t := c.Theme()
		if m.result != nil {
			a.rbacResultView(c)
			return
		}
		ui.Column(c).Width(720).Height(560).Gap(10).Children(func() {
			ui.Text(c, "用户授权（RBAC）").Bold().FontSize(15)

			// Cluster + namespace pickers.
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, "集群（context）：").Shrink(0)
				ui.Select(c, &m.contextName, a.rbacContextOptions()).Width(240)
				if cur := a.current(); cur != nil && cur.Name == m.contextName {
					ui.Badge(c, "当前")
				}
				if ui.Button(c, "测试连接").Disabled(m.contextName == "" || m.testing).Clicked() {
					go a.testRbacConnection()
				}
				if m.testing {
					ui.Spinner(c)
				}
				if m.serverVersion != "" {
					ui.Badge(c, m.serverVersion)
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "命名空间：").Shrink(0)
				ui.Combobox(c, &m.namespace, m.nsOptions).Width(240).Placeholder("命名空间（可手动输入）")
				ui.Spacer(c)
			})
			if m.contextName == "" {
				ui.Text(c, "请先选择集群").TextColor(t.Warning)
			}

			ui.Tabs(c, &m.tab, "创建用户", "已有用户")
			if m.tab == 0 {
				a.rbacCreateForm(c)
			} else {
				a.rbacUsersPanel(c)
			}

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.showRbac = false
				}
				if ui.PrimaryButton(c, "创建并生成 kubeconfig").Disabled(m.busy || m.contextName == "").Clicked() {
					m.tried = true
					if a.rbacValidate() == "" {
						go a.runRbacCreate()
					}
				}
			})
		})
	})
}

// rbacContextOptions lists the context names for the picker.
func (a *App) rbacContextOptions() []string {
	opts := make([]string, 0, len(a.contexts))
	for _, c := range a.contexts {
		opts = append(opts, c.Name)
	}
	return opts
}

// rbacContextName normalizes the picker value (defensive; the picker now
// holds plain names).
func rbacContextName(v string) string {
	return strings.TrimSuffix(v, "（当前）")
}

// testRbacConnection pings the chosen context and shows the server version.
func (a *App) testRbacConnection() {
	m := &a.rbac
	ctxName := rbacContextName(m.contextName)
	a.win.Update(func() { m.testing = true })
	version, err := a.svc.RbacTestConnection(ctxName)
	a.win.Update(func() {
		m.testing = false
		if err != nil {
			m.serverVersion = ""
			a.toastError(errText(err))
			return
		}
		m.serverVersion = version
		a.toastSuccess("连接成功："+version, "")
	})
}

// rbacValidate reports the first blocking validation error of the create
// form, mirroring the antd rules.
func (a *App) rbacValidate() string {
	m := &a.rbac
	name := strings.TrimSpace(m.username)
	if name == "" {
		return "请输入用户名"
	}
	if m.credential == rbac.CredentialServiceAccount && (!saNamePattern.MatchString(name) || len(name) > 63) {
		return "仅允许小写字母、数字与中划线，以字母或数字开头和结尾（最长 63）"
	}
	if m.credential == rbac.CredentialCertificate && (m.caCertPEM == "" || m.caKeyPEM == "") {
		return "客户端证书方式需要提供集群 CA 证书与 CA 私钥"
	}
	if m.scope == rbac.ScopeNamespace && strings.TrimSpace(m.namespace) == "" {
		return "请输入命名空间"
	}
	switch m.roleMode {
	case rbac.RoleModeBuiltin:
		if m.builtin == "" {
			return "请选择内置角色"
		}
	case rbac.RoleModeExisting:
		if m.existing == "" {
			return "请选择已有角色"
		}
	case rbac.RoleModeCustom:
		if !roleNamePattern.MatchString(strings.TrimSpace(m.customName)) {
			return "仅允许小写字母、数字、中划线与点，以字母或数字开头和结尾"
		}
		for i, r := range m.rules {
			if r.apiGroup == "" || r.resource == "" || r.verb == "" {
				return fmt.Sprintf("第 %d 条规则不完整", i+1)
			}
		}
	}
	return ""
}

// rbacCreateForm draws the create-user form with cascading selects.
func (a *App) rbacCreateForm(c *ui.Context) {
	m := &a.rbac
	t := c.Theme()

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Fill().Gap(12).Children(func() {
			// 凭证方式（证书不支持永不过期，切换时回落到 1 年）
			ui.Field(c, "凭证方式", func() {
				ui.RadioGroup(c, func() {
					ui.Row(c).Gap(12).Wrap().Children(func() {
						ui.Radio(c, &m.credential, rbac.CredentialServiceAccount, "ServiceAccount 令牌")
						ui.Radio(c, &m.credential, rbac.CredentialCertificate, "客户端证书")
					})
				})
			}).Error(fieldErr(m.tried, m.credential == ""))
			if m.credential == rbac.CredentialCertificate && m.expiry == "永不过期（长期 Secret 令牌）" {
				m.expiry = "1 年"
			}

			// 用户名
			name := strings.TrimSpace(m.username)
			nameErr := ""
			if m.tried {
				if name == "" {
					nameErr = "请输入用户名"
				} else if m.credential == rbac.CredentialServiceAccount && (!saNamePattern.MatchString(name) || len(name) > 63) {
					nameErr = "仅允许小写字母、数字与中划线，以字母或数字开头和结尾（最长 63）"
				}
			}
			placeholder := "如 bob@example.com"
			if m.credential == rbac.CredentialServiceAccount {
				placeholder = "如 dev-user"
			}
			ui.Field(c, func() string {
				if m.credential == rbac.CredentialServiceAccount {
					return "用户名（ServiceAccount 名称）"
				}
				return "用户名（证书 CN）"
			}(), func() {
				ui.TextInput(c, &m.username).Placeholder(placeholder)
			}).Error(nameErr)

			// 证书方式：CA 文件
			if m.credential == rbac.CredentialCertificate {
				caErr := fieldErr(m.tried, m.caCertPEM == "" || m.caKeyPEM == "")
				ui.Field(c, "集群 CA 证书与私钥（仅在本机内存中使用）", func() {
					ui.Row(c).Gap(8).Wrap().Children(func() {
						label := "选择 CA 证书"
						if m.caCertPath != "" {
							label = "CA 证书：" + m.caCertPath
						}
						if ui.Button(c, label).Clicked() {
							go a.pickCAFile(true)
						}
						label = "选择 CA 私钥"
						if m.caKeyPath != "" {
							label = "CA 私钥：" + m.caKeyPath
						}
						if ui.Button(c, label).Clicked() {
							go a.pickCAFile(false)
						}
					})
				}).Error(caErr).Description("用于签发用户证书；证书有效期不会超过 CA 自身有效期")
			}

			// 有效期
			expiryList := expiryOptions
			if m.credential == rbac.CredentialCertificate {
				expiryList = expiryOptionsCert
			}
			ui.Field(c, "凭证有效期", func() {
				ui.Select(c, &m.expiry, expiryList).Width(240)
			})
			if m.expiry == "自定义（天）…" {
				ui.Field(c, "自定义有效期（天）", func() {
					ui.NumberInput(c, &m.customDays, 1, 36500, 1).Width(160)
				}).Description("证书方式最少 1 年（不支持永不过期）")
			}

			// 授权范围 + 角色来源
			ui.Field(c, "授权范围", func() {
				ui.RadioGroup(c, func() {
					ui.Column(c).Gap(6).Children(func() {
						ui.Radio(c, &m.scope, rbac.ScopeNamespace, "命名空间内（RoleBinding）")
						ui.Radio(c, &m.scope, rbac.ScopeCluster, "集群级 · 所有命名空间（ClusterRoleBinding）")
					})
				})
			})
			ui.Field(c, "角色来源", func() {
				ui.Segmented(c, &m.roleModeIdx, "内置角色", "已有角色", "自定义角色")
			})
			m.roleMode = []string{rbac.RoleModeBuiltin, rbac.RoleModeExisting, rbac.RoleModeCustom}[m.roleModeIdx]

			switch m.roleMode {
			case rbac.RoleModeBuiltin:
				ui.Field(c, "内置角色", func() {
					ui.Select(c, &m.builtin, builtinRoles).Width(420)
				})
			case rbac.RoleModeExisting:
				opts := m.existingOptions
				placeholder := "搜索或选择角色"
				if opts == nil {
					placeholder = "正在加载角色列表…"
					opts = []string{}
				}
				ui.Field(c, "已有角色（命名空间与集群角色均可绑定）", func() {
					in := ui.Combobox(c, &m.existing, opts).Width(420).Placeholder(placeholder)
					_ = in
				}).Error(fieldErr(m.tried, m.existing == ""))
			case rbac.RoleModeCustom:
				ui.Field(c, "自定义角色名称", func() {
					ui.TextInput(c, &m.customName).Width(280).Placeholder("如 pod-reader")
				}).Error(fieldErr(m.tried, !roleNamePattern.MatchString(strings.TrimSpace(m.customName))))
				ui.Field(c, "权限规则", func() {
					ui.Column(c).Gap(8).Children(func() {
						for i := range m.rules {
							r := &m.rules[i]
							idx := i
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Select(c, &r.apiGroup, apiGroupOptions).Width(220)
								ui.Select(c, &r.resource, resourceOptions).Width(180)
								ui.Select(c, &r.verb, verbOptions).Width(160)
								if len(m.rules) > 1 {
									// OnClick runs after the build pass, so
									// removing from the slice is safe here.
									ui.Button(c, "✕").Label("删除规则").OnClick(func() {
										m.rules = append(m.rules[:idx], m.rules[idx+1:]...)
									})
								}
							})
						}
						ui.Button(c, "＋ 添加规则").OnClick(func() {
							m.rules = append(m.rules, rbacRuleDraft{apiGroup: apiGroupOptions[0]})
						})
					})
				}).Description("逐条添加规则；「core」即核心 API 组，* 表示全部")
			}

			if m.scope == rbac.ScopeNamespace && strings.TrimSpace(m.namespace) == "" && m.tried {
				ui.Text(c, "请输入命名空间").TextColor(t.Danger)
			}
			if msg := a.rbacValidate(); m.tried && msg != "" && nameErr == "" {
				ui.Text(c, msg).TextColor(t.Danger)
			}
		})
	})
}

// fieldErr returns the message when tried and cond fails, else "".
func fieldErr(tried bool, bad bool) string {
	if tried && bad {
		return "必填"
	}
	return ""
}

// pickCAFile reads the CA certificate or key file into the draft.
func (a *App) pickCAFile(cert bool) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win,
		Title: map[bool]string{true: "选择 CA 证书", false: "选择 CA 私钥"}[cert],
		Filters: []mygo.FileFilter{
			{Name: "PEM", Extensions: []string{"pem", "crt", "cer", "key", "txt"}},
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
		if cert {
			a.rbac.caCertPath, a.rbac.caCertPEM = baseName(paths[0]), string(data)
		} else {
			a.rbac.caKeyPath, a.rbac.caKeyPEM = baseName(paths[0]), string(data)
		}
	})
}

// runRbacCreate provisions the user and stores the result view.
func (a *App) runRbacCreate() {
	m := &a.rbac
	params := rbac.CreateParams{
		ContextName:    rbacContextName(m.contextName),
		Namespace:      strings.TrimSpace(m.namespace),
		Username:       strings.TrimSpace(m.username),
		CredentialType: m.credential,
		Scope:          m.scope,
		RoleMode:       m.roleMode,
		Groups:         []string{},
		CACertPEM:      m.caCertPEM,
		CAKeyPEM:       m.caKeyPEM,
	}
	switch m.roleMode {
	case rbac.RoleModeBuiltin:
		if idx := indexOf(builtinRoles, m.builtin); idx >= 0 && idx < len(builtinRoleNames) {
			params.RoleName = builtinRoleNames[idx]
		} else {
			params.RoleName = roleLabelRe.ReplaceAllString(m.builtin, "")
		}
	case rbac.RoleModeExisting:
		params.RoleName = strings.TrimSuffix(m.existing, clusterRoleMark)
	case rbac.RoleModeCustom:
		params.RoleName = strings.TrimSpace(m.customName)
		for _, r := range m.rules {
			params.CustomRules = append(params.CustomRules, rbac.PolicyRule{
				ApiGroups: []string{apiGroupValue(r.apiGroup)},
				Resources: []string{resourceValue(r.resource)},
				Verbs:     []string{verbValue(r.verb)},
			})
		}
	}
	params.ExpirySeconds = expirySeconds(m.credential, m.expiry, int64(m.customDays))

	a.win.Update(func() { m.busy = true })
	res, err := a.svc.RbacCreateUser(params)
	a.win.Update(func() {
		m.busy = false
		if err != nil {
			a.toastError("创建失败：" + errText(err))
			return
		}
		m.result = res
		m.resultEd = newYamlViewer(res.Kubeconfig)
	})
}

// apiGroupValue maps the option label back to the API group identifier.
func apiGroupValue(label string) string {
	if label == "" {
		return ""
	}
	if strings.HasPrefix(label, "core") {
		return ""
	}
	if strings.HasPrefix(label, "*") {
		return "*"
	}
	if i := strings.Index(label, "（"); i > 0 {
		return label[:i]
	}
	return label
}

// resourceValue / verbValue map labels back to identifiers.
func resourceValue(label string) string {
	if strings.HasPrefix(label, "*") {
		return "*"
	}
	return label
}

func verbValue(label string) string {
	if strings.HasPrefix(label, "*") {
		return "*"
	}
	return label
}

// expirySeconds converts the expiry choice, falling back per RbacModal.tsx
// (certificate credentials cannot be non-expiring).
func expirySeconds(credential, label string, customDays int64) int64 {
	var secs int64
	switch label {
	case "永不过期（长期 Secret 令牌）":
		secs = 0
	case "30 天":
		secs = 30 * daySeconds
	case "10 年":
		secs = 10 * yearSeconds
	case "自定义（天）…":
		secs = customDays * daySeconds
	default: // "1 年"
		secs = yearSeconds
	}
	if credential == rbac.CredentialCertificate && secs == 0 {
		return yearSeconds
	}
	return secs
}

// rbacResultView shows the created user summary with save/import actions.
func (a *App) rbacResultView(c *ui.Context) {
	m := &a.rbac
	r := m.result
	t := c.Theme()
	ui.Column(c).Width(720).Gap(12).Children(func() {
		ui.Text(c, "用户已创建并完成授权").Bold().FontSize(15).TextColor(t.Success)
		ui.Column(c).Gap(2).Children(func() {
			for _, line := range r.Created {
				ui.Text(c, "· "+line).TextColor(t.TextMuted)
			}
		})
		expiry := r.ExpiresAt
		if expiry != "" {
			expiry = strings.Replace(strings.TrimSpace(expiry), "T", " ", 1)
			if len(expiry) > 16 {
				expiry = expiry[:16]
			}
		} else {
			expiry = "永不过期"
		}
		ui.Textf(c, "凭证有效期：%s", expiry)
		ui.Textf(c, "新 context 名称：%s", r.ContextName)
		ui.Text(c, "kubeconfig 内容（可在下方保存或导入）：").TextColor(t.TextMuted)
		editor.View(c, m.resultEd).Height(220).FillWidth()
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "复制 kubeconfig").Disabled(m.busy).Clicked() {
				mygo.Clipboard.WriteText(r.Kubeconfig)
				a.queueToast(ui.Toast{Title: "已复制到剪贴板", Type: "success"})
			}
			if ui.Button(c, "保存为文件").Disabled(m.busy).Clicked() {
				go a.saveRbacResult()
			}
			if ui.PrimaryButton(c, "导入到当前配置").Disabled(m.busy).Clicked() {
				go a.importRbacResult()
			}
			if ui.Button(c, "继续创建").Clicked() {
				def := rbacContextName(m.contextName)
				a.rbac.reset(def)
				go a.loadRbacMeta()
			}
			if ui.Button(c, "完成").Clicked() {
				a.showRbac = false
			}
		})
	})
}

// saveRbacResult writes the generated kubeconfig through the save dialog.
func (a *App) saveRbacResult() {
	m := &a.rbac
	path, err := a.svc.SaveKubeconfigFile(m.result.Kubeconfig, m.result.ContextName+"-kubeconfig.yaml")
	if err != nil {
		a.win.Update(func() { a.toastError(errText(err)) })
		return
	}
	if path == "" {
		a.win.Update(func() { a.queueToast(ui.Toast{Title: "已取消保存", Type: "info"}) })
		return
	}
	a.win.Update(func() { a.toastSuccess("已保存到 "+path, "") })
}

// importRbacResult merges the generated kubeconfig into the managed file.
func (a *App) importRbacResult() {
	m := &a.rbac
	res, err := a.svc.Import(m.result.Kubeconfig, kube.ConflictRename)
	a.win.Update(func() {
		if err != nil {
			a.toastError("导入失败：" + errText(err))
			return
		}
		added := 0
		if res != nil {
			added = len(res.Added)
		}
		a.toastSuccess(fmt.Sprintf("已导入到当前管理的 kubeconfig（新增 %d 个 context）", added), "")
	})
	if err == nil {
		a.Refresh()
		a.notifyChange()
	}
}

// rbacUsersPanel lists the namespace's users with their bound roles.
func (a *App) rbacUsersPanel(c *ui.Context) {
	m := &a.rbac
	t := c.Theme()

	// Load once per context/namespace combination.
	key := rbacContextName(m.contextName) + "/" + m.namespace
	if !m.usersLoaded || m.usersKey != key {
		m.usersKey = key
		m.usersLoaded = true
		m.usersLoading = true
		go a.loadRbacUsers(rbacContextName(m.contextName), m.namespace)
	}

	if m.usersLoading {
		ui.Column(c).Fill().Center().Padding(32).Children(func() { ui.Spinner(c) })
		return
	}
	if len(m.users) == 0 {
		ui.Text(c, "该命名空间下暂无用户").TextColor(t.TextMuted)
		return
	}
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Fill().Gap(6).Children(func() {
			for _, u := range m.users {
				u := u
				ui.Column(c).Padding(8, 12).Gap(4).Background(t.Surface).Radius(t.Radius).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, u.Name).Bold().Grow(1)
						if u.Kind == rbac.KindServiceAccount {
							ui.Badge(c, "ServiceAccount")
						} else {
							ui.Badge(c, "证书用户").Tooltip("由客户端证书等外部凭证认证的用户")
						}
						if u.CreationTime != "" {
							ui.Text(c, shortTime(u.CreationTime)).FontSize(12).TextColor(t.TextMuted)
						}
						if !(u.Kind == rbac.KindServiceAccount && u.Name == "default") {
							deleting := m.deleting == u.Kind+"/"+u.Name
							if ui.Button(c, "删除").Disabled(deleting).Clicked() {
								go a.confirmDeleteUser(u)
							}
						}
					})
					if len(u.Roles) == 0 {
						ui.Text(c, "未绑定角色").FontSize(12).TextColor(t.TextMuted)
					} else {
						ui.Row(c).Gap(4).Wrap().Children(func() {
							for _, r := range u.Roles {
								badge := ui.Badge(c, r.Role)
								badge.Tooltip(r.Kind + " · " + map[string]string{"cluster": "集群级", "namespace": "命名空间内"}[r.Scope] + " · 绑定名 " + r.Binding)
							}
						})
					}
				})
			}
		})
	})
}

// loadRbacUsers fetches the user list for the users tab.
func (a *App) loadRbacUsers(ctxName, ns string) {
	users, err := a.svc.RbacListUsers(ctxName, ns)
	a.win.Update(func() {
		m := &a.rbac
		m.usersLoading = false
		if err != nil {
			m.users = nil
			a.toastError(errText(err))
			return
		}
		m.users = users
		sort.SliceStable(m.users, func(i, j int) bool { return m.users[i].Name < m.users[j].Name })
	})
}

// confirmDeleteUser asks before removing the user and its bindings.
func (a *App) confirmDeleteUser(u rbac.UserSummary) {
	title, detail := fmt.Sprintf("删除 %s 及其授权？", u.Name), "将同时删除该 ServiceAccount、其令牌 Secret 与全部角色绑定"
	if u.Kind != rbac.KindServiceAccount {
		title, detail = fmt.Sprintf("解除 %s 的全部授权？", u.Name), "证书本身无法吊销，仅删除其全部角色绑定以撤销权限"
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             a.win,
		Type:               mygo.MessageWarning,
		Title:              title,
		Message:            title,
		Detail:             detail,
		Buttons:            []string{"取消", "删除"},
		DestructiveButtons: []int{1},
	})
	if err != nil || res.Button != 1 {
		return
	}
	m := &a.rbac
	a.win.Update(func() { m.deleting = u.Kind + "/" + u.Name })
	ctxName := rbacContextName(m.contextName)
	derr := a.svc.RbacDeleteUser(ctxName, m.namespace, u.Name, u.Kind)
	a.win.Update(func() {
		m.deleting = ""
		if derr != nil {
			a.toastError("删除失败：" + errText(derr))
			return
		}
		a.toastSuccess("已删除用户 "+u.Name+" 及其授权绑定", "")
	})
	if derr == nil {
		a.win.Update(func() { m.usersLoaded = false })
	}
}

// shortTime trims an RFC3339 stamp to "2006-01-02 15:04".
func shortTime(s string) string {
	s = strings.Replace(s, "T", " ", 1)
	if len(s) > 16 {
		s = s[:16]
	}
	return s
}

// indexOf returns i if list[i] == v, else -1.
func indexOf(list []string, v string) int {
	for i, s := range list {
		if s == v {
			return i
		}
	}
	return -1
}
