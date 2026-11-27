package parser

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/pkg/spec"
)

func TestDrawParamSampleParsesAndResolvesStyles(t *testing.T) {
	filename := filepath.Join("..", "..", "testdata", "ofd-creator/drawparam.ofd")
	ofd, err := NewOFD(filename)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少绘制参数样例 %s", filename)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()

	if len(ofd.Documents) != 1 {
		t.Fatalf("document count = %d, want 1", len(ofd.Documents))
	}
	doc := ofd.Documents[0]
	// 这里的 ID 是 fixture 里实际写入的 StID，不是 example manifest 里的资源名。
	// 名字（dp-10、dp-20…）只是 manifest 内部的名字，创建器按出现顺序分配
	// StID，两者对不上：drawparam.yaml 的 dp-10 落到 StID 2，dp-20 落到 11。
	// 早先这里按名字的字面值查（10/12/20/21/22），在 fixture 由 e3c0a9f 用更新后
	// 的创建器重建之前恰好成立，重建后就全错位了。属性值本身没变，仍按下表断言。
	for _, test := range []struct {
		id        uint64
		lineWidth float64
		cap       string
		join      string
		stroke    string
	}{
		{2, 0.353, "Butt", "Miter", "0 0 0"},
		{4, 3, "Round", "Round", "0 0 200"},
		{11, 4, "Butt", "Miter", "0 100 255"},
		{12, 3, "Round", "Round", "255 100 0"},
		{13, 1, "Butt", "Miter", "0 180 0"},
	} {
		dp := doc.GetDrawParam(spec.StID(test.id))
		if dp == nil {
			t.Fatalf("DrawParam %d is nil", test.id)
		}
		if dp.LineWidth != test.lineWidth || dp.Cap != test.cap || dp.Join != test.join {
			t.Fatalf("DrawParam %d = width %g cap %q join %q", test.id, dp.LineWidth, dp.Cap, dp.Join)
		}
		if dp.StrokeColor == nil || dp.StrokeColor.Value == nil || dp.StrokeColor.Value.String() != test.stroke {
			t.Fatalf("DrawParam %d stroke color = %#v, want %q", test.id, dp.StrokeColor, test.stroke)
		}
	}

	for _, page := range doc.Pages {
		if err := page.EnsureLoaded(); err != nil {
			t.Fatal(err)
		}
	}
	path := findPathAt(doc.Pages[0].Content().Layer[0].Items, 1)
	if path.LineWidth != 1 {
		t.Fatalf("PathObject LineWidth = %g, want 1", path.LineWidth)
	}
	if path.StrokeColor == nil || path.StrokeColor.Value == nil {
		t.Fatal("PathObject StrokeColor was not parsed")
	}
	// 同样按新 fixture 的 StID 查：旧版的 ID=51/31 在重建后已经不存在。
	// 旧 ID=51（LineWidth=3）对应新的 ID=53。
	miterPath := findPathByID(doc.Pages[1].Content().Layer[0].Items, 53)
	if miterPath == nil || miterPath.LineWidth != 3 {
		if miterPath == nil {
			t.Fatal("page 2 PathObject ID=53 was not parsed")
		}
		t.Fatalf("page 2 PathObject ID=53 LineWidth = %g, want 3", miterPath.LineWidth)
	}
	// 这里要验的是"引用 DrawParam 的路径能解析出该参数"，所以挑一个真的引用了
	// DrawParam 的对象。旧版用 ID=31 引用 StID=18（manifest 里的 dp-18）；新
	// fixture 里 dp-18 拿到 StID=13，引用它的路径是 ID=104。
	drawParamPath := findPathByID(doc.Pages[3].Content().Layer[0].Items, 104)
	if drawParamPath == nil || drawParamPath.DrawParam != 13 {
		if drawParamPath == nil {
			t.Fatal("page 4 PathObject ID=104 was not parsed")
		}
		t.Fatalf("PathObject ID=104 DrawParam = %d, want 13", drawParamPath.DrawParam)
	}
}

// findPathByID 从页面块文档序列表中查找指定 ID 的路径对象。
func findPathByID(items []spec.PageItem, id spec.StID) *spec.PathObject {
	for i := range items {
		if items[i].Kind != spec.PageItemPath {
			continue
		}
		if items[i].Path.ID == id {
			return items[i].Path
		}
	}
	return nil
}

// findPathAt 返回页面块文档序列表中第 n 个路径对象。
func findPathAt(items []spec.PageItem, n int) *spec.PathObject {
	for i := range items {
		if items[i].Kind != spec.PageItemPath {
			continue
		}
		if n == 0 {
			return items[i].Path
		}
		n--
	}
	return nil
}

func TestGetDrawParamPreservesExplicitZeroOverrides(t *testing.T) {
	var params spec.DrawParams
	if err := xml.Unmarshal([]byte(`<DrawParams>
  <DrawParam ID="1" LineWidth="2" DashOffset="4" MiterLimit="8"/>
  <DrawParam ID="2" Relative="1" LineWidth="0" DashOffset="0" MiterLimit="0"/>
</DrawParams>`), &params); err != nil {
		t.Fatal(err)
	}

	drawParams := make(map[spec.StID]*spec.DrawParam, len(params.DrawParam))
	for _, param := range params.DrawParam {
		drawParams[param.ID] = param
	}
	doc := &Document{drawParams: drawParams}
	got := doc.GetDrawParam(2)
	if got == nil {
		t.Fatal("resolved DrawParam is nil")
	}
	if got.LineWidth != 0 || got.DashOffset != 0 || got.MiterLimit != 0 {
		t.Fatalf("explicit zero overrides = width %g offset %g miter %g", got.LineWidth, got.DashOffset, got.MiterLimit)
	}
}
