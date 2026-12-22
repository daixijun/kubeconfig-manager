package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appTheme layers the app palette over one of the engine's appearances: a
// soft gray canvas with white panels in light mode, layered dark grays in
// dark mode, hairline borders throughout. Accent-family colors stay engine
// managed (View sets the desktop's accent on the result), so the app
// keeps following the system accent color.
func appTheme(dark bool) *ui.Theme {
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	t := *base
	if t.Dark {
		t.Background = s.Hex("#1a1b1e")
		t.Surface = s.Hex("#232529")
		t.SurfaceHover = s.Hex("#2b2d32")
		t.SurfacePressed = s.Hex("#33363b")
		t.Border = s.Hex("#33353a")
	} else {
		t.Background = s.Hex("#f5f6f8")
		t.Surface = s.Hex("#ffffff")
		t.SurfaceHover = s.Hex("#f0f1f4")
		t.SurfacePressed = s.Hex("#e8eaef")
		t.Border = s.Hex("#e3e5ea")
	}
	return &t
}

// authColor maps a credential type to its badge color, mirroring the antd
// build's authColors (token blue / basic purple / client-cert cyan / exec
// orange); dark mode gets brightened variants for contrast. The result is
// a constant that follows the theme as it is painted.
func authColor(authType string) s.Color {
	switch authType {
	case "token":
		return s.Palette.Accent
	case "basic":
		return s.LightDark(s.Hex("#8b5cf6"), s.Hex("#a78bfa"))
	case "client-cert":
		return s.LightDark(s.Hex("#0891b2"), s.Hex("#22d3ee"))
	case "exec":
		return s.LightDark(s.Hex("#ea580c"), s.Hex("#fbbf24"))
	default: // "none" and unknown
		return s.Palette.TextMuted
	}
}

// authBadge draws the credential-type pill tinted with its color.
func authBadge(authType string) {
	col := authColor(authType)
	ui.Badge(authLabel(authType)).Style(s.Background(col.Alpha(0.14)), s.TextColor(col))
}
