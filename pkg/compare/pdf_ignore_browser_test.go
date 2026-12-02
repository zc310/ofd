package compare

import (
	"bytes"
	"context"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestPDFIgnoreEditorExportsRotatedCoordinatesAndKeepsTargetDraftsIndependent(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{}, pdfTestPage{content: pdfTextContent("Amount 100"), rotation: 90})
	b := writePDFTest(t, pdfTestPage{}, pdfTestPage{content: pdfTextContent("Amount 200"), rotation: 90})
	initial := IgnoreRegion{Width: 1, Height: 1}
	report, err := PDFFiles(t.Context(), []string{a, b, b}, PDFOptions{
		Visual: true, Pages: "2", IgnoreRegions: []IgnoreRegion{initial},
	})
	if err != nil {
		t.Fatal(err)
	}
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "report.html")
	if err := os.WriteFile(filename, html.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := openPDFIgnoreTestBrowser(t, filename)
	eval := func(script string) {
		t.Helper()
		if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](script)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(script string) {
		t.Helper()
		if ok, err := chromedp.Run(ctx, chromedp.Poll[bool](script)); err != nil || !ok {
			t.Fatalf("忽略区域编辑交互失败: %v %v", ok, err)
		}
	}
	value := func() string {
		t.Helper()
		text, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('#target-2 .ignore-output').value`))
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	drag := func(selector string, x1, y1, x2, y2 float64, escape bool) {
		t.Helper()
		dragPDFIgnoreTest(ctx, t, selector, [4]float64{x1, y1, x2, y2}, escape)
	}
	eval(`(()=>{document.querySelector('#target-2 .ignore-editor').open=true;return true;})()`)
	check(`document.querySelector('#target-2 .ignore-output').value==='--ignore-region "0:0,0,1,1"'`)
	eval(`(()=>{document.querySelector('#target-2 .ignore-enable').click();return true;})()`)
	mapSelector := `#target-2 [data-pdf-page="2"] .ignore-select-map`
	// 反向拖动实际鼠标事件，验证旋转后毫米坐标与原始选中页码。
	drag(mapSelector, .8, .8, .2, .2, false)
	check(`document.querySelectorAll('#target-2 .ignore-rules li').length===2`)
	pageArgs := value()
	regions := parsePDFIgnoreTestArgs(t, pageArgs)
	page := report.Inputs[0].Pages[1]
	got := regions[1]
	if got.Page != 2 || math.Abs(got.X-page.Width*.2) > .2 || math.Abs(got.Y-page.Height*.2) > .2 ||
		math.Abs(got.Width-page.Width*.6) > .2 || math.Abs(got.Height-page.Height*.6) > .2 {
		t.Fatalf("旋转页框选坐标错误: %+v，页面 %+v", got, page)
	}
	recompared, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Visual: true, Pages: "2", IgnoreRegions: regions})
	if err != nil || !recompared.Comparisons[0].Equal {
		t.Fatal("导出区域重新比较后未同时忽略文字和画面差异", err)
	}
	drag(mapSelector, .1, .1, .4, .4, true)
	if value() != pageArgs {
		t.Fatal("Esc 取消后仍新增了忽略区域")
	}
	if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(360, 900)); err != nil {
		t.Fatal(err)
	}
	eval(`(()=>{document.querySelector('#target-2 .ignore-scope').value='all';return true;})()`)
	drag(`#target-2 .text-region-map.after + .ignore-select-map`, .1, .2, .7, .8, false)
	check(`document.querySelectorAll('#target-2 .ignore-rules li').length===3 && document.documentElement.scrollWidth<=innerWidth+1`)
	allArgs := value()
	regions = parsePDFIgnoreTestArgs(t, allArgs)
	if regions[2].Page != 0 || math.Abs(regions[2].Width-page.Width*.6) > .2 {
		t.Fatalf("窄屏或全部页规则错误: %+v", regions[2])
	}
	checkPDFIgnoreTouchTest(ctx, t, allArgs)
	eval(`(()=>{const select=document.getElementById('target');select.value='target-3';select.dispatchEvent(new Event('change'));document.querySelector('#target-3 .ignore-editor').open=true;return true;})()`)
	check(`document.querySelector('#target-3 .ignore-output').value==='--ignore-region "0:0,0,1,1"'`)
	eval(`(()=>{const select=document.getElementById('target');select.value='target-2';select.dispatchEvent(new Event('change'));Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>{window.copiedIgnore=text;}}});document.querySelector('#target-2 .ignore-copy').click();return true;})()`)
	check(`window.copiedIgnore===document.querySelector('#target-2 .ignore-output').value && document.querySelector('#target-2 .ignore-message').textContent.includes('已复制')`)
	eval(`(()=>{
	  URL.createObjectURL=blob=>{window.ignoreBlob=blob;return 'blob:ignore-test';};
	  URL.revokeObjectURL=()=>{};
	  HTMLAnchorElement.prototype.click=function(){window.ignoreDownloadName=this.download;};
	  document.querySelector('#target-2 .ignore-download').click();return true;
	})()`)
	download, err := chromedp.Run(ctx, chromedp.Evaluate[string](`window.ignoreBlob.text()`, chromedp.EvalAwaitPromise))
	if err != nil || download != allArgs+"\n" {
		t.Fatalf("忽略参数下载内容错误: %q %v", download, err)
	}
	check(`window.ignoreDownloadName==='pdf-ignore-regions-target-2.txt'`)
	eval(`(()=>{document.querySelector('#target-2 .ignore-rules li:last-child button').click();return true;})()`)
	if value() != pageArgs {
		t.Fatal("移除区域影响了其他区域或目标草稿")
	}
	eval(`(()=>{document.querySelector('#target-2 .ignore-reset').click();return true;})()`)
	check(`document.querySelector('#target-2 .ignore-output').value==='--ignore-region "0:0,0,1,1"' && document.querySelector('#target-2 .page').dataset.changed==='true'`)
	// 离线剪贴板不可用时保留完整参数选区，允许用户手动复制。
	eval(`(()=>{Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async()=>{throw Error('offline');}}});document.execCommand=()=>false;document.querySelector('#target-2 .ignore-copy').click();return true;})()`)
	check(`(()=>{const out=document.querySelector('#target-2 .ignore-output');return document.activeElement===out&&out.selectionStart===0&&out.selectionEnd===out.value.length;})()`)

	textOnly, err := PDFFiles(t.Context(), []string{a, a}, PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	html.Reset()
	if err := WriteReport(&html, textOnly, "html"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, html.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Reload()); err != nil {
		t.Fatal(err)
	}
	eval(`(()=>{document.querySelector('.ignore-editor').open=true;return true;})()`)
	check(`document.querySelector('.ignore-enable').disabled && document.querySelector('.ignore-message').textContent.includes('没有可框选') && document.querySelector('.coverage-warning').textContent.includes('未检查画面')`)
}

