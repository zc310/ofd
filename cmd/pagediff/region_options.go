//go:build (linux && !android) || darwin || windows

package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

type regionDisplayOptions struct {
	minPixels  int
	minDensity float64
}

func (o regionDisplayOptions) defaults() regionDisplayOptions {
	if o.minPixels == 0 {
		return regionDisplayOptions{minPixels: 1, minDensity: .05}
	}
	return o
}

func visualInputs(paths [2]string) bool {
	return documentInputs(paths) || mixedImageInputs(paths) ||
		(imageFileName(paths[0]) && imageFileName(paths[1]))
}

func (d *Desktop) regionOptions() regionDisplayOptions {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.regionDisplay.defaults()
}

func (d *Desktop) setRegionOptions(options regionDisplayOptions) error {
	selected, err := compare.NormalizeDocumentPairOptions(compare.DocumentPairOptions{
		MinRegionPixels: options.minPixels, MinRegionDensity: options.minDensity,
	})
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.regionDisplay = regionDisplayOptions{minPixels: selected.MinRegionPixels, minDensity: selected.MinRegionDensity}
	return nil
}

func (w *window) drawRegionOptions() {
	options := w.session.regionOptions()
	ui.Divider()
	ui.Text(tr("regionDisplay")).Style(s.FontWeight(s.Bold))
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(tr("minRegionPixels")).Style(s.Width(160))
		pixels := ui.NewSignal(float64(options.minPixels))
		ui.NumberInput(pixels, 1, 10_000_000, 1).Style(s.Width(150)).Label(tr("minRegionPixels")).
			Disabled(w.busyBinding()).OnChange(func() {
			current := w.session.regionOptions()
			current.minPixels = int(pixels.Peek())
			w.editRegionOptions(current)
		})
	})
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(tr("minRegionDensity")).Style(s.Width(160))
		density := ui.NewSignal(options.minDensity * 100)
		ui.NumberInput(density, 0, 100, 1).Style(s.Width(150)).Label(tr("minRegionDensity")).
			Disabled(w.busyBinding()).OnChange(func() {
			current := w.session.regionOptions()
			current.minDensity = density.Peek() / 100
			w.editRegionOptions(current)
		})
	})
	ui.Text(tr("regionDisplayHelp")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

func (w *window) editRegionOptions(options regionDisplayOptions) {
	if err := w.session.setRegionOptions(options); err != nil {
		w.setStatus(errorMessage(err))
		return
	}
	w.inputsReady()
}
