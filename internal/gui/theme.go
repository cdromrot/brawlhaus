package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// palette — Brawlback client look: near-black surfaces, mint accent,
// muted grey-green secondary text, thin dark borders.
var (
	colSurface       = color.NRGBA{R: 0x10, G: 0x14, B: 0x13, A: 0xff}
	colSurfaceBorder = color.NRGBA{R: 0x1e, G: 0x26, B: 0x23, A: 0xff}
	colGood          = color.NRGBA{R: 0x3d, G: 0xdc, B: 0x97, A: 0xff}
	colWarn          = color.NRGBA{R: 0xe6, G: 0xb4, B: 0x50, A: 0xff}
	colBad           = color.NRGBA{R: 0xe0, G: 0x52, B: 0x52, A: 0xff}
	colIdle          = color.NRGBA{R: 0x24, G: 0x2e, B: 0x2a, A: 0xff}
	colAccent        = color.NRGBA{R: 0x3d, G: 0xdc, B: 0x97, A: 0xff}
)

// bblTheme is a Fyne theme override matching the Brawlback client: black
// background, mint primary, dark green-grey cards and controls.
type bblTheme struct{}

func (bblTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return color.NRGBA{R: 0x0a, G: 0x0c, B: 0x0b, A: 0xff}
	case theme.ColorNameForeground:
		return color.NRGBA{R: 0xe6, G: 0xef, B: 0xe9, A: 0xff}
	case theme.ColorNameInputBackground:
		return color.NRGBA{R: 0x0e, G: 0x12, B: 0x10, A: 0xff}
	case theme.ColorNameInputBorder:
		return color.NRGBA{R: 0x23, G: 0x2c, B: 0x28, A: 0xff}
	case theme.ColorNamePrimary:
		return colAccent
	case theme.ColorNameButton:
		return color.NRGBA{R: 0x1a, G: 0x20, B: 0x1e, A: 0xff}
	case theme.ColorNameSeparator:
		return color.NRGBA{R: 0x1e, G: 0x26, B: 0x23, A: 0xff}
	case theme.ColorNamePlaceHolder:
		return color.NRGBA{R: 0x72, G: 0x80, B: 0x79, A: 0xff}
	case theme.ColorNameHover:
		return color.NRGBA{R: 0x20, G: 0x28, B: 0x25, A: 0xff}
	case theme.ColorNamePressed:
		return color.NRGBA{R: 0x28, G: 0x32, B: 0x2e, A: 0xff}
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return color.NRGBA{R: 0x0e, G: 0x12, B: 0x10, A: 0xff}
	case theme.ColorNameScrollBar:
		return color.NRGBA{R: 0x2a, G: 0x34, B: 0x30, A: 0xcc}
	}
	return theme.DefaultTheme().Color(n, theme.VariantDark)
}

func (bblTheme) Font(s fyne.TextStyle) fyne.Resource {
	return theme.DefaultTheme().Font(s)
}

func (bblTheme) Icon(n fyne.ThemeIconName) fyne.Resource {
	return theme.DefaultTheme().Icon(n)
}

func (bblTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNamePadding:
		return 5
	case theme.SizeNameInnerPadding:
		return 12
	case theme.SizeNameInputRadius:
		return 6
	case theme.SizeNameSelectionRadius:
		return 6
	case theme.SizeNameText:
		return 13.5
	case theme.SizeNameCaptionText:
		return 11.5
	case theme.SizeNameSubHeadingText:
		return 14.5
	case theme.SizeNameHeadingText:
		return 21
	}
	return theme.DefaultTheme().Size(n)
}
