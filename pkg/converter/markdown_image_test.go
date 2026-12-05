package converter_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/converter"
	markdown "github.com/zc310/ofd/pkg/converter/import/markdown"
)

func TestMarkdownImportOnlyEmbedsPermittedImageResources(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "markdown")
	if err := os.Mkdir(base, 0o700); err != nil {
		t.Fatal(err)
	}
	imageData := markdownImageData(t, 4)
	for index, path := range []string{filepath.Join(base, "inside.png"), filepath.Join(dir, "outside.png")} {
		if err := os.WriteFile(path, markdownImageData(t, 4+index), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// 保留合法 PNG 头，在稀疏文件尾部扩展出超出单图上限的数据。
	large, err := os.OpenFile(filepath.Join(base, "large.png"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := large.Write(markdownImageData(t, 6)); err != nil {
		_ = large.Close()
		t.Fatal(err)
	}
	truncateErr := large.Truncate(16<<20 + 1)
	closeErr := large.Close()
	if truncateErr != nil || closeErr != nil {
		t.Fatalf("准备超限图片失败: %v, %v", truncateErr, closeErr)
	}
	source := "# Images\n\n![inside](inside.png)\n\n![outside](../outside.png)\n\n![absolute](<" +
		filepath.ToSlash(filepath.Join(dir, "outside.png")) + ">)\n\n![large](large.png)\n\n![inline](data:image/png;base64," +
		base64.StdEncoding.EncodeToString(markdownImageData(t, 7)) + ")\n"
	mdPath := filepath.Join(base, "document.md")
	if err := os.WriteFile(mdPath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, direct := range []bool{false, true} {
		for _, kind := range []string{"path", "bytes", "reader"} {
			t.Run(kind+map[bool]string{false: "/registered", true: "/direct"}[direct], func(t *testing.T) {
				var input any = mdPath
				want := 2
				switch kind {
				case "bytes":
					input, want = []byte(source), 1
				case "reader":
					input, want = strings.NewReader(source), 1
				}
				var output bytes.Buffer
				if err := convertMarkdownImages(t.Context(), direct, input, &output); err != nil {
					t.Fatal(err)
				}
				archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
				if err != nil {
					t.Fatal(err)
				}
				count := 0
				for _, file := range archive.File {
					if strings.HasSuffix(strings.ToLower(file.Name), ".png") {
						count++
						reader, err := file.Open()
						if err != nil {
							t.Fatal(err)
						}
						data, readErr := io.ReadAll(reader)
						closeErr := reader.Close()
						if readErr != nil || closeErr != nil {
							t.Fatalf("读取嵌入图片失败: %v, %v", readErr, closeErr)
						}
						if !bytes.Equal(data, imageData) && !bytes.Equal(data, markdownImageData(t, 7)) {
							t.Fatal("受限的图片数据出现在输出中")
						}
					}
				}
				if count != want {
					t.Fatalf("嵌入图片数 = %d，期望 %d；受限资源可能被读取", count, want)
				}
			})
		}
	}
}

func markdownImageData(t *testing.T, width int) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := png.Encode(&output, image.NewRGBA(image.Rect(0, 0, width, 3))); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func convertMarkdownImages(ctx context.Context, direct bool, input any, output io.Writer) error {
	if direct {
		return markdown.Convert(ctx, input, output)
	}
	return converter.Convert(ctx, "markdown", "ofd", input, output)
}
