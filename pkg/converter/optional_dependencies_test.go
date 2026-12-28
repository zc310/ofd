package converter_test

import (
	"os/exec"
	"strings"
	"testing"
)

// 只导入转换核心或 Markdown 导入器时，不应隐式链接可选的 Chroma 实现。
// 转换核心本身也不需要为高亮接口加载整个 creator 实现。
func TestOptionalHighlightDependencies(t *testing.T) {
	for _, tc := range []struct {
		pkg            string
		forbiddenExact []string
	}{
		{pkg: ".", forbiddenExact: []string{"github.com/zc310/ofd/pkg/creator"}},
		{pkg: "./import/markdown"},
	} {
		t.Run(tc.pkg, func(t *testing.T) {
			output, err := exec.CommandContext(t.Context(), "go", "list", "-deps", tc.pkg).CombinedOutput()
			if err != nil {
				t.Fatalf("检查依赖失败: %v\n%s", err, output)
			}
			for dependency := range strings.FieldsSeq(string(output)) {
				if dependency == "github.com/alecthomas/chroma/v3" || strings.HasPrefix(dependency, "github.com/alecthomas/chroma/v3/") {
					t.Fatalf("%s 意外引入依赖 %s", tc.pkg, dependency)
				}
				for _, forbidden := range tc.forbiddenExact {
					if dependency == forbidden {
						t.Fatalf("%s 意外引入依赖 %s", tc.pkg, dependency)
					}
				}
			}
		})
	}
}
