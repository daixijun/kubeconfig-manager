package ui

import (
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/daixijun/kubeconfig-manager/internal/kube"
)

// debugApp builds an App with representative fake data for rendering.
func debugApp() *App {
	a := NewApp(nil)
	a.contexts = []kube.ContextInfo{
		{Name: "ack-verystar-prod", Cluster: "ack-verystar", Server: "https://example.com:6443", User: "prod-admin", Namespace: "default", AuthType: "token", Current: true},
		{Name: "dev-cluster", Cluster: "dev", Server: "https://dev.example.com:6443", User: "dev-user", Namespace: "kube-system", AuthType: "client-cert"},
		{Name: "staging", Cluster: "staging", Server: "https://staging.example.com:6443", User: "ci", Namespace: "", AuthType: "basic"},
		{Name: "kind-local", Cluster: "kind", Server: "https://127.0.0.1:6443", User: "kind-admin", Namespace: "default", AuthType: "exec"},
	}
	a.configPath = "/Users/xi/.kube/config"
	return a
}

// TestRenderViewDebug renders the root view offscreen and writes a PNG, for
// visual debugging without launching the app. Set KM_RENDER_OUT to enable;
// KM_RENDER_MODE=dark renders the dark palette.
func TestRenderViewDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT")
	if out == "" {
		t.Skip("set KM_RENDER_OUT=<png path> to render the view offscreen")
	}

	a := debugApp()
	view := a.View
	if os.Getenv("KM_RENDER_MODE") == "dark" {
		view = func(c *ui.Context) {
			c.SetTheme(ui.DarkTheme())
			a.View(c)
		}
	}

	img := ui.Render(view, 1100, 720, 2)
	savePNG(t, img, out)
}

// TestRenderRawModalDebug renders the raw-kubeconfig modal with the
// highlighted YAML editor. Same env vars as TestRenderViewDebug.
func TestRenderRawModalDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT_RAW")
	if out == "" {
		t.Skip("set KM_RENDER_OUT_RAW=<png path> to render the raw modal offscreen")
	}

	a := debugApp()
	a.showRaw = true
	a.raw = rawState{text: sampleKubeconfig, ed: newYamlViewer(sampleKubeconfig)}
	img := ui.Render(a.View, 1100, 720, 2)
	savePNG(t, img, out)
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
