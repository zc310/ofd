package cidmap

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"testing"
)

func TestGB1CIDMatchesFirstExtractableText(t *testing.T) {
	want := make(map[string]uint16)
	for cid := 1; cid < gb1Count; cid++ {
		text, ok := GB1Text(cid)
		if ok && text != "" && text != "\uFFFD" && want[text] == 0 {
			want[text] = uint16(cid)
		}
	}
	check := func(text string) {
		t.Helper()
		expected, found := want[text]
		if got, ok := GB1CID(text); got != expected || ok != found {
			t.Fatalf("%q 反查得到 (%d, %t)，期望 (%d, %t)", text, got, ok, expected, found)
		}
	}
	for text := range want {
		check(text)
	}
	for r := rune(0); r <= 0xffff; r++ {
		check(string(r))
	}
	for _, text := range []string{"", "\xff", "中文", "中\U000E01EF"} {
		check(text)
	}
}

func TestGB1CompleteMappingFingerprints(t *testing.T) {
	glyphHash, textHash := sha256.New(), sha256.New()
	var word [4]byte
	for cid := range 65536 {
		r, ok := GB1GlyphUnicode(cid)
		if !ok {
			r = 0
		}
		binary.BigEndian.PutUint32(word[:], uint32(r))
		glyphHash.Write(word[:])
		text, ok := GB1Text(cid)
		if !ok {
			text = "\ufffd"
		}
		binary.BigEndian.PutUint32(word[:], uint32(len(text)))
		textHash.Write(word[:])
		textHash.Write([]byte(text))
	}
	if got := fmt.Sprintf("%x", glyphHash.Sum(nil)); got != "8ba3ea0e86d4cbd03eb9ecab98eb2b470d4f8a10df2306cf90359328135598df" {
		t.Fatalf("glyph mapping fingerprint = %s", got)
	}
	if got := fmt.Sprintf("%x", textHash.Sum(nil)); got != "371b4cf0c50dc00db8f6d0e941ee4ef73755d8f8f23133773680de88ba6ada03" {
		t.Fatalf("text mapping fingerprint = %s", got)
	}
	for _, cid := range []int{-1, 30284, 65536} {
		if _, ok := GB1Text(cid); ok {
			t.Fatalf("out-of-range CID %d accepted", cid)
		}
	}
}
