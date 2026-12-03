//go:build linux && !android

package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestPageDiffApplicationIconAndDesktopEntry(t *testing.T) {
	_, data, err := loadAppIcon()
	if err != nil {
		t.Fatal(err)
	}
	image, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || image.Width != 256 || image.Height != 256 {
		t.Fatal("窗口管理器需要有效的 256 像素 PNG 图标", err)
	}
	entry, err := os.ReadFile("share/" + applicationID + ".desktop")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Exec=pagediff", "TryExec=pagediff", "Icon=" + applicationID, "StartupWMClass=" + applicationID, "Name[zh_CN]=" + tr("appTitle"), "Terminal=false"} {
		if !slices.Contains(strings.Split(string(entry), "\n"), line) {
			t.Errorf("桌面入口缺少 %s", line)
		}
	}
	if strings.Contains(string(entry), "%F") || strings.Contains(string(entry), "MimeType=") {
		t.Fatal("菜单入口应打开空窗口；当前 CLI 不接受单文件关联启动")
	}
	if validator, err := exec.LookPath("desktop-file-validate"); err == nil {
		runPageDiffPackageCommand(t, validator, "share/"+applicationID+".desktop")
	}
}

func TestPageDiffNativePackages(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过实际安装包构建")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("安装包支持 Linux amd64 和 arm64")
	}
	nfpm := os.Getenv("NFPM")
	if nfpm == "" {
		nfpm = "nfpm"
	}
	nfpm, err := exec.LookPath(nfpm)
	if err != nil {
		t.Skip("安装包测试需要 nFPM，执行 make install-nfpm 或设置 NFPM")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	build, dist := filepath.Join(dir, "build"), filepath.Join(dir, "dist")
	const version = "9.8.7"
	runPageDiffPackageCommand(t, "make", "-C", root, "package-pagediff-linux", "GOOS=linux", "GOARCH="+runtime.GOARCH,
		"CGO_ENABLED=1", "VERSION="+version, "NFPM="+nfpm, "BUILD_DIR="+build, "DIST_DIR="+dist)
	binary := filepath.Join(build, "bin", "linux-"+runtime.GOARCH, "native", "pagediff")
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	cgoDisabled := false
	for _, setting := range info.Settings {
		if setting.Key == "CGO_ENABLED" {
			cgoDisabled = setting.Value == "0"
		}
	}
	if !cgoDisabled {
		t.Fatal("安装包没有使用独立的 CGO_ENABLED=0 构建")
	}
	if got := strings.TrimSpace(string(runPageDiffPackageCommand(t, binary, "--version"))); got != "PageDiff v"+version {
		t.Fatalf("安装程序版本未使用 Makefile 注入值：%s", got)
	}
	program, err := elf.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	defer program.Close()
	machine, rpmArch, loader := elf.EM_X86_64, "x86_64", "ld-linux-x86-64.so.2"
	if runtime.GOARCH == "arm64" {
		machine, rpmArch, loader = elf.EM_AARCH64, "aarch64", "ld-linux-aarch64.so.1"
	}
	if program.Machine != machine {
		t.Fatalf("安装包 ELF 架构错误：%v", program.Machine)
	}
	libraries, err := program.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{
		"usr/bin/pagediff": binary,
		"usr/share/applications/io.github.zc310.pagediff.desktop":            filepath.Join(root, "cmd/pagediff/share/io.github.zc310.pagediff.desktop"),
		"usr/share/icons/hicolor/scalable/apps/io.github.zc310.pagediff.svg": filepath.Join(root, "cmd/pagediff/share/io.github.zc310.pagediff.svg"),
		"usr/share/doc/pagediff/README.md":                                   filepath.Join(root, "cmd/pagediff/README.md"),
		"usr/share/doc/pagediff/LICENSE":                                     filepath.Join(root, "LICENSE"),
		"usr/share/doc/pagediff/NOTICE":                                      filepath.Join(root, "NOTICE"),
		"usr/share/doc/pagediff/THIRD-PARTY-LICENSES":                        filepath.Join(root, "THIRD-PARTY-LICENSES"),
		"usr/share/doc/pagediff/ADOBE-GB1-NOTICE":                            filepath.Join(root, "internal/cidmap/NOTICE"),
	}
	digests := map[string]string{}
	for name, source := range sources {
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		digests[name] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	cacheScript, err := os.ReadFile("update-caches.sh")
	if err != nil {
		t.Fatal(err)
	}
	pathFor := func(t *testing.T, ext string) string {
		t.Helper()
		paths, err := filepath.Glob(filepath.Join(dist, "*."+ext))
		if err != nil || len(paths) != 1 {
			t.Fatalf("安装包数量错误：%v，%v", paths, err)
		}
		return paths[0]
	}
	fixture := pageDiffPackageFixture{digests: digests, cacheScript: cacheScript, version: version, rpmArch: rpmArch, loader: loader, libraries: libraries}
	t.Run("deb", func(t *testing.T) {
		if _, err := exec.LookPath("dpkg-deb"); err != nil {
			t.Skip("检查 DEB 需要 dpkg-deb")
		}
		fixture.checkDEB(t, pathFor(t, "deb"))
	})
	t.Run("rpm", func(t *testing.T) {
		for _, name := range []string{"rpm", "rpmkeys"} {
			if _, err := exec.LookPath(name); err != nil {
				t.Skipf("检查 RPM 需要 %s", name)
			}
		}
		fixture.checkRPM(t, pathFor(t, "rpm"))
	})
}

type pageDiffPackageFixture struct {
	digests                  map[string]string
	cacheScript              []byte
	version, rpmArch, loader string
	libraries                []string
}

func (f pageDiffPackageFixture) checkDEB(t *testing.T, path string) {
	t.Helper()
	for field, want := range map[string]string{"Package": "pagediff", "Version": f.version + "-1", "Architecture": runtime.GOARCH} {
		if got := strings.TrimSpace(string(runPageDiffPackageCommand(t, "dpkg-deb", "--field", path, field))); got != want {
			t.Fatalf("DEB %s 错误：%s", field, got)
		}
	}
	deps := strings.Split(strings.TrimSpace(string(runPageDiffPackageCommand(t, "dpkg-deb", "--field", path, "Depends"))), ", ")
	for _, dep := range []string{"libc6", "libgtk-3-0 | libgtk-3-0t64", "libgl1", "libegl1", "libepoxy0", "zenity", "poppler-utils", "fontconfig", "xdg-utils", "desktop-file-utils", "hicolor-icon-theme"} {
		if !slices.Contains(deps, dep) {
			t.Errorf("DEB 缺少运行时加载或外部工具依赖 %s", dep)
		}
	}
	for _, dep := range deps {
		if strings.Contains(dep, "webkit") {
			t.Errorf("原生报告不应依赖浏览器运行库：%s", dep)
		}
	}
	if got := strings.TrimSpace(string(runPageDiffPackageCommand(t, "dpkg-deb", "--field", path, "Recommends"))); got != "fonts-noto-cjk" {
		t.Fatal("DEB 未声明推荐的中文字体")
	}
	f.checkDEBFiles(t, runPageDiffPackageCommand(t, "dpkg-deb", "--fsys-tarfile", path))
	control := filepath.Join(t.TempDir(), "control")
	runPageDiffPackageCommand(t, "dpkg-deb", "--control", path, control)
	for _, name := range []string{"postinst", "postrm"} {
		data, err := os.ReadFile(filepath.Join(control, name))
		if err != nil || !bytes.Equal(data, f.cacheScript) {
			t.Fatalf("DEB 缓存脚本错误：%s，%v", name, err)
		}
	}
}

func (f pageDiffPackageFixture) checkDEBFiles(t *testing.T, data []byte) {
	t.Helper()
	archive := tar.NewReader(bytes.NewReader(data))
	seen := map[string]bool{}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		name := strings.TrimPrefix(header.Name, "./")
		data, err := io.ReadAll(archive)
		mode := int64(0644)
		if name == "usr/bin/pagediff" {
			mode = 0755
		}
		if err != nil || seen[name] || f.digests[name] != fmt.Sprintf("%x", sha256.Sum256(data)) || header.Mode != mode || header.Uid != 0 || header.Gid != 0 {
			t.Fatalf("DEB 文件内容或权限错误：%s，%v", name, err)
		}
		seen[name] = true
	}
	if len(seen) != len(f.digests) {
		t.Fatalf("DEB 缺少文件：%v", seen)
	}
}

