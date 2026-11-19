package ui

import (
	"github.com/egoist/mygo/ui"
)

// customize layers the app palette over the engine theme: a soft gray
// canvas with white panels in light mode, layered dark grays in dark
// mode, hairline borders throughout. Accent-family colors stay engine
// managed, so the app keeps following the system accent color. Called at
// the root of every frame, so theme switches take effect immediately.
func (a *App) customize(c *ui.Context) *ui.Theme {
	t := *c.Theme()
	if t.Dark {
		t.Background = ui.Hex("#1a1b1e")
		t.Surface = ui.Hex("#232529")
		t.SurfaceHover = ui.Hex("#2b2d32")
		t.SurfacePressed = ui.Hex("#33363b")
		t.Border = ui.Hex("#33353a")
	} else {
		t.Background = ui.Hex("#f5f6f8")
		t.Surface = ui.Hex("#ffffff")
		t.SurfaceHover = ui.Hex("#f0f1f4")
		t.SurfacePressed = ui.Hex("#e8eaef")
		t.Border = ui.Hex("#e3e5ea")
	}
	c.SetTheme(&t)
	return &t
}

// authColor maps a credential type to its badge color, mirroring the antd
// build's authColors (token blue / basic purple / client-cert cyan / exec
// orange); dark mode gets brightened variants for contrast.
func authColor(t *ui.Theme, authType string) ui.Color {
	switch authType {
	case "token":
		return t.Accent
	case "basic":
		if t.Dark {
			return ui.Hex("#a78bfa")
		}
		return ui.Hex("#8b5cf6")
	case "client-cert":
		if t.Dark {
			return ui.Hex("#22d3ee")
		}
		return ui.Hex("#0891b2")
	case "exec":
		if t.Dark {
			return ui.Hex("#fbbf24")
		}
		return ui.Hex("#ea580c")
	default: // "none" and unknown
		return t.TextMuted
	}
}

// authBadge draws the credential-type pill tinted with its color.
func authBadge(c *ui.Context, t *ui.Theme, authType string) {
	col := authColor(t, authType)
	ui.Badge(c, authLabel(authType)).Background(col.Alpha(0.14)).TextColor(col)
}
