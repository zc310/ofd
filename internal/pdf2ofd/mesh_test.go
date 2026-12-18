package pdf2ofd

import (
	"bytes"
	"math"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/pkg/spec"
)

func TestConvertTensorPatchMeshEmitsGouraudPath(t *testing.T) {
	// Adobe 生成的 Type 7（Tensor）网格按 Coons 边界顺序排列控制点，
	// 角点为 p0/p3/p6/p9。转换后应输出覆盖网格范围的矢量 Gouraud 网格，
	// 而不是位图。
	mesh := buildAdobeTensorPatchStream([4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}})
	dict := "/ShadingType 7 /ColorSpace /DeviceRGB /BitsPerCoordinate 32 /BitsPerComponent 8 /BitsPerFlag 8" +
		" /Decode [0 100 0 100 0 1 0 1 0 1] /Length " + itoa(len(mesh))
	shading := "<< " + dict + " >>\nstream\n" + string(mesh) + "\nendstream"
	content := []byte("q /Sh0 sh Q")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /Shading << /Sh0 5 0 R >> >> /Contents 4 0 R >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + string(content) + "\nendstream",
		shading,
	}
	pdf := assemblePDF(objects)
	var output bytes.Buffer
	if err := Convert(t.Context(), pdf, &output, ""); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	page := ofd.Documents[0].Pages[0]
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	block := page.Content().Layer[0]
	if len(layerImages(block)) != 0 {
		t.Fatal("tensor patch mesh should be emitted as vector, not an image")
	}
	var gouraud *spec.CTGouraudShd
	var boundary spec.StBox
	for index := range layerPaths(block) {
		color := layerPaths(block)[index].FillColor
		if color != nil && color.GouraudShd != nil {
			gouraud = color.GouraudShd
			boundary = layerPaths(block)[index].Boundary
			break
		}
	}
	if gouraud == nil {
		t.Fatal("tensor patch mesh produced no Gouraud shading")
	}
	// 网格覆盖整页（100pt ≈ 35.28mm），填充路径边界应接近该值。
	if boundary.Width < 30 || boundary.Width > 36 {
		t.Fatalf("mesh path width = %g, want ~35.28", boundary.Width)
	}
	if len(gouraud.Point) < 3 {
		t.Fatalf("gouraud points = %d, want >= 3", len(gouraud.Point))
	}
	for _, point := range gouraud.Point {
		if point.Color.Value == nil {
			t.Fatal("gouraud point has no color value")
		}
		if point.Color.Value.R < 150 || point.Color.Value.G > 80 || point.Color.Value.B > 80 {
			t.Fatalf("gouraud point color = %+v, want red", point.Color.Value.RGBA)
		}
	}
}

func TestFreeFormMeshReadsFlagForEveryByteAlignedVertex(t *testing.T) {
	// PDF Reference 1.6 §4.6：每个顶点记录均包含标志位；三角形后两个
	// 标志的低两位被忽略，高位也不参与后续顶点的连接规则。
	shading := &pdfShading{colorSpace: deviceRGBSpace, mesh: &pdfMeshData{
		kind: 4, bitsPerCoordinate: 8, bitsPerComponent: 8, bitsPerFlag: 8,
		decode: []float64{0, 100, 0, 100, 0, 1, 0, 1, 0, 1},
		data: []byte{
			0, 0, 0, 255, 0, 0,
			2, 255, 0, 0, 255, 0,
			1, 0, 255, 0, 0, 255,
			0xfd, 255, 255, 255, 255, 0,
		},
	}}
	points, _, ok := decodeMeshPoints(shading)
	if !ok || len(points) != 4 || points[1].x != 100 || points[2].y != 100 ||
		points[3].x != 100 || points[3].y != 100 || points[3].flag != 1 {
		t.Fatalf("矢量网格顶点 = %+v, ok=%v", points, ok)
	}
	triangles := decodeMeshTriangles(shading)
	if len(triangles) != 2 || triangles[1][0].x != 100 || triangles[1][1].y != 100 ||
		triangles[1][2].x != 100 || triangles[1][2].y != 100 {
		t.Fatalf("位图回退三角形 = %+v", triangles)
	}
}

