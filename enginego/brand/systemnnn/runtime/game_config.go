package runtime

import (
	"os"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
)

// MaxTextBytes is game_config::max_text_bytes.
const MaxTextBytes = 4 * 1024 * 1024

// FilenameEncoder mirrors resource::FilenameEncoder: it maps an actual
// non-ASCII UTF-8 filename component to original CP932 bytes. ok is false when
// the component cannot be represented without substitution.
type FilenameEncoder = func(utf8Component string) (encoded string, ok bool)

// AsciiLower folds ASCII A-Z only; CP932 bytes are untouched.
func AsciiLower(text string) string {
	bytes := []byte(text)
	for i, c := range bytes {
		if c >= 'A' && c <= 'Z' {
			bytes[i] = c + ('a' - 'A')
		}
	}
	return string(bytes)
}

// normalizeCP932Path normalizes only separators outside CP932 characters and
// folds the result. An invalid path returns empty. This mirrors
// resource::normalize_cp932_path using the resource package primitives.
func normalizeCP932Path(encoded string) string {
	bytes := []byte(encoded)
	start := 0
	for i := 0; i < len(bytes); i++ {
		if resource.CP932Lead(bytes[i]) && i+1 < len(bytes) {
			i++
			continue
		}
		if bytes[i] != '/' && bytes[i] != '\\' {
			continue
		}
		if !resource.ValidComponent(string(bytes[start:i])) {
			return ""
		}
		bytes[i] = '/'
		start = i + 1
	}
	if !resource.ValidComponent(string(bytes[start:])) {
		return ""
	}
	return resource.FoldCP932(string(bytes))
}

// Find resolves a game configuration file. CNameList::LoadInit tries the
// encrypted init2 setup before the text setup; script-side lists keep their
// FXF beside the corresponding XTX. An empty result means "not found"; an
// invalid basename is an error.
func Find(root, folder, name string, encode FilenameEncoder) (string, error) {
	if !resource.ValidComponent(name) {
		return "", errInvalidConfigBasename
	}
	key := resource.FoldCP932(name)
	setup := AsciiLower(folder) == "init"
	text := len(key) >= 4 && key[len(key)-4:] == ".xtx"
	if setup && text {
		encrypted := resource.FindFile(resource.FindDirectory(root, "init2", nil),
			name[:len(name)-4]+".fxf", encode)
		if encrypted != "" {
			return encrypted, nil
		}
	}
	directory := resource.FindDirectory(root, folder, encode)
	path := resource.FindFile(directory, name, encode)
	if setup || !text || path != "" {
		return path, nil
	}
	return resource.FindFile(directory, name[:len(name)-4]+".fxf", encode), nil
}

// ReadText reads a whole configuration file as raw bytes. An empty path or a
// non-regular file yields "". .fxf files are XORed with 0xFF. Files larger
// than MaxTextBytes are rejected rather than truncated.
func ReadText(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil
	}
	if info.Size() > MaxTextBytes {
		return "", &ConfigError{Op: "read", Path: path, Detail: "configuration exceeds text limit"}
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return "", &ConfigError{Op: "read", Path: path, Detail: err.Error()}
	}
	if int64(len(bytes)) != info.Size() {
		return "", &ConfigError{Op: "read", Path: path, Detail: "configuration changed while reading"}
	}
	if strings.EqualFold(extension(path), ".fxf") {
		for i := range bytes {
			bytes[i] ^= 0xff
		}
	}
	return string(bytes), nil
}

// Read resolves and reads a configuration file.
func Read(root, folder, name string, encode FilenameEncoder) (string, error) {
	path, err := Find(root, folder, name, encode)
	if err != nil {
		return "", err
	}
	return ReadText(path)
}

func extension(path string) string {
	base := path
	if index := strings.LastIndexAny(base, "/\\"); index >= 0 {
		base = base[index+1:]
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		// std::filesystem treats a leading dot as part of the stem.
		return ""
	}
	return base[dot:]
}

// ConfigError reports a configuration I/O or format failure.
type ConfigError struct {
	Op     string
	Path   string
	Detail string
}

func (e *ConfigError) Error() string {
	if e.Path == "" {
		return "config " + e.Op + ": " + e.Detail
	}
	return "config " + e.Op + " " + e.Path + ": " + e.Detail
}

type configError string

func (e configError) Error() string { return string(e) }

const errInvalidConfigBasename = configError("Invalid configuration basename")
