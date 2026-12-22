package ui

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/rbac"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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

var expiryOptions = []string{expiryNever, "30 天", "1 年", "10 年", expiryCustom}
var expiryOptionsCert = []string{"30 天", "1 年", "10 年", expiryCustom}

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
	saNamePattern   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	roleNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	roleLabelRe     = regexp.MustCompile(`^([a-z0-9.-]+) — `)
	clusterRoleMark = "（ClusterRole）"
)

// rbacRuleDraft is one editable permission rule row.
type rbacRuleDraft struct {
	apiGroup *ui.Signal[string]
	resource *ui.Signal[string]
	verb     *ui.Signal[string]
}

func newRule(apiGroup, resource, verb string) *rbacRuleDraft {
	return &rbacRuleDraft{
		apiGroup: ui.NewSignal(apiGroup),
		resource: ui.NewSignal(resource),
		verb:     ui.NewSignal(verb),
	}
}

// sameRules reports whether two rule lists hold the same rows in the same
// order (the rows' own signals change on their own).
func sameRules(a, b []*rbacRuleDraft) bool {
	return slices.Equal(a, b)
}

// sameUsers reports whether two user lists are the same, role bindings
// included.
func sameUsers(a, b []rbac.UserSummary) bool {
	return slices.EqualFunc(a, b, func(x, y rbac.UserSummary) bool {
		return x.Name == y.Name && x.Kind == y.Kind && x.CreationTime == y.CreationTime &&
			slices.Equal(x.Roles, y.Roles)
	})
}

// roleModes are the role sources the 角色来源 switch offers, in its order.
var roleModes = []string{rbac.RoleModeBuiltin, rbac.RoleModeExisting, rbac.RoleModeCustom}

const expiryNever = "永不过期（长期 Secret 令牌）"
const expiryCustom = "自定义（天）…"

// rbacModal is the RBAC dialog's full state, made anew each time it opens:
// header pickers, the create form, its result and the users table.
type rbacModal struct {
	tab         *ui.Signal[int] // 0 = 创建用户, 1 = 已有用户
	contextName *ui.Signal[string]
	namespace   *ui.Signal[string]
	nsOptions   *ui.Signal[[]string]

	testing       *ui.Signal[bool]
	serverVersion *ui.Signal[string]

	busy     *ui.Signal[bool]
	result   *ui.Signal[*rbac.CreateResult] // nil until a user was created
	resultEd *editor.State                  // highlighted preview of result.Kubeconfig

	// Create form drafts.
	credential      *ui.Signal[string] // serviceaccount | certificate
	username        *ui.Signal[string]
	expiry          *ui.Signal[string]
	customDays      *ui.Signal[float64]
	scope           *ui.Signal[string] // namespace | cluster
	roleModeIdx     *ui.Signal[int]    // 角色来源 switch index
	builtin         *ui.Signal[string]
	existing        *ui.Signal[string]
	existingOptions *ui.Signal[[]string]
	customName      *ui.Signal[string]
	rules           *ui.Signal[[]*rbacRuleDraft]
	caCertPath      *ui.Signal[string]
	caCertPEM       *ui.Signal[string]
	caKeyPath       *ui.Signal[string]
	caKeyPEM        *ui.Signal[string]
	tried           *ui.Signal[bool]

	// Users panel. usersLoaded/usersKey are plain: they say which
	// context/namespace combination the users slice holds.
	users        *ui.Signal[[]rbac.UserSummary]
	usersLoading *ui.Signal[bool]
	usersLoaded  bool
	loadedKey    string
	deleting     *ui.Signal[string]
}

