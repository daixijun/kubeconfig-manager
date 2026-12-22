package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
	"github.com/daixijun/kubeconfig-manager/internal/rbac"
	"github.com/egoist/mygo/ui"
)

// debugApp builds an App with representative fake data for rendering.
// Its services are nil: nothing here may reach the cluster or the disk.
func debugApp() *App {
	a := NewApp(nil)
	a.contexts.Set([]kube.ContextInfo{
		{Name: "ack-verystar-prod", Cluster: "ack-verystar", Server: "https://example.com:6443", User: "prod-admin", Namespace: "default", AuthType: "token", Current: true},
		{Name: "dev-cluster", Cluster: "dev", Server: "https://dev.example.com:6443", User: "dev-user", Namespace: "kube-system", AuthType: "client-cert"},
		{Name: "staging", Cluster: "staging", Server: "https://staging.example.com:6443", User: "ci", Namespace: "", AuthType: "basic"},
		{Name: "kind-local", Cluster: "kind", Server: "https://127.0.0.1:6443", User: "kind-admin", Namespace: "default", AuthType: "exec"},
	})
	a.configPath.Set("/Users/xi/.kube/config")
	return a
}

// renderApp mounts an App's view in a tester, dark or light, and returns
// its last frame.
func renderApp(t *testing.T, a *App, dark bool) *image.RGBA {
	t.Helper()
	tt := ui.NewTesterWith(a.View, 1100, 720, ui.TesterOptions{Dark: dark})
	t.Cleanup(tt.Close)
	tt.SetScale(2)
	tt.Frame()
	return tt.Image()
}

// TestRenderViewDebug renders the root view offscreen and writes a PNG, for
// visual debugging without launching the app. Set KM_RENDER_OUT to enable;
// KM_RENDER_MODE=dark renders the dark palette.
func TestRenderViewDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT")
	if out == "" {
		t.Skip("set KM_RENDER_OUT=<png path> to render the view offscreen")
	}
	savePNG(t, renderApp(t, debugApp(), os.Getenv("KM_RENDER_MODE") == "dark"), out)
}

// TestRenderRawModalDebug renders the raw-kubeconfig modal with the
// highlighted YAML editor. Same env vars as TestRenderViewDebug.
func TestRenderRawModalDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT_RAW")
	if out == "" {
		t.Skip("set KM_RENDER_OUT_RAW=<png path> to render the raw modal offscreen")
	}

	a := debugApp()
	a.rawView.Set(&rawSession{
		loading: ui.NewSignal(false),
		text:    ui.NewSignal(sampleKubeconfig),
		ed:      newYamlViewer(sampleKubeconfig),
	})
	savePNG(t, renderApp(t, a, os.Getenv("KM_RENDER_MODE") == "dark"), out)
}

const sampleKubeconfig = `apiVersion: v1
kind: Config
clusters:
  - cluster:
      server: https://example.com:6443
      certificate-authority-data: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCg==
    name: ack-verystar
contexts:
  - context:
      cluster: ack-verystar
      user: prod-admin
      namespace: default
    name: ack-verystar-prod
current-context: ack-verystar-prod
users:
  - name: prod-admin
    token: ghp_exampletokenvalue
`

func savePNG(t *testing.T, img *image.RGBA, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// TestRenderEditModalDebug renders the edit modal offscreen: its form tab,
// or the direct-entry tab with KM_RENDER_EDIT_TAB=kubeconfig, where
// KM_RENDER_EDIT_STATE=error shows a rejected text instead of an accepted
// one. No services are attached, so the tab's parse is pre-settled: the
// watch sees the text as already parsed (kubeVer caught up).
func TestRenderEditModalDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT_EDIT")
	if out == "" {
		t.Skip("set KM_RENDER_OUT_EDIT=<png path> to render the edit modal offscreen")
	}

	a := debugApp()
	st := newEditState("ack-verystar-prod")
	st.server.Set("https://example.com:6443")
	st.token.Set("ghp_exampletokenvalue")
	st.caData.Set("-----BEGIN CERTIFICATE-----\nMIIBkTCB+wIJAKoXJY0qG2hP\n-----END CERTIFICATE-----\n")
	st.detail = &kube.ContextDetail{
		Name: "ack-verystar-prod", Server: "https://example.com:6443", Namespace: "default",
		AuthType: "token", Token: "ghp_exampletokenvalue",
		CertificateAuthorityData: "-----BEGIN CERTIFICATE-----\nMIIBkTCB+wIJAKoXJY0qG2hP\n-----END CERTIFICATE-----\n",
	}
	st.loading.Set(false)
	if os.Getenv("KM_RENDER_EDIT_TAB") == "kubeconfig" {
		st.tab.Set(editTabKubeconfig)
		if os.Getenv("KM_RENDER_EDIT_STATE") == "error" {
			st.kubeEd.Buffer.Set("apiVersion: v1\nkind: Config\nclusters: []\n")
			st.kubeErr = "内容中没有 context"
		} else {
			st.kubeEd.Buffer.Set(sampleKubeconfig)
			st.kubePreview = &kube.KubeconfigSummary{
				Contexts: 3, Source: "ack-verystar-prod", Picked: "name", Cluster: "ack-verystar",
				AuthInfo: "prod-admin", Server: "https://example.com:6443", Namespace: "default", AuthType: "token",
			}
		}
		st.kubeVer = st.kubeEd.Buffer.Version()
	}
	a.editing.Set(st)
	savePNG(t, renderApp(t, a, os.Getenv("KM_RENDER_MODE") == "dark"), out)
}

