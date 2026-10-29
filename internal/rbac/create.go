package rbac

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

// builtinRoles are the well-known ClusterRoles shipped with every cluster.
var builtinRoles = map[string]bool{
	"view":          true,
	"edit":          true,
	"admin":         true,
	"cluster-admin": true,
}

var (
	saNamePattern  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	roleNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	dnsCollapse     = regexp.MustCompile(`[-.]{2,}`)
)

const tokenRequestMinSeconds = 600 // enforced by the API server

// CreateUser provisions the user, the role/binding and the credential on the
// cluster selected by params.ContextName, then builds a standalone kubeconfig
// for the new identity.
func CreateUser(ctx context.Context, configPath string, p CreateParams) (*CreateResult, error) {
	p.applyDefaults()
	if err := p.validate(); err != nil {
		return nil, err
	}
	client, err := NewClient(configPath, p.ContextName)
	if err != nil {
		return nil, err
	}
	return createUserWith(ctx, client, configPath, p)
}

func createUserWith(ctx context.Context, client *Client, configPath string, p CreateParams) (*CreateResult, error) {
	p.applyDefaults()
	result := &CreateResult{Created: []string{}}

	if p.CredentialType == CredentialServiceAccount {
		created, err := client.ensureServiceAccount(ctx, p.Namespace, p.Username)
		if err != nil {
			return nil, err
		}
		if created {
			result.Created = append(result.Created, fmt.Sprintf("ServiceAccount %s/%s", p.Namespace, p.Username))
		}
	}

	roleRef, roleDesc, err := client.ensureRole(ctx, p)
	if err != nil {
		return nil, err
	}
	if roleDesc != "" {
		result.Created = append(result.Created, roleDesc)
	}

	bindingName, bindingCreated, err := client.ensureBinding(ctx, p, roleRef)
	if err != nil {
		return nil, err
	}
	if bindingCreated {
		roleLabel := roleRef.Kind + " " + roleRef.Name
		if p.Scope == ScopeCluster {
			result.Created = append(result.Created, fmt.Sprintf("ClusterRoleBinding %s → %s", bindingName, roleLabel))
		} else {
			result.Created = append(result.Created, fmt.Sprintf("RoleBinding %s/%s → %s", p.Namespace, bindingName, roleLabel))
		}
	}

	authInfo := &api.AuthInfo{}
	switch p.CredentialType {
	case CredentialServiceAccount:
		token, expiresAt, err := client.serviceAccountToken(ctx, p.Namespace, p.Username, p.ExpirySeconds)
		if err != nil {
			return nil, err
		}
		authInfo.Token = token
		result.ExpiresAt = expiresAt
		if expiresAt == "" {
			result.Created = append(result.Created, "ServiceAccount 令牌（长期有效，永不过期）")
		} else {
			result.Created = append(result.Created, fmt.Sprintf("ServiceAccount 令牌（有效期至 %s）", expiresAt))
		}
	default: // certificate
		notAfter := time.Now().Add(time.Duration(p.ExpirySeconds) * time.Second)
		certPEM, keyPEM, effective, err := SignClientCert(p.CACertPEM, p.CAKeyPEM, p.Username, p.Groups, notAfter)
		if err != nil {
			return nil, err
		}
		authInfo.ClientCertificateData = []byte(certPEM)
		authInfo.ClientKeyData = []byte(keyPEM)
		result.ExpiresAt = effective.Format(time.RFC3339)
		result.Created = append(result.Created, fmt.Sprintf("客户端证书 CN=%s（有效期至 %s）", p.Username, effective.Format(time.DateOnly)))
	}

	yamlText, contextName, err := buildKubeconfig(configPath, p.ContextName, p, authInfo)
	if err != nil {
		return nil, err
	}
	result.Kubeconfig = yamlText
	result.ContextName = contextName
	return result, nil
}

func (p *CreateParams) applyDefaults() {
	if p.Namespace == "" {
		p.Namespace = "default"
	}
	if p.CredentialType == "" {
		p.CredentialType = CredentialServiceAccount
	}
	if p.Scope == "" {
		p.Scope = ScopeNamespace
	}
	if p.RoleMode == "" {
		p.RoleMode = RoleModeBuiltin
	}
}

