package rbac

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// Client talks to the cluster selected by one context of a kubeconfig file.
type Client struct {
	clientset kubernetes.Interface

	// How long to wait for the token controller to fill in a
	// service-account-token Secret (the fake clientset in tests shrinks it).
	pollCount    int
	pollInterval time.Duration
}

// NewClient builds a clientset pinned to the given context of the kubeconfig
// at configPath. Credentials (CA data, client certs, tokens, exec plugins,
// insecure-skip-tls-verify) are resolved exactly like kubectl does for that
// context.
func NewClient(configPath, contextName string) (*Client, error) {
	loadingRules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: configPath}
	overrides := &clientcmd.ConfigOverrides{CurrentContext: contextName}
	restConfig, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("构建集群 %q 的客户端失败: %w", contextName, err)
	}
	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("创建 kubernetes 客户端失败: %w", err)
	}
	return &Client{clientset: clientset, pollCount: 20, pollInterval: 500 * time.Millisecond}, nil
}

// Ping verifies connectivity and credentials, returning the server version.
func (c *Client) Ping(ctx context.Context) (string, error) {
	info, err := c.clientset.Discovery().ServerVersion()
	if err != nil {
		return "", fmt.Errorf("连接集群失败: %w", err)
	}
	return info.GitVersion, nil
}

// ListNamespaces returns all namespace names for the picker.
func (c *Client) ListNamespaces(ctx context.Context) ([]string, error) {
	list, err := c.clientset.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取命名空间列表失败: %w", err)
	}
	names := make([]string, 0, len(list.Items))
	for _, ns := range list.Items {
		names = append(names, ns.Name)
	}
	sort.Strings(names)
	return names, nil
}

// ListRoleNames returns the roles available for binding, hiding the noisy
// system:* aggregates that no one binds manually.
func (c *Client) ListRoleNames(ctx context.Context, namespace string) (*RoleNames, error) {
	roles, err := c.clientset.RbacV1().Roles(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取角色列表失败: %w", err)
	}
	clusterRoles, err := c.clientset.RbacV1().ClusterRoles().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取集群角色列表失败: %w", err)
	}
	out := &RoleNames{}
	for _, r := range roles.Items {
		if !strings.HasPrefix(r.Name, "system:") {
			out.Roles = append(out.Roles, r.Name)
		}
	}
	for _, r := range clusterRoles.Items {
		if !strings.HasPrefix(r.Name, "system:") {
			out.ClusterRoles = append(out.ClusterRoles, r.Name)
		}
	}
	sort.Strings(out.Roles)
	sort.Strings(out.ClusterRoles)
	return out, nil
}
