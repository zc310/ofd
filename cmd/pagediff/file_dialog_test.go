//go:build (linux && !android) || darwin || windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileDialogStartsInSelectedSideDirectoryOrOtherSide(t *testing.T) {
	baseline, target := t.TempDir(), t.TempDir()
	relative, err := filepath.Abs(filepath.Join("images", "page.png"))
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		name  string
		paths [2]string
		slot  int
		want  string
	}{
		{"尚未选择文件", [2]string{}, 0, ""},
		{"替换基准版", [2]string{filepath.Join(baseline, "a.ofd"), filepath.Join(target, "b.pdf")}, 0, baseline},
		{"替换对比版", [2]string{filepath.Join(baseline, "a.ofd"), filepath.Join(target, "b.pdf")}, 1, target},
		{"首次选择对比版", [2]string{filepath.Join(baseline, "a.ofd"), ""}, 1, baseline},
		{"首次选择基准版", [2]string{"", filepath.Join(target, "b.pdf")}, 0, target},
		{"相对路径转为绝对目录", [2]string{filepath.Join("images", "page.png"), ""}, 0, filepath.Dir(relative)},
		{"无效侧索引", [2]string{filepath.Join(baseline, "a.ofd"), ""}, 2, ""},
	} {
		t.Run(sample.name, func(t *testing.T) {
			d := Desktop{paths: sample.paths}
			want := sample.want
			if want != "" {
				want += string(os.PathSeparator)
			}
			if got := d.selectionDirectory(sample.slot); got != want {
				t.Fatalf("文件选择框目录为 %q，期望 %q", got, want)
			}
		})
	}
}

func TestFileDialogDirectoryFollowsSwapAndClearsWithNewGroup(t *testing.T) {
	d := Desktop{paths: [2]string{
		filepath.Join(t.TempDir(), "a.png"),
		filepath.Join(t.TempDir(), "b.pdf"),
	}}
	before := [2]string{d.selectionDirectory(0), d.selectionDirectory(1)}
	if err := d.Swap(); err != nil {
		t.Fatal(err)
	}
	if d.selectionDirectory(0) != before[1] || d.selectionDirectory(1) != before[0] {
		t.Fatal("交换两侧后，选择框没有跟随当前侧文件的目录")
	}
	if err := d.clearFiles(); err != nil {
		t.Fatal(err)
	}
	if d.selectionDirectory(0) != "" || d.selectionDirectory(1) != "" {
		t.Fatal("新一组没有恢复文件选择框的默认目录")
	}
}
