package converter

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 监制章的小字不能改变整页列宽，密码区的行框也不能挤乱相邻的购买方信息。
func Test999PDFTextLayoutKeepsInvoiceColumnsAndExcludesSeal(t *testing.T) {
	const input = "../../testdata/ofdrw/999.ofd"
	if _, err := os.Stat(input); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			t.Skipf("缺少样例 %s", input)
		}
		t.Fatal(err)
	}
	tool, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("缺少 pdftotext")
	}
	var output bytes.Buffer
	if err := PDF(t.Context(), input, &output, Page(1)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), tool, "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(output.Bytes())
	text, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("提取 PDF 布局失败：%v：%s", err, text)
	}
	lines := map[string]bool{}
	for line := range strings.SplitSeq(string(text), "\n") {
		lines[strings.Join(strings.Fields(line), " ")] = true
	}
	for _, want := range []string{
		"重庆增值税电子普通发票 发票代码：050001700111",
		"发票号码：12235358",
		"开票日期：2020年08月05日",
		"纳税人识别号： 5*65<02<>0002040*72+/537<<80",
		"买 码",
		"合 计 ¥10000.00 ¥600.00",
		"价税合计（大写） 壹万零陆佰圆整 （小写）¥10600.00",
	} {
		if !lines[want] {
			t.Errorf("缺少预期同一行的文字 %q：\n%s", want, text)
		}
	}
	for _, seal := range []string{"国家税务总局", "全国统一发票监制章", "重庆市税务局"} {
		if strings.Contains(string(text), seal) {
			t.Errorf("监制章文字混入正文：%s", seal)
		}
	}
}