func (p *CreateParams) validate() error {
	if p.ContextName == "" {
		return fmt.Errorf("未选择集群")
	}
	if p.Username == "" {
		return fmt.Errorf("用户名不能为空")
	}
	if p.CredentialType == CredentialServiceAccount && !saNamePattern.MatchString(p.Username) {
		return fmt.Errorf("ServiceAccount 用户名仅允许小写字母、数字与中划线，需以字母或数字开头和结尾（最长 63 字符）")
	}
	if p.CredentialType == CredentialCertificate {
		if len(p.Username) > 64 {
			return fmt.Errorf("证书用户名过长（最多 64 字符）")
		}
		if strings.TrimSpace(p.CACertPEM) == "" || strings.TrimSpace(p.CAKeyPEM) == "" {
			return fmt.Errorf("客户端证书方式需要提供集群 CA 证书与 CA 私钥")
		}
	}
	if p.ExpirySeconds < 0 {
		return fmt.Errorf("有效期不能为负数")
	}
	if p.CredentialType == CredentialServiceAccount && p.ExpirySeconds > 0 && p.ExpirySeconds < tokenRequestMinSeconds {
		return fmt.Errorf("令牌有效期不能低于 %d 秒（API 服务器限制）", tokenRequestMinSeconds)
	}
	if !saNamePattern.MatchString(p.Namespace) || len(p.Namespace) > 63 {
		return fmt.Errorf("命名空间名称不合法")
	}
	switch p.RoleMode {
	case RoleModeBuiltin:
		if !builtinRoles[p.RoleName] {
			return fmt.Errorf("未知内置角色 %q", p.RoleName)
		}
	case RoleModeExisting:
		if p.RoleName == "" {
			return fmt.Errorf("未选择已有角色")
		}
	case RoleModeCustom:
		if !roleNamePattern.MatchString(p.RoleName) {
			return fmt.Errorf("自定义角色名仅允许小写字母、数字、中划线与点，需以字母或数字开头和结尾")
		}
		if len(p.CustomRules) == 0 {
			return fmt.Errorf("自定义角色需要至少一条规则")
		}
	default:
		return fmt.Errorf("未知角色来源 %q", p.RoleMode)
	}
	return nil
}

// subject returns the RBAC subject matching the credential type: cert users
// authenticate as kind User, ServiceAccount tokens as their SA.
func (p *CreateParams) subject() rbacv1.Subject {
	if p.CredentialType == CredentialCertificate {
		return rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: p.Username}
	}
	return rbacv1.Subject{Kind: rbacv1.ServiceAccountKind, Namespace: p.Namespace, Name: p.Username}
}

func (c *Client) ensureServiceAccount(ctx context.Context, namespace, name string) (bool, error) {
	_, err := c.clientset.CoreV1().ServiceAccounts(namespace).Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return false, nil
	}
	if !apierrors.IsNotFound(err) {
		return false, fmt.Errorf("查询 ServiceAccount 失败: %w", err)
	}
	_, err = c.clientset.CoreV1().ServiceAccounts(namespace).Create(ctx,
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: name}}, metav1.CreateOptions{})
	if err != nil {
		if apierrors.IsAlreadyExists(err) {
			return false, nil
		}
		return false, fmt.Errorf("创建 ServiceAccount 失败: %w", err)
	}
	return true, nil
}

// ensureRole resolves the RoleRef for the chosen role source, creating or
// updating a custom Role/ClusterRole when roleMode is custom. The returned
// description is empty when nothing new was created.
func (c *Client) ensureRole(ctx context.Context, p CreateParams) (rbacv1.RoleRef, string, error) {
	switch p.RoleMode {
	case RoleModeBuiltin:
		return clusterRoleRef(p.RoleName), "", nil
	case RoleModeExisting:
		return c.resolveExistingRole(ctx, p)
	default:
		return c.ensureCustomRole(ctx, p)
	}
}

func clusterRoleRef(name string) rbacv1.RoleRef {
	return rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: name}
}

