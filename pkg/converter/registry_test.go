package converter

import (
	"io"
	"maps"
	"sync"
	"testing"
)

type registryEncoder struct {
	name string
	exts []string
}

func (e *registryEncoder) Name() string         { return e.name }
func (*registryEncoder) Kind() Kind             { return KindImage }
func (e *registryEncoder) Extensions() []string { return e.exts }
func (*registryEncoder) MIME() string           { return "image/test" }
func (*registryEncoder) Encode(any, io.Writer, *Converter) error {
	return nil
}

// 使用不可比较的值类型，保护重注册过程不直接比较 Importer 接口值。
type registryImporter struct {
	name string
	exts []string
}

func (i registryImporter) Name() string         { return i.name }
func (i registryImporter) Extensions() []string { return i.exts }
func (registryImporter) MIME() string           { return "application/test" }
func (registryImporter) Import(any, io.Writer, *Converter) error {
	return nil
}

func preserveRegistry(t *testing.T) {
	t.Helper()
	registryMu.Lock()
	formats, extensions := maps.Clone(formatList), maps.Clone(extMap)
	importers, importerExtensions := maps.Clone(importerList), maps.Clone(importerExtMap)
	registryMu.Unlock()
	t.Cleanup(func() {
		registryMu.Lock()
		defer registryMu.Unlock()
		formatList, extMap = formats, extensions
		importerList, importerExtMap = importers, importerExtensions
	})
}

func TestRegisterReplacementRemovesOnlyOwnedExtensions(t *testing.T) {
	preserveRegistry(t)
	old := &registryEncoder{name: " Test-Registry ", exts: []string{"OLD-REGISTRY", ".shared-registry", ""}}
	Register(old)
	old.exts[0] = ".mutated"
	other := &registryEncoder{name: "other-registry", exts: []string{".shared-registry"}}
	Register(other)
	replacement := &registryEncoder{name: "TEST-REGISTRY", exts: []string{"NEW-REGISTRY"}}
	Register(replacement)
	if _, ok := FormatByExtension(".old-registry"); ok {
		t.Fatal("重注册后仍能通过旧扩展名查找编码器")
	}
	if f, ok := FormatByExtension(".shared-registry"); !ok || f.encoder != other {
		t.Fatal("重注册删除了其他编码器占用的扩展名")
	}
	for _, name := range []string{"test-registry", " TEST-REGISTRY ", ".new-registry"} {
		f, ok := FormatByName(name)
		if !ok || f.encoder != replacement || f.Name != "test-registry" {
			t.Fatalf("查找 %q 未返回新编码器: %v", name, f)
		}
	}
}

func TestFormatSnapshotsCannotMutateRegistry(t *testing.T) {
	preserveRegistry(t)
	extensions := []string{".snapshot-registry"}
	Register(&registryEncoder{name: "snapshot-registry", exts: extensions})
	extensions[0] = ".changed"
	byName, _ := FormatByName("snapshot-registry")
	byExtension, _ := FormatByExtension(".snapshot-registry")
	all := Formats()
	snapshots := []*Format{byName, byExtension}
	for _, f := range all {
		if f.Name == "snapshot-registry" {
			snapshots = append(snapshots, f)
		}
	}
	for _, snapshot := range snapshots {
		snapshot.Name = "changed"
		snapshot.Kind = KindDocument
		snapshot.MIME = "changed"
		snapshot.Extensions[0] = ".changed"
	}
	f, ok := FormatByName("snapshot-registry")
	if !ok || f.Name != "snapshot-registry" || f.Kind != KindImage ||
		f.MIME != "image/test" || len(f.Extensions) != 1 || f.Extensions[0] != ".snapshot-registry" {
		t.Fatalf("注册表被外部修改: %+v", f)
	}
	if _, ok := FormatByExtension(".changed"); ok {
		t.Fatal("外部修改创建了扩展名映射")
	}
}

func TestRegisterImporterReplacementRemovesOnlyOwnedExtensions(t *testing.T) {
	preserveRegistry(t)
	old := registryImporter{name: " Test-Import ", exts: []string{".old-import", ".shared-import"}}
	RegisterImporter(old)
	old.exts[0] = ".changed-import"
	RegisterImporter(registryImporter{name: "other-import", exts: []string{".shared-import"}})
	RegisterImporter(registryImporter{name: "TEST-IMPORT", exts: []string{"NEW-IMPORT"}})
	if _, ok := ImporterByExtension(".old-import"); ok {
		t.Fatal("重注册后旧导入器的扩展名未清除")
	}
	if imp, ok := ImporterByExtension(".shared-import"); !ok || imp.Name() != "other-import" {
		t.Fatal("重注册删除了其他导入器占用的扩展名")
	}
	for _, name := range []string{"test-import", " TEST-IMPORT ", ".new-import"} {
		if imp, ok := ImporterByName(name); !ok || imp.Name() != "TEST-IMPORT" {
			t.Fatalf("查找 %q 未返回新导入器: %v", name, imp)
		}
	}
}

func TestRegistrationIgnoresNilAndEmptyNames(t *testing.T) {
	preserveRegistry(t)
	formatCount, importerCount := len(Formats()), len(ImportFormats())
	Register(nil)
	Register((*registryEncoder)(nil))
	Register(&registryEncoder{name: "  ", exts: []string{".invalid-registry"}})
	RegisterImporter(nil)
	RegisterImporter((*registryImporter)(nil))
	RegisterImporter(registryImporter{name: "  ", exts: []string{".invalid-import"}})
	if len(Formats()) != formatCount || len(ImportFormats()) != importerCount {
		t.Fatal("无效注册改变了注册表")
	}
	if _, ok := FormatByExtension(".invalid-registry"); ok {
		t.Fatal("空名称编码器被注册")
	}
	if _, ok := ImporterByExtension(".invalid-import"); ok {
		t.Fatal("空名称导入器被注册")
	}
}

func TestFormatSnapshotsAreSafeDuringRegistration(t *testing.T) {
	preserveRegistry(t)
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			for range 100 {
				Register(&registryEncoder{name: "concurrent-registry", exts: []string{".concurrent-registry"}})
				RegisterImporter(registryImporter{name: "concurrent-import", exts: []string{".concurrent-import"}})
				if f, ok := FormatByName("concurrent-registry"); ok {
					f.Name = "external mutation"
					f.Extensions[0] = ".external"
				}
				if f, ok := FormatByExtension(".concurrent-registry"); ok {
					f.Extensions[0] = ".external"
				}
				for _, f := range Formats() {
					f.Name = "external mutation"
				}
				if _, ok := ImporterByExtension(".concurrent-import"); !ok {
					t.Error("并发重注册丢失导入器扩展名")
				}
			}
		})
	}
	workers.Wait()
	f, ok := FormatByName("concurrent-registry")
	if !ok || f.Name != "concurrent-registry" || f.Extensions[0] != ".concurrent-registry" {
		t.Fatalf("并发修改快照影响注册表: %+v", f)
	}
}
