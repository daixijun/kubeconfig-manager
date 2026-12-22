// Package services is the thin application service layer between the UI and
// the core logic packages internal/kube and internal/rbac. It owns the native
// dialogs (file save/open, message boxes) and the "reveal in Finder" shell
// integration; all kubeconfig logic stays in internal/kube.
package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/rbac"
	"github.com/egoist/mygo"
)

// RBACTimeout bounds every cluster round-trip triggered from the UI, including
// the wait for the token controller to fill a fresh token Secret.
const RBACTimeout = 60 * time.Second

func rbacContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), RBACTimeout)
}

// Services exposes the application operations to the UI. It is safe for
// concurrent use: every kubeconfig operation goes through kube.NewManager()
// and the dialogs marshal to the main thread internally.
type Services struct {
	// win is set once the main window exists, so file dialogs can attach to
	// it as sheets. Nil before that; the dialogs then simply have no parent.
	win *mygo.Window
}

// AttachWindow wires the main window for sheet-style dialogs.
func (s *Services) AttachWindow(win *mygo.Window) { s.win = win }

func (s *Services) GetConfigPath() string {
	return kube.NewManager().Path
}

func (s *Services) ListContexts() ([]kube.ContextInfo, error) {
	return kube.NewManager().ListContexts()
}

func (s *Services) GetContextDetail(name string) (*kube.ContextDetail, error) {
	return kube.NewManager().GetContextDetail(name)
}

func (s *Services) SwitchContext(name string) error {
	return kube.NewManager().SwitchContext(name)
}

// Import merges kubeconfig YAML content into the managed file.
// policy is "rename" (default) or "overwrite".
func (s *Services) Import(content string, policy kube.ConflictPolicy) (*kube.ImportResult, error) {
	if policy != kube.ConflictOverwrite {
		policy = kube.ConflictRename
	}
	return kube.NewManager().Import(content, policy)
}

func (s *Services) DeleteContext(name string, purge bool) error {
	return kube.NewManager().DeleteContext(name, purge)
}

func (s *Services) RenameContext(oldName, newName string) error {
	return kube.NewManager().RenameContext(oldName, newName)
}

func (s *Services) UpdateContext(name string, fields kube.UpdateFields) error {
	return kube.NewManager().UpdateContext(name, fields)
}

// SummarizeKubeconfig reports which context a pasted kubeconfig would feed
// into the context name, for the edit modal's live preview. It fails the
// way ReplaceContext would.
func (s *Services) SummarizeKubeconfig(content, name string) (*kube.KubeconfigSummary, error) {
	return kube.SummarizeKubeconfig(content, name)
}

// ReplaceContext rewrites the named context from a pasted kubeconfig.
func (s *Services) ReplaceContext(name, content string) (*kube.ReplaceResult, error) {
	return kube.NewManager().ReplaceContext(name, content)
}

// ExportContexts shows a native save-file dialog (directory and file name are
// chosen by the user) and writes the selected contexts to the chosen path.
// It returns the path written, or "" when the user cancels the dialog.
func (s *Services) ExportContexts(names []string) (string, error) {
	if len(names) == 0 {
		return "", fmt.Errorf("未选择要导出的 context")
	}
	destPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:            s.win,
		Title:             "选择导出位置",
		DefaultPath:       kube.SuggestedExportName(names),
		CreateDirectories: true,
	})
	if err != nil {
		return "", fmt.Errorf("打开保存对话框失败: %w", err)
	}
	if destPath == "" {
		return "", nil // user cancelled
	}
	// The macOS save panel has no extension filter, so re-append the
	// conventional one when the user removed it.
	if filepath.Ext(destPath) == "" {
		destPath += ".yaml"
	}
	return kube.NewManager().ExportContexts(names, destPath)
}

// ContextKubeconfig returns the standalone kubeconfig YAML for one context,
// for the table's one-click copy.
func (s *Services) ContextKubeconfig(name string) (string, error) {
	return kube.NewManager().ContextKubeconfig(name)
}

func (s *Services) ReadRaw() (string, error) {
	return kube.NewManager().ReadRaw()
}

// RevealPath shows the file in the system file manager.
func (s *Services) RevealPath(path string) error {
	if path == "" {
		return nil
	}
	mygo.Shell.ShowItemInFolder(path)
	return nil
}

// SaveKubeconfigFile shows a native save-file dialog and writes the given
// kubeconfig text to the chosen path. It returns the path written, or ""
// when the user cancels the dialog.
func (s *Services) SaveKubeconfigFile(content, suggestedName string) (string, error) {
	if content == "" {
		return "", fmt.Errorf("没有可保存的内容")
	}
	destPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:            s.win,
		Title:             "保存 kubeconfig",
		DefaultPath:       filepath.Base(suggestedName),
		CreateDirectories: true,
	})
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

// RbacTestConnection verifies that the selected context can reach its cluster
// and returns the server version.
func (s *Services) RbacTestConnection(contextName string) (string, error) {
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
func (s *Services) RbacListNamespaces(contextName string) ([]string, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	client, err := rbac.NewClient(kube.NewManager().Path, contextName)
	if err != nil {
		return nil, err
	}
	return client.ListNamespaces(ctx)
}

// RbacListRoles returns namespaced and cluster-wide roles for the picker.
func (s *Services) RbacListRoles(contextName, namespace string) (*rbac.RoleNames, error) {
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
func (s *Services) RbacListUsers(contextName, namespace string) ([]rbac.UserSummary, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	return rbac.ListUsers(ctx, kube.NewManager().Path, contextName, namespace)
}

// RbacDeleteUser removes the user and its bindings from the cluster. This
// only touches the cluster, so no kubeconfig refresh is needed.
func (s *Services) RbacDeleteUser(contextName, namespace, username, kind string) error {
	ctx, cancel := rbacContext()
	defer cancel()
	return rbac.DeleteUser(ctx, kube.NewManager().Path, contextName, namespace, username, kind)
}

// RbacCreateUser provisions the user (ServiceAccount or client certificate),
// grants the chosen role and generates a standalone kubeconfig for it.
func (s *Services) RbacCreateUser(params rbac.CreateParams) (*rbac.CreateResult, error) {
	ctx, cancel := rbacContext()
	defer cancel()
	return rbac.CreateUser(ctx, kube.NewManager().Path, params)
}
