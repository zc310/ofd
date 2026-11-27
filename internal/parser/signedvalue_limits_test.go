package parser

import (
	"bytes"
	"encoding/asn1"
	"errors"
	"testing"
)

func nestedSignedValue(tb testing.TB, depth int) []byte {
	tb.Helper()
	data := []byte{2, 1, 1}
	for range depth - 1 {
		data = compoundSignedValue(tb, data)
	}
	return data
}

func compoundSignedValue(tb testing.TB, children []byte) []byte {
	tb.Helper()
	data, err := asn1.Marshal(asn1.RawValue{Tag: asn1.TagSequence, IsCompound: true, Bytes: children})
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func TestSignedValueASN1Limits(t *testing.T) {
	for _, test := range []struct {
		name string
		data []byte
		err  error
	}{
		{"depth_at_limit", nestedSignedValue(t, maxASN1Depth), nil},
		{"depth_over_limit", nestedSignedValue(t, maxASN1Depth+1), errASN1DepthExceeded},
		{"nodes_at_limit", compoundSignedValue(t, bytes.Repeat([]byte{2, 1, 1}, maxASN1Nodes-1)), nil},
		{"nodes_over_limit", compoundSignedValue(t, bytes.Repeat([]byte{2, 1, 1}, maxASN1Nodes)), errASN1NodesExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			value, err := ParseSignedValue(test.data)
			if !errors.Is(err, test.err) {
				t.Fatalf("解析错误 = %v，期望 %v", err, test.err)
			}
			if (value == nil) != (test.err != nil) {
				t.Fatalf("解析结果与错误不一致：%v，%v", value, err)
			}
		})
	}
}

func TestSignedValueASN1SharesOwnedReadOnlyBytes(t *testing.T) {
	input := nestedSignedValue(t, 100)
	original := bytes.Clone(input)
	value, err := ParseSignedValue(input)
	if err != nil {
		t.Fatal(err)
	}
	clear(input)
	if !bytes.Equal(value.Raw, original) {
		t.Fatal("修改输入改变了解析器持有的原始数据")
	}
	raw := value.Raw
	for node := value.ASN1; ; node = node.Children[0] {
		if !bytes.Equal(node.FullBytes, raw) || &node.FullBytes[0] != &raw[0] {
			t.Fatal("嵌套节点没有复用解析器持有的原始数据")
		}
		if len(node.FullBytes) != cap(node.FullBytes) || len(node.Bytes) != cap(node.Bytes) {
			t.Fatal("节点字节切片追加时可能覆盖其他节点")
		}
		if len(node.Children) == 0 {
			break
		}
		raw = raw[len(raw)-len(node.Bytes):]
	}
}

func BenchmarkSignedValueASN1Depth(b *testing.B) {
	for _, test := range []struct {
		name  string
		depth int
	}{{"16", 16}, {"128", 128}} {
		b.Run(test.name, func(b *testing.B) {
			data := nestedSignedValue(b, test.depth)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := ParseSignedValue(data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
