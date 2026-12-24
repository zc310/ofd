package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/zc310/ofd/internal/reader/preview"
	"github.com/zc310/ofd/pkg/spec"
)

const (
	maxSealBytes      = 8 << 20
	sealPreviewEdge   = 2048
	sealThumbnailEdge = 256
)

var (
	errSealMissing   = viewerError("签章数据不存在")
	errSealTooLarge  = viewerError("印章数据超过大小限制")
	errSealType      = viewerError("暂不支持该印章格式")
	errSealScope     = viewerError("签名作用域超出范围")
	errSealDocument  = viewerError("签名所属文档为空")
	errSealSignature = viewerError("签名不存在")
	errSealIndex     = viewerError("签章索引超出范围")
	errSealEmpty     = viewerError("签章为空")
	errSealMixed     = viewerError("印章请求不能与其他请求组合")
)

type sealRequest struct {
	scope       int
	signatureID string
	stampIndex  int
	thumbnail   bool
}

type sealResult struct {
	image image.Image
	err   error
}

// sealImage 在文档 worker 内读取印章并解码；OFD 印章只渲染子文档第一页。
// 返回图像不代表验签通过，访问权限由解析器的文档视图负责。
func (m *documentModel) sealImage(ctx context.Context, req sealRequest) sealResult {
	if m == nil || m.ofd == nil {
		return sealResult{err: errNoDocument}
	}
	if err := ctx.Err(); err != nil {
		return sealResult{err: err}
	}
	if req.scope < 0 || req.scope >= len(m.ofd.Documents) {
		return sealResult{err: fmt.Errorf("%w: %d", errSealScope, req.scope)}
	}
	document := m.ofd.Documents[req.scope]
	if document == nil {
		return sealResult{err: errSealDocument}
	}
	signature := document.GetSignature(req.signatureID)
	if signature == nil {
		return sealResult{err: fmt.Errorf("%w: %s", errSealSignature, req.signatureID)}
	}
	if req.stampIndex < 0 || req.stampIndex >= len(signature.SignedInfo.StampAnnot) {
		return sealResult{err: fmt.Errorf("%w: %d", errSealIndex, req.stampIndex)}
	}
	annot := signature.SignedInfo.StampAnnot[req.stampIndex]
	if annot == nil {
		return sealResult{err: errSealEmpty}
	}
	var data []byte
	var kind string
	for _, seal := range document.GetSeals(spec.StID(annot.PageRef)) {
		if seal == nil || seal.StampAnnot == nil || seal.SealData == nil {
			continue
		}
		if seal.StampAnnot.ID == annot.ID {
			data, kind = seal.SealData.Data, seal.SealData.FileType
			break
		}
	}
	if len(data) == 0 {
		return sealResult{err: errSealMissing}
	}
	if len(data) > maxSealBytes {
		return sealResult{err: errSealTooLarge}
	}
	if err := ctx.Err(); err != nil {
		return sealResult{err: err}
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "png", "jpg", "jpeg":
		img, _, err := image.Decode(bytes.NewReader(data))
		return sealResult{image: img, err: err}
	case "ofd":
		edge := sealPreviewEdge
		if req.thumbnail {
			edge = sealThumbnailEdge
		}
		encoded, err := preview.OFDSeal(ctx, data, edge)
		if err != nil {
			return sealResult{err: err}
		}
		img, _, err := image.Decode(bytes.NewReader(encoded))
		return sealResult{image: img, err: err}
	default:
		return sealResult{err: errSealType}
	}
}