func newRbacModal(defaultContext string) *rbacModal {
	return &rbacModal{
		tab:             ui.NewSignal(0),
		contextName:     ui.NewSignal(defaultContext),
		namespace:       ui.NewSignal("default"),
		nsOptions:       ui.NewSignalFunc([]string{"default"}, slices.Equal[[]string]),
		testing:         ui.NewSignal(false),
		serverVersion:   ui.NewSignal(""),
		busy:            ui.NewSignal(false),
		result:          ui.NewSignal[*rbac.CreateResult](nil),
		credential:      ui.NewSignal(rbac.CredentialServiceAccount),
		username:        ui.NewSignal(""),
		expiry:          ui.NewSignal("1 年"),
		customDays:      ui.NewSignal(float64(365)),
		scope:           ui.NewSignal(rbac.ScopeNamespace),
		roleModeIdx:     ui.NewSignal(0),
		builtin:         ui.NewSignal(builtinRoles[0]),
		existing:        ui.NewSignal(""),
		existingOptions: ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
		customName:      ui.NewSignal(""),
		rules:           ui.NewSignalFunc([]*rbacRuleDraft{newRule(apiGroupOptions[0], "pods", "list")}, sameRules),
		caCertPath:      ui.NewSignal(""),
		caCertPEM:       ui.NewSignal(""),
		caKeyPath:       ui.NewSignal(""),
		caKeyPEM:        ui.NewSignal(""),
		tried:           ui.NewSignal(false),
		users:           ui.NewSignalFunc([]rbac.UserSummary(nil), sameUsers),
		usersLoading:    ui.NewSignal(false),
		deleting:        ui.NewSignal(""),
	}
}

// roleMode is the role source the form shows.
func (m *rbacModal) roleMode() string { return roleModes[m.roleModeIdx.Get()] }

func (a *App) openRbac() {
	def := ""
	if sel := a.selectedNames(); len(sel) == 1 {
		def = sel[0]
	} else if cur := a.current(); cur != nil {
		def = cur.Name
	}
	a.openRbacWith(def)
}

func (a *App) openRbacWith(defaultContext string) {
	m := newRbacModal(defaultContext)
	a.rbac.Set(m)
	if defaultContext != "" {
		go a.loadRbacMeta(m)
	}
}

// loadRbacMeta fetches namespaces and role names for the chosen context.
func (a *App) loadRbacMeta(m *rbacModal) {
	ctxName := rbacContextName(m.contextName.Peek())
	ns := m.namespace.Peek()
	nsList, err := a.svc.RbacListNamespaces(ctxName)
	roles, _ := a.svc.RbacListRoles(ctxName, ns)
	a.post(func() {
		if rbacContextName(m.contextName.Peek()) != ctxName {
			return // the user switched context meanwhile
		}
		if err == nil && len(nsList) > 0 {
			m.nsOptions.Set(nsList)
		} else {
			m.nsOptions.Set([]string{"default"})
		}
		if roles != nil {
			opts := make([]string, 0, len(roles.Roles)+len(roles.ClusterRoles))
			for _, r := range roles.Roles {
				opts = append(opts, r)
			}
			for _, r := range roles.ClusterRoles {
				opts = append(opts, r+clusterRoleMark)
			}
			m.existingOptions.Set(opts)
		} else {
			m.existingOptions.Set([]string{})
		}
	})
}

// rbacModal mounts the RBAC dialog.
func (a *App) rbacModal() {
	ui.DialogFor(a.rbac, func(m *rbacModal, panel ui.Element) {
		panel.Style(s.Width(720))
		c := ui.Current()
		t := ui.Untrack(func() *ui.Theme { return c.Theme() })
		// Certificates cannot be non-expiring: switching to them moves
		// the expiry off the choice they do not offer.
		ui.Watch(m.credential.Get, func(cred, _ string) {
			if cred == rbac.CredentialCertificate && m.expiry.Peek() == expiryNever {
				m.expiry.Set("1 年")
			}
		})
		ui.Show(func() bool { return m.result.Get() != nil }, func() {
			a.rbacResultView(m)
		}, func() {
			a.rbacForm(m, t)
		})
	})
}

