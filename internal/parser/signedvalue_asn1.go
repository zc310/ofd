package parser

import (
	"encoding/asn1"
	"errors"
	"fmt"
	"slices"
	"time"
)

// ASN1Node 是 SignedValue.dat 的通用 ASN.1 节点，用于保留标准结构之外的
// 厂商扩展，避免解析未知字段时丢失原始内容。字节切片只读。
type ASN1Node struct {
	Class       int
	Tag         int
	Constructed bool
	Bytes       []byte
	FullBytes   []byte
	Children    []*ASN1Node
}

const (
	maxASN1Depth = 128
	maxASN1Nodes = 65536
)

var (
	errASN1DepthExceeded = errors.New("ASN.1 嵌套超过 128 层")
	errASN1NodesExceeded = errors.New("ASN.1 节点超过 65536 个")
	errASN1Sequence      = errors.New("不是 SEQUENCE")
	errASN1ChildLength   = errors.New("子节点长度无效")
	errASN1Integer       = errors.New("不是 INTEGER")
	errASN1TrailingData  = errors.New("存在尾随数据")
	errASN1Boolean       = errors.New("不是 BOOLEAN")
	errASN1OID           = errors.New("不是 OBJECT IDENTIFIER")
	errASN1StringType    = errors.New("类型错误，期望 tag")
	errASN1Octets        = errors.New("不是 OCTET STRING")
	errASN1BitString     = errors.New("不是 BIT STRING")
	errASN1Time          = errors.New("不是 GeneralizedTime")
)

func buildASN1Node(value asn1.RawValue) (*ASN1Node, error) {
	remaining := maxASN1Nodes
	return buildASN1NodeLimited(value, 1, &remaining)
}

func buildASN1NodeLimited(value asn1.RawValue, depth int, nodesLeft *int) (*ASN1Node, error) {
	if depth > maxASN1Depth {
		return nil, errASN1DepthExceeded
	}
	if *nodesLeft == 0 {
		return nil, errASN1NodesExceeded
	}
	*nodesLeft--
	node := &ASN1Node{
		Class:       value.Class,
		Tag:         value.Tag,
		Constructed: value.IsCompound,
		Bytes:       slices.Clip(value.Bytes),
		FullBytes:   slices.Clip(value.FullBytes),
	}
	if !value.IsCompound {
		return node, nil
	}
	rest := value.Bytes
	for len(rest) > 0 {
		var child asn1.RawValue
		remaining, err := asn1.Unmarshal(rest, &child)
		if err != nil {
			return nil, err
		}
		childNode, err := buildASN1NodeLimited(child, depth+1, nodesLeft)
		if err != nil {
			return nil, err
		}
		node.Children = append(node.Children, childNode)
		rest = remaining
	}
	return node, nil
}

func isUniversal(value asn1.RawValue, tag int) bool {
	return value.Class == asn1.ClassUniversal && value.Tag == tag
}

func signedValueSequence(value asn1.RawValue, field string) ([]asn1.RawValue, error) {
	if !isUniversal(value, asn1.TagSequence) {
		return nil, fmt.Errorf("%s %w", field, errASN1Sequence)
	}
	var result []asn1.RawValue
	rest := value.Bytes
	for len(rest) > 0 {
		var child asn1.RawValue
		remaining, err := asn1.Unmarshal(rest, &child)
		if err != nil {
			return nil, fmt.Errorf("%s 子节点解析失败: %w", field, err)
		}
		if len(remaining) >= len(rest) {
			return nil, fmt.Errorf("%s %w", field, errASN1ChildLength)
		}
		result = append(result, child)
		rest = remaining
	}
	return result, nil
}

func signedValueInt(value asn1.RawValue, field string) (int64, error) {
	if !isUniversal(value, asn1.TagInteger) {
		return 0, fmt.Errorf("%s %w", field, errASN1Integer)
	}
	var result int64
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return 0, fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return 0, fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return result, nil
}

func signedValueBool(value asn1.RawValue, field string) (bool, error) {
	if !isUniversal(value, asn1.TagBoolean) {
		return false, fmt.Errorf("%s %w", field, errASN1Boolean)
	}
	var result bool
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return false, fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return false, fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return result, nil
}

func signedValueOID(value asn1.RawValue, field string) (asn1.ObjectIdentifier, error) {
	if !isUniversal(value, asn1.TagOID) {
		return nil, fmt.Errorf("%s %w", field, errASN1OID)
	}
	var result asn1.ObjectIdentifier
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return nil, fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return nil, fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return result, nil
}

func signedValueString(value asn1.RawValue, tag int, field string) (string, error) {
	if !isUniversal(value, tag) {
		return "", fmt.Errorf("%s %w %d", field, errASN1StringType, tag)
	}
	var result string
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return "", fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return "", fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return result, nil
}

func signedValueOctets(value asn1.RawValue, field string) ([]byte, error) {
	if !isUniversal(value, asn1.TagOctetString) {
		return nil, fmt.Errorf("%s %w", field, errASN1Octets)
	}
	var result []byte
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return nil, fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return nil, fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return append([]byte(nil), result...), nil
}

func signedValueBitString(value asn1.RawValue, field string) (BitString, error) {
	if !isUniversal(value, asn1.TagBitString) {
		return BitString{}, fmt.Errorf("%s %w", field, errASN1BitString)
	}
	var result asn1.BitString
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return BitString{}, fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return BitString{}, fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return BitString{Bytes: append([]byte(nil), result.Bytes...), UnusedBits: len(result.Bytes)*8 - result.BitLength}, nil
}

func signedValueTime(value asn1.RawValue, field string) (time.Time, error) {
	if !isUniversal(value, asn1.TagGeneralizedTime) {
		return time.Time{}, fmt.Errorf("%s %w", field, errASN1Time)
	}
	var result time.Time
	if rest, err := asn1.Unmarshal(value.FullBytes, &result); err != nil || len(rest) != 0 {
		if err != nil {
			return time.Time{}, fmt.Errorf("%s 解析失败: %w", field, err)
		}
		return time.Time{}, fmt.Errorf("%s %w", field, errASN1TrailingData)
	}
	return result, nil
}
