package gui

import (
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// maskText is what a hidden secret looks like — fixed length so it doesn't
// even leak how many characters the value has.
const maskText = "••••••••••••••••"

// maskValue returns the display form for a secret value: empty stays empty
// (the placeholder shows), anything else becomes the bullet mask.
func maskValue(v string) string {
	if v == "" {
		return ""
	}
	return maskText
}

// secretField is an entry that shows its value masked by default with an eye
// button to reveal it. The real value lives in `real`, never in the widget
// while hidden — Save must call Value(), not read entry.Text.
type secretField struct {
	entry *widget.Entry
	btn   *widget.Button
	real  string
	shown bool
}

func newSecretField(placeholder string) *secretField {
	s := &secretField{}
	s.entry = widget.NewEntry()
	s.entry.SetPlaceHolder(placeholder)
	s.entry.OnChanged = func(v string) {
		if s.shown {
			s.real = v
			return
		}
		// Hidden: reject any direct edit (typing, pasting) by snapping back.
		if want := maskValue(s.real); v != want {
			s.entry.SetText(want)
		}
	}
	s.btn = widget.NewButtonWithIcon("", theme.VisibilityOffIcon(), s.toggle)
	s.btn.Importance = widget.LowImportance
	s.sync()
	return s
}

func (s *secretField) toggle() {
	s.shown = !s.shown
	s.sync()
}

func (s *secretField) sync() {
	if s.shown {
		s.entry.SetText(s.real)
		s.btn.Icon = theme.VisibilityIcon()
		s.btn.SetText("Hide")
	} else {
		s.entry.SetText(maskValue(s.real))
		s.btn.Icon = theme.VisibilityOffIcon()
		s.btn.SetText("Reveal")
	}
	s.btn.Refresh()
}

// Set replaces the real value (display follows the masked/shown state).
func (s *secretField) Set(v string) {
	s.real = v
	s.sync()
}

// Value returns the real value regardless of display state.
func (s *secretField) Value() string {
	return s.real
}
