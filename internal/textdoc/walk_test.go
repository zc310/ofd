package textdoc

import (
	"context"
	"errors"
	"testing"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/parser"
)

func TestWalkPagesStopsAtCallbackFailureOrCancellation(t *testing.T) {
	failure := errors.New("页面回调失败")
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		doc := &parser.Document{Pages: []*parser.Page{
			nil, parser.NewPage(models.PageContent{}), parser.NewPage(models.PageContent{}),
		}}
		calls := 0
		err := WalkPages(ctx, []*parser.Document{nil, doc}, 0, 2, func(page Page) error {
			calls++
			if page.Owner != doc || page.Source != doc.Pages[1] {
				t.Fatal("页面来源或所属文档丢失")
			}
			if canceled {
				cancel()
				return nil
			}
			return failure
		})
		cancel()
		if canceled {
			if err != context.Canceled { //nolint:errorlint // 取消错误须原样返回。
				t.Fatalf("取消错误=%v", err)
			}
		} else if !errors.Is(err, failure) {
			t.Fatalf("回调错误=%v", err)
		}
		if calls != 1 {
			t.Fatalf("回调失败或取消后仍处理后续页面: calls=%d", calls)
		}
	}
}