func (f pageDiffPackageFixture) checkRPM(t *testing.T, path string) {
	t.Helper()
	metadata := runPageDiffRPMCommand(t, "rpm", "-qp", "--queryformat", "%{NAME}\n%{VERSION}-%{RELEASE}\n%{ARCH}\n%{FILEDIGESTALGO}\n", path)
	if string(metadata) != "pagediff\n"+f.version+"-1\n"+f.rpmArch+"\n8\n" {
		t.Fatalf("RPM 元数据错误：%s", metadata)
	}
	runPageDiffRPMCommand(t, "rpmkeys", "--checksig", "--nosignature", path)
	deps := strings.Split(strings.TrimSpace(string(runPageDiffRPMCommand(t, "rpm", "-qp", "--requires", path))), "\n")
	required := make([]string, 0, 14+len(f.libraries))
	required = append(required, "/bin/sh", f.loader+"()(64bit)", "libgtk-3.so.0()(64bit)", "libgdk-3.so.0()(64bit)", "libGL.so.1()(64bit)", "libEGL.so.1()(64bit)", "libepoxy.so.0()(64bit)", "zenity", "poppler-utils", "fontconfig", "xdg-utils", "desktop-file-utils", "hicolor-icon-theme")
	for _, library := range f.libraries {
		required = append(required, library+"()(64bit)")
	}
	for _, dep := range required {
		if !slices.Contains(deps, dep) {
			t.Errorf("RPM 缺少运行库或工具依赖 %s", dep)
		}
	}
	for _, dep := range deps {
		if strings.Contains(dep, "webkit") {
			t.Errorf("原生报告不应依赖浏览器运行库：%s", dep)
		}
	}
	if got := strings.TrimSpace(string(runPageDiffRPMCommand(t, "rpm", "-qp", "--recommends", path))); got != "google-noto-sans-cjk-vf-fonts" {
		t.Fatalf("RPM 未推荐中文字体：%s", got)
	}
	listing := runPageDiffRPMCommand(t, "rpm", "-qp", "--queryformat", "[%{FILENAMES}\t%{FILEMODES:octal}\t%{FILEUSERNAME}\t%{FILEGROUPNAME}\t%{FILEDIGESTS}\n]", path)
	f.checkRPMFiles(t, listing)
	for _, tag := range []string{"POSTTRANS", "POSTUN"} {
		if got := runPageDiffRPMCommand(t, "rpm", "-qp", "--queryformat", "%{"+tag+"}", path); !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(f.cacheScript)) {
			t.Fatalf("RPM 缓存脚本错误：%s", tag)
		}
	}
}

