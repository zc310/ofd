package converter

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/internal/models"
)

func TestConversionParsesSignaturesWithoutVerification(t *testing.T) {
	input := filepath.Join("..", "..", "testdata", "ofdrw", "zsbk.ofd")
	documents, ofd, err := parseRenderDocuments(input, newConverter(t.Context()))
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少签名样本 %s", input)
	}
	if ofd != nil {
		defer ofd.Close()
	}
	defer func() {
		for _, document := range documents {
			document.Close()
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, document := range documents {
		document.ForEachSignature(func(id string, signature *models.Signature) bool {
			count++
			if signature == nil || document.GetSignedValue(id) == nil {
				t.Fatal("转换时丢失了签名声明或签名值")
			}
			if document.GetDigestResult(id) != nil || document.GetVerificationResult(id) != nil || document.GetVerificationError(id) != nil {
				t.Fatal("转换时不应执行签名验证")
			}
			return true
		})
	}
	if count == 0 {
		t.Fatal("样本必须包含签名")
	}
}
