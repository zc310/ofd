package testutil

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

// ZIPEntry 是 ZIP 测试包中的一个条目。
type ZIPEntry struct {
	Name string
	Data []byte
}

// ZIP 返回包含给定条目的 ZIP 字节。
func ZIP(entries ...ZIPEntry) []byte {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for _, entry := range entries {
		writer, err := archive.Create(entry.Name)
		if err != nil {
			panic(err)
		}
		if _, err := writer.Write(entry.Data); err != nil {
			panic(err)
		}
	}
	if err := archive.Close(); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

// PNG 返回指定像素颜色的 2×1 PNG 字节。
func PNG(pixel color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(0, 0, pixel)
	img.SetRGBA(1, 0, pixel)
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

// HugePNG 返回一个声明了超大尺寸的 PNG 头，用于测试像素预算。
// 只包含签名、IHDR 和 IEND，足够 image.DecodeConfig 读取尺寸。
func HugePNG(width, height uint32) []byte {
	signature := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], width)
	binary.BigEndian.PutUint32(ihdr[4:], height)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 0 // color type: grayscale
	result := append([]byte{}, signature...)
	result = append(result, pngChunk("IHDR", ihdr)...)
	result = append(result, pngChunk("IEND", nil)...)
	return result
}

func pngChunk(chunkType string, data []byte) []byte {
	chunk := make([]byte, 8+len(data)+4)
	binary.BigEndian.PutUint32(chunk[0:], uint32(len(data)))
	copy(chunk[4:], chunkType)
	copy(chunk[8:], data)
	binary.BigEndian.PutUint32(chunk[8+len(data):], crc32.ChecksumIEEE(chunk[4:8+len(data)]))
	return chunk
}

// JPEG 返回指定像素颜色的 2×1 JPEG 字节。
func JPEG(pixel color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(0, 0, pixel)
	img.SetRGBA(1, 0, pixel)
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

// MinimalOFD 返回一个包含两页的最小 OFD ZIP 字节。
// 第一页为红色，第二页为蓝色，页面尺寸由 width 和 height 指定。
func MinimalOFD(width, height float64) []byte {
	root := `<ofd:OFD xmlns:ofd="http://www.ofdspec.org/2016" Version="1.0" DocType="OFD"><ofd:DocBody><ofd:DocInfo><ofd:DocID>thumbnail-test</ofd:DocID></ofd:DocInfo><ofd:DocRoot>Doc_0/Document.xml</ofd:DocRoot></ofd:DocBody></ofd:OFD>`
	document := fmt.Sprintf(`<ofd:Document xmlns:ofd="http://www.ofdspec.org/2016"><ofd:CommonData><ofd:MaxUnitID>6</ofd:MaxUnitID><ofd:PageArea><ofd:PhysicalBox>0 0 %g %g</ofd:PhysicalBox></ofd:PageArea></ofd:CommonData><ofd:Pages><ofd:Page ID="1" BaseLoc="Pages/First.xml"/><ofd:Page ID="4" BaseLoc="Pages/Second.xml"/></ofd:Pages></ofd:Document>`, width, height)
	page := func(layer, object int, fill string) []byte {
		return []byte(fmt.Sprintf(`<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016"><ofd:Area><ofd:PhysicalBox>0 0 %g %g</ofd:PhysicalBox></ofd:Area><ofd:Content><ofd:Layer ID="%d"><ofd:PathObject ID="%d" Boundary="0 0 %g %g" Fill="true" Stroke="false"><ofd:FillColor Value="%s"/><ofd:AbbreviatedData>M 0 0 L %g 0 L %g %g L 0 %g C</ofd:AbbreviatedData></ofd:PathObject></ofd:Layer></ofd:Content></ofd:Page>`, width, height, layer, object, width, height, fill, width, width, height, height))
	}
	return ZIP(
		ZIPEntry{"OFD.xml", []byte(root)},
		ZIPEntry{"Doc_0/Document.xml", []byte(document)},
		ZIPEntry{"Doc_0/Pages/First.xml", page(2, 3, "255 0 0")},
		ZIPEntry{"Doc_0/Pages/Second.xml", page(5, 6, "0 0 255")},
	)
}