func (c *Client) resolveExistingRole(ctx context.Context, p CreateParams) (rbacv1.RoleRef, string, error) {
	if p.Scope == ScopeCluster {
		if _, err := c.clientset.RbacV1().ClusterRoles().Get(ctx, p.RoleName, metav1.GetOptions{}); err != nil {
			return rbacv1.RoleRef{}, "", fmt.Errorf("集群角色 %q 不存在或无权访问: %w", p.RoleName, err)
		}
		return clusterRoleRef(p.RoleName), "", nil
	}
	// Namespace scope: prefer a namespaced Role, fall back to a ClusterRole
	// bound through a RoleBinding (both are valid k8s patterns).
	if _, err := c.clientset.RbacV1().Roles(p.Namespace).Get(ctx, p.RoleName, metav1.GetOptions{}); err == nil {
		return rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: p.RoleName}, "", nil
	} else if !apierrors.IsNotFound(err) {
		return rbacv1.RoleRef{}, "", fmt.Errorf("查询角色 %q 失败: %w", p.RoleName, err)
	}
	if _, err := c.clientset.RbacV1().ClusterRoles().Get(ctx, p.RoleName, metav1.GetOptions{}); err == nil {
		return clusterRoleRef(p.RoleName), "", nil
	} else if !apierrors.IsNotFound(err) {
		return rbacv1.RoleRef{}, "", fmt.Errorf("查询集群角色 %q 失败: %w", p.RoleName, err)
	}
	return rbacv1.RoleRef{}, "", fmt.Errorf("角色 %q 在命名空间 %q 和集群级别均不存在", p.RoleName, p.Namespace)
}

func (c *Client) ensureCustomRole(ctx context.Context, p CreateParams) (rbacv1.RoleRef, string, error) {
	rules := toRBACRules(p.CustomRules)
	if len(rules) == 0 {
		return rbacv1.RoleRef{}, "", fmt.Errorf("自定义角色需要至少一条规则")
	}
	if p.Scope == ScopeCluster {
		created, err := c.ensureClusterRoleObject(ctx, p.RoleName, rules)
		if err != nil {
			return rbacv1.RoleRef{}, "", err
		}
		desc := ""
		if created {
			desc = fmt.Sprintf("ClusterRole %s（%d 条规则）", p.RoleName, len(rules))
		}
		return clusterRoleRef(p.RoleName), desc, nil
	}
	created, err := c.ensureRoleObject(ctx, p.Namespace, p.RoleName, rules)
	if err != nil {
		return rbacv1.RoleRef{}, "", err
	}
	desc := ""
	if created {
		desc = fmt.Sprintf("Role %s/%s（%d 条规则）", p.Namespace, p.RoleName, len(rules))
	}
	return rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: p.RoleName}, desc, nil
}

// ensureRoleObject upserts a namespaced Role; existing roles get their rules
// replaced so re-running with edited rules converges.
func (c *Client) ensureRoleObject(ctx context.Context, namespace, name string, rules []rbacv1.PolicyRule) (bool, error) {
	existing, err := c.clientset.RbacV1().Roles(namespace).Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		existing.Rules = rules
		if _, err := c.clientset.RbacV1().Roles(namespace).Update(ctx, existing, metav1.UpdateOptions{}); err != nil {
			return false, fmt.Errorf("更新 Role %s/%s 失败: %w", namespace, name, err)
		}
		return false, nil
	}
	if !apierrors.IsNotFound(err) {
		return false, fmt.Errorf("查询 Role %s/%s 失败: %w", namespace, name, err)
	}
	_, err = c.clientset.RbacV1().Roles(namespace).Create(ctx,
		&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: name}, Rules: rules}, metav1.CreateOptions{})
	if err != nil {
		return false, fmt.Errorf("创建 Role %s/%s 失败: %w", namespace, name, err)
	}
	return true, nil
}

func (c *Client) ensureClusterRoleObject(ctx context.Context, name string, rules []rbacv1.PolicyRule) (bool, error) {
	existing, err := c.clientset.RbacV1().ClusterRoles().Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		existing.Rules = rules
		if _, err := c.clientset.RbacV1().ClusterRoles().Update(ctx, existing, metav1.UpdateOptions{}); err != nil {
			return false, fmt.Errorf("更新 ClusterRole %s 失败: %w", name, err)
		}
		return false, nil
	}
	if !apierrors.IsNotFound(err) {
		return false, fmt.Errorf("查询 ClusterRole %s 失败: %w", name, err)
	}
	_, err = c.clientset.RbacV1().ClusterRoles().Create(ctx,
		&rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: name}, Rules: rules}, metav1.CreateOptions{})
	if err != nil {
		return false, fmt.Errorf("创建 ClusterRole %s 失败: %w", name, err)
	}
	return true, nil
}

