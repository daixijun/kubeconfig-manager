package ui

import (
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
	iconSwitch = mustIcon(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`) // rotate-cw
	iconEdit   = mustIcon(`<path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/><path d="m15 5 4 4"/>`)
	iconCopy   = mustIcon(`<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`)
	iconExport = mustIcon(`<path d="M4.226 20.925A2 2 0 0 0 6 22h12a2 2 0 0 0 2-2V8a2.4 2.4 0 0 0-.706-1.706l-3.588-3.588A2.4 2.4 0 0 0 14 2H6a2 2 0 0 0-2 2v3.127"/><path d="M14 2v5a1 1 0 0 0 1 1h5"/><path d="m5 11-3 3"/><path d="m5 17-3-3h10"/>`) // file-output
	iconTrash  = mustIcon(`<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/><line x1="10" x2="10" y1="11" y2="17"/><line x1="14" x2="14" y1="11" y2="17"/>`)
	iconMore   = mustIcon(`<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>`)
)

// iconButton draws a flat icon-only button and reports clicks. Disabled
// buttons dim and never fire; danger buttons tint red on hover, the rest
// accent.
func (a *App) iconButton(c *ui.Context, icon *ui.SVG, label string, disabled, danger bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).
		Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).Center().
		Disabled(disabled).DimDisabled(true)
	col := t.TextMuted
	switch {
	case disabled:
	case b.Hovered():
		if danger {
			col = t.Danger
			b.Background(t.Danger.Alpha(0.1))
		} else {
			col = t.Accent
			b.Background(t.SurfaceHover)
		}
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(col)
	})
	return !disabled && b.Clicked()
}

// iconMenuButton draws the ⋯ overflow button that opens a menu on click.
func (a *App) iconMenuButton(c *ui.Context, icon *ui.SVG, label string, menu func(*ui.Menu)) {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).
		Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).Center()
	col := t.TextMuted
	if b.Hovered() {
		col = t.Text
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(col)
	})
	b.Menu(menu)
}
