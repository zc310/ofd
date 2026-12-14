//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	webpcodec "github.com/zc310/ofd/internal/media/webp"
	"github.com/zc310/ofd/internal/testutil"
)

func imageDesktop(t *testing.T) (*Desktop, uint64) {
	t.Helper()
	dir := t.TempDir()
	paths := make([]string, 0, 2)
	for i, name := range []string{"before.WEBP", "after.png"} {
		img := image.NewRGBA(image.Rect(0, 0, 64, 48))
		if i == 1 {
			img.SetRGBA(3, 5, color.RGBA{A: 255})
		}
		path := filepath.Join(dir, name)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		encode := png.Encode
		if i == 0 {
			encode = webpcodec.Encode
		}
		encodeErr := encode(file, img)
		closeErr := file.Close()
		if encodeErr != nil || closeErr != nil {
			t.Fatalf("生成测试图片：%v %v", encodeErr, closeErr)
		}
		paths = append(paths, path)
	}
	d := &Desktop{}
	if err := d.setFiles(0, paths); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return d, id
}

func TestImageDesktopKeepsReportWhenBackendChangesOrRecomparisonFails(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	d, id := imageDesktop(t)
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	if reportVerdict(report) != tr("imagesDifferent") || !d.reportMatchesInputs() {
		t.Fatal("图片报告没有正确的结论或输入关联")
	}
	if err := d.setPDFBackend("pdfium"); err != nil {
		t.Fatal(err)
	}
	if !d.reportMatchesInputs() {
		t.Fatal("与图片无关的 PDF 后端改变使报告失效")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("图片重比取消错误不可识别：%v", err)
	}
	if err := os.WriteFile(d.paths[1], []byte("损坏的图片"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.compare(t.Context(), nil); err == nil {
		t.Fatal("损坏图片重比没有失败")
	}
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("失败重比覆盖了旧图片报告", err)
	}
	if err := d.save(id, filepath.Join(t.TempDir(), "image.html")); err != nil {
		t.Fatal("失败后无法导出旧图片报告", err)
	}
	link := filepath.Join(t.TempDir(), "linked.html")
	if err := os.Link(d.paths[0], link); err != nil {
		t.Fatal(err)
	}
	if err := d.save(id, link); !errors.Is(err, errOverwrite) {
		t.Fatal("图片导出未保护输入文件的硬链接", err)
	}
}

func TestImageReportSupportsCompactThemesAndDifferenceNavigation(t *testing.T) {
	d, id := imageDesktop(t)
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		w := newWindow()
		w.reportID, w.status = id, msg("completed")
		// Desktop 含锁，不复制已使用的会话。
		w.session.paths = d.paths
		w.review.setReport(report, false)
		tester := ui.NewTester(w.draw, 780, 480)
		tester.SetDark(dark)
		if !tester.HasText(tr("imagesDifferent")) || !tester.HasText("64 × 48 px") ||
			tester.HasText(tr("internalFiles")) || tester.HasText("Poppler") {
			t.Fatal("图片概况缺少尺寸和结论，或出现无关控件", tester.Texts())
		}
		if err := tester.Click(tr("nextDifference")); err != nil {
			t.Fatal(err)
		}
		if w.review.page.Get() != 0 || w.review.picture.region.Get() != 0 || !tester.HasText(tr("imageReview")) {
			t.Fatal("图片差异导航没有定位变化区域")
		}
		if tester.HasText(tr("text")) || tester.HasText(tr("structure")) {
			t.Fatal("图片审阅显示了不适用的文字或结构标签")
		}
		canvas, ok := tester.Find(tr("pagePicture"))
		// 紧凑布局包含小数行高，容许最终边界舍入多出 1 DIP。
		if !ok || canvas.H < 160 || canvas.Y+canvas.H > 481 {
			t.Fatalf("紧凑窗口没有保留可用的图片画面：%+v", canvas)
		}
		for mode := range 3 {
			w.review.picture.mode.Set(mode)
			tester.Frame()
		}
		w.review.setReport(report, true)
		if w.review.page.Get() != 0 {
			t.Fatal("同组重比没有恢复图片审阅位置")
		}
	}
}