// rbacForm draws the dialog's pickers, the active tab and its buttons.
func (a *App) rbacForm(m *rbacModal, t *ui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text("用户授权（RBAC）").Style(s.FontWeight(s.Bold), s.FontSize(15))

		// Cluster + namespace pickers.
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("集群（context）：").Style(s.NoShrink(true))
			ui.Select(m.contextName, func() []string {
				opts := make([]string, 0, len(a.contexts.Get()))
				for _, c := range a.contexts.Get() {
					opts = append(opts, c.Name)
				}
				return opts
			}).Style(s.Width(240))
			ui.Show(func() bool { return a.isCurrent(m.contextName.Get()) }, func() {
				ui.Badge("当前")
			})
			ui.Button("测试连接").Disabled(func() bool { return m.contextName.Get() == "" || m.testing.Get() }).OnClick(func() {
				go a.testRbacConnection(m)
			})
			ui.Show(m.testing, func() { ui.Spinner() })
			ui.Show(func() bool { return m.serverVersion.Get() != "" }, func() {
				ui.Badge(m.serverVersion)
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("命名空间：").Style(s.NoShrink(true))
			ui.Combobox(m.namespace, m.nsOptions).Placeholder("命名空间（可手动输入）").Style(s.Width(240))
			ui.Spacer()
		})
		ui.Show(func() bool { return m.contextName.Get() == "" }, func() {
			ui.Text("请先选择集群").Style(s.TextColor(s.Palette.Warning))
		})

		ui.Tabs(m.tab, "创建用户", "已有用户")
		ui.Show(func() bool { return m.tab.Get() == 0 }, func() {
			a.rbacCreateForm(m)
		}, func() {
			a.rbacUsersPanel(m, t)
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { a.rbac.Set(nil) })
			ui.PrimaryButton("创建并生成 kubeconfig").
				Disabled(func() bool { return m.busy.Get() || m.contextName.Get() == "" }).
				OnClick(func() {
					m.tried.Set(true)
					if a.rbacValidate(m) == "" {
						go a.runRbacCreate(m)
					}
				})
		})
	})
}

// rbacContextName normalizes the picker value (defensive; the picker now
// holds plain names).
func rbacContextName(v string) string {
	return strings.TrimSuffix(v, "（当前）")
}

// testRbacConnection pings the chosen context and shows the server version.
func (a *App) testRbacConnection(m *rbacModal) {
	ctxName := rbacContextName(m.contextName.Peek())
	a.post(func() { m.testing.Set(true) })
	version, err := a.svc.RbacTestConnection(ctxName)
	a.post(func() {
		m.testing.Set(false)
		if err != nil {
			m.serverVersion.Set("")
			a.toastError(errText(err))
			return
		}
		m.serverVersion.Set(version)
		a.toastSuccess("连接成功："+version, "")
	})
}

// rbacValidate reports the first blocking validation error of the create
// form, mirroring the antd rules. It reads the form's signals, so in a
// memo or binding it follows them.
func (a *App) rbacValidate(m *rbacModal) string {
	name := strings.TrimSpace(m.username.Get())
	if name == "" {
		return "请输入用户名"
	}
	if cred := m.credential.Get(); cred == rbac.CredentialServiceAccount && (!saNamePattern.MatchString(name) || len(name) > 63) {
		return "仅允许小写字母、数字与中划线，以字母或数字开头和结尾（最长 63）"
	} else if cred == rbac.CredentialCertificate && (m.caCertPEM.Get() == "" || m.caKeyPEM.Get() == "") {
		return "客户端证书方式需要提供集群 CA 证书与 CA 私钥"
	}
	if m.scope.Get() == rbac.ScopeNamespace && strings.TrimSpace(m.namespace.Get()) == "" {
		return "请输入命名空间"
	}
	switch m.roleMode() {
	case rbac.RoleModeBuiltin:
		if m.builtin.Get() == "" {
			return "请选择内置角色"
		}
	case rbac.RoleModeExisting:
		if m.existing.Get() == "" {
			return "请选择已有角色"
		}
	case rbac.RoleModeCustom:
		if !roleNamePattern.MatchString(strings.TrimSpace(m.customName.Get())) {
			return "仅允许小写字母、数字、中划线与点，以字母或数字开头和结尾"
		}
		for i, r := range m.rules.Get() {
			if r.apiGroup.Get() == "" || r.resource.Get() == "" || r.verb.Get() == "" {
				return fmt.Sprintf("第 %d 条规则不完整", i+1)
			}
		}
	}
	return ""
}