// assertClean fails the test for reads, writes and effects the reactive
// graph reports: a signal read once in a view body, a write from a body
// or a binding, or a watch that reads no signal and so never runs again.
func assertClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("writes outside handlers: %v", w)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

// TestViewFollowsSignals drives the main view through its state: the
// search filter, the table's selection and the import dialog, checking
// that the view follows the signals behind them.
func TestViewFollowsSignals(t *testing.T) {
	a := debugApp()
	tt := ui.NewTester(a.View, 1100, 720)
	t.Cleanup(tt.Close)
	tt.Frame()
	for _, want := range []string{"ack-verystar-prod", "dev-cluster", "staging", "kind-local", "当前：ack-verystar-prod"} {
		if !tt.HasText(want) {
			t.Fatalf("the table does not show %q: %q", want, tt.Texts())
		}
	}

	// The theme switch moves between the system, light and dark.
	tt.Click("深色")
	if a.themeMode.Peek() != 2 {
		t.Fatalf("深色 left the theme at %d", a.themeMode.Peek())
	}
	tt.Click("跟随系统")
	if a.themeMode.Peek() != 0 {
		t.Fatalf("跟随系统 left the theme at %d", a.themeMode.Peek())
	}

	// The search narrows the table and counts the matches.
	a.query.Set("staging")
	tt.Frame()
	if !tt.HasText("匹配 1 / 4") || tt.HasText("dev-cluster") {
		t.Fatalf("filtering for staging: %q", tt.Texts())
	}
	a.query.Set("")
	tt.Frame()

	// A click chooses a row, a Cmd-click on the row chosen takes it out
	// (the engine's own way, as in Finder); the export button counts what
	// is chosen.
	tt.Click("dev-cluster")
	if !a.sel.PeekHas("dev-cluster") || !tt.HasText("导出选中（1）") {
		t.Fatalf("clicking a row did not choose it: %q", tt.Texts())
	}
	tt.HoldModifiers(ui.Cmd)
	tt.Click("dev-cluster")
	tt.HoldModifiers(0)
	if a.sel.PeekLen() != 0 || !tt.HasText("导出选中（0）") {
		t.Fatalf("a Cmd-click on the chosen row did not clear the choice: %q", tt.Texts())
	}

	// The columns share the window's width: 操作 ends at the table's end
	// (the 24pt margin less the room kept for a scroll bar).
	if r, ok := tt.Find("操作"); !ok || r.X+r.W < 1040 {
		t.Errorf("the 操作 column ends at %v, not at the table's right edge", r)
	}
	for _, col := range []string{"用户", "Namespace", "凭证类型"} {
		if r, ok := tt.Find(col); !ok || r.W < 60 {
			t.Errorf("the %s column is %v (found %v)", col, r, ok)
		}
	}

	// The import dialog opens over the view and closes on 取消.
	tt.Click("导入配置")
	if a.importing.Peek() == nil || !tt.HasText("导入 kubeconfig") {
		t.Fatalf("the import dialog did not open: %q", tt.Texts())
	}
	tt.Click("取消")
	if a.importing.Peek() != nil || tt.HasText("导入 kubeconfig") {
		t.Fatalf("the import dialog did not close: %q", tt.Texts())
	}
	assertClean(t, tt)
}

