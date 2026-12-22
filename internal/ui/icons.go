package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Icons from Lucide (https://lucide.dev, ISC license), inlined as SVG
// markup: 24×24 strokes in currentColor, so they follow the text color
// and with it the theme.

const iconWrap = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">`

func mustIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(iconWrap + body + "</svg>"))
}

var (
	iconSwitch  = mustIcon(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`) // rotate-cw
	iconEdit    = mustIcon(`<path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/><path d="m15 5 4 4"/>`)
	iconCopy    = mustIcon(`<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`)
	iconExport  = mustIcon(`<path d="M4.226 20.925A2 2 0 0 0 6 22h12a2 2 0 0 0 2-2V8a2.4 2.4 0 0 0-.706-1.706l-3.588-3.588A2.4 2.4 0 0 0 14 2H6a2 2 0 0 0-2 2v3.127"/><path d="M14 2v5a1 1 0 0 0 1 1h5"/><path d="m5 11-3 3"/><path d="m5 17-3-3h10"/>`) // file-output
	iconTrash   = mustIcon(`<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/><line x1="10" x2="10" y1="11" y2="17"/><line x1="14" x2="14" y1="11" y2="17"/>`)
	iconImport  = mustIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M12 12v6"/><path d="m15 15-3-3-3 3"/>`)                                                                                           // file-up
	iconRaw     = mustIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 9H8"/><path d="M16 13H8"/><path d="M16 17H8"/>`)                                                                              // file-text
	iconRbac    = mustIcon(`<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><polyline points="16 11 18 13 22 9"/>`)                                                                                                                           // user-check
	iconRefresh = mustIcon(`<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>`)                                                                          // refresh-cw
	iconSystem  = mustIcon(`<rect width="20" height="14" x="2" y="3" rx="2"/><line x1="8" x2="16" y1="21" y2="21"/><line x1="12" x2="12" y1="17" y2="21"/>`)                                                                                                                    // monitor
	iconSun     = mustIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`) // sun
	iconMoon    = mustIcon(`<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>`)                                                                                                                                                                                                    // moon
	iconMore    = mustIcon(`<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>`)
)

// iconButtonStyle is the flat look of the table's icon buttons: the
// stroke's currentColor follows the button's text color, muted at rest
// and accented under the pointer; danger buttons tint red on hover.
// Disabled buttons dim and never fire.
func iconButtonStyle(danger bool) s.Attr {
	col := s.Of(s.TextColor(s.Palette.TextMuted))
	if danger {
		return s.Of(col, s.Hover(s.TextColor(s.Palette.Danger), s.Background(s.Palette.Danger.Alpha(0.1))))
	}
	return s.Of(col, s.Hover(s.TextColor(s.Palette.Accent), s.Background(s.Palette.SurfaceHover)))
}

// iconButton draws a flat icon-only button that runs onClick. It is a
// function rather than a method as Go methods take no type parameters.
func iconButton[V ui.BoolValue](a *App, t *ui.Theme, icon *ui.SVG, label string, disabled V, danger bool, onClick func()) {
	ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Padding(t.Space(1), t.Space(1.5)), s.Radius(t.Radius), s.Align(s.Center), s.Justify(s.Center), iconButtonStyle(danger)).
		Disabled(disabled).DimDisabled(true).
		OnClick(onClick).
		Children(func() {
			ui.Icon(icon).Style(s.FontSize(15))
		})
}

// iconMenuButton draws the ⋯ overflow button that opens a menu on click.
func (a *App) iconMenuButton(t *ui.Theme, icon *ui.SVG, label string, menu func(*ui.Menu)) {
	ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Padding(t.Space(1), t.Space(1.5)), s.Radius(t.Radius), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(s.Palette.TextMuted),
			s.Hover(s.TextColor(s.Palette.Text), s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Icon(icon).Style(s.FontSize(15))
		}).Menu(menu)
}