// TestDecodeFreeFormPointsEdgeFlag3ReusesFirstEdge 回归：PDF 自由网格的
// EdgeFlag=3（复用上一个三角形的 v0-v1 边）此前被 decodeFreeFormPoints
// 当作普通单点丢弃/错误连线；现在应按完整 (0,1,2) 三元组输出同一个三角形，
// 并且后续邻接链（flag 1）仍与 flag 3 输出的三角形正确衔接。
func TestDecodeFreeFormPointsEdgeFlag3ReusesFirstEdge(t *testing.T) {
	writer := &meshBitWriter{}
	maxCoord := float64(math.MaxUint32)
	writeCoords := func(x, y, r, g, b float64) {
		writer.write(uint32(x*maxCoord), 32)
		writer.write(uint32(y*maxCoord), 32)
		writer.write(uint32(r), 8)
		writer.write(uint32(g), 8)
		writer.write(uint32(b), 8)
		writer.align()
	}
	// 每个顶点都有标志位和对齐填充；v1/v2 的标志值会被忽略。
	writer.write(0, 2)
	writeCoords(0.02, 0.02, 200, 10, 10) // v0 = (2,2)
	writer.write(2, 2)
	writeCoords(0.18, 0.02, 10, 200, 10) // v1 = (18,2)
	writer.write(1, 2)
	writeCoords(0.10, 0.18, 10, 10, 200) // v2 = (10,18)
	writer.write(3, 2)
	writeCoords(0.10, 0.32, 200, 200, 10) // v3 = (10,32)，flag 3 → {v0,v1,v3}
	writer.write(1, 2)
	writeCoords(0.18, 0.52, 10, 10, 200) // v4 = (18,52)，flag 1 → 衔接 {v1,v3,v4}

	shading := &pdfShading{
		shadingType: 4,
		colorSpace:  deviceRGBSpace,
		mesh: &pdfMeshData{
			kind:              4,
			bitsPerCoordinate: 32,
			bitsPerComponent:  8,
			bitsPerFlag:       2,
			decode:            []float64{0, 100, 0, 100, 0, 1, 0, 1, 0, 1},
			data:              writer.bytes(),
		},
	}
	points, ok := decodeFreeFormPoints(shading.mesh, &meshBitReader{data: shading.mesh.data}, shading)
	if !ok {
		t.Fatal("decodeFreeFormPoints failed")
	}
	wantXY := [][2]float64{
		{2, 2}, {18, 2}, {10, 18}, // 三角形 1
		{2, 2}, {18, 2}, {10, 32}, // 三角形 2（flag 3 展开）
		{18, 52}, // flag 1 连接后续
	}
	wantFlag := []int{0, 1, 2, 0, 1, 2, 1}
	wantColor := []pdfColor{
		{200, 10, 10}, {10, 200, 10}, {10, 10, 200},
		{200, 10, 10}, {10, 200, 10}, {200, 200, 10}, {10, 10, 200},
	}
	if len(points) != len(wantXY) {
		t.Fatalf("points = %d, want %d", len(points), len(wantXY))
	}
	for i, point := range points {
		if math.Abs(point.x-wantXY[i][0]) > 1e-6 || math.Abs(point.y-wantXY[i][1]) > 1e-6 {
			t.Fatalf("point %d pos = (%g,%g), want (%g,%g)", i, point.x, point.y, wantXY[i][0], wantXY[i][1])
		}
		if point.flag != wantFlag[i] {
			t.Fatalf("point %d flag = %d, want %d", i, point.flag, wantFlag[i])
		}
		withinTolerance := func(a, b uint8) bool { d := int(a) - int(b); return d >= -2 && d <= 2 }
		if !withinTolerance(point.color.r, wantColor[i].r) || !withinTolerance(point.color.g, wantColor[i].g) || !withinTolerance(point.color.b, wantColor[i].b) {
			t.Fatalf("point %d color = %+v, want %+v", i, point.color, wantColor[i])
		}
	}
}

