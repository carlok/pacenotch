//go:build gui

package gui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
)

// stretchLayout stacks its objects top to bottom, like a vertical box. When the window is
// taller than they need, the spare height goes to the objects marked with stretch (the
// charts), shared equally; the bars and the text keep their size. With none marked, it goes
// to the spacers, as in a vertical box.
type stretchLayout struct{ grow map[fyne.CanvasObject]bool }

func newStretchLayout() *stretchLayout { return &stretchLayout{grow: map[fyne.CanvasObject]bool{}} }

// stretch marks o as one that takes the spare height, and returns it.
func (l *stretchLayout) stretch(o fyne.CanvasObject) fyne.CanvasObject {
	l.grow[o] = true
	return o
}

func (l *stretchLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	n := 0
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		w = max(w, m.Width)
		h += m.Height
		n++
	}
	if n > 1 {
		h += theme.Padding() * float32(n-1)
	}
	return fyne.NewSize(w, h)
}

func (l *stretchLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	extra := max(size.Height-l.MinSize(objs).Height, 0)
	var takers []fyne.CanvasObject
	for _, o := range objs {
		if o.Visible() && l.grow[o] {
			takers = append(takers, o)
		}
	}
	if len(takers) == 0 {
		for _, o := range objs {
			if s, ok := o.(layout.SpacerObject); ok && o.Visible() && s.ExpandVertical() {
				takers = append(takers, o)
			}
		}
	}
	var share float32
	if len(takers) > 0 {
		share = extra / float32(len(takers))
	}
	taker := map[fyne.CanvasObject]bool{}
	for _, o := range takers {
		taker[o] = true
	}
	var y float32
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		h := o.MinSize().Height
		if taker[o] {
			h += share
		}
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h + theme.Padding()
	}
}
