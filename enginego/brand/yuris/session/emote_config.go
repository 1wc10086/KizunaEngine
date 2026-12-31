package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
)

const emoteConfigName = "kizuna-yuris-emote.json"

type gameEmoteOptions struct {
	enabled bool
	model   string
	key     *uint32
}

// The reference takes a model key explicitly from the host. Keep it local to
// this game directory, never in launch logs, traces or shared app settings.
func loadGameEmoteConfig(dir string) (gameEmoteOptions, error) {
	const maxBytes = 256
	var out gameEmoteOptions
	invalid := errors.New("invalid local E-mote configuration")
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out, err
	}
	defer root.Close()
	info, err := root.Lstat(emoteConfigName)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return out, invalid
	}
	file, err := root.Open(emoteConfigName)
	if err != nil {
		return out, invalid
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return out, invalid
	}
	var opts struct {
		Enabled bool   `json:"enabled"`
		Model   string `json:"model"`
		Key     string `json:"key"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&opts) != nil || d.Decode(new(any)) != io.EOF {
		return out, invalid
	}
	if !opts.Enabled {
		return out, nil
	}
	if opts.Model != "" && (strings.HasPrefix(opts.Model, "/") || strings.ContainsAny(opts.Model, `\:`) || strings.ContainsFunc(opts.Model, unicode.IsControl)) {
		return out, invalid
	}
	for path := range strings.SplitSeq(opts.Model, "/") {
		if path == "." || path == ".." {
			return out, invalid
		}
	}
	out.enabled, out.model = true, opts.Model
	if opts.Key == "" {
		return out, nil
	}
	var value uint64
	if len(opts.Key) > 2 && (opts.Key[:2] == "0x" || opts.Key[:2] == "0X") {
		value, err = strconv.ParseUint(opts.Key[2:], 16, 32)
	} else {
		value, err = strconv.ParseUint(opts.Key, 10, 32)
	}
	if err != nil {
		return gameEmoteOptions{}, invalid
	}
	k := uint32(value)
	out.key = &k
	return out, nil
}