// TestDecodeFreeFormMeshEdgeFlag3ReusesFirstEdge 回归：位图回退路径
// decodeFreeFormMesh 对 EdgeFlag=3 同样应复用上一个三角形的 v0-v1 边，
// 否则 meshImage 会丢失三角形。
func TestDecodeFreeFormMeshEdgeFlag3ReusesFirstEdge(t *testing.T) {
	writer := &meshBitWriter{}
	maxCoord := float64(math.MaxUint32)
	writeCoords := func(x, y, r, g, b float64) {
		writer.write(uint32(x*maxCoord), 32)
		writer.write(uint32(y*maxCoord), 32)
		writer.write(uint32(r), 8)
		writer.write(uint32(g), 8)
		writer.write(uint32(b), 8)
		writer.align()
	}
	writer.write(0, 2)
	writeCoords(0.02, 0.02, 200, 10, 10)
	writer.write(2, 2)
	writeCoords(0.18, 0.02, 10, 200, 10)
	writer.write(1, 2)
	writeCoords(0.10, 0.18, 10, 10, 200)
	writer.write(3, 2)
	writeCoords(0.10, 0.32, 200, 200, 10)

	shading := &pdfShading{
		shadingType: 4,
		colorSpace:  deviceRGBSpace,
		mesh: &pdfMeshData{
			kind:              4,
			bitsPerCoordinate: 32,
			bitsPerComponent:  8,
			bitsPerFlag:       2,
			decode:            []float64{0, 100, 0, 100, 0, 1, 0, 1, 0, 1},
			data:              writer.bytes(),
		},
	}
	triangles := decodeFreeFormMesh(shading.mesh, &meshBitReader{data: shading.mesh.data}, shading)
	if len(triangles) != 2 {
		t.Fatalf("triangles = %d, want 2", len(triangles))
	}
	// 三角形 2 应为 {v0, v1, v3} = {(2,2),(18,2),(10,32)}。
	second := triangles[1]
	want := [][2]float64{{2, 2}, {18, 2}, {10, 32}}
	for i := 0; i < 3; i++ {
		if math.Abs(second[i].x-want[i][0]) > 1e-6 || math.Abs(second[i].y-want[i][1]) > 1e-6 {
			t.Fatalf("tri2 vertex %d = (%g,%g), want (%g,%g)", i, second[i].x, second[i].y, want[i][0], want[i][1])
		}
	}
}

func TestConvertLatticeMeshEmitsLaGouraudPath(t *testing.T) {
	// Type 5 规则网格应输出 LaGouraudShd，保留每行顶点数。
	mesh := buildLatticeMeshStream(2, [][3]uint8{{200, 10, 10}, {10, 200, 10}, {10, 10, 200}, {200, 200, 10}})
	dict := "/ShadingType 5 /ColorSpace /DeviceRGB /BitsPerCoordinate 32 /BitsPerComponent 8" +
		" /VerticesPerRow 2 /Decode [0 100 0 100 0 1 0 1 0 1] /Length " + itoa(len(mesh))
	shading := "<< " + dict + " >>\nstream\n" + string(mesh) + "\nendstream"
	content := []byte("q /Sh0 sh Q")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /Shading << /Sh0 5 0 R >> >> /Contents 4 0 R >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + string(content) + "\nendstream",
		shading,
	}
	pdf := assemblePDF(objects)
	var output bytes.Buffer
	if err := Convert(t.Context(), pdf, &output, ""); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	page := ofd.Documents[0].Pages[0]
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	block := page.Content().Layer[0]
	if len(layerImages(block)) != 0 {
		t.Fatal("lattice mesh should be emitted as vector, not an image")
	}
	var laGouraud *spec.CTLaGouraudShd
	for index := range layerPaths(block) {
		color := layerPaths(block)[index].FillColor
		if color == nil {
			continue
		}
		// 规范 XML Schema 使用 LaGourandShd 拼写，正文使用 LaGouraudShd。
		if color.LaGouraudShd != nil {
			laGouraud = color.LaGouraudShd
			break
		}
		if color.LaGourandShd != nil {
			laGouraud = color.LaGourandShd
			break
		}
	}
	if laGouraud == nil {
		t.Fatal("lattice mesh produced no LaGouraud shading")
	}
	if laGouraud.VerticesPerRow != 2 {
		t.Fatalf("VerticesPerRow = %d, want 2", laGouraud.VerticesPerRow)
	}
	if len(laGouraud.Point) != 4 {
		t.Fatalf("laGouraud points = %d, want 4", len(laGouraud.Point))
	}
}

// buildAdobeTensorPatchStream 按规范（PDF 32000-1 表 90）顺序构造单个 Type 7
// 张量补丁的位流：16 个控制点按 4×4 点阵排列（左边、上边、右边、下边、4 个
// 内部点），随后是 4 个角点颜色。
func buildAdobeTensorPatchStream(corners [4][2]float64) []byte {
	// corners 顺序为 p0、p3、p6、p9，即点阵角 (0,0)、(0,1)、(1,1)、(1,0)。
	points := tensorPatchPointsFromCorners(corners)
	color := [3]uint8{200, 10, 10}
	writer := &meshBitWriter{}
	writer.write(0, 8)
	maxCoordinate := float64(math.MaxUint32)
	for _, point := range points {
		writer.write(uint32(point[0]*maxCoordinate), 32)
		writer.write(uint32(point[1]*maxCoordinate), 32)
	}
	for i := 0; i < 4; i++ {
		for _, component := range color {
			writer.write(uint32(component), 8)
		}
	}
	return writer.bytes()
}

