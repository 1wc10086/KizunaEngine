package rfvpsave

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"slices"
	"unicode/utf8"
)

const maxPayload = 64 << 20

var (
	charType = reflect.TypeFor[Char]()
	valueType = reflect.TypeFor[Value]()
)

// splitChunk mirrors snapshot_codec.rs. Never consume a thumbnail as state or
// decode a postcard (console) footer using the fixed-width mobile codec.
func splitChunk(file []byte, magic string) (prefix, payload []byte, err error) {
	end := len(file)
	if end < 8 || string(file[end-4:]) != magic {
		return nil, nil, fmt.Errorf("rfvp save: %s footer missing", magic)
	}
	n := int(binary.LittleEndian.Uint32(file[end-8:]))
	if n < 0 || n > maxPayload || n > end-8 {
		return nil, nil, fmt.Errorf("rfvp save: invalid %s chunk length %d", magic, n)
	}
	start := end - 8 - n
	return file[:start], file[start:end-8], nil
}

func appendChunk(prefix []byte, value any, magic string) ([]byte, error) {
	var c codec
	c.write(reflect.ValueOf(value), 0)
	if c.err != nil {
		return nil, c.err
	}
	if c.out.Len() > maxPayload {
		return nil, fmt.Errorf("rfvp save: state is too large")
	}
	out := append(prefix, c.out.Bytes()...)
	out = binary.LittleEndian.AppendUint32(out, uint32(c.out.Len()))
	return append(out, magic...), nil
}

func decode(data []byte, out any) error {
	c := codec{in: data}
	c.read(reflect.ValueOf(out).Elem(), 0)
	if c.err != nil {
		return c.err
	}
	if len(c.in) != 0 {
		return fmt.Errorf("rfvp save: %d trailing state bytes", len(c.in))
	}
	return nil
}

type codec struct {
	in  []byte
	out bytes.Buffer
	err error
}

func (c *codec) take(n int) []byte {
	if n < 0 || n > len(c.in) {
		c.err = fmt.Errorf("rfvp save: truncated state")
		return nil
	}
	b := c.in[:n]
	c.in = c.in[n:]
	return b
}

func (c *codec) uint(n int) uint64 {
	data := c.take(n)
	var v uint64
	for i, b := range data {
		v |= uint64(b) << (8 * i)
	}
	return v
}

func (c *codec) put(v uint64, n int) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	c.out.Write(b[:n])
}

func (c *codec) count(limit int) int {
	n := c.uint(8)
	if n > uint64(limit) || n > uint64(len(c.in)) {
		c.err = fmt.Errorf("rfvp save: invalid sequence length %d", n)
		return 0
	}
	return int(n)
}

func (c *codec) flag() bool {
	n := c.uint(1)
	if n > 1 {
		c.err = fmt.Errorf("rfvp save: invalid option or boolean %d", n)
	}
	return n != 0
}

// read/write are deliberately restricted to V1 schema types. Lists, maps and
// strings use u64 counts; structs have neither padding nor field names.
func (c *codec) read(v reflect.Value, depth int) {
	if c.err != nil {
		return
	}
	if depth > 96 {
		c.err = fmt.Errorf("rfvp save: nested value exceeds depth limit")
		return
	}
	switch v.Type() {
	case charType:
		r, n := utf8.DecodeRune(c.in)
		if n == 0 || r == utf8.RuneError && n == 1 {
			c.err = fmt.Errorf("rfvp save: invalid char")
			return
		}
		c.take(n)
		v.SetInt(int64(r))
		return
	case valueType:
		v.Field(0).SetUint(c.uint(4))
		for _, field := range c.variantFields(v.Field(0).Uint()) {
			c.read(v.Field(field), depth+1)
		}
		return
	}

	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			c.read(v.Field(i), depth+1)
		}
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(c.uint(int(v.Type().Size())))
	case reflect.Int16:
		v.SetInt(int64(int16(c.uint(2))))
	case reflect.Int32:
		v.SetInt(int64(int32(c.uint(4))))
	case reflect.Float32:
		v.SetFloat(float64(math.Float32frombits(uint32(c.uint(4)))))
	case reflect.Bool:
		v.SetBool(c.flag())
	case reflect.String:
		b := c.take(c.count(maxPayload))
		if !utf8.Valid(b) {
			c.err = fmt.Errorf("rfvp save: invalid UTF-8 string")
		}
		v.SetString(string(b))
	case reflect.Pointer:
		if c.flag() && c.err == nil {
			v.Set(reflect.New(v.Type().Elem()))
			c.read(v.Elem(), depth+1)
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			v.SetBytes(c.take(c.count(maxPayload)))
			return
		}
		n := c.count(1 << 18)
		if c.err != nil {
			return
		}
		if v.Type() == reflect.TypeFor[[]uint32]() {
			raw := c.take(n * 4)
			if c.err == nil {
				values := make([]uint32, n)
				for i := range values {
					values[i] = binary.LittleEndian.Uint32(raw[i*4:])
				}
				v.Set(reflect.ValueOf(values))
			}
			return
		}
		v.Set(reflect.MakeSlice(v.Type(), n, n))
		for i := 0; i < n && c.err == nil; i++ {
			c.read(v.Index(i), depth+1)
		}
	case reflect.Map:
		n := c.count(1 << 16)
		v.Set(reflect.MakeMapWithSize(v.Type(), n))
		for i := 0; i < n && c.err == nil; i++ {
			key := reflect.New(v.Type().Key()).Elem()
			value := reflect.New(v.Type().Elem()).Elem()
			c.read(key, depth+1)
			c.read(value, depth+1)
			v.SetMapIndex(key, value)
		}
	default:
		c.err = fmt.Errorf("rfvp save: unsupported field %v", v.Type())
	}
}

