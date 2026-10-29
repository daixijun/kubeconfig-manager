package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/rbac"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// rbacTimeout bounds every cluster round-trip triggered from the UI, including
// the wait for the token controller to fill a fresh token Secret.
const rbacTimeout = 60 * time.Second

func rbacContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), rbacTimeout)
}

// RbacTestConnection verifies that the selected context can reach its cluster
// and returns the server version.
func (s *KubeconfigService) RbacTestConnection(contextName string) (string, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	client, err := rbac.NewClient(kube.NewManager().Path, contextName)
	if err != nil {
		return "", err
	}
	return client.Ping(ctx)
}

// RbacListNamespaces returns the namespaces of the selected cluster for the
// picker. Callers fall back to free text when this fails.
func (s *KubeconfigService) RbacListNamespaces(contextName string) ([]string, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	client, err := rbac.NewClient(kube.NewManager().Path, contextName)
	if err != nil {
		return nil, err
	}
	return client.ListNamespaces(ctx)
}

// RbacListRoles returns namespaced and cluster-wide roles for the picker.
func (s *KubeconfigService) RbacListRoles(contextName, namespace string) (*rbac.RoleNames, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	client, err := rbac.NewClient(kube.NewManager().Path, contextName)
	if err != nil {
		return nil, err
	}
	return client.ListRoleNames(ctx, namespace)
}

// RbacListUsers lists the ServiceAccounts of a namespace plus external
// (certificate) users referenced by bindings, with their granted roles.
func (s *KubeconfigService) RbacListUsers(contextName, namespace string) ([]rbac.UserSummary, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	return rbac.ListUsers(ctx, kube.NewManager().Path, contextName, namespace)
}

// RbacDeleteUser removes the user and its bindings from the cluster. This
// only touches the cluster, so no kubeconfig:changed event is needed.
func (s *KubeconfigService) RbacDeleteUser(contextName, namespace, username, kind string) error {
	ctx, cancel := rbacContext()
	defer cancel()
	return rbac.DeleteUser(ctx, kube.NewManager().Path, contextName, namespace, username, kind)
}

// RbacCreateUser provisions the user (ServiceAccount or client certificate),
// grants the chosen role and generates a standalone kubeconfig for it.
func (s *KubeconfigService) RbacCreateUser(params rbac.CreateParams) (*rbac.CreateResult, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	return rbac.CreateUser(ctx, kube.NewManager().Path, params)
}

// SaveKubeconfigFile shows a native save-file dialog and writes the given
// kubeconfig text to the chosen path. It returns the path written, or ""
// when the user cancels the dialog.
func (s *KubeconfigService) SaveKubeconfigFile(content, suggestedName string) (string, error) {
	if content == "" {
		return "", fmt.Errorf("没有可保存的内容")
	}
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("应用尚未初始化")
	}
	dialog := app.Dialog.SaveFile().
		SetMessage("保存 kubeconfig").
		SetFilename(filepath.Base(suggestedName)).
		CanCreateDirectories(true)
	if s.window != nil {
		dialog = dialog.AttachToWindow(s.window)
	}
	destPath, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("打开保存对话框失败: %w", err)
	}
	if destPath == "" {
		return "", nil // user cancelled
	}
	if filepath.Ext(destPath) == "" {
		destPath += ".yaml"
	}
	if dir := filepath.Dir(destPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("创建目录失败: %w", err)
		}
	}
	if err := os.WriteFile(destPath, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("写入 %s 失败: %w", destPath, err)
	}
	return destPath, nil
}
