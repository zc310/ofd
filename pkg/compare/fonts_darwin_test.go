//go:build darwin

package compare

import (
	"os"
	"strings"
	"testing"
)

func TestSFNTSystemFontCatalog(t *testing.T) {
	path := "/System/Library/Fonts/Helvetica.ttc"
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("缺少系统字体 %s", path)
		}
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	faces := sfntReaderFaces(file)
	if len(faces) == 0 {
		t.Fatal("未能从系统字体读取家族与样式")
	}
	found := false
	for _, face := range faces {
		if strings.HasPrefix(face, "Helvetica\t") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("系统字体清单缺少 Helvetica：%v", faces)
	}
}
