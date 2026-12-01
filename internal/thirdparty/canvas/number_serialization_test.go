package canvas

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/tdewolff/minify/v2"
)

func TestNumberSerializationPreservesRoundingAndPrecision(t *testing.T) {
	original := Precision
	t.Cleanup(func() { Precision = original })
	edgeValues := []float64{
		0, math.Copysign(0, -1), 1, -1, .5, -.5, 1000, 10000, 100000,
		1.23456789, 9.99999995, 1e-9, 1e20, math.MaxInt32 + 1, math.MinInt32 - 1,
		math.MaxFloat64, math.SmallestNonzeroFloat64, math.NaN(), math.Inf(1), math.Inf(-1),
	}
	random := rand.New(rand.NewSource(1))
	values := make([]float64, len(edgeValues)+1024)
	copy(values, edgeValues)
	for index := len(edgeValues); index < len(values); index++ {
		values[index] = math.Float64frombits(random.Uint64())
	}
	for _, precision := range []int{1, 4, 8, 16} {
		Precision = precision
		for _, value := range values {
			// 对照原先的 fmt 格式化契约，包括精度边界、负零及指数写法。
			number := fmt.Sprintf("%.*g", precision, value)
			if (value > math.MaxInt32 || value < math.MinInt32) && !strings.ContainsAny(number, ".eE") {
				number += ".0"
			}
			want := string(minify.Number([]byte(number), precision))
			if got := num(value).String(); got != want {
				t.Fatalf("精度 %d，数值 %v：得到 %q，期望 %q", precision, value, got, want)
			}
		}
	}
}