func (f pageDiffPackageFixture) checkRPMFiles(t *testing.T, listing []byte) {
	t.Helper()
	seen := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(listing)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			t.Fatalf("RPM 文件记录错误：%q", line)
		}
		mode, err := strconv.ParseUint(fields[1], 8, 32)
		if err != nil {
			t.Fatal(err)
		}
		if mode&0170000 == 0040000 {
			continue
		}
		name := strings.TrimPrefix(fields[0], "/")
		wantMode := uint64(0100644)
		if name == "usr/bin/pagediff" {
			wantMode = 0100755
		}
		if seen[name] || f.digests[name] != fields[4] || fields[4] == "" || mode != wantMode || fields[2] != "root" || fields[3] != "root" {
			t.Fatalf("RPM 文件内容或权限错误：%s", line)
		}
		seen[name] = true
	}
	if len(seen) != len(f.digests) {
		t.Fatalf("RPM 缺少文件：%v", seen)
	}
}

func TestPageDiffPackageCacheUpdates(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls")
	for _, name := range []string{"update-desktop-database", "gtk-update-icon-cache"} {
		script := "#!/bin/sh\nprintf '%s:%s\\n' \"${0##*/}\" \"$*\" >> \"$PAGEDIFF_CACHE_LOG\"\nexit 9\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("PAGEDIFF_CACHE_LOG", logPath)
	for _, arg := range []string{"configure", "triggered", "remove", "purge", "0", "1", "2", "upgrade", "abort-upgrade", ""} {
		if err := os.WriteFile(logPath, nil, 0600); err != nil {
			t.Fatal(err)
		}
		runPageDiffPackageCommand(t, "/bin/sh", "update-caches.sh", arg)
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		want := "update-desktop-database:/usr/share/applications\ngtk-update-icon-cache:-q -t -f /usr/share/icons/hicolor\n"
		if arg == "upgrade" || arg == "abort-upgrade" || arg == "" {
			want = ""
		}
		if string(data) != want {
			t.Fatalf("缓存更新阶段 %q 的行为错误：%s", arg, data)
		}
	}
}

func runPageDiffRPMCommand(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	// RPM 查询也可能创建数据库锁，全部限定在测试临时目录中。
	return runPageDiffPackageCommand(t, name, append([]string{"--dbpath", t.TempDir()}, args...)...)
}

func runPageDiffPackageCommand(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %v 失败：%v\n%s\n%s", name, args, err, output, diagnostics.Bytes())
	}
	return output
}