// TestRenameDialog checks the rename dialog's validation and its submit.
func TestRenameDialog(t *testing.T) {
	a := debugApp()
	tt := ui.NewTester(a.View, 1100, 720)
	t.Cleanup(tt.Close)
	a.openRename("dev-cluster")
	tt.Frame()
	if !tt.HasText("重命名 context") {
		t.Fatalf("the rename dialog did not open: %q", tt.Texts())
	}
	st := a.renaming.Peek()

	// A name another context has is refused, and disables 确定.
	st.newName.Set("staging")
	tt.Frame()
	if !tt.HasText("该名称已存在") {
		t.Fatalf("a taken name shows no error: %q", tt.Texts())
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if a.renaming.Peek() == nil {
		t.Fatal("确定 closed the dialog on an invalid name")
	}

	// An empty name is refused too.
	st.newName.Set("  ")
	tt.Frame()
	if !tt.HasText("名称不能为空") {
		t.Fatalf("an empty name shows no error: %q", tt.Texts())
	}

	// Enter in the field with a valid name submits: the (nil) services
	// fail, and the dialog stays open with the error toasted.
	st.newName.Set("dev-cluster-2")
	tt.Frame()
	tt.Focus("新名称")
	tt.Key(0, ui.KeyEnter)
	if a.renaming.Peek() == nil {
		t.Fatal("submitting a valid name closed the dialog before the rename")
	}
	assertClean(t, tt)
}

// TestDialogsFitMinimumWindow mounts each dialog in a window of the
// minimum size and checks that its panel fits: the dialogs draw inside
// the window and clip to its edges.
func TestDialogsFitMinimumWindow(t *testing.T) {
	const h = 560
	a := debugApp()
	tt := ui.NewTester(a.View, 880, h)
	t.Cleanup(tt.Close)
	st := newEditState("ack-verystar-prod")
	st.detail = &kube.ContextDetail{Name: "ack-verystar-prod", AuthType: "client-cert",
		ClientCertificate: "/tmp/client.crt", CertificateAuthority: "/tmp/ca.crt"}
	st.loading.Set(false)
	st.tab.Set(editTabKubeconfig)
	a.editing.Set(st)
	tt.Frame()
	save, _ := tt.Find("保存")
	if save.Y+save.H > h-8 || save.X < 8 {
		t.Errorf("the edit dialog's 保存 is at %v in a %d-high window", save, h)
	}
	cancel, _ := tt.Find("取消")
	if cancel.Y+cancel.H > h-8 {
		t.Errorf("the edit dialog's 取消 is at %v", cancel)
	}

	m := newRbacModal("")
	a.editing.Set(nil)
	a.rbac.Set(m)
	tt.Frame()
	if b, ok := tt.Find("创建并生成 kubeconfig"); !ok || b.Y+b.H > h-8 {
		t.Errorf("the RBAC dialog's buttons end at %v (found %v)", b, ok)
	}
	assertClean(t, tt)
}

// TestRenderDialogsDebug renders the import and RBAC dialogs offscreen,
// in a window of the minimum size. KM_RENDER_MODE=dark renders the dark
// palette.
func TestRenderDialogsDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT_DIALOGS")
	if out == "" {
		t.Skip("set KM_RENDER_OUT_DIALOGS=<dir> to render the import and RBAC dialogs")
	}
	dark := os.Getenv("KM_RENDER_MODE") == "dark"
	for name, open := range map[string]func(a *App){
		"import": func(a *App) { a.openImport() },
		"rbac":   func(a *App) { a.rbac.Set(newRbacModal("ack-verystar-prod")) },
		"users": func(a *App) {
			m := newRbacModal("ack-verystar-prod")
			m.tab.Set(1)
			m.usersLoaded, m.loadedKey = true, m.usersKey()
			m.users.Set([]rbac.UserSummary{{Name: "dev-user", Kind: rbac.KindServiceAccount, Roles: []rbac.BoundRole{{Role: "view", Kind: "Role", Scope: "namespace", Binding: "dev-user-view"}}}})
			a.rbac.Set(m)
		},
	} {
		a := debugApp()
		open(a)
		tt := ui.NewTesterWith(a.View, 880, 560, ui.TesterOptions{Dark: dark})
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		tt.Frame()
		savePNG(t, tt.Image(), filepath.Join(out, name+".png"))
		assertClean(t, tt)
	}
}