// tensorPatchPointsFromCorners 由 4 个角点（p0、p3、p6、p9）双线性生成 4×4
// 点阵，并按规范顺序摊平成 16 个流控制点。
func tensorPatchPointsFromCorners(corners [4][2]float64) [16][2]float64 {
	p00, p03, p33, p30 := corners[0], corners[1], corners[2], corners[3]
	var lattice [4][4][2]float64
	for i := 0; i < 4; i++ {
		u := float64(i) / 3
		for j := 0; j < 4; j++ {
			v := float64(j) / 3
			lattice[i][j] = [2]float64{
				(1-u)*(1-v)*p00[0] + u*(1-v)*p30[0] + u*v*p33[0] + (1-u)*v*p03[0],
				(1-u)*(1-v)*p00[1] + u*(1-v)*p30[1] + u*v*p33[1] + (1-u)*v*p03[1],
			}
		}
	}
	return flattenPatchLattice(lattice)
}

// flattenPatchLattice 把 4×4 点阵按规范顺序摊平成 16 个流控制点。
func flattenPatchLattice(lattice [4][4][2]float64) [16][2]float64 {
	var points [16][2]float64
	for i, index := range patchPointIndex {
		points[i] = lattice[index[0]][index[1]]
	}
	return points
}

// TestDecodeTensorPatchSharesEdgeAcrossFlags 回归：Type 7 的 flag 1/2/3 表示当前
// 补丁与上一补丁共享一条边，共享的 4 个控制点与 2 个角颜色在流中省略。解码器
// 此前在 flag != 0 时直接停止，多补丁网格（如 tensor-allflags-withfunction.pdf
// 用满 0/1/2/3 的 2×2 网格）只剩第一块。
func TestDecodeTensorPatchSharesEdgeAcrossFlags(t *testing.T) {
	const coordBits = 16
	const size = 100.0
	maxCoord := float64(uint32(1)<<coordBits - 1)
	writer := &meshBitWriter{}
	writePoint := func(point [2]float64) {
		writer.write(uint32(point[0]/size*maxCoord+0.5), coordBits)
		writer.write(uint32(point[1]/size*maxCoord+0.5), coordBits)
	}
	writeColor := func(value uint8) {
		for i := 0; i < 3; i++ {
			writer.write(uint32(value), 8)
		}
	}
	// 补丁 1：flag 0，完整写出 16 个控制点与 4 个角颜色。
	writer.write(0, 8)
	for _, point := range buildAdobeTensorPatchStreamPoints(0, 0, 50) {
		writePoint(point)
	}
	for i := 0; i < 4; i++ {
		writeColor(200)
	}
	writer.align()
	// 补丁 2：flag 1 复用补丁 1 的共享边，只写 12 个新控制点与 2 个角颜色。
	second := buildAdobeTensorPatchStreamPoints(50, 50, 50)
	writer.write(1, 8)
	for _, point := range second[4:] {
		writePoint(point)
	}
	writeColor(10)
	writeColor(10)

	shading := &pdfShading{
		shadingType: 7,
		colorSpace:  deviceRGBSpace,
		mesh: &pdfMeshData{
			kind:              7,
			bitsPerCoordinate: coordBits,
			bitsPerComponent:  8,
			bitsPerFlag:       8,
			decode:            []float64{0, size, 0, size, 0, 1, 0, 1, 0, 1},
			data:              writer.bytes(),
		},
	}
	triangles := decodePatchMesh(shading.mesh, &meshBitReader{data: shading.mesh.data}, shading)
	if len(triangles) < 2*minPatchTessellationSteps*minPatchTessellationSteps*2 {
		t.Fatalf("三角形数 = %d，两个补丁都必须完整输出", len(triangles))
	}
	last := triangles[len(triangles)-1][1]
	if math.Abs(last.x-second[6][0]) > .01 || math.Abs(last.y-second[6][1]) > .01 || last.color.r != 10 {
		t.Fatalf("第二个补丁的末角未保留：%+v", last)
	}
}

// buildAdobeTensorPatchStreamPoints 生成一个 origin 起、边长 size 的规则补丁的
// 16 个规范顺序控制点。
func buildAdobeTensorPatchStreamPoints(originX, originY, size float64) [16][2]float64 {
	var lattice [4][4][2]float64
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			lattice[i][j] = [2]float64{originX + float64(j)/3*size, originY + float64(i)/3*size}
		}
	}
	return flattenPatchLattice(lattice)
}

