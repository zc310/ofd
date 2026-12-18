package pdf2ofd

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strconv"
)

type pdfName string
type pdfString []byte
type pdfDecimal string

type pdfContentTokenizer struct {
	data            []byte
	pos             int
	depth           int64
	control         *conversionControl
	preserveNumbers bool
	inlineNoSpace   bool
}

func newPDFContentTokenizer(data []byte) *pdfContentTokenizer {
	return &pdfContentTokenizer{data: data}
}
func (t *pdfContentTokenizer) next() (any, bool, error) {
	// 无意义的分隔符用循环跳过，避免恶意的连续 ] 或 > 造成递归栈溢出。
	for {
		t.skipSpace()
		if t.pos >= len(t.data) {
			return nil, false, nil
		}
		if t.control != nil {
			if err := t.control.check(); err != nil {
				return nil, false, err
			}
			if t.control.operations >= t.control.options.Limits.MaxOperations {
				return nil, false, t.control.limit("operations", t.control.operations+1, t.control.options.Limits.MaxOperations)
			}
			t.control.operations++
		}
		switch t.data[t.pos] {
		case '/':
			value, err := t.name()
			return value, true, err
		case '(':
			value, err := t.literal()
			return pdfString(value), true, err
		case '<':
			if t.pos+1 < len(t.data) && t.data[t.pos+1] == '<' {
				value, err := t.dict()
				return value, true, err
			}
			value, err := t.hex()
			return pdfString(value), true, err
		case '[':
			value, err := t.array()
			return value, true, err
		case ']':
			t.pos++
			continue
		default:
			token := t.word()
			if token == "" {
				t.pos++
				continue
			}
			// 绘图指令通常以字母开头，不必让 ParseFloat 为它们分配语法
			// 错误。仍保留其接受的 Inf/NaN 等既有解析行为。
			first := token[0]
			if t.preserveNumbers {
				if first >= '0' && first <= '9' || first == '+' || first == '-' || first == '.' {
					return normalizedDecimal(token)
				}
				return token, true, nil
			}
			if first >= '0' && first <= '9' || first == '+' || first == '-' || first == '.' ||
				first == 'I' || first == 'i' || first == 'N' || first == 'n' {
				if number, err := strconv.ParseFloat(token, 64); err == nil {
					return number, true, nil
				}
			}
			return token, true, nil
		}
	}
}
func (t *pdfContentTokenizer) skipSpace() {
	for t.pos < len(t.data) {
		switch t.data[t.pos] {
		case ' ', '\t', '\r', '\n', '\f', 0:
			t.pos++
		case '%':
			for t.pos < len(t.data) && t.data[t.pos] != '\n' && t.data[t.pos] != '\r' {
				t.pos++
			}
		default:
			return
		}
	}
}
func (t *pdfContentTokenizer) word() string {
	start := t.pos
	for t.pos < len(t.data) {
		c := t.data[t.pos]
		if isPDFWhitespace(c) || isPDFDelimiter(c) {
			break
		}
		t.pos++
	}
	return string(t.data[start:t.pos])
}
func (t *pdfContentTokenizer) name() (pdfName, error) {
	t.pos++
	start := t.pos
	var result bytes.Buffer
	for t.pos < len(t.data) {
		c := t.data[t.pos]
		if isPDFWhitespace(c) || isPDFDelimiter(c) {
			break
		}
		if c == '#' && t.pos+2 < len(t.data) {
			value, err := hex.DecodeString(string(t.data[t.pos+1 : t.pos+3]))
			if err != nil {
				return "", err
			}
			result.Write(value)
			t.pos += 3
		} else {
			result.WriteByte(c)
			t.pos++
		}
	}
	if result.Len() == 0 {
		return pdfName(string(t.data[start:t.pos])), nil
	}
	return pdfName(result.String()), nil
}
func (t *pdfContentTokenizer) literal() ([]byte, error) {
	t.pos++
	depth := 1
	var result bytes.Buffer
	for t.pos < len(t.data) {
		c := t.data[t.pos]
		t.pos++
		if c == '\\' && t.pos < len(t.data) {
			escaped := t.data[t.pos]
			t.pos++
			switch escaped {
			case '\n':
				// ISO 32000-1 7.3.4.2：反斜杠后的行结束符仅用于续行。
			case '\r':
				if t.pos < len(t.data) && t.data[t.pos] == '\n' {
					t.pos++
				}
			case 'n':
				result.WriteByte('\n')
			case 'r':
				result.WriteByte('\r')
			case 't':
				result.WriteByte('\t')
			case 'b':
				result.WriteByte('\b')
			case 'f':
				result.WriteByte('\f')
			case '(', ')', '\\':
				result.WriteByte(escaped)
			default:
				if escaped >= '0' && escaped <= '7' {
					value := escaped - '0'
					for i := 0; i < 2 && t.pos < len(t.data) && t.data[t.pos] >= '0' && t.data[t.pos] <= '7'; i++ {
						value = value*8 + t.data[t.pos] - '0'
						t.pos++
					}
					result.WriteByte(value)
				} else {
					result.WriteByte(escaped)
				}
			}
			continue
		}
		// 未转义的 CR 和 CRLF 在字面字符串中都归一化为一个 LF。
		if c == '\r' {
			if t.pos < len(t.data) && t.data[t.pos] == '\n' {
				t.pos++
			}
			c = '\n'
		}
		if c == '(' {
			depth++
			result.WriteByte(c)
			continue
		}
		if c == ')' {
			depth--
			if depth == 0 {
				return result.Bytes(), nil
			}
			result.WriteByte(c)
			continue
		}
		result.WriteByte(c)
	}
	return nil, fmt.Errorf("未闭合的 PDF 字符串")
}
func (t *pdfContentTokenizer) hex() ([]byte, error) {
	t.pos++
	start := t.pos
	for t.pos < len(t.data) && t.data[t.pos] != '>' {
		t.pos++
	}
	if t.pos >= len(t.data) {
		return nil, fmt.Errorf("未闭合的 PDF 十六进制字符串")
	}
	raw := bytes.Map(func(c rune) rune {
		if c <= 255 && isPDFWhitespace(byte(c)) {
			return -1
		}
		return c
	}, t.data[start:t.pos])
	t.pos++
	if len(raw)%2 == 1 {
		raw = append(raw, '0')
	}
	result, err := hex.DecodeString(string(raw))
	return result, err
}