// rbacCreateForm draws the create-user form with cascading selects.
func (a *App) rbacCreateForm(m *rbacModal) {
	isCert := func() bool { return m.credential.Get() == rbac.CredentialCertificate }
	credErr := ui.NewMemo(func() string { return fieldErr(m.tried.Get(), m.credential.Get() == "") })
	nameErr := ui.NewMemo(func() string {
		if !m.tried.Get() {
			return ""
		}
		name := strings.TrimSpace(m.username.Get())
		switch {
		case name == "":
			return "请输入用户名"
		case m.credential.Get() == rbac.CredentialServiceAccount && (!saNamePattern.MatchString(name) || len(name) > 63):
			return "仅允许小写字母、数字与中划线，以字母或数字开头和结尾（最长 63）"
		}
		return ""
	})
	formErr := ui.NewMemo(func() string {
		if msg := a.rbacValidate(m); m.tried.Get() && nameErr.Peek() == "" {
			return msg
		}
		return ""
	})

	ui.ScrollView().Style(s.Grow(1), s.Height(280)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// 凭证方式
			ui.Field("凭证方式", func() {
				ui.RadioGroup(func() {
					ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
						ui.Radio(m.credential, rbac.CredentialServiceAccount, "ServiceAccount 令牌")
						ui.Radio(m.credential, rbac.CredentialCertificate, "客户端证书")
					})
				})
			}).Error(credErr)

			// 用户名
			ui.Field("用户名", func() {
				ui.TextInput(m.username).Placeholder(func() string {
					if m.credential.Get() == rbac.CredentialServiceAccount {
						return "如 dev-user"
					}
					return "如 bob@example.com"
				})
			}).Error(nameErr).Description(func() string {
				if isCert() {
					return "证书 CN"
				}
				return "ServiceAccount 名称"
			})

			// 证书方式：CA 文件
			ui.Show(isCert, func() {
				ui.Field("集群 CA 证书与私钥（仅在本机内存中使用）", func() {
					ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Button(func() string {
							if p := m.caCertPath.Get(); p != "" {
								return "CA 证书：" + p
							}
							return "选择 CA 证书"
						}).OnClick(func() {
							go a.pickCAFile(m, true)
						})
						ui.Button(func() string {
							if p := m.caKeyPath.Get(); p != "" {
								return "CA 私钥：" + p
							}
							return "选择 CA 私钥"
						}).OnClick(func() {
							go a.pickCAFile(m, false)
						})
					})
				}).Error(ui.NewMemo(func() string {
					return fieldErr(m.tried.Get(), m.caCertPEM.Get() == "" || m.caKeyPEM.Get() == "")
				})).Description("用于签发用户证书；证书有效期不会超过 CA 自身有效期")
			})

			// 有效期
			ui.Field("凭证有效期", func() {
				ui.Select(m.expiry, func() []string {
					if isCert() {
						return expiryOptionsCert
					}
					return expiryOptions
				}).Style(s.Width(240))
			})
			ui.Show(func() bool { return m.expiry.Get() == expiryCustom }, func() {
				ui.Field("自定义有效期（天）", func() {
					ui.NumberInput(m.customDays, 1, 36500, 1).Style(s.Width(160))
				}).Description("证书方式最少 1 年（不支持永不过期）")
			})

			// 授权范围 + 角色来源
			ui.Field("授权范围", func() {
				ui.RadioGroup(func() {
					ui.Column().Style(s.Gap(6)).Children(func() {
						ui.Radio(m.scope, rbac.ScopeNamespace, "命名空间内（RoleBinding）")
						ui.Radio(m.scope, rbac.ScopeCluster, "集群级 · 所有命名空间（ClusterRoleBinding）")
					})
				})
			})
			ui.Field("角色来源", func() {
				ui.Segmented(m.roleModeIdx, "内置角色", "已有角色", "自定义角色")
			})
			ui.DynamicOn(m.roleModeIdx.Get, func(idx int) {
				switch roleModes[idx] {
				case rbac.RoleModeBuiltin:
					ui.Field("内置角色", func() {
						ui.Select(m.builtin, builtinRoles).Style(s.Width(420))
					})
				case rbac.RoleModeExisting:
					ui.Field("已有角色（命名空间与集群角色均可绑定）", func() {
						ui.Combobox(m.existing, func() []string {
							opts := m.existingOptions.Peek()
							if opts == nil {
								return []string{}
							}
							return opts
						}).Placeholder(func() string {
							if m.existingOptions.Get() == nil {
								return "正在加载角色列表…"
							}
							return "搜索或选择角色"
						}).Style(s.Width(420))
					}).Error(ui.NewMemo(func() string { return fieldErr(m.tried.Get(), m.existing.Get() == "") }))
				case rbac.RoleModeCustom:
					ui.Field("自定义角色名称", func() {
						ui.TextInput(m.customName).Placeholder("如 pod-reader").Style(s.Width(280))
					}).Error(ui.NewMemo(func() string {
						return fieldErr(m.tried.Get(), !roleNamePattern.MatchString(strings.TrimSpace(m.customName.Get())))
					}))
					ui.Field("权限规则", func() {
						ui.Column().Style(s.Gap(8)).Children(func() {
							ui.For(m.rules, func(r *rbacRuleDraft) *rbacRuleDraft { return r }, func(r *rbacRuleDraft) {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Select(r.apiGroup, apiGroupOptions).Style(s.Width(220))
									ui.Select(r.resource, resourceOptions).Style(s.Width(180))
									ui.Select(r.verb, verbOptions).Style(s.Width(160))
									ui.Show(func() bool { return len(m.rules.Get()) > 1 }, func() {
										ui.Button("✕").Label("删除规则").OnClick(func() {
											m.rules.Update(func(rs []*rbacRuleDraft) []*rbacRuleDraft {
												return slices.DeleteFunc(slices.Clone(rs), func(x *rbacRuleDraft) bool { return x == r })
											})
										})
									})
								})
							})
							ui.Button("＋ 添加规则").OnClick(func() {
								m.rules.Update(func(rs []*rbacRuleDraft) []*rbacRuleDraft {
									return append(slices.Clone(rs), newRule(apiGroupOptions[0], "", ""))
								})
							})
						})
					}).Description("逐条添加规则；「core」即核心 API 组，* 表示全部")
				}
			})

			ui.Show(func() bool {
				return m.scope.Get() == rbac.ScopeNamespace && strings.TrimSpace(m.namespace.Get()) == "" && m.tried.Get()
			}, func() {
				ui.Text("请输入命名空间").Style(s.TextColor(s.Palette.Danger))
			})
			ui.Show(func() bool { return formErr.Get() != "" }, func() {
				ui.Text(formErr).Style(s.TextColor(s.Palette.Danger))
			})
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
func (a *App) pickCAFile(m *rbacModal, cert bool) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win,
		Title:  map[bool]string{true: "选择 CA 证书", false: "选择 CA 私钥"}[cert],
		Filters: []mygo.FileFilter{
			{Name: "PEM", Extensions: []string{"pem", "crt", "cer", "key", "txt"}},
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
		if cert {
			m.caCertPath.Set(baseName(paths[0]))
			m.caCertPEM.Set(string(data))
		} else {
			m.caKeyPath.Set(baseName(paths[0]))
			m.caKeyPEM.Set(string(data))
		}
	})
}

