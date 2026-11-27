package parser

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/ses"
	"github.com/zc310/ofd/internal/signeddata"
	"github.com/zc310/ofd/pkg/spec"
)

type countedParserSource struct {
	pkg       *container.Package
	reads     map[string]int
	overrides map[string][]byte
}

func (s *countedParserSource) OFDPackage() (*container.Package, error) {
	return container.NewVirtual(s.pkg.Entries(), func(name string) (io.ReadCloser, error) {
		s.reads[name]++
		if data, ok := s.overrides[name]; ok {
			return io.NopCloser(bytes.NewReader(data)), nil
		}
		return s.pkg.Open(name)
	}, nil)
}

func openCountedParser(t *testing.T, data []byte) (*OFD, *countedParserSource) {
	t.Helper()
	pkg, err := container.OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pkg.Close() })
	source := &countedParserSource{pkg: pkg, reads: make(map[string]int), overrides: make(map[string][]byte)}
	ofd, err := NewOFD(source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ofd.Close() })
	return ofd, source
}

func TestOpenSESSignatureReadsReferencesAndSignedValueOnce(t *testing.T) {
	filename := filepath.Join("..", "..", "testdata", "ofdrw", "999.ofd")
	data, err := os.ReadFile(filename)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少签章样例 %s", filename)
	}
	if err != nil {
		t.Fatal(err)
	}
	ofd, source := openCountedParser(t, data)
	doc := ofd.Documents[0]
	signaturesPath := ofd.DocBodies[0].Signatures
	var signatures Signatures
	if err := source.pkg.ReadXML(signaturesPath.String(), &signatures); err != nil {
		t.Fatal(err)
	}
	locations := make(map[string]string)
	for _, ref := range signatures.Signatures {
		locations[ref.ID] = ref.BaseLoc.Resolve(signaturesPath.Dir()).String()
	}
	pagePath := strings.TrimPrefix(doc.Document.Pages.Pages[0].BaseLoc.Resolve(doc.BaseLoc).String(), "/")
	if got := source.reads[pagePath]; got != 1 {
		t.Fatalf("页面引用读取次数 = %d，期望 1", got)
	}
	for id, sig := range doc.signs {
		name := strings.TrimPrefix(sig.SignedValue.Resolve(spec.StLoc(sig.FilePath).Dir()).String(), "/")
		if got := source.reads[name]; got != 1 {
			t.Fatalf("签名 %s 的签名值读取次数 = %d，期望 1", id, got)
		}
		if len(doc.seals) == 0 || doc.digestResults[id] == nil || !doc.digestResults[id].Valid {
			t.Fatal("复用数据改变了印章外观或摘要结果")
		}
		expected, err := VerifySignatureDigest(source.pkg, locations[id], sig, doc.GetSignedValue(id))
		if err != nil || !reflect.DeepEqual(doc.GetDigestResult(id), expected) {
			t.Fatalf("打开时的摘要诊断与独立计算不同：%+v，%v", expected, err)
		}
		source.overrides[pagePath] = []byte("changed reference")
		result, err := doc.VerifySignature(t.Context(), id, nil)
		if err != nil {
			t.Fatal(err)
		}
		requireSignatureCheck(t, result, "document.integrity", "invalid")
		if got := source.reads[pagePath]; got != 2 {
			t.Fatalf("显式验签未重新读取页面引用：%d", got)
		}
	}
}

func digitalRelativeSignaturesPackage(t *testing.T, baseState string) []byte {
	t.Helper()
	now := time.Now().Add(-time.Minute)
	key, _, cert, err := ses.NewSelfSignedCertificate("parser test", "OFD test", now)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Doc_0/Signs/Signatures.xml": `<Signatures xmlns="http://www.ofdspec.org/2016"><Signature ID="s2" Type="Sign" Relative="s1" BaseLoc="s2.xml"/><Signature ID="s1" Type="Sign" BaseLoc="s1.xml"/></Signatures>`,
	}
	for _, id := range []string{"s1", "s2"} {
		payload := "payload-" + id
		sum := sha256.Sum256([]byte(payload))
		data := fmt.Sprintf(`<Signature xmlns="http://www.ofdspec.org/2016" ID="%s"><SignedInfo><Provider ProviderName="test" Version="1"/><SignatureMethod>1.2.156.10197.1.501</SignatureMethod><References CheckMethod="SHA256"><Reference FileRef="/Payload/%s.bin"><CheckValue>%s</CheckValue></Reference></References></SignedInfo><SignedValue>%s.dat</SignedValue></Signature>`,
			id, id, base64.StdEncoding.EncodeToString(sum[:]), id)
		value, err := signeddata.Create([]byte(data), cert, key, signeddata.Options{Time: now})
		if err != nil {
			t.Fatal(err)
		}
		if baseState == "invalid_value" && id == "s1" {
			value = []byte("invalid signature")
		}
		files["Doc_0/Signs/"+id+".xml"] = data
		files["Doc_0/Signs/"+id+".dat"] = string(value)
		files["Payload/"+id+".bin"] = payload
	}
	if baseState == "missing_value" {
		delete(files, "Doc_0/Signs/s1.dat")
	}
	return signaturesPackage(t, files)
}

func TestOpenDigitalRelativeSignaturesReuseOnlyCurrentVerification(t *testing.T) {
	for _, baseState := range []string{"valid", "invalid_value", "missing_value"} {
		t.Run(baseState, func(t *testing.T) {
			ofd, source := openCountedParser(t, digitalRelativeSignaturesPackage(t, baseState))
			doc := ofd.Documents[0]
			for _, id := range []string{"s1", "s2"} {
				wantValueReads := 1
				if id == "s1" && baseState == "missing_value" {
					wantValueReads = 0
				}
				if source.reads["Payload/"+id+".bin"] != 1 || source.reads["Doc_0/Signs/"+id+".dat"] != wantValueReads {
					t.Fatalf("签名 %s 的引用或签名值重复读取：%v", id, source.reads)
				}
				digest := doc.GetDigestResult(id)
				if digest == nil || !digest.Valid {
					t.Fatalf("签名 %s 的摘要结果未保留：%+v", id, digest)
				}
				expected, err := VerifySignatureDigest(source.pkg, "/Doc_0/Signs/"+id+".xml", doc.GetSignature(id), nil)
				if err != nil || !reflect.DeepEqual(digest, expected) {
					t.Fatalf("签名 %s 的摘要诊断与独立计算不同：%+v，%v", id, expected, err)
				}
			}
			opened := doc.GetVerificationResult("s2")
			explicit, err := doc.VerifySignature(t.Context(), "s2", nil)
			if err != nil {
				t.Fatal(err)
			}
			if opened == nil || !reflect.DeepEqual(opened.Validation, explicit.Validation) {
				t.Fatalf("打开与显式验签的 Relative 结论不同：%+v，%+v", opened, explicit)
			}
			source.overrides["Payload/s2.bin"] = []byte("tampered")
			changed, err := doc.VerifySignature(t.Context(), "s2", nil)
			if err != nil {
				t.Fatal(err)
			}
			requireSignatureCheck(t, changed, "document.integrity", "invalid")
			if !doc.GetDigestResult("s2").Valid {
				t.Fatal("显式验签修改了打开时的摘要快照")
			}
		})
	}
}

func requireSignatureCheck(t *testing.T, result *SignatureVerificationResult, code, status string) {
	t.Helper()
	if result != nil && result.Validation != nil {
		for _, check := range result.Validation.Checks {
			if check.Code == code && check.Status == status {
				return
			}
		}
	}
	t.Fatalf("未找到检查 %s=%s：%+v", code, status, result)
}