// inlineImage 解析 BI 之后的内联图像字典与数据，直到 EI。
// 调用前 "BI" 已被消费；返回后位置停在 "EI" 之后。
func (t *pdfContentTokenizer) inlineImage(dataLength func(map[string]any) (int64, error)) (map[string]any, []byte, error) {
	t.inlineNoSpace = false
	dict := map[string]any{}
	for {
		t.skipSpace()
		if t.pos >= len(t.data) {
			return nil, nil, fmt.Errorf("未结束的 PDF 内联图像")
		}
		if t.data[t.pos] == 'I' && t.pos+1 < len(t.data) && t.data[t.pos+1] == 'D' && (t.pos+2 >= len(t.data) || isPDFWhitespace(t.data[t.pos+2])) {
			t.pos += 2
			break
		}
		key, ok, err := t.next()
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, fmt.Errorf("未结束的 PDF 内联图像")
		}
		name, ok := key.(pdfName)
		if !ok {
			return nil, nil, fmt.Errorf("PDF 内联图像字典键无效")
		}
		value, ok, err := t.next()
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, fmt.Errorf("PDF 内联图像字典缺少值")
		}
		dict[string(name)] = value
	}
	// ID 之后恰好一个空白字节，然后才是图像数据。
	if t.pos < len(t.data) {
		if t.data[t.pos] == '\r' && t.pos+1 < len(t.data) && t.data[t.pos+1] == '\n' {
			t.pos += 2
		} else if isPDFWhitespace(t.data[t.pos]) {
			t.pos++
		}
	}
	start := t.pos
	length, err := dataLength(dict)
	if err != nil {
		return nil, nil, err
	}
	if length >= 0 {
		if t.control != nil && length > t.control.options.Limits.MaxStreamBytes {
			return nil, nil, t.control.limit("stream_bytes", length, t.control.options.Limits.MaxStreamBytes)
		}
		if length > int64(len(t.data)-start) {
			return nil, nil, fmt.Errorf("PDF 内联图像数据不足")
		}
		t.pos += int(length)
		end := t.pos
		for t.pos < len(t.data) && isPDFWhitespace(t.data[t.pos]) {
			t.pos++
		}
		if !t.inlineImageEnd() {
			return nil, nil, fmt.Errorf("PDF 内联图像数据后缺少 EI")
		}
		// 兼容未在 EI 前写空白的非规范文件；仅在原始数据长度可精确确定时
		// 接受，不能对过滤后的未知长度数据猜测终点。
		t.inlineNoSpace = t.pos == end
		t.pos += 2
		return dict, append([]byte(nil), t.data[start:end]...), nil
	}
	for t.pos < len(t.data) {
		if t.control != nil && (t.pos-start)%4096 == 0 {
			if err := t.control.check(); err != nil {
				return nil, nil, err
			}
			if int64(t.pos-start) > t.control.options.Limits.MaxStreamBytes {
				return nil, nil, t.control.limit("stream_bytes", int64(t.pos-start), t.control.options.Limits.MaxStreamBytes)
			}
		}
		if t.inlineImageEnd() && t.pos > start && isPDFWhitespace(t.data[t.pos-1]) {
			if t.control != nil && int64(t.pos-start-1) > t.control.options.Limits.MaxStreamBytes {
				return nil, nil, t.control.limit("stream_bytes", int64(t.pos-start-1), t.control.options.Limits.MaxStreamBytes)
			}
			data := append([]byte(nil), t.data[start:t.pos-1]...)
			t.pos += 2
			return dict, data, nil
		}
		t.pos++
	}
	return nil, nil, fmt.Errorf("未结束的 PDF 内联图像数据")
}

