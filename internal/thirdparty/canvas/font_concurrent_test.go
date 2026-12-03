package canvas

import (
	"bytes"
	"strconv"
	"sync"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/gofont/goregular"
)

func TestConcurrentNamelessFontsReceiveUniqueNames(t *testing.T) {
	t.Parallel()
	face, err := font.ParseSFNT(bytes.Clone(goregular.TTF), 0)
	if err != nil {
		t.Fatal(err)
	}
	face.Tables["name"] = []byte{0, 0, 0, 0, 0, 6}
	data := face.Write()
	var names sync.Map
	for i := range 32 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			loaded, err := LoadFont(data, 0, FontRegular)
			if err != nil {
				t.Fatal(err)
			}
			defer loaded.Destroy()
			if _, duplicate := names.LoadOrStore(loaded.Name(), true); duplicate {
				t.Fatalf("并发加载的无名字体使用了重复名称: %s", loaded.Name())
			}
		})
	}
}
