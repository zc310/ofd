// Package external 根据显式加载的配置调用本地程序生成 PDF，并按需继续转换为 OFD。
package external

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v4"

	"github.com/zc310/ofd/pkg/converter"
)

const (
	inputPlaceholder  = "{input}"
	outputPlaceholder = "{output}"
)

var errInvalidConfig = errors.New("外部转换配置无效")

type configFile struct {
	Providers map[string]providerConfig `yaml:"providers"`
	Routes    map[string]string         `yaml:"routes"`
}

type providerConfig struct {
	Command        string        `yaml:"command"`
	Args           []string      `yaml:"args"`
	Timeout        time.Duration `yaml:"timeout"`
	MaxConcurrency int           `yaml:"max_concurrency"`
}

type provider struct {
	providerConfig

	name  string
	slots chan struct{}
}

// Config 保存已校验的扩展名路由。同一个配置可并发复用，指向同一后端的路由共享并发限额。
type Config struct {
	routes map[string]*provider
}

// LoadConfig 从本地文件加载外部转换配置。
func LoadConfig(filename string) (*Config, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("打开外部转换配置 %q 失败: %w", filename, err)
	}
	defer file.Close()

	config, err := ParseConfig(file)
	if err != nil {
		return nil, fmt.Errorf("读取外部转换配置 %q 失败: %w", filename, err)
	}
	return config, nil
}

// ParseConfig 读取一个 YAML 文档并校验其后端和扩展名。可执行文件在实际使用时查找。
func ParseConfig(input io.Reader) (*Config, error) {
	decoder := yaml.NewDecoder(input)
	decoder.KnownFields(true)
	var file configFile
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidConfig, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidConfig, err)
		}
		return nil, fmt.Errorf("%w: 只能包含一个 YAML 文档", errInvalidConfig)
	}
	if len(file.Routes) == 0 {
		return nil, fmt.Errorf("%w: routes 不能为空", errInvalidConfig)
	}

	providers := make(map[string]*provider, len(file.Providers))
	for name, settings := range file.Providers {
		if err := settings.validate(name); err != nil {
			return nil, err
		}
		p := &provider{name: name, providerConfig: settings}
		if settings.MaxConcurrency > 0 {
			p.slots = make(chan struct{}, settings.MaxConcurrency)
		}
		providers[name] = p
	}

	config := &Config{routes: make(map[string]*provider, len(file.Routes))}
	for suffix, name := range file.Routes {
		extension := normalizeExtension(suffix)
		if !validExtension(extension) {
			return nil, fmt.Errorf("%w: 无效的扩展名 %q", errInvalidConfig, suffix)
		}
		if extension == "pdf" || extension == "ofd" {
			return nil, fmt.Errorf("%w: .%s 是内置格式，不能配置外部路由", errInvalidConfig, extension)
		}
		if _, exists := config.routes[extension]; exists {
			return nil, fmt.Errorf("%w: 重复的扩展名 %q", errInvalidConfig, extension)
		}
		p, ok := providers[name]
		if !ok {
			return nil, fmt.Errorf("%w: .%s 引用了未定义的后端 %q", errInvalidConfig, extension, name)
		}
		config.routes[extension] = p
	}
	return config, nil
}

func (settings *providerConfig) validate(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: 后端名称不能为空", errInvalidConfig)
	}
	settings.Command = strings.TrimSpace(settings.Command)
	if settings.Command == "" {
		return fmt.Errorf("%w: 后端 %q 必须设置 command", errInvalidConfig, name)
	}
	if settings.Timeout < 0 || settings.MaxConcurrency < 0 {
		return fmt.Errorf("%w: 后端 %q 的 timeout 和 max_concurrency 不能为负数", errInvalidConfig, name)
	}
	var hasInput, hasOutput bool
	for _, arg := range settings.Args {
		hasInput = hasInput || strings.Contains(arg, inputPlaceholder)
		hasOutput = hasOutput || strings.Contains(arg, outputPlaceholder)
	}
	if !hasInput || !hasOutput {
		return fmt.Errorf("%w: 后端 %q 的 args 必须包含 %s 和 %s", errInvalidConfig, name, inputPlaceholder, outputPlaceholder)
	}
	return nil
}

func normalizeExtension(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.TrimPrefix(value, ".")
}

func validExtension(value string) bool {
	if value == "" || strings.ContainsAny(value, `./\:*?"<>|`) {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) == -1
}

// HasRoute 报告是否存在与 Route 相同条件匹配的后端。
func (c *Config) HasRoute(from, filename, to string) bool {
	_, p := c.lookup(from, filename, to)
	return p != nil
}

// Extensions 返回已配置的输入扩展名快照，包含前导点并按字典序排列。
func (c *Config) Extensions() []string {
	if c == nil {
		return nil
	}
	extensions := make([]string, 0, len(c.routes))
	for extension := range c.routes {
		extensions = append(extensions, "."+extension)
	}
	sort.Strings(extensions)
	return extensions
}

// Route 选择生成 PDF 的后端，仅匹配 pdf 和 ofd 目标。显式 from 优先，否则匹配
// 文件名最后一个后缀。大小写和前导点不影响匹配。无匹配或配置为 nil 时返回 nil。
func (c *Config) Route(from, filename, to string) converter.ExternalPDFRoute {
	extension, p := c.lookup(from, filename, to)
	if p == nil {
		return nil
	}
	return func(input any, output io.Writer, conv *converter.Converter) error {
		return p.convert(input, output, conv, "."+extension, to)
	}
}

func (c *Config) lookup(from, filename, to string) (string, *provider) {
	if c == nil || (to != "pdf" && to != "ofd") {
		return "", nil
	}
	if strings.TrimSpace(from) == "" {
		from = filepath.Ext(filename)
	}
	extension := normalizeExtension(from)
	return extension, c.routes[extension]
}