// runRbacCreate provisions the user and stores the result view.
func (a *App) runRbacCreate(m *rbacModal) {
	params := rbac.CreateParams{
		ContextName:    rbacContextName(m.contextName.Peek()),
		Namespace:      strings.TrimSpace(m.namespace.Peek()),
		Username:       strings.TrimSpace(m.username.Peek()),
		CredentialType: m.credential.Peek(),
		Scope:          m.scope.Peek(),
		RoleMode:       m.roleMode(),
		Groups:         []string{},
		CACertPEM:      m.caCertPEM.Peek(),
		CAKeyPEM:       m.caKeyPEM.Peek(),
	}
	switch params.RoleMode {
	case rbac.RoleModeBuiltin:
		builtin := m.builtin.Peek()
		if idx := indexOf(builtinRoles, builtin); idx >= 0 && idx < len(builtinRoleNames) {
			params.RoleName = builtinRoleNames[idx]
		} else {
			params.RoleName = roleLabelRe.ReplaceAllString(builtin, "")
		}
	case rbac.RoleModeExisting:
		params.RoleName = strings.TrimSuffix(m.existing.Peek(), clusterRoleMark)
	case rbac.RoleModeCustom:
		params.RoleName = strings.TrimSpace(m.customName.Peek())
		for _, r := range m.rules.Peek() {
			params.CustomRules = append(params.CustomRules, rbac.PolicyRule{
				ApiGroups: []string{apiGroupValue(r.apiGroup.Peek())},
				Resources: []string{resourceValue(r.resource.Peek())},
				Verbs:     []string{verbValue(r.verb.Peek())},
			})
		}
	}
	params.ExpirySeconds = expirySeconds(params.CredentialType, m.expiry.Peek(), int64(m.customDays.Peek()))

	a.post(func() { m.busy.Set(true) })
	res, err := a.svc.RbacCreateUser(params)
	a.post(func() {
		m.busy.Set(false)
		if err != nil {
			a.toastError("创建失败：" + errText(err))
			return
		}
		m.resultEd = newYamlViewer(res.Kubeconfig)
		m.result.Set(res)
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
func (a *App) rbacResultView(m *rbacModal) {
	r := m.result.Peek()

	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("用户已创建并完成授权").Style(s.FontWeight(s.Bold), s.FontSize(15), s.TextColor(s.Palette.Success))
		ui.Column().Style(s.Gap(2)).Children(func() {
			for _, line := range r.Created {
				ui.Text("· " + line).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		expiry := r.ExpiresAt
		if expiry != "" {
			expiry = shortTime(expiry)
		} else {
			expiry = "永不过期"
		}
		ui.Textf("凭证有效期：%s", expiry)
		ui.Textf("新 context 名称：%s", r.ContextName)
		ui.Text("kubeconfig 内容（可在下方保存或导入）：").Style(s.TextColor(s.Palette.TextMuted))
		editor.View(m.resultEd).Style(s.Width(s.Fill), s.Height(220))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("复制 kubeconfig").Disabled(m.busy).OnClick(func() {
				mygo.Clipboard.WriteText(r.Kubeconfig)
				a.toast(ui.Toast{Title: "已复制到剪贴板", Type: "success"})
			})
			ui.Button("保存为文件").Disabled(m.busy).OnClick(func() {
				go a.saveRbacResult(m)
			})
			ui.PrimaryButton("导入到当前配置").Disabled(m.busy).OnClick(func() {
				go a.importRbacResult(m)
			})
			ui.Button("继续创建").OnClick(func() {
				a.openRbacWith(rbacContextName(m.contextName.Peek()))
			})
			ui.Button("完成").OnClick(func() {
				a.rbac.Set(nil)
			})
		})
	})
}

// saveRbacResult writes the generated kubeconfig through the save dialog.
func (a *App) saveRbacResult(m *rbacModal) {
	r := m.result.Peek()
	path, err := a.svc.SaveKubeconfigFile(r.Kubeconfig, r.ContextName+"-kubeconfig.yaml")
	if err != nil {
		a.post(func() { a.toastError(errText(err)) })
		return
	}
	if path == "" {
		a.post(func() { a.toast(ui.Toast{Title: "已取消保存", Type: "info"}) })
		return
	}
	a.post(func() { a.toastSuccess("已保存到 "+path, "") })
}

// importRbacResult merges the generated kubeconfig into the managed file.
func (a *App) importRbacResult(m *rbacModal) {
	res, err := a.svc.Import(m.result.Peek().Kubeconfig, kube.ConflictRename)
	a.post(func() {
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

// usersKey is the context/namespace combination the users list is for.
func (m *rbacModal) usersKey() string {
	return rbacContextName(m.contextName.Get()) + "/" + m.namespace.Get()
}

// rbacUsersPanel lists the namespace's users with their bound roles,
// loading them once per context/namespace combination.
func (a *App) rbacUsersPanel(m *rbacModal, t *ui.Theme) {
	ui.Watch(m.usersKey, func(key, _ string) {
		if m.usersLoaded && m.loadedKey == key {
			return
		}
		a.loadRbacUsers(m, key)
	})
	ui.Show(m.usersLoading, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(280), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() { ui.Spinner() })
	}, func() {
		ui.Show(func() bool { return len(m.users.Get()) == 0 }, func() {
			ui.Text("该命名空间下暂无用户").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.ScrollView().Style(s.Grow(1), s.Height(280)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.For(m.users, func(u rbac.UserSummary) string { return u.Kind + "/" + u.Name }, func(u rbac.UserSummary) {
						key := u.Kind + "/" + u.Name
						ui.Column().Style(s.Padding(8, 12), s.Gap(4), s.Background(s.Palette.Surface), s.Radius(t.Radius)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(u.Name).Style(s.FontWeight(s.Bold), s.Grow(1))
								if u.Kind == rbac.KindServiceAccount {
									ui.Badge("ServiceAccount")
								} else {
									ui.Badge("证书用户").Tooltip("由客户端证书等外部凭证认证的用户")
								}
								if u.CreationTime != "" {
									ui.Text(shortTime(u.CreationTime)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								}
								if !(u.Kind == rbac.KindServiceAccount && u.Name == "default") {
									ui.Button("删除").Disabled(func() bool { return m.deleting.Get() == key }).OnClick(func() {
										go a.confirmDeleteUser(m, u)
									})
								}
							})
							if len(u.Roles) == 0 {
								ui.Text("未绑定角色").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							} else {
								ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
									for _, role := range u.Roles {
										ui.Badge(role.Role).Tooltip(role.Kind + " · " + map[string]string{"cluster": "集群级", "namespace": "命名空间内"}[role.Scope] + " · 绑定名 " + role.Binding)
									}
								})
							}
						})
					})
				})
			})
		})
	})
}

