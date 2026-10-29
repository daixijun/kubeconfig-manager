package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// KubeconfigService exposes the kubeconfig management operations to the
// frontend. Every method operates on the file resolved by kube.NewManager()
// ($KUBECONFIG first entry, else ~/.kube/config).
type KubeconfigService struct {
	// window is set in main.go so file dialogs can attach as sheets.
	window application.Window
}

// emitConfigChanged notifies the system tray and the frontend after a
// successful mutation of the managed kubeconfig. The event is registered with
// a string payload, so the empty string is sent when there is no context name.
func emitConfigChanged() {
	if app := application.Get(); app != nil {
		app.Event.Emit(eventConfigChanged, "")
	}
}

func (s *KubeconfigService) GetConfigPath() string {
	return kube.NewManager().Path
}

func (s *KubeconfigService) ListContexts() ([]kube.ContextInfo, error) {
	return kube.NewManager().ListContexts()
}

func (s *KubeconfigService) GetContextDetail(name string) (*kube.ContextDetail, error) {
	return kube.NewManager().GetContextDetail(name)
}

func (s *KubeconfigService) SwitchContext(name string) error {
	if err := kube.NewManager().SwitchContext(name); err != nil {
		return err
	}
	emitConfigChanged()
	return nil
}

// Import merges kubeconfig YAML content into the managed file.
// policy is "rename" (default) or "overwrite".
func (s *KubeconfigService) Import(content string, policy kube.ConflictPolicy) (*kube.ImportResult, error) {
	if policy != kube.ConflictOverwrite {
		policy = kube.ConflictRename
	}
	result, err := kube.NewManager().Import(content, policy)
	if err != nil {
		return nil, err
	}
	emitConfigChanged()
	return result, nil
}

func (s *KubeconfigService) DeleteContext(name string, purge bool) error {
	if err := kube.NewManager().DeleteContext(name, purge); err != nil {
		return err
	}
	emitConfigChanged()
	return nil
}

func (s *KubeconfigService) RenameContext(oldName, newName string) error {
	if err := kube.NewManager().RenameContext(oldName, newName); err != nil {
		return err
	}
	emitConfigChanged()
	return nil
}

func (s *KubeconfigService) UpdateContext(name string, fields kube.UpdateFields) error {
	if err := kube.NewManager().UpdateContext(name, fields); err != nil {
		return err
	}
	emitConfigChanged()
	return nil
}

// ExportContexts shows a native save-file dialog (directory and file name are
// chosen by the user) and writes the selected contexts to the chosen path.
// It returns the path written, or "" when the user cancels the dialog.
func (s *KubeconfigService) ExportContexts(names []string) (string, error) {
	if len(names) == 0 {
		return "", fmt.Errorf("未选择要导出的 context")
	}
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("应用尚未初始化")
	}
	dialog := app.Dialog.SaveFile().
		SetMessage("选择导出位置").
		SetFilename(kube.SuggestedExportName(names)).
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
	// The macOS save panel has no extension filter, so re-append the
	// conventional one when the user removed it.
	if filepath.Ext(destPath) == "" {
		destPath += ".yaml"
	}
	return kube.NewManager().ExportContexts(names, destPath)
}

// ContextKubeconfig returns the standalone kubeconfig YAML for one context,
// for the table's one-click copy. Writing it to the clipboard happens in the
// frontend; this only builds the text.
func (s *KubeconfigService) ContextKubeconfig(name string) (string, error) {
	return kube.NewManager().ContextKubeconfig(name)
}

func (s *KubeconfigService) ReadRaw() (string, error) {
	return kube.NewManager().ReadRaw()
}

// SetThemeBackground syncs the native window background colour with the
// frontend theme so dark mode shows no light edges during paint.
func (s *KubeconfigService) SetThemeBackground(dark bool) {
	if s.window == nil {
		return
	}
	if dark {
		s.window.SetBackgroundColour(application.NewRGB(20, 20, 20))
	} else {
		s.window.SetBackgroundColour(application.NewRGB(255, 255, 255))
	}
}

// RevealPath opens the file's containing folder in the system file manager.
func (s *KubeconfigService) RevealPath(path string) error {
	if path == "" {
		return nil
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	case "windows":
		cmd = exec.Command("explorer.exe", "/select,", path)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	return cmd.Start()
}