// ensureBinding creates (or reuses) the RoleBinding/ClusterRoleBinding that
// grants the role to the user. When the preferred name is taken by a binding
// with a different roleRef/subject, a -N suffixed name is used.
func (c *Client) ensureBinding(ctx context.Context, p CreateParams, roleRef rbacv1.RoleRef) (string, bool, error) {
	base := sanitizeDNS(p.Username+"-"+p.RoleName, 253)
	subject := p.subject()
	if p.Scope == ScopeCluster {
		for i := 0; i < 50; i++ {
			name := uniqueName(base, i)
			existing, err := c.clientset.RbacV1().ClusterRoleBindings().Get(ctx, name, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				_, err := c.clientset.RbacV1().ClusterRoleBindings().Create(ctx, &rbacv1.ClusterRoleBinding{
					ObjectMeta: metav1.ObjectMeta{Name: name},
					RoleRef:    roleRef,
					Subjects:   []rbacv1.Subject{subject},
				}, metav1.CreateOptions{})
				if err != nil {
					return "", false, fmt.Errorf("创建 ClusterRoleBinding %s 失败: %w", name, err)
				}
				return name, true, nil
			}
			if err != nil {
				return "", false, fmt.Errorf("查询 ClusterRoleBinding %s 失败: %w", name, err)
			}
			if roleRefEqual(existing.RoleRef, roleRef) && subjectsContain(existing.Subjects, subject) {
				return name, false, nil
			}
		}
		return "", false, fmt.Errorf("无法为 ClusterRoleBinding 分配可用名称")
	}
	for i := 0; i < 50; i++ {
		name := uniqueName(base, i)
		existing, err := c.clientset.RbacV1().RoleBindings(p.Namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			_, err := c.clientset.RbacV1().RoleBindings(p.Namespace).Create(ctx, &rbacv1.RoleBinding{
				ObjectMeta: metav1.ObjectMeta{Name: name},
				RoleRef:    roleRef,
				Subjects:   []rbacv1.Subject{subject},
			}, metav1.CreateOptions{})
			if err != nil {
				return "", false, fmt.Errorf("创建 RoleBinding %s/%s 失败: %w", p.Namespace, name, err)
			}
			return name, true, nil
		}
		if err != nil {
			return "", false, fmt.Errorf("查询 RoleBinding %s/%s 失败: %w", p.Namespace, name, err)
		}
		if roleRefEqual(existing.RoleRef, roleRef) && subjectsContain(existing.Subjects, subject) {
			return name, false, nil
		}
	}
	return "", false, fmt.Errorf("无法为 RoleBinding 分配可用名称")
}

// serviceAccountToken mints a bearer token for the SA: expirySeconds == 0
// creates a long-lived service-account-token Secret (never expires, works on
// 1.24+), otherwise a bounded TokenRequest token.
func (c *Client) serviceAccountToken(ctx context.Context, namespace, name string, expirySeconds int64) (string, string, error) {
	if expirySeconds == 0 {
		return c.secretToken(ctx, namespace, name)
	}
	resp, err := c.clientset.CoreV1().ServiceAccounts(namespace).CreateToken(ctx, name,
		&authenticationv1.TokenRequest{
			Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: &expirySeconds},
		}, metav1.CreateOptions{})
	if err != nil {
		return "", "", fmt.Errorf("申请令牌失败（当前凭证可能缺少创建 TokenRequest 的权限）: %w", err)
	}
	return resp.Status.Token, resp.Status.ExpirationTimestamp.Time.Format(time.RFC3339), nil
}

