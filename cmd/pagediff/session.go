//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/zc310/ofd/internal/fileutil"
	"github.com/zc310/ofd/pkg/compare"
)

var (
	errInput     = errors.New("请选择两份普通 OFD 或 PDF 文件")
	errBusy      = errors.New("比较正在进行，请先取消或等待完成")
	errNoReport  = errors.New("请先完成这两份文件的比较")
	errOverwrite = errors.New("报告路径不能指向输入文档")
)

// Desktop 保存当前窗口的输入和最后一次成功生成的 HTML。
type Desktop struct {
	mu     sync.Mutex
	paths  [2]string
	busy   bool
	report []byte
	id     uint64
}

func (d *Desktop) setFiles(slot int, paths []string) error {
	if slot < 0 || slot > 1 || len(paths) == 0 || len(paths) > 2 {
		return errInput
	}
	for _, path := range paths {
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".ofd" && ext != ".pdf" {
			return errInput
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errInput
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	if len(paths) == 2 {
		slot = 0
	}
	copy(d.paths[slot:], paths)
	d.report = nil
	return nil
}

// Names 返回基准版和对比版的文件名。
func (d *Desktop) Names() [2]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	names := d.paths
	for i, path := range names {
		if path != "" {
			names[i] = filepath.Base(path)
		}
	}
	return names
}

func (d *Desktop) absolutePaths() ([2]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	paths := d.paths
	for i, path := range paths {
		var err error
		paths[i], err = filepath.Abs(path)
		if err != nil {
			return [2]string{}, err
		}
	}
	return paths, nil
}

// Swap 交换两侧，已有报告失效。
func (d *Desktop) Swap() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.paths[0], d.paths[1] = d.paths[1], d.paths[0]
	d.report = nil
	return nil
}

func (d *Desktop) compare(ctx context.Context, progress func(compare.PDFProgress)) (uint64, error) {
	d.mu.Lock()
	paths := d.paths
	if d.busy {
		d.mu.Unlock()
		return 0, errBusy
	}
	if paths[0] == "" || paths[1] == "" {
		d.mu.Unlock()
		return 0, errInput
	}
	d.busy = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.busy = false
		d.mu.Unlock()
	}()
	report, err := compare.DocumentPair(ctx, paths[0], paths[1], progress)
	if err != nil {
		return 0, err
	}
	for i := range report.Inputs {
		report.Inputs[i].Name = filepath.Base(paths[i])
	}
	var buf bytes.Buffer
	if err := compare.WriteReport(&cancelWriter{ctx.Err, &buf}, report, "html"); err != nil {
		return 0, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	d.id++
	d.report = buf.Bytes()
	return d.id, nil
}

type cancelWriter struct {
	err func() error
	buf *bytes.Buffer
}

func (w *cancelWriter) Write(data []byte) (int, error) {
	if err := w.err(); err != nil {
		return 0, err
	}
	return w.buf.Write(data)
}

func (d *Desktop) serveReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
	d.mu.Lock()
	data, current := d.report, d.id
	d.mu.Unlock()
	if err != nil || id != current || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (d *Desktop) save(id uint64, path string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report == nil || id != d.id {
		return errNoReport
	}
	for _, input := range d.paths {
		if fileutil.SamePath(input, path) {
			return errOverwrite
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pagediff-*.html")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if _, err := f.Write(d.report); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("保存报告: %w", err)
	}
	return nil
}
