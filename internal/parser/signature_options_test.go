package parser

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/zc310/ofd/internal/models"
)

func TestSkipSignatureVerificationPreservesSignaturesAndSealAppearance(t *testing.T) {
	input := filepath.Join("..", "..", "testdata", "ofdrw", "zsbk.ofd")
	verified, err := NewOFD(input)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少签名样本 %s", input)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer verified.Close()
	skipped, err := NewOFD(input, Options{SkipSignatureVerification: true})
	if err != nil {
		t.Fatal(err)
	}
	defer skipped.Close()
	original, document := verified.Documents[0], skipped.Documents[0]
	if len(original.signs) == 0 || len(original.seals) == 0 {
		t.Fatal("样本必须包含签名和印章外观")
	}
	if !reflect.DeepEqual(original.signs, document.signs) || !reflect.DeepEqual(original.seals, document.seals) {
		t.Fatal("跳过验签改变了签名声明或印章外观")
	}
	original.ForEachSignature(func(id string, _ *models.Signature) bool {
		if original.GetDigestResult(id) == nil || original.GetVerificationResult(id) == nil {
			t.Fatalf("默认选项未保留签名 %s 的验证结果", id)
		}
		if document.GetDigestResult(id) != nil || document.GetVerificationResult(id) != nil || document.GetVerificationError(id) != nil {
			t.Fatalf("跳过选项仍执行了签名 %s 的验证", id)
		}
		value := document.GetSignedValue(id)
		if value == nil || !bytes.Equal(value.Raw, original.GetSignedValue(id).Raw) {
			t.Fatalf("跳过验签未保留签名值 %s", id)
		}
		result, err := document.VerifySignature(t.Context(), id, nil)
		if err != nil || result == nil || result.Valid != original.GetVerificationResult(id).Valid {
			t.Fatalf("跳过打开时验签后，显式验签结果不一致: %+v, %v", result, err)
		}
		return true
	})
}

func TestSkipSignatureVerificationKeepsRelativeStructureChecks(t *testing.T) {
	data := legacyNumericSignaturesPackage(t, `<Signature ID="1" Type="Sign" BaseLoc="Sign_0/Signature.xml" Relative="2"/>`)
	ofd, err := NewOFD(data, Options{SkipSignatureVerification: true})
	if ofd != nil {
		defer ofd.Close()
	}
	if err == nil {
		t.Fatal("跳过验签不应忽略悬空的 Relative 引用")
	}
}