//nolint:ireturn // 测试辅助函数保留 chromedp 泛型 Action 的具体返回类型。
func runPDFIgnoreBrowserAction[T any](ctx context.Context, t *testing.T, action chromedp.Action[T]) T {
	t.Helper()
	value, err := chromedp.Run(ctx, action)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func openPDFIgnoreTestBrowser(t *testing.T, filename string) context.Context {
	t.Helper()
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		chrome, err = exec.LookPath("chromium")
	}
	if err != nil {
		t.Skip("未安装 Chrome 或 Chromium")
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.Flag("disable-dev-shm-usage", true))
	allocator, stop := chromedp.NewExecAllocator(t.Context(), opts...)
	t.Cleanup(stop)
	ctx, cancel := chromedp.NewContext(allocator)
	t.Cleanup(cancel)
	ctx, end := context.WithTimeout(ctx, 45*time.Second)
	t.Cleanup(end)
	runPDFIgnoreBrowserAction(ctx, t, chromedp.EmulateViewport(1280, 900))
	runPDFIgnoreBrowserAction(ctx, t, chromedp.Navigate((&url.URL{Scheme: "file", Path: filename}).String()))
	return ctx
}

func dragPDFIgnoreTest(ctx context.Context, t *testing.T, selector string, fractions [4]float64, escape bool) {
	t.Helper()
	quoted := strconv.Quote(selector)
	runPDFIgnoreBrowserAction(ctx, t, chromedp.Evaluate[bool](`(()=>{const svg=document.querySelector(`+quoted+`);svg.scrollIntoView({block:'center',behavior:'instant'});svg.parentElement.querySelector('img').loading='eager';return true;})()`))
	runPDFIgnoreBrowserAction(ctx, t, chromedp.Poll[bool](`(()=>{const img=document.querySelector(`+quoted+`).parentElement.querySelector('img');return img.complete&&img.naturalWidth>0;})()`))
	bounds := runPDFIgnoreBrowserAction(ctx, t, chromedp.Evaluate[[4]float64](`(()=>{const r=document.querySelector(`+quoted+`).getBoundingClientRect();return [r.left,r.top,r.width,r.height];})()`))
	startX, startY := bounds[0]+bounds[2]*fractions[0], bounds[1]+bounds[3]*fractions[1]
	endX, endY := bounds[0]+bounds[2]*fractions[2], bounds[1]+bounds[3]*fractions[3]
	pressed := func(p *input.DispatchMouseEventParams) { p.Buttons = 1; p.ClickCount = 1 }
	runPDFIgnoreBrowserAction(ctx, t, chromedp.MouseEvent(chromedp.MouseMoved, startX, startY))
	runPDFIgnoreBrowserAction(ctx, t, chromedp.MouseEvent(chromedp.MousePressed, startX, startY, chromedp.ButtonLeft, pressed))
	runPDFIgnoreBrowserAction(ctx, t, chromedp.MouseEvent(chromedp.MouseMoved, endX, endY, chromedp.ButtonLeft, pressed))
	if escape {
		runPDFIgnoreBrowserAction(ctx, t, chromedp.KeyEvent(kb.Escape))
	}
	runPDFIgnoreBrowserAction(ctx, t, chromedp.MouseEvent(chromedp.MouseReleased, endX, endY, chromedp.ButtonLeft))
}