// secretToken creates (or reuses) the SA token Secret and polls until the
// token controller has injected the token data.
func (c *Client) secretToken(ctx context.Context, namespace, saName string) (string, string, error) {
	secretName := sanitizeDNS(saName+"-token", 253)
	secret, err := c.clientset.CoreV1().Secrets(namespace).Get(ctx, secretName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		secret, err = c.clientset.CoreV1().Secrets(namespace).Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name: secretName,
				Annotations: map[string]string{
					corev1.ServiceAccountNameKey: saName,
				},
			},
			Type: corev1.SecretTypeServiceAccountToken,
		}, metav1.CreateOptions{})
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return "", "", fmt.Errorf("创建令牌 Secret 失败: %w", err)
		}
		if err == nil && len(secret.Data[corev1.ServiceAccountTokenKey]) > 0 {
			return string(secret.Data[corev1.ServiceAccountTokenKey]), "", nil
		}
	} else if err != nil {
		return "", "", fmt.Errorf("查询令牌 Secret 失败: %w", err)
	}

	for attempt := 0; attempt < c.pollCount; attempt++ {
		select {
		case <-ctx.Done():
			return "", "", fmt.Errorf("等待令牌生成被取消")
		case <-time.After(c.pollInterval):
		}
		secret, err = c.clientset.CoreV1().Secrets(namespace).Get(ctx, secretName, metav1.GetOptions{})
		if err != nil {
			return "", "", fmt.Errorf("查询令牌 Secret 失败: %w", err)
		}
		if token := secret.Data[corev1.ServiceAccountTokenKey]; len(token) > 0 {
			return string(token), "", nil
		}
	}
	return "", "", fmt.Errorf("等待令牌生成超时（集群的令牌控制器未响应，请检查集群版本与权限）")
}

// buildKubeconfig assembles a standalone kubeconfig that reuses the cluster
// connection of sourceContext but authenticates as the new user.
func buildKubeconfig(configPath, sourceContext string, p CreateParams, authInfo *api.AuthInfo) (string, string, error) {
	cfg, err := (&kube.Manager{Path: configPath}).Load()
	if err != nil {
		return "", "", err
	}
	ctx := cfg.Contexts[sourceContext]
	if ctx == nil {
		return "", "", fmt.Errorf("context %q 不存在", sourceContext)
	}
	cluster := cfg.Clusters[ctx.Cluster]
	if cluster == nil {
		return "", "", fmt.Errorf("context %q 引用的 cluster %q 不存在", sourceContext, ctx.Cluster)
	}

	newCluster := cluster.DeepCopy()
	newCluster.LocationOfOrigin = ""

	contextName := p.NewContextName
	if contextName == "" {
		contextName = sanitizeContextName(p.Username+"@"+sourceContext, 253)
	}

	out := api.NewConfig()
	out.Clusters[ctx.Cluster] = newCluster
	out.AuthInfos[p.Username] = authInfo
	out.Contexts[contextName] = &api.Context{
		Cluster:   ctx.Cluster,
		AuthInfo:  p.Username,
		Namespace: p.Namespace,
	}
	out.CurrentContext = contextName

	data, err := clientcmd.Write(*out)
	if err != nil {
		return "", "", fmt.Errorf("序列化 kubeconfig 失败: %w", err)
	}
	return string(data), contextName, nil
}

func toRBACRules(rules []PolicyRule) []rbacv1.PolicyRule {
	out := make([]rbacv1.PolicyRule, 0, len(rules))
	for _, r := range rules {
		if len(r.Verbs) == 0 || len(r.Resources) == 0 {
			continue
		}
		out = append(out, rbacv1.PolicyRule{
			APIGroups:     r.ApiGroups,
			Resources:     r.Resources,
			ResourceNames: r.ResourceNames,
			Verbs:         r.Verbs,
		})
	}
	return out
}

func roleRefEqual(a, b rbacv1.RoleRef) bool {
	return a.Kind == b.Kind && a.Name == b.Name
}

func subjectsContain(subjects []rbacv1.Subject, want rbacv1.Subject) bool {
	for _, s := range subjects {
		if s.Kind == want.Kind && s.Name == want.Name && s.Namespace == want.Namespace {
			return true
		}
	}
	return false
}

// uniqueName returns base for i == 0 and base-2, base-3, … afterwards.
func uniqueName(base string, i int) string {
	if i == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, i+1)
}

// sanitizeDNS lowercases and replaces everything outside [a-z0-9.-] with
// dashes so user input can be used as an object name.
func sanitizeDNS(s string, max int) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := dnsCollapse.ReplaceAllString(b.String(), "-")
	out = strings.Trim(out, "-.")
	if out == "" {
		out = "user"
	}
	if len(out) > max {
		out = strings.Trim(out[:max], "-.")
	}
	if out == "" {
		out = "user"
	}
	return out
}

// sanitizeContextName keeps the readable name@cluster form for the generated
// context while stripping path separators and whitespace.
func sanitizeContextName(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '.', r == '@', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		out = "user"
	}
	if len(out) > max {
		out = strings.Trim(out[:max], "-.")
	}
	if out == "" {
		out = "user"
	}
	return out
}
