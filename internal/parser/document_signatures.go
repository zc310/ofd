package parser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/securexml"
	"github.com/zc310/ofd/pkg/spec"
)

// Signatures 和 Signature 暂时保留内部名称，统一复用公开的签名索引声明。
type Signatures = spec.Signatures
type Signature = spec.SignatureRef

var (
	errInvalidSignatureID     = errors.New("普通签名标识不是合法 xs:ID")
	errEmptySignatureID       = errors.New("签名标识为空")
	errDuplicateSignatureID   = errors.New("签名标识重复")
	errSignatureRelativeIndex = errors.New("签名 Relative 悬空、循环或超过 32 层")
	errSignatureIDMismatch    = errors.New("签名 XML 的 ID 与列表不一致")
	errSignatureRelativeDepth = errors.New("签名 Relative 存在循环或超过深度上限")
	errMissingBaseSignature   = errors.New("基础签名不存在")
)

// legacyNumericSignatureID 仅兼容真实旧文档使用的非空 ASCII 十进制标识。
// 标识不转整数，避免丢失前导零或改变签名间的引用关系。
func legacyNumericSignatureID(value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

// ParseSigns 解析签名声明、签名值和印章外观，verify 控制是否同时验签。
func (p *Document) ParseSigns(file *spec.StLoc, verify bool) error {
	p.signs = make(map[string]*models.Signature)
	p.signedValues = make(map[string]*SignedValue)
	p.signedValueErrors = make(map[string]error)
	p.digestResults = make(map[string]*SignatureDigestResult)
	p.verificationResults = make(map[string]*SignatureVerificationResult)
	p.verificationErrors = make(map[string]error)
	p.seals = make(map[spec.StID][]*SealInfo)
	if file == nil {
		return nil
	}
	var err error
	var signatures Signatures
	dir := file.Dir()
	if err = p.FileCache.ReadXML(file.String(), &signatures); err != nil {
		// Signatures 在 OFD.xsd 中是可选部件。真实 OFD 存在声明了
		// DocBody/Signatures 却没有随包提供签名索引文件的情况，此时按未签名
		// 处理，与 SignedValue 缺失的既有策略一致，不中止普通文档解析。
		if errors.Is(err, os.ErrNotExist) {
			slog.Warn("签名索引文件不存在，按未签名处理", "file", file.String())
			return nil
		}
		return err
	}

	ids := map[string]string{}
	for _, body := range signatures.Signatures {
		if body.ID == "" {
			return errEmptySignatureID
		}
		if _, exists := ids[body.ID]; exists {
			return fmt.Errorf("%w: %s", errDuplicateSignatureID, body.ID)
		}
		ids[body.ID] = body.Relative
		if body.Type == spec.SigTypeSign && !securexml.ValidID(body.ID) {
			// GB/T 33190—2016 §18.1 表66 要求 xs:ID，但历史 Suwell 样例
			// 使用纯数字 ID。阅读时保留原值，不修改被签名的 XML；格式合法性
			// 仍由严格校验器检查，签名验证也不因兼容读取而跳过。
			if !legacyNumericSignatureID(body.ID) {
				return errInvalidSignatureID
			}
			slog.Warn("兼容读取非 xs:ID 的数字签名标识", "signature", body.ID, "file", file.String())
		}
	}
	for id := range ids {
		seen := map[string]bool{}
		for current := id; current != ""; current = ids[current] {
			if _, ok := ids[current]; !ok || seen[current] || len(seen) >= 32 {
				return errSignatureRelativeIndex
			}
			seen[current] = true
		}
	}
	// 保留全部单签名验证错误供 Relative 绑定使用，不重复执行同一次打开的验签。
	openVerificationErrors := make(map[string]error)
	for _, body := range signatures.Signatures {
		var sig models.Signature
		if body.Type == spec.SigTypeSign {
			data, readErr := readDigitalEntry(p.FileCache, body.BaseLoc.Resolve(dir).String())
			if readErr != nil {
				return readErr
			}
			if err := securexml.Decode(context.Background(), data, "Signature", &sig); err != nil {
				return err
			}
		} else {
			if err = p.FileCache.ReadXML(body.BaseLoc.Resolve(dir).String(), &sig); err != nil {
				return err
			}
		}
		seDir := body.BaseLoc.Resolve(dir).Dir()
		if sig.ID != "" && sig.ID != body.ID {
			return errSignatureIDMismatch
		}
		sig.Type, sig.Relative, sig.FilePath = body.Type, body.Relative, strings.TrimPrefix(body.BaseLoc.Resolve(dir).String(), "/")
		p.signs[body.ID] = &sig
		var signedValue *SignedValue
		if sig.SignedValue != "" {
			signedValuePath := sig.SignedValue.Resolve(seDir).String()
			var signedValueBytes []byte
			if body.Type == spec.SigTypeSign {
				signedValueBytes, err = readDigitalEntry(p.FileCache, signedValuePath)
			} else {
				signedValueBytes, err = p.FileCache.Read(signedValuePath)
			}
			if err != nil {
				// 签名值属于签名扩展数据。文件缺失只影响当前签名，不能中止普通文档解析。
				signedValueErr := fmt.Errorf("%s: 读取签名值失败: %w", signedValuePath, err)
				p.signedValueErrors[body.ID] = signedValueErr
				slog.Warn("读取签名值失败", "signature", body.ID, "file", signedValuePath, "error", err)
			} else if body.Type == spec.SigTypeSign {
				format := "CMS SignedData"
				if sig.SignedInfo.SignatureMethod == sm2WithSM3OID {
					format = "GB/T 35275 SignedData"
				}
				signedValue = &SignedValue{Raw: signedValueBytes, Format: format}
				p.signedValues[body.ID] = signedValue
			} else if signedValue, err = ParseSignedValue(signedValueBytes); err != nil {
				// SignedValue 是二进制扩展点。非 ASN.1 生产者数据继续保持历史兼容，
				// 同时将解析错误保存下来供调用方查看。
				signedValue = &SignedValue{
					Raw:    append([]byte(nil), signedValueBytes...),
					Format: "unknown",
				}
				p.signedValues[body.ID] = signedValue
				p.signedValueErrors[body.ID] = fmt.Errorf("%s: %w", signedValuePath, err)
				slog.Warn("解析签名值失败", "file", signedValuePath, "error", err)
			} else {
				p.signedValues[body.ID] = signedValue
			}
		}
		if verify {
			signaturePath := body.BaseLoc.Resolve(dir).String()
			verification, digest, verificationErr := verifyDocumentSignature(context.Background(), p.FileCache, &sig, signedValue, nil, signaturePath)
			if digest == nil {
				// 签名值或算法不可验证时，仍保留独立的引用摘要诊断。
				var digestErr error
				digest, digestErr = VerifySignatureDigest(p.FileCache, signaturePath, &sig, signedValue)
				if digestErr != nil {
					slog.Warn("校验签名摘要失败", "signature", body.ID, "error", digestErr)
				}
			}
			if digest != nil {
				p.digestResults[body.ID] = digest
			}
			if verificationErr != nil {
				openVerificationErrors[body.ID] = verificationErr
				if signedValue != nil && (signedValue.SES != nil || body.Type == spec.SigTypeSign) {
					p.verificationErrors[body.ID] = verificationErr
					slog.Warn("验证签名失败", "signature", body.ID, "error", verificationErr)
				}
			} else if verification != nil {
				p.verificationResults[body.ID] = verification
			}
		}
		p.loadSeals(body.ID, &sig, seDir, signedValue)
	}
	if !verify {
		return nil
	}
	resolved := make(map[string]bool)
	for id, signature := range p.signs {
		if signature.Relative != "" {
			result, err := p.bindOpenedSignature(id, openVerificationErrors, resolved)
			if err != nil {
				p.verificationErrors[id] = err
			} else {
				p.verificationResults[id] = result
			}
		}
	}
	return nil
}

// 签名链结构已检查过悬空、循环及深度；这里只绑定本次打开时的单签名结果。
func (p *Document) bindOpenedSignature(id string, verificationErrors map[string]error, resolved map[string]bool) (*SignatureVerificationResult, error) {
	result, err := p.verificationResults[id], verificationErrors[id]
	if err != nil || resolved[id] {
		return result, err
	}
	resolved[id] = true
	if relative := p.signs[id].Relative; relative != "" {
		base, baseErr := p.bindOpenedSignature(relative, verificationErrors, resolved)
		bindRelativeSignature(result, base, relative, baseErr)
	}
	return result, nil
}

// VerifySignature 连同 Relative 指定的基础签名验证，最多递归 32 层。
func (p *Document) VerifySignature(ctx context.Context, id string, options *SignatureVerificationOptions) (*SignatureVerificationResult, error) {
	return p.verifySignature(ctx, id, options, map[string]bool{})
}

func (p *Document) verifySignature(ctx context.Context, id string, options *SignatureVerificationOptions, seen map[string]bool) (*SignatureVerificationResult, error) {
	if seen[id] || len(seen) >= 32 {
		return nil, errSignatureRelativeDepth
	}
	seen[id] = true
	defer delete(seen, id)
	signature := p.GetSignature(id)
	if signature == nil {
		return nil, fmt.Errorf("%w: %s", errMissingBaseSignature, id)
	}
	result, err := VerifyDocumentSignature(ctx, p.FileCache, signature, p.GetSignedValue(id), options)
	if err != nil {
		return nil, err
	}
	if signature.Relative != "" {
		base, err := p.verifySignature(ctx, signature.Relative, options, seen)
		bindRelativeSignature(result, base, signature.Relative, err)
	}
	return result, nil
}

func bindRelativeSignature(result, base *SignatureVerificationResult, relative string, err error) {
	switch {
	case err != nil:
		result.Validation.set("signature.relative", "invalid", err.Error())
	case !base.FullyValid():
		result.Validation.set("signature.relative", base.Validation.Status, "基础签名未完整通过验证: "+relative)
	default:
		result.Validation.check("signature.relative", nil)
	}
}

// ForEachSignedValue 遍历已解析的签名值。
// 回调返回 false 时停止遍历。
func (p *Document) ForEachSignedValue(fn func(id string, value *SignedValue) bool) {
	if p == nil || fn == nil {
		return
	}
	p.signatureMu.RLock()
	values := snapshotEntries(p.signedValues)
	p.signatureMu.RUnlock()
	for _, item := range values {
		if !fn(item.id, item.value) {
			return
		}
	}
}

// ForEachSignature 遍历当前文档的签名。回调返回 false 时停止遍历。
func (p *Document) ForEachSignature(fn func(id string, signature *models.Signature) bool) {
	if p == nil || fn == nil {
		return
	}
	p.signatureMu.RLock()
	signatures := snapshotEntries(p.signs)
	p.signatureMu.RUnlock()
	for _, item := range signatures {
		if !fn(item.id, item.value) {
			return
		}
	}
}

// SignedValuesSnapshot 返回签名值的快照。
func (p *Document) SignedValuesSnapshot() map[string]*SignedValue {
	result := make(map[string]*SignedValue)
	p.ForEachSignedValue(func(id string, value *SignedValue) bool {
		result[id] = value
		return true
	})
	return result
}

// SetVerificationResult 保存签名验证结果。
func (p *Document) SetVerificationResult(id string, value *SignatureVerificationResult) {
	p.signatureMu.Lock()
	defer p.signatureMu.Unlock()
	if p.verificationResults == nil {
		p.verificationResults = make(map[string]*SignatureVerificationResult)
	}
	p.verificationResults[id] = value
}

// DeleteVerificationResult 删除签名验证结果。
func (p *Document) DeleteVerificationResult(id string) {
	p.signatureMu.Lock()
	defer p.signatureMu.Unlock()
	delete(p.verificationResults, id)
}

// SetVerificationError 保存签名验证错误。
func (p *Document) SetVerificationError(id string, err error) {
	p.signatureMu.Lock()
	defer p.signatureMu.Unlock()
	if p.verificationErrors == nil {
		p.verificationErrors = make(map[string]error)
	}
	p.verificationErrors[id] = err
}

// DeleteVerificationError 删除签名验证错误。
func (p *Document) DeleteVerificationError(id string) {
	p.signatureMu.Lock()
	defer p.signatureMu.Unlock()
	delete(p.verificationErrors, id)
}

// GetSignature 返回指定签名。
func (p *Document) GetSignature(id string) *models.Signature {
	p.signatureMu.RLock()
	defer p.signatureMu.RUnlock()
	return p.signs[id]
}

// GetSignedValue 返回指定签名的解析值。
func (p *Document) GetSignedValue(id string) *SignedValue {
	p.signatureMu.RLock()
	defer p.signatureMu.RUnlock()
	return p.signedValues[id]
}

// GetSignedValueError 返回指定签名值的解析错误。
func (p *Document) GetSignedValueError(id string) error {
	p.signatureMu.RLock()
	defer p.signatureMu.RUnlock()
	return p.signedValueErrors[id]
}

// GetDigestResult 返回指定签名的摘要校验结果。
func (p *Document) GetDigestResult(id string) *SignatureDigestResult {
	p.signatureMu.RLock()
	defer p.signatureMu.RUnlock()
	return p.digestResults[id]
}

// GetVerificationResult 返回指定签名的验证结果。
func (p *Document) GetVerificationResult(id string) *SignatureVerificationResult {
	p.signatureMu.RLock()
	defer p.signatureMu.RUnlock()
	return p.verificationResults[id]
}

// GetVerificationError 返回指定签名的验证错误。
func (p *Document) GetVerificationError(id string) error {
	p.signatureMu.RLock()
	defer p.signatureMu.RUnlock()
	return p.verificationErrors[id]
}
