package rbac

import (
	"context"
	"fmt"
	"sort"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ListUsers returns the ServiceAccounts of a namespace plus any external
// (e.g. certificate) users referenced by bindings, each with the roles
// granted to them.
func ListUsers(ctx context.Context, configPath, contextName, namespace string) ([]UserSummary, error) {
	client, err := NewClient(configPath, contextName)
	if err != nil {
		return nil, err
	}
	return listUsers(ctx, client, namespace)
}

func listUsers(ctx context.Context, client *Client, namespace string) ([]UserSummary, error) {
	if namespace == "" {
		namespace = "default"
	}
	saList, err := client.clientset.CoreV1().ServiceAccounts(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取 ServiceAccount 列表失败: %w", err)
	}
	rbList, err := client.clientset.RbacV1().RoleBindings(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取 RoleBinding 列表失败: %w", err)
	}
	crbList, err := client.clientset.RbacV1().ClusterRoleBindings().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取 ClusterRoleBinding 列表失败: %w", err)
	}

	rolesByUser := map[string][]BoundRole{}
	for _, rb := range rbList.Items {
		for _, s := range rb.Subjects {
			if key, ok := namespaceSubjectKey(s, namespace); ok {
				rolesByUser[key] = append(rolesByUser[key], BoundRole{
					Role:    rb.RoleRef.Name,
					Kind:    rb.RoleRef.Kind,
					Scope:   ScopeNamespace,
					Binding: rb.Name,
				})
			}
		}
	}
	for _, crb := range crbList.Items {
		for _, s := range crb.Subjects {
			if key, ok := namespaceSubjectKey(s, namespace); ok {
				rolesByUser[key] = append(rolesByUser[key], BoundRole{
					Role:    crb.RoleRef.Name,
					Kind:    crb.RoleRef.Kind,
					Scope:   ScopeCluster,
					Binding: crb.Name,
				})
			}
		}
	}

	users := make([]UserSummary, 0, len(saList.Items))
	for _, sa := range saList.Items {
		key := "sa:" + sa.Namespace + ":" + sa.Name
		users = append(users, UserSummary{
			Name:         sa.Name,
			Namespace:    sa.Namespace,
			Kind:         KindServiceAccount,
			Roles:        rolesByUser[key],
			CreationTime: sa.CreationTimestamp.Format("2006-01-02 15:04"),
		})
	}
	// External users (kind User subjects, e.g. client certificates) that are
	// not ServiceAccounts get their own entries without creation timestamps.
	for key, roles := range rolesByUser {
		if !strings.HasPrefix(key, "user:") {
			continue
		}
		name := strings.TrimPrefix(key, "user:")
		if isServiceAccountName(users, name) {
			continue
		}
		users = append(users, UserSummary{
			Name:      name,
			Namespace: namespace,
			Kind:      KindUser,
			Roles:     roles,
		})
	}

	sort.Slice(users, func(i, j int) bool {
		if users[i].Kind != users[j].Kind {
			return users[i].Kind == KindServiceAccount
		}
		return users[i].Name < users[j].Name
	})
	return users, nil
}

// namespaceSubjectKey maps a binding subject to a lookup key when it belongs
// to the listed namespace: "sa:<ns>:<name>" for ServiceAccounts and
// "user:<name>" for User subjects. Group subjects are not manageable users
// and are skipped.
func namespaceSubjectKey(s rbacv1.Subject, namespace string) (string, bool) {
	switch s.Kind {
	case rbacv1.ServiceAccountKind:
		saNS := s.Namespace
		if saNS == "" {
			saNS = namespace // empty namespace defaults to the binding's own
		}
		if saNS != namespace {
			return "", false
		}
		return "sa:" + saNS + ":" + s.Name, true
	case rbacv1.UserKind:
		return "user:" + s.Name, true
	default:
		return "", false
	}
}

func isServiceAccountName(users []UserSummary, name string) bool {
	for _, u := range users {
		if u.Kind == KindServiceAccount && u.Name == name {
			return true
		}
	}
	return false
}

// DeleteUser removes the user from the cluster: a ServiceAccount is deleted
// together with its token Secret and every binding that references it; an
// external (certificate) user only loses its bindings — the certificate
// itself cannot be revoked short of rotating the CA.
func DeleteUser(ctx context.Context, configPath, contextName, namespace, username, kind string) error {
	client, err := NewClient(configPath, contextName)
	if err != nil {
		return err
	}
	return deleteUser(ctx, client, namespace, username, kind)
}

func deleteUser(ctx context.Context, client *Client, namespace, username, kind string) error {
	if namespace == "" {
		namespace = "default"
	}

	subjectMatches := func(s rbacv1.Subject) bool {
		switch kind {
		case KindServiceAccount:
			ns := s.Namespace
			if ns == "" {
				ns = namespace
			}
			return s.Kind == rbacv1.ServiceAccountKind && s.Name == username && ns == namespace
		case KindUser:
			return s.Kind == rbacv1.UserKind && s.Name == username
		default:
			return false
		}
	}
	deleteRoleBinding := func(name string) error {
		if err := client.clientset.RbacV1().RoleBindings(namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("删除 RoleBinding %s/%s 失败: %w", namespace, name, err)
		}
		return nil
	}

	if kind == KindServiceAccount {
		if username == "default" {
			return fmt.Errorf("为保持集群正常工作，不允许删除 default ServiceAccount")
		}
		if err := client.clientset.CoreV1().ServiceAccounts(namespace).Delete(ctx, username, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("删除 ServiceAccount %s/%s 失败: %w", namespace, username, err)
		}
		if err := client.clientset.CoreV1().Secrets(namespace).Delete(ctx, sanitizeDNS(username+"-token", 253), metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("删除令牌 Secret 失败: %w", err)
		}
	} else if kind != KindUser {
		return fmt.Errorf("未知用户类型 %q", kind)
	}

	rbList, err := client.clientset.RbacV1().RoleBindings(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("获取 RoleBinding 列表失败: %w", err)
	}
	for _, rb := range rbList.Items {
		for _, s := range rb.Subjects {
			if subjectMatches(s) {
				if err := deleteRoleBinding(rb.Name); err != nil {
					return err
				}
				break
			}
		}
	}
	crbList, err := client.clientset.RbacV1().ClusterRoleBindings().List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("获取 ClusterRoleBinding 列表失败: %w", err)
	}
	for _, crb := range crbList.Items {
		for _, s := range crb.Subjects {
			if subjectMatches(s) {
				if err := client.clientset.RbacV1().ClusterRoleBindings().Delete(ctx, crb.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
					return fmt.Errorf("删除 ClusterRoleBinding %s 失败: %w", crb.Name, err)
				}
				break
			}
		}
	}
	return nil
}
