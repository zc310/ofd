package main

import (
	"math"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

// documentSignatures 是后台构建、发布后只读的签名清单。
// byPage 只收纳页码和可见边界都有效的签章，供页面热区直接使用。
type documentSignatures struct {
	infos  []signatureInfo
	byPage map[int][]pageSeal
}

// signatureInfo 保留签名声明和打开文档时已有的摘要/验签结果。
// 这些结果是解析时快照，不表示界面重新执行过验签。
type signatureInfo struct {
	Scope             int
	ID                string
	Provider          string
	Company           string
	Version           string
	Method            string
	Date              string
	HasDigest         bool
	DigestValid       bool
	DigestMethod      string
	HasVerification   bool
	Verified          bool
	Trusted           bool
	TrustChecked      bool
	VerificationError string
	ValidationStatus  string
	Checks            []signatureCheck
	Stamps            []signatureStamp
}

type signatureCheck struct {
	Code    string
	Status  string
	Message string
}

// signatureStamp 描述签名关联的一个签章位置。
type signatureStamp struct {
	ID              string
	Page            int
	Boundary        signatureBox
	VisibleBoundary signatureBox
	HasSeal         bool
	SealType        string
}

// signatureBox 使用页面毫米坐标；零值表示未声明或无效。
type signatureBox struct {
	X, Y, Width, Height float64
}

func (b signatureBox) valid() bool {
	return validPositive(b.Width) && validPositive(b.Height) && finiteGeometry(b.X) && finiteGeometry(b.Y)
}

// pageSeal 是页面热区使用的签名和签章副本，避免场景缓存持有解析器对象。
type pageSeal struct {
	Info  signatureInfo
	Stamp signatureStamp
}

func (s pageSeal) key() string {
	return s.Info.ID + "\x00" + s.Stamp.ID
}

func (i signatureInfo) label() string {
	if i.Provider != "" {
		return i.Provider
	}
	if i.Company != "" {
		return i.Company
	}
	if i.ID != "" {
		return "签名 " + i.ID
	}
	return "签名"
}

func (s pageSeal) stampIndex() int {
	for index := range s.Info.Stamps {
		if s.Info.Stamps[index].ID == s.Stamp.ID {
			return index
		}
	}
	return -1
}

func (s pageSeal) label() string {
	if s.Info.Provider != "" {
		return s.Info.Provider
	}
	if s.Info.Company != "" {
		return s.Info.Company
	}
	if s.Info.ID != "" {
		return "签名 " + s.Info.ID
	}
	return "签名"
}

// readSignatures 在页面索引建立后读取签名；解析器已在打开时完成可用的摘要和验签。
func (m *documentModel) readSignatures() *documentSignatures {
	model := &documentSignatures{byPage: make(map[int][]pageSeal)}
	for scope, document := range m.documents {
		if document == nil {
			continue
		}
		document.ForEachSignature(func(id string, signature *models.Signature) bool {
			if signature == nil {
				return true
			}
			info := signatureInfo{
				Scope:    scope,
				ID:       id,
				Provider: signature.SignedInfo.Provider.ProviderName,
				Company:  signature.SignedInfo.Provider.Company,
				Version:  signature.SignedInfo.Provider.Version,
				Method:   signature.SignedInfo.SignatureMethod,
				Date:     signature.SignedInfo.SignatureDateTime,
			}
			if digest := document.GetDigestResult(id); digest != nil {
				info.HasDigest, info.DigestValid, info.DigestMethod = true, digest.Valid, digest.Method
			}
			if verification := document.GetVerificationResult(id); verification != nil {
				info.HasVerification, info.Verified = true, verification.Valid
				info.Trusted, info.TrustChecked = verification.Trusted, verification.TrustChecked
				if validation := verification.Validation; validation != nil {
					info.ValidationStatus = validation.Status
					for _, check := range validation.Checks {
						info.Checks = append(info.Checks, signatureCheck{Code: check.Code, Status: check.Status, Message: check.Message})
					}
				}
			}
			if verificationErr := document.GetVerificationError(id); verificationErr != nil {
				info.VerificationError = verificationErr.Error()
			}
			for _, annot := range signature.SignedInfo.StampAnnot {
				if annot == nil {
					continue
				}
				stamp := signatureStamp{
					ID:              annot.ID,
					Page:            -1,
					Boundary:        signatureBoxFromSpec(annot.Boundary),
					VisibleBoundary: signatureVisibleBoundary(annot),
				}
				if index, ok := m.pageIndexes[document][spec.StID(annot.PageRef)]; ok {
					stamp.Page = index
				}
				for _, seal := range document.GetSeals(spec.StID(annot.PageRef)) {
					if seal == nil || seal.StampAnnot == nil || seal.SealData == nil {
						continue
					}
					if seal.StampAnnot.ID == annot.ID {
						stamp.HasSeal, stamp.SealType = true, seal.SealData.FileType
						break
					}
				}
				info.Stamps = append(info.Stamps, stamp)
			}
			model.infos = append(model.infos, info)
			return true
		})
	}
	for infoIndex := range model.infos {
		info := &model.infos[infoIndex]
		for stampIndex := range info.Stamps {
			stamp := &info.Stamps[stampIndex]
			if stamp.Page < 0 || !stamp.VisibleBoundary.valid() {
				continue
			}
			model.byPage[stamp.Page] = append(model.byPage[stamp.Page], pageSeal{Info: *info, Stamp: *stamp})
		}
	}
	return model
}

// signatureVisibleBoundary 与渲染器的 sealClipBox 一致：Clip 相对印章盒左上角，
// 先夹回盒内，再转为页面坐标；缺省或无效 Clip 按整枚印章处理。
func signatureVisibleBoundary(annot *spec.StampAnnot) signatureBox {
	box, clip := annot.Boundary, annot.Clip
	if box.Width > 0 && box.Height > 0 && clip.Width > 0 && clip.Height > 0 &&
		box.IsFinite() && clip.IsFinite() {
		x0, y0 := math.Max(clip.X, 0), math.Max(clip.Y, 0)
		x1 := math.Min(clip.X+clip.Width, box.Width)
		y1 := math.Min(clip.Y+clip.Height, box.Height)
		if x1 > x0 && y1 > y0 {
			return signatureBox{X: box.X + x0, Y: box.Y + y0, Width: x1 - x0, Height: y1 - y0}
		}
	}
	return signatureBoxFromSpec(box)
}

func signatureBoxFromSpec(box spec.StBox) signatureBox {
	if !box.IsFinite() {
		return signatureBox{}
	}
	return signatureBox{X: box.X, Y: box.Y, Width: box.Width, Height: box.Height}
}

// signatureMethodLabel 把常见签名/摘要算法 OID 显示为易读名称。
func signatureMethodLabel(method string) string {
	switch method {
	case "1.2.156.10197.1.501":
		return "SM2"
	case "1.2.156.10197.1.401":
		return "SM3"
	case "1.3.14.3.2.26":
		return "SHA1"
	case "1.2.840.113549.2.5":
		return "MD5"
	case "2.16.840.1.101.3.4.2.1":
		return "SHA256"
	default:
		return method
	}
}

func signatureCheckLabel(code string) string {
	switch code {
	case "ses.format":
		return "签章格式"
	case "ses.extensions":
		return "签章扩展"
	case "seal.signature":
		return "印章签名"
	case "signer.signature":
		return "签章签名"
	case "signer.authorization":
		return "用章授权"
	case "seal.validity":
		return "印章有效期"
	case "signing.time":
		return "签章时间"
	case "seal.certificate_usage":
		return "制章者证书用途"
	case "signer.certificate_usage":
		return "签章者证书用途"
	case "certificates.trust":
		return "证书信任链"
	case "certificates.revocation":
		return "证书吊销状态"
	case "seal.status":
		return "印章状态"
	case "timestamp":
		return "时间戳"
	case "timestamp.signing_time":
		return "时间戳时刻的签章者证书"
	case "document.integrity":
		return "文档完整性"
	default:
		return "验证项目"
	}
}

func signatureCheckStatusLabel(status string) string {
	switch status {
	case "valid":
		return "通过"
	case "invalid":
		return "失败"
	case "incomplete":
		return "未完成"
	case "not_applicable":
		return "不适用"
	default:
		return "未完成"
	}
}

// signatureValidationLabel 只描述解析时快照，不能替代重新验签。
func signatureValidationLabel(status string) string {
	switch status {
	case "valid":
		return "完整验证通过"
	case "invalid":
		return "完整验证失败"
	default:
		return "完整验证未完成"
	}
}

// signatureSealBounds 返回用于定位的可见边界；无效时返回原始边界。
func (s signatureStamp) bounds() signatureBox {
	if s.VisibleBoundary.valid() {
		return s.VisibleBoundary
	}
	return s.Boundary
}

// signatureSealPage 返回可定位的页面；页码无效时返回 false。
func (s signatureStamp) page(total int) (int, bool) {
	return s.Page, s.Page >= 0 && s.Page < total && s.bounds().valid()
}
