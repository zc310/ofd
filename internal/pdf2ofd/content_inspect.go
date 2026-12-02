package pdf2ofd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

var errContentSyntax = errors.New("PDF 内容流语法无效")

func normalizedDecimal(s string) (any, bool, error) {
	unsigned := strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	whole, fraction, _ := strings.Cut(unsigned, ".")
	if whole+fraction == "" || strings.Trim(whole+fraction, "0123456789") != "" || strings.HasPrefix(s, "-+") {
		return nil, false, fmt.Errorf("%w: 数值 %q", errContentSyntax, s)
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if fraction = strings.TrimRight(fraction, "0"); fraction != "" {
		whole += "." + fraction
	}
	if whole != "0" && strings.HasPrefix(s, "-") {
		whole = "-" + whole
	}
	return pdfDecimal(whole), true, nil
}

func operandSyntax(v any) string {
	switch x := v.(type) {
	case pdfDecimal:
		return string(x)
	case pdfName:
		return "/" + types.EncodeName(string(x))
	case pdfString:
		return fmt.Sprintf("<%X>", []byte(x))
	case []any:
		parts := make([]string, len(x))
		for i, value := range x {
			parts[i] = operandSyntax(value)
		}
		return "[" + strings.Join(parts, " ") + "]"
	case map[string]any:
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			parts = append(parts, operandSyntax(pdfName(k)), operandSyntax(x[k]))
		}
		return "<<" + strings.Join(parts, " ") + ">>"
	default:
		return fmt.Sprint(v)
	}
}

// InspectContent 逐条传递规范化绘图指令。bind 按操作数的类型解析局部资源名，
// inline 处理独立的内联图像数据，调用方控制累计工作量和输出大小。
func InspectContent(ctx context.Context, doc *model.Context, resources types.Dict, data []byte,
	bind func(kind, name string) (string, error), inline func(*types.StreamDict) (string, error), emit func(string) error) error {
	options, err := (Options{}).Normalize()
	if err != nil {
		return err
	}
	options.Limits.MaxOperations = 2_000_000
	control := &conversionControl{ctx: ctx, options: options}
	t := &pdfContentTokenizer{data: data, control: control, preserveNumbers: true}
	var operands []any
	for {
		v, ok, err := t.next()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		op, operator := v.(string)
		if !operator || op == "true" || op == "false" || op == "null" {
			operands = append(operands, v)
			continue
		}
		if op == "BI" {
			t.preserveNumbers = false
			var stream *types.StreamDict
			_, raw, err := t.inlineImage(func(dict map[string]any) (int64, error) {
				stream = inlineImageStream(dict)
				probe := *stream
				probe.Dict = maps.Clone(stream.Dict)
				if name, ok := probe.Dict["ColorSpace"].(types.Name); ok {
					if spaces, found := dereferencedSubDict(doc, resources, "ColorSpace"); found {
						if obj, found := spaces.Find(name.Value()); found {
							probe.Dict["ColorSpace"] = obj
						}
					}
				}
				return (&pdfInterpreter{ctx: doc, control: control}).inlineImageRawLength(&probe)
			})
			if err != nil {
				return err
			}
			t.preserveNumbers = true
			stream.Raw = raw
			label, err := inline(stream)
			if err != nil {
				return err
			}
			op = "BI " + label + " EI"
		}
		args := make([]string, 0, len(operands)+1)
		for _, v := range operands {
			args = append(args, operandSyntax(v))
		}
		kind, index := resourceOperand(op, len(args))
		if index >= 0 && index < len(args) {
			if name, ok := operands[index].(pdfName); ok {
				args[index], err = bind(kind, string(name))
				if err != nil {
					return err
				}
			}
		}
		if err := emit(strings.Join(append(args, op), " ")); err != nil {
			return err
		}
		operands = operands[:0]
	}
	if len(operands) > 0 {
		return fmt.Errorf("%w: 末尾缺少操作符", errContentSyntax)
	}
	return ctx.Err()
}

func resourceOperand(op string, n int) (string, int) {
	switch op {
	case "Tf":
		return "Font", 0
	case "Do":
		return "XObject", 0
	case "gs":
		return "ExtGState", 0
	case "sh":
		return "Shading", 0
	case "cs", "CS":
		return "ColorSpace", 0
	case "scn", "SCN":
		return "Pattern", n - 1
	case "BDC", "DP":
		return "Properties", 1
	}
	return "", -1
}
