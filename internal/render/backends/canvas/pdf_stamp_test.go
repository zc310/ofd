package canvas

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// 同一子场景先作为正文、再作为印章，不能因 Form 缓存混用而丢字或混入章内小字。
func TestPDFStampSeparatesTextAndPreservesNestedVectorAppearance(t *testing.T) {
	family := pdfTextTestFamily(t)
	child := canvas.New(25, 10)
	child.RenderText(canvas.NewTextLine(family.Face(12, canvas.Red), "Seal", canvas.Left), canvas.Identity.Translate(2, 3))
	stamp := canvas.New(30, 15)
	stamp.RenderCanvas(child, canvas.Identity.Translate(1, 2))
	matrix := canvas.Identity.Translate(40, 10).Rotate(12).Scale(0.9, 1.1)
	render := func(annotation bool) []byte {
		return renderPDFText(t, 90, 45, func(r pdfTextRenderer) {
			r.RenderCanvas(child, canvas.Identity.Translate(5, 28))
			parent := canvas.New(90, 45)
			if annotation {
				parent.RenderStamp(stamp, matrix)
			} else {
				parent.RenderCanvasMultiply(stamp, matrix)
			}
			// 覆盖含印章的父 Form，确保印章注释仍挂到页面。
			r.RenderCanvas(parent, canvas.Identity)
			r.RenderText(canvas.NewTextLine(family.Face(12, canvas.Black), "After", canvas.Left), canvas.Identity.Translate(5, 5))
		})
	}
	data := render(true)
	ctx, err := api.ReadContext(t.Context(), bytes.NewReader(data), model.NewStatelessConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	if err := api.ValidateContext(t.Context(), ctx); err != nil {
		t.Fatal(err)
	}
	page, _, _, err := ctx.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	annots, err := ctx.DereferenceArray(page["Annots"])
	if err != nil || len(annots) != 1 {
		t.Fatalf("页面应包含一枚印章：%v，%v", annots, err)
	}
	annot, err := ctx.DereferenceDict(annots[0])
	if err != nil {
		t.Fatal(err)
	}
	if annot.NameEntry("Subtype") == nil || *annot.NameEntry("Subtype") != "Stamp" ||
		annot.IntEntry("F") == nil || *annot.IntEntry("F")&4 == 0 {
		t.Fatalf("缺少可打印的 Stamp 注释：%v", annot)
	}
	contents, err := ctx.DereferenceText(annot["Contents"])
	if err != nil || contents != "Seal" {
		t.Fatalf("印章原文未保存在说明中：%q，%v", contents, err)
	}
	ap, err := ctx.DereferenceDict(annot["AP"])
	if err != nil {
		t.Fatal(err)
	}
	appearance, _, err := ctx.DereferenceStreamDict(ap["N"])
	if err != nil || appearance == nil {
		t.Fatalf("印章缺少外观流：%v", err)
	}
	if err := appearance.DecodeWithLimit(1 << 20); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(appearance.Content, []byte(" Tf")) || !bytes.Contains(appearance.Content, []byte(" c")) {
		t.Fatal("印章应保留字形曲线，不能以原生文字操作符混入正文提取")
	}
	if images := pdfTextImages(t, data); len(images) != 0 {
		t.Fatal("矢量印章被转换为图片")
	}
	t.Run("正文与后续文字", func(t *testing.T) {
		tool, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("缺少 pdftotext")
		}
		cmd := exec.CommandContext(t.Context(), tool, "-", "-")
		cmd.Stdin = bytes.NewReader(data)
		text, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("文字提取失败：%v：%s", err, text)
		}
		if got := strings.Join(strings.Fields(string(text)), " "); got != "Seal After" {
			t.Fatalf("正文丢失、重复或混入印章：%q", got)
		}
	})
	t.Run("位置与外观", func(t *testing.T) {
		tool, err := exec.LookPath("pdftoppm")
		if err != nil {
			t.Skip("缺少 pdftoppm")
		}
		want, err := testutil.RasterizePDFPages(t.Context(), tool, render(false), 144)
		if err != nil {
			t.Fatal(err)
		}
		got, err := testutil.RasterizePDFPages(t.Context(), tool, data, 144)
		if err != nil {
			t.Fatal(err)
		}
		if len(want) != 1 || len(got) != 1 || want[0].Bounds() != got[0].Bounds() {
			t.Fatal("印章改变了页面尺寸")
		}
		var difference uint64
		for i, value := range want[0].Pix {
			delta := int(value) - int(got[0].Pix[i])
			if delta < 0 {
				delta = -delta
			}
			difference += uint64(delta)
		}
		// 原生字形与无网格吸附的轮廓允许少量抗锯齿差异；位置或缩放错误会明显超出。
		if mean := float64(difference) / float64(len(want[0].Pix)); mean > 0.3 {
			t.Fatalf("印章位置或外观变化过大：平均通道差 %g", mean)
		}
	})
}