func (c *codec) write(v reflect.Value, depth int) {
	if c.err != nil {
		return
	}
	if depth > 96 || c.out.Len() > maxPayload {
		c.err = fmt.Errorf("rfvp save: state exceeds encoding limits")
		return
	}
	switch v.Type() {
	case charType:
		c.out.WriteRune(rune(v.Int()))
		return
	case valueType:
		kind := v.Field(0).Uint()
		c.put(kind, 4)
		for _, field := range c.variantFields(kind) {
			c.write(v.Field(field), depth+1)
		}
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			c.write(v.Field(i), depth+1)
		}
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		c.put(v.Uint(), int(v.Type().Size()))
	case reflect.Int16, reflect.Int32:
		c.put(uint64(v.Int()), int(v.Type().Size()))
	case reflect.Float32:
		c.put(uint64(math.Float32bits(float32(v.Float()))), 4)
	case reflect.Bool:
		if v.Bool() {
			c.out.WriteByte(1)
		} else {
			c.out.WriteByte(0)
		}
	case reflect.String:
		c.put(uint64(v.Len()), 8)
		c.out.WriteString(v.String())
	case reflect.Pointer:
		if v.IsNil() {
			c.out.WriteByte(0)
		} else {
			c.out.WriteByte(1)
			c.write(v.Elem(), depth+1)
		}
	case reflect.Slice:
		c.put(uint64(v.Len()), 8)
		if v.Type().Elem().Kind() == reflect.Uint8 {
			c.out.Write(v.Bytes())
			return
		}
		if v.Type() == reflect.TypeFor[[]uint32]() {
			// The read-text bitmap alone is 256K words. Encode these directly
			// so both periodic checkpoints and slot saves skip reflection per word.
			c.out.Grow(v.Len() * 4)
			raw := c.out.AvailableBuffer()
			for _, value := range v.Interface().([]uint32) {
				raw = binary.LittleEndian.AppendUint32(raw, value)
			}
			c.out.Write(raw)
			return
		}
		for i := 0; i < v.Len() && c.err == nil; i++ {
			c.write(v.Index(i), depth+1)
		}
	case reflect.Map:
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int {
			if a.Uint() < b.Uint() {
				return -1
			}
			if a.Uint() > b.Uint() {
				return 1
			}
			return 0
		})
		c.put(uint64(len(keys)), 8)
		for _, key := range keys {
			c.write(key, depth+1)
			c.write(v.MapIndex(key), depth+1)
		}
	default:
		c.err = fmt.Errorf("rfvp save: unsupported field %v", v.Type())
	}
}

func (c *codec) variantFields(kind uint64) []int {
	switch kind {
	case 0, 1:
		return nil
	case 2:
		return []int{1}
	case 3:
		return []int{2}
	case 4:
		return []int{3}
	case 5:
		return []int{3, 4}
	case 6:
		return []int{5}
	case 7:
		return []int{6}
	default:
		c.err = fmt.Errorf("rfvp save: invalid Variant %d", kind)
		return nil
	}
}
