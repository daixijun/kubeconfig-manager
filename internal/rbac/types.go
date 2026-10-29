// Package rbac manages cluster users, roles and bindings: it provisions
// ServiceAccounts or client certificates, grants permissions through
// RoleBindings/ClusterRoleBindings and generates standalone kubeconfigs for
// the new identities.
package rbac

// Credential types for the generated user.
const (
	CredentialServiceAccount = "serviceaccount"
	CredentialCertificate    = "certificate"
)

// Permission scopes for the role binding.
const (
	ScopeNamespace = "namespace"
	ScopeCluster   = "cluster"
)

// Role sources for the binding.
const (
	RoleModeBuiltin  = "builtin"
	RoleModeExisting = "existing"
	RoleModeCustom   = "custom"
)

// User kinds reported by ListUsers.
const (
	KindServiceAccount = "ServiceAccount"
	KindUser           = "User"
)

// PolicyRule is the frontend-facing mirror of rbacv1.PolicyRule.
type PolicyRule struct {
	ApiGroups     []string `json:"apiGroups"`
	Resources     []string `json:"resources"`
	ResourceNames []string `json:"resourceNames"`
	Verbs         []string `json:"verbs"`
}

// CreateParams describes one user-provisioning request.
type CreateParams struct {
	ContextName    string       `json:"contextName"`
	Namespace      string       `json:"namespace"`
	Username       string       `json:"username"`
	CredentialType string       `json:"credentialType"` // serviceaccount | certificate
	Scope          string       `json:"scope"`          // namespace | cluster
	RoleMode       string       `json:"roleMode"`       // builtin | existing | custom
	RoleName       string       `json:"roleName"`
	CustomRules    []PolicyRule `json:"customRules"`
	ExpirySeconds  int64        `json:"expirySeconds"` // 0 = SA token that never expires
	Groups         []string     `json:"groups"`        // cert O fields (RBAC groups)
	CACertPEM      string       `json:"caCertPem"`
	CAKeyPEM       string       `json:"caKeyPem"`
	NewContextName string       `json:"newContextName"`
}

// CreateResult carries the generated kubeconfig and a summary of what was
// created on the cluster.
type CreateResult struct {
	Kubeconfig  string   `json:"kubeconfig"`
	ContextName string   `json:"contextName"`
	Created     []string `json:"created"`
	ExpiresAt   string   `json:"expiresAt"` // RFC3339; empty = never expires
}

// BoundRole is one role granted to a listed user.
type BoundRole struct {
	Role    string `json:"role"`
	Kind    string `json:"kind"` // Role | ClusterRole
	Scope   string `json:"scope"` // namespace | cluster
	Binding string `json:"binding"`
}

// UserSummary is one identity visible in a namespace: a ServiceAccount or an
// external (e.g. certificate) user referenced by bindings.
type UserSummary struct {
	Name         string      `json:"name"`
	Namespace    string      `json:"namespace"`
	Kind         string      `json:"kind"` // ServiceAccount | User
	Roles        []BoundRole `json:"roles"`
	CreationTime string      `json:"creationTime"` // RFC3339; empty for external users
}

// RoleNames feeds the "existing role" picker.
type RoleNames struct {
	Roles        []string `json:"roles"`
	ClusterRoles []string `json:"clusterRoles"`
}