func (t *pdfContentTokenizer) inlineImageEnd() bool {
	return t.pos+1 < len(t.data) && t.data[t.pos] == 'E' && t.data[t.pos+1] == 'I' &&
		(t.pos+2 == len(t.data) || isPDFWhitespace(t.data[t.pos+2]) || isPDFDelimiter(t.data[t.pos+2]))
}

func isPDFWhitespace(c byte) bool {
	switch c {
	case 0, '\t', '\n', '\f', '\r', ' ':
		return true
	default:
		return false
	}
}

func isPDFDelimiter(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	default:
		return false
	}
}

// dict 解析内容流中的 << ... >> 字典，主要用于内联图像的 DecodeParms。
func (t *pdfContentTokenizer) dict() (map[string]any, error) {
	if err := t.enterContainer(); err != nil {
		return nil, err
	}
	defer func() { t.depth-- }()
	t.pos += 2
	result := map[string]any{}
	for {
		t.skipSpace()
		if t.pos >= len(t.data) {
			return nil, fmt.Errorf("未闭合的 PDF 字典")
		}
		if t.data[t.pos] == '>' && t.pos+1 < len(t.data) && t.data[t.pos+1] == '>' {
			t.pos += 2
			return result, nil
		}
		key, ok, err := t.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("未闭合的 PDF 字典")
		}
		name, ok := key.(pdfName)
		if !ok {
			return nil, fmt.Errorf("PDF 字典键无效")
		}
		value, ok, err := t.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("PDF 字典缺少值")
		}
		result[string(name)] = value
	}
}

func (t *pdfContentTokenizer) array() ([]any, error) {
	if err := t.enterContainer(); err != nil {
		return nil, err
	}
	defer func() { t.depth-- }()
	t.pos++
	result := []any{}
	for {
		t.skipSpace()
		if t.pos >= len(t.data) {
			return nil, fmt.Errorf("未闭合的 PDF 数组")
		}
		if t.data[t.pos] == ']' {
			t.pos++
			return result, nil
		}
		value, ok, err := t.next()
		if err != nil {
			return nil, err
		}
		if ok {
			result = append(result, value)
		}
	}
}

func (t *pdfContentTokenizer) enterContainer() error {
	maximum := int64(64)
	if t.control != nil {
		maximum = t.control.options.Limits.MaxDepth
	}
	if t.depth >= maximum {
		err := &LimitError{Resource: "content_depth", Actual: t.depth + 1, Limit: maximum}
		if t.control != nil {
			t.control.fail(err)
		}
		return err
	}
	t.depth++
	return nil
}
