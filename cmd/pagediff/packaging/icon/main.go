// 图标从应用使用的 SVG 生成，供系统安装包使用。
package main

import (
	"encoding/binary"
	"image/color"
	"image/png"
	"log"
	"os"

	"github.com/egoist/mygo/ui"
)

func main() {
	if len(os.Args) != 4 {
		log.Fatal("用法：icon SVG PNG ICO")
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	icon, err := ui.ParseSVG(data)
	if err != nil {
		log.Fatal(err)
	}
	f, err := os.Create(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, icon.Image(1024, 1024, color.NRGBA{A: 255})); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	// ICO 支持以 PNG 数据存储图像；宽高为 0 表示 256 像素。
	var buf [22]byte
	binary.LittleEndian.PutUint16(buf[2:], 1)
	binary.LittleEndian.PutUint16(buf[4:], 1)
	binary.LittleEndian.PutUint16(buf[10:], 1)
	binary.LittleEndian.PutUint16(buf[12:], 32)
	binary.LittleEndian.PutUint32(buf[18:], 22)
	// ICO 的图像必须为 256 × 256，单独生成以匹配目录项。
	f, err = os.Create(os.Args[3] + ".png")
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, icon.Image(256, 256, color.NRGBA{A: 255})); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	data, err = os.ReadFile(os.Args[3] + ".png")
	if err != nil {
		log.Fatal(err)
	}
	_ = os.Remove(os.Args[3] + ".png")
	binary.LittleEndian.PutUint32(buf[14:], uint32(len(data)))
	if err := os.WriteFile(os.Args[3], append(buf[:], data...), 0600); err != nil {
		log.Fatal(err)
	}
}