func TestMixedImageSessionKeepsPendingConditionsSeparateFromReport(t *testing.T) {
	d, _ := imageDesktop(t)
	document := filepath.Join(t.TempDir(), "page.pdf")
	if err := os.WriteFile(document, testutil.MinimalPDF(nil, 72, 72), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.setPDFBackend("pdfium"); err != nil {
		t.Fatal(err)
	}
	if err := d.setFiles(1, []string{document}); err != nil {
		t.Fatal(err)
	}
	if err := d.setImageDocumentOptions(1, 72); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	if !d.reportMatchesInputs() || report.Image.DocumentPage != 1 || report.Options.DPI != 72 {
		t.Fatal("混合报告没有关联本次条件")
	}
	w := newWindow()
	w.reportID, w.status = id, msg("completed")
	w.session.paths, w.session.reportPaths = d.paths, d.paths
	w.session.report, w.session.id = report, id
	w.session.pdfBackend, w.session.reportBackend = "pdfium", "pdfium"
	w.session.imageDocument, w.session.reportImageDocument = d.imageDocument, d.reportImageDocument
	w.review.setReport(report, false)
	w.review.choosePage(0)
	for _, dark := range []bool{false, true} {
		tester := ui.NewTester(w.draw, 780, 480)
		tester.SetDark(dark)
		for _, label := range []string{tr("documentPage"), tr("renderDPI"), "PDFium"} {
			if !tester.HasText(label) {
				t.Fatalf("混合比较缺少条件控件：%s", label)
			}
		}
		canvas, ok := tester.Find(tr("pagePicture"))
		// 紧凑布局包含小数行高，容许最终边界舍入多出 1 DIP。
		if !ok || canvas.H < 140 || canvas.Y+canvas.H > 481 {
			t.Fatalf("混合比较的紧凑画面不可完整审阅：%+v", canvas)
		}
	}
	tester := ui.NewTester(w.draw, 780, 480)
	for _, field := range []struct {
		label, text string
		want        imageDocumentOptions
	}{
		{tr("renderDPI"), "144", imageDocumentOptions{page: 1, dpi: 144}},
		{tr("renderDPI"), "300", imageDocumentOptions{page: 1, dpi: 300}},
		{tr("renderDPI"), "96", imageDocumentOptions{page: 1, dpi: 96}},
		{tr("documentPage"), "2", imageDocumentOptions{page: 2, dpi: 96}},
	} {
		label, ok := tester.Find(field.label)
		if !ok {
			t.Fatal("混合设置缺少标签", field.label)
		}
		// 紧凑横排中，标签右侧即为数字输入框，点击其文字区域。
		tester.ClickAt(ui.Point{X: label.X + label.W + 28, Y: label.Y + label.H/2})
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(field.text)
		if got := w.session.imageDocumentOptions(); got != field.want || w.cancel != nil || w.session.busy {
			t.Fatalf("修改 %s 没有更新待比较条件，或自动启动了比较：%+v", field.label, got)
		}
		if !tester.HasText(tr("previousResult", "message", "")) || w.review.report != report {
			t.Fatal("编辑混合条件丢失了旧报告或未标明上次结果")
		}
	}
	for _, selected := range []imageDocumentOptions{{page: 1, dpi: 96}, {page: 2, dpi: 72}} {
		if err := d.setImageDocumentOptions(selected.page, selected.dpi); err != nil {
			t.Fatal(err)
		}
		if d.reportMatchesInputs() {
			t.Fatal("页码或 DPI 改变后旧报告仍被标为当前结果")
		}
		if current, err := d.result(id); err != nil || current != report || current.Options.DPI != 72 {
			t.Fatal("修改待比较条件改写了显示中的报告", err)
		}
	}
	if _, err := d.compare(t.Context(), nil); err == nil {
		t.Fatal("不存在的文档页没有报错")
	}
	if err := d.save(id, filepath.Join(t.TempDir(), "previous.html")); err != nil {
		t.Fatal("混合重比失败后无法导出旧报告", err)
	}
	if err := d.setImageDocumentOptions(1, 72); err != nil {
		t.Fatal(err)
	}
	if err := d.Swap(); err != nil {
		t.Fatal(err)
	}
	id, err = d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err = d.result(id)
	if err != nil || report.Image.DocumentInput != 1 {
		t.Fatal("交换两侧后没有把页码应用到文档一侧", err)
	}
}