// buildLatticeMeshStream 按行优先构造 Type 5 规则网格的位流（无 EdgeFlag）。
func buildLatticeMeshStream(verticesPerRow int, colors [][3]uint8) []byte {
	writer := &meshBitWriter{}
	maxCoordinate := float64(math.MaxUint32)
	rows := len(colors) / verticesPerRow
	for row := 0; row < rows; row++ {
		for column := 0; column < verticesPerRow; column++ {
			index := row*verticesPerRow + column
			x := float64(column) / float64(verticesPerRow-1)
			y := float64(row) / float64(rows-1)
			writer.write(uint32(x*maxCoordinate), 32)
			writer.write(uint32(y*maxCoordinate), 32)
			for _, component := range colors[index] {
				writer.write(uint32(component), 8)
			}
		}
	}
	return writer.bytes()
}

type meshBitWriter struct {
	data []byte
	pos  int
}

func (w *meshBitWriter) write(value uint32, bits int) {
	for i := bits - 1; i >= 0; i-- {
		if w.pos%8 == 0 {
			w.data = append(w.data, 0)
		}
		if (value>>uint(i))&1 == 1 {
			w.data[len(w.data)-1] |= 1 << uint(7-w.pos%8)
		}
		w.pos++
	}
}

func (w *meshBitWriter) bytes() []byte { return w.data }

// align 把写入位置补齐到下一个字节边界，与解码端的 meshBitReader.align 对应。
func (w *meshBitWriter) align() {
	if remainder := w.pos % 8; remainder != 0 {
		w.pos += 8 - remainder
	}
}

func TestDecodeLatticeRejectsExcessiveVerticesPerRow(t *testing.T) {
	huge := int(^uint(0) >> 1)
	for _, perRow := range []int{maxLatticeVerticesPerRow + 1, huge} {
		mesh := &pdfMeshData{
			kind:              5,
			verticesPerRow:    perRow,
			bitsPerCoordinate: 8,
			bitsPerComponent:  8,
			data:              []byte{0, 0, 0, 0},
		}
		shading := &pdfShading{colorSpace: deviceRGBSpace}
		if got := decodeLatticeMesh(mesh, &meshBitReader{data: mesh.data}, shading); got != nil {
			t.Fatalf("perRow=%d: triangles=%d, want nil", perRow, len(got))
		}
		if points, gotPerRow, ok := decodeLatticePoints(mesh, &meshBitReader{data: mesh.data}, shading); ok || gotPerRow != 0 || points != nil {
			t.Fatalf("perRow=%d: points=%d perRow=%d ok=%v, want rejection", perRow, len(points), gotPerRow, ok)
		}
	}
}

func TestConvertShMeshClipsFillToMeshBounds(t *testing.T) {
	mesh := buildLatticeMeshStream(2, [][3]uint8{{200, 10, 10}, {10, 200, 10}, {10, 10, 200}, {200, 200, 10}})
	dict := "/ShadingType 5 /ColorSpace /DeviceRGB /BitsPerCoordinate 32 /BitsPerComponent 8" +
		" /VerticesPerRow 2 /Decode [0 100 0 100 0 1 0 1 0 1] /Length " + itoa(len(mesh))
	shading := "<< " + dict + " >>\nstream\n" + string(mesh) + "\nendstream"
	content := []byte("q /Sh0 sh Q")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Shading << /Sh0 5 0 R >> >> /Contents 4 0 R >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + string(content) + "\nendstream",
		shading,
	}
	pdf := assemblePDF(objects)
	var output bytes.Buffer
	if err := Convert(t.Context(), pdf, &output, ""); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	page := ofd.Documents[0].Pages[0]
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	var boundary spec.StBox
	for index := range layerPaths(page.Content().Layer[0]) {
		color := layerPaths(page.Content().Layer[0])[index].FillColor
		if color != nil && (color.LaGouraudShd != nil || color.LaGourandShd != nil) {
			boundary = layerPaths(page.Content().Layer[0])[index].Boundary
			break
		}
	}
	if boundary.Width < 30 || boundary.Width > 40 {
		t.Fatalf("sh mesh boundary width=%g, want ~35.28mm, not the 200pt page", boundary.Width)
	}
	if boundary.Height < 30 || boundary.Height > 40 {
		t.Fatalf("sh mesh boundary height=%g, want ~35.28mm", boundary.Height)
	}
}