func checkPDFIgnoreTouchTest(ctx context.Context, t *testing.T, wantArgs string) {
	t.Helper()
	// 原生触摸取消不增加规则，完整手势可以增加规则。
	runPDFIgnoreBrowserAction(ctx, t, chromedp.EmulateViewport(360, 900, chromedp.EmulateTouch))
	runPDFIgnoreBrowserAction(ctx, t, chromedp.Evaluate[bool](`(()=>{document.querySelector('#target-2 .text-region-map.after + .ignore-select-map').scrollIntoView({block:'center',behavior:'instant'});return true;})()`))
	bounds := runPDFIgnoreBrowserAction(ctx, t, chromedp.Evaluate[[4]float64](`(()=>{const r=document.querySelector('#target-2 .text-region-map.after + .ignore-select-map').getBoundingClientRect();return [r.left,r.top,r.width,r.height];})()`))
	for _, finish := range []input.DispatchTouchEventType{input.DispatchTouchEventTypeTouchCancel, input.DispatchTouchEventTypeTouchEnd} {
		for _, params := range []input.DispatchTouchEventParams{
			{Type: input.DispatchTouchEventTypeTouchStart, TouchPoints: []*input.TouchPoint{{X: bounds[0] + bounds[2]*.2, Y: bounds[1] + bounds[3]*.2}}},
			{Type: input.DispatchTouchEventTypeTouchMove, TouchPoints: []*input.TouchPoint{{X: bounds[0] + bounds[2]*.6, Y: bounds[1] + bounds[3]*.6}}},
			{Type: finish, TouchPoints: []*input.TouchPoint{}},
		} {
			runPDFIgnoreBrowserAction(ctx, t, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(ctx, target, input.DispatchTouchEvent, params)
				return err
			}))
		}
		if finish == input.DispatchTouchEventTypeTouchEnd {
			runPDFIgnoreBrowserAction(ctx, t, chromedp.Poll[bool](`document.querySelectorAll('#target-2 .ignore-rules li').length===4`))
			runPDFIgnoreBrowserAction(ctx, t, chromedp.Evaluate[bool](`(()=>{document.querySelector('#target-2 .ignore-rules li:last-child button').click();return true;})()`))
		}
		if got := runPDFIgnoreBrowserAction(ctx, t, chromedp.Evaluate[string](`document.querySelector('#target-2 .ignore-output').value`)); got != wantArgs {
			t.Fatal("触摸取消或移除新区域改变了其他规则")
		}
	}
}

func parsePDFIgnoreTestArgs(t *testing.T, args string) []IgnoreRegion {
	t.Helper()
	matches := regexp.MustCompile(`--ignore-region "([^"]+)"`).FindAllStringSubmatch(args, -1)
	regions := make([]IgnoreRegion, 0, len(matches))
	for _, match := range matches {
		pageText, coordinates, _ := strings.Cut(match[1], ":")
		page, err := strconv.Atoi(pageText)
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(coordinates, ",")
		if len(parts) != 4 {
			t.Fatal("导出坐标数量错误", match[1])
		}
		var values [4]float64
		for i, part := range parts {
			values[i], err = strconv.ParseFloat(part, 64)
			if err != nil {
				t.Fatal(err)
			}
		}
		regions = append(regions, IgnoreRegion{Page: page, X: values[0], Y: values[1], Width: values[2], Height: values[3]})
	}
	if _, err := NormalizePDFOptions(PDFOptions{IgnoreRegions: regions}); err != nil {
		t.Fatal("导出区域不符合比较 API 规则", err)
	}
	return regions
}