// loadRbacUsers fetches the user list for the users tab.
func (a *App) loadRbacUsers(m *rbacModal, key string) {
	m.loadedKey = key
	m.usersLoaded = true
	m.usersLoading.Set(true)
	ctxName, ns, _ := strings.Cut(key, "/")
	go func() {
		users, err := a.svc.RbacListUsers(ctxName, ns)
		a.post(func() {
			if m.loadedKey != key {
				return // the user switched context or namespace meanwhile
			}
			m.usersLoading.Set(false)
			if err != nil {
				m.users.Set(nil)
				a.toastError(errText(err))
				return
			}
			sort.SliceStable(users, func(i, j int) bool { return users[i].Name < users[j].Name })
			m.users.Set(users)
		})
	}()
}

// confirmDeleteUser asks before removing the user and its bindings.
func (a *App) confirmDeleteUser(m *rbacModal, u rbac.UserSummary) {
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
	ctxName, ns, key := rbacContextName(m.contextName.Peek()), m.namespace.Peek(), u.Kind+"/"+u.Name
	a.post(func() { m.deleting.Set(key) })
	derr := a.svc.RbacDeleteUser(ctxName, ns, u.Name, u.Kind)
	a.post(func() {
		m.deleting.Set("")
		if derr != nil {
			a.toastError("删除失败：" + errText(derr))
			return
		}
		a.toastSuccess("已删除用户 "+u.Name+" 及其授权绑定", "")
		// Load the list again to show the user gone.
		a.loadRbacUsers(m, m.loadedKey)
	})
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
