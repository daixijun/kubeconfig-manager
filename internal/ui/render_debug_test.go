package ui

import (
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/daixijun/kubeconfig-manager/internal/kube"
)

// TestRenderViewDebug renders the root view offscreen and writes a PNG, for
// visual debugging without launching the app. Set KM_RENDER_OUT to enable.
func TestRenderViewDebug(t *testing.T) {
	out := os.Getenv("KM_RENDER_OUT")
	if out == "" {
		t.Skip("set KM_RENDER_OUT=<png path> to render the view offscreen")
	}

	a := NewApp(nil)
	a.contexts = []kube.ContextInfo{
		{Name: "ack-verystar-prod", Cluster: "ack-verystar", Server: "https://example.com:6443", User: "prod-admin", Namespace: "default", AuthType: "token", Current: true},
		{Name: "dev-cluster", Cluster: "dev", Server: "https://dev.example.com:6443", User: "dev-user", Namespace: "kube-system", AuthType: "client-cert"},
		{Name: "staging", Cluster: "staging", Server: "https://staging.example.com:6443", User: "ci", Namespace: "", AuthType: "basic"},
	}
	a.configPath = "/Users/xi/.kube/config"

	img := ui.Render(a.View, 1100, 720, 2)
	savePNG(t, img, out)
}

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
