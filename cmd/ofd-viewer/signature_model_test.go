package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/pkg/spec"
)

func TestSignatureVisibleBoundaryMatchesRenderClip(t *testing.T) {
	tests := []struct {
		name string
		box  spec.StBox
		clip spec.StBox
		want signatureBox
	}{
		{"整枚", spec.StBox{X: 170, Y: 128.5, Width: 40, Height: 40}, spec.StBox{}, signatureBox{X: 170, Y: 128.5, Width: 40, Height: 40}},
		{"左侧", spec.StBox{X: 202, Y: 128.5, Width: 40, Height: 40}, spec.StBox{X: 0, Y: 0, Width: 8, Height: 40}, signatureBox{X: 202, Y: 128.5, Width: 8, Height: 40}},
		{"中间", spec.StBox{X: 186, Y: 128.5, Width: 40, Height: 40}, spec.StBox{X: 16, Y: 0, Width: 8, Height: 40}, signatureBox{X: 202, Y: 128.5, Width: 8, Height: 40}},
		{"底部", spec.StBox{X: 85, Y: 277, Width: 40, Height: 40}, spec.StBox{X: 0, Y: 12, Width: 40, Height: 8}, signatureBox{X: 85, Y: 289, Width: 40, Height: 8}},
		{"越界夹回", spec.StBox{X: 10, Y: 20, Width: 40, Height: 40}, spec.StBox{X: -5, Y: 30, Width: 20, Height: 20}, signatureBox{X: 10, Y: 50, Width: 15, Height: 10}},
		{"完全在盒外", spec.StBox{X: 10, Y: 20, Width: 40, Height: 40}, spec.StBox{X: 50, Y: 0, Width: 8, Height: 40}, signatureBox{X: 10, Y: 20, Width: 40, Height: 40}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			annot := &spec.StampAnnot{Boundary: test.box, Clip: test.clip}
			if got := signatureVisibleBoundary(annot); got != test.want {
				t.Fatalf("可见边界 = %+v，期望 %+v", got, test.want)
			}
		})
	}
}

func TestSignatureModelIndexesStampsByPage(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	files := map[string]string{
		"OFD.xml":            `<OFD Version="1.0"><DocBody><DocRoot>Doc/Document.xml</DocRoot><Signatures>Doc/Signatures.xml</Signatures></DocBody></OFD>`,
		"Doc/Document.xml":   `<Document><CommonData><PageArea><PhysicalBox>0 0 210 297</PhysicalBox></PageArea></CommonData><Pages><Page ID="1" BaseLoc="Page.xml"/><Page ID="2" BaseLoc="Page2.xml"/></Pages></Document>`,
		"Doc/Page.xml":       `<Page><Content><Layer ID="2"/></Content></Page>`,
		"Doc/Page2.xml":      `<Page><Content><Layer ID="3"/></Content></Page>`,
		"Doc/Signatures.xml": `<Signatures><Signature ID="s1" BaseLoc="Signature.xml"/></Signatures>`,
		"Doc/Signature.xml": `<Signature><SignedInfo><Provider ProviderName="test"/>
<StampAnnot ID="whole" PageRef="1" Boundary="170 128.5 40 40"/>
<StampAnnot ID="left" PageRef="1" Boundary="202 128.5 40 40" Clip="0 0 8 40"/>
<StampAnnot ID="second" PageRef="2" Boundary="10 20 30 30"/>
<StampAnnot ID="bad" PageRef="99" Boundary="10 20 30 30"/>
</SignedInfo></Signature>`,
	}
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	model, err := openDocumentInput("signature.ofd", data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer model.close()
	if model.signatures == nil || len(model.signatures.infos) != 1 {
		t.Fatalf("签名清单缺失: %+v", model.signatures)
	}
	info := model.signatures.infos[0]
	if info.Provider != "test" || len(info.Stamps) != 4 {
		t.Fatalf("签名声明不正确: %+v", info)
	}
	if got := model.signatures.byPage[0]; len(got) != 2 {
		t.Fatalf("第 1 页签章 = %d，期望 2", len(got))
	}
	if got := model.signatures.byPage[1]; len(got) != 1 || got[0].Stamp.ID != "second" {
		t.Fatalf("第 2 页签章 = %+v", got)
	}
	for _, stamp := range info.Stamps {
		if stamp.ID == "left" && (stamp.VisibleBoundary.Width != 8 || stamp.VisibleBoundary.X != 202) {
			t.Fatalf("裁剪后的可见边界不正确: %+v", stamp)
		}
		if stamp.ID == "bad" && stamp.Page != -1 {
			t.Fatalf("无效页码不应映射: %+v", stamp)
		}
	}
}

func TestSignatureModelReadsSignedFixture(t *testing.T) {
	path := filepath.Join("../../testdata/ofdrw", "999.ofd")
	model, err := openDocument(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少签章样例 %s", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer model.close()
	if model.signatures == nil || len(model.signatures.infos) != 1 {
		t.Fatalf("999.ofd 签名清单 = %+v", model.signatures)
	}
	info := model.signatures.infos[0]
	if info.Provider != "KingGrid" || len(info.Stamps) != 1 {
		t.Fatalf("999.ofd 签名声明不正确: %+v", info)
	}
	stamp := info.Stamps[0]
	if stamp.Page != 0 || !stamp.HasSeal || !stamp.VisibleBoundary.valid() {
		t.Fatalf("999.ofd 签章位置不正确: %+v", stamp)
	}
	if seals := model.signatures.byPage[0]; len(seals) != 1 || seals[0].Stamp.ID != stamp.ID {
		t.Fatalf("999.ofd 页面签章索引不正确: %+v", seals)
	}
	if page, ok := stamp.page(len(model.pages)); !ok || page != 0 {
		t.Fatalf("签章页码 = %d, %v，期望 0", page, ok)
	}
}

func TestSealImageReadsSignedFixture(t *testing.T) {
	path := filepath.Join("../../testdata/ofdrw", "999.ofd")
	model, err := openDocument(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少签章样例 %s", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer model.close()
	result := model.sealImage(context.Background(), sealRequest{scope: 0, signatureID: "1", stampIndex: 0, thumbnail: true})
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.image == nil || result.image.Bounds().Empty() {
		t.Fatalf("印章图像为空: %+v", result.image)
	}
	bad := model.sealImage(context.Background(), sealRequest{scope: 0, signatureID: "missing", stampIndex: 0})
	if bad.err == nil {
		t.Fatal("不存在的签名不应返回印章")
	}
}
