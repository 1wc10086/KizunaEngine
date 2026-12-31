package render

import "sync"

// rgbPool recycles temporary RGB byte buffers. The layers keep their own
// long-lived surfaces; this pool is for short-lived copies such as the
// shift-screen source and wipe staging buffers, which would otherwise churn
// the garbage collector every frame.
var rgbPool = sync.Pool{New: func() any {
	b := make([]byte, 0, 64*1024)
	return &b
}}

func acquireRGB(size int) []byte {
	holder := rgbPool.Get().(*[]byte)
	b := *holder
	if cap(b) < size {
		b = make([]byte, size)
	} else {
		b = b[:size]
	}
	return b
}

func releaseRGB(b []byte) {
	if b == nil || cap(b) > MaxPixels*3 {
		return
	}
	b = b[:0]
	rgbPool.Put(&b)
}
