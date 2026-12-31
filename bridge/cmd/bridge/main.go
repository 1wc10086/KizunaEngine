// Command bridge exports the Go playback ABI for the Apple c-archive.
// Lua translation links separately and does not share the Go runtime.
package main

/* #include <stdlib.h> */
import "C"

import (
	"unsafe"

	"kizuna/enginego/capi"
)

// ---- engine ----

//export KzEngineCreate
func KzEngineCreate() unsafe.Pointer {
	return capi.Create()
}

//export KzEngineDestroy
func KzEngineDestroy(h unsafe.Pointer) {
	capi.Destroy(h)
}

//export KzEngineInvoke
func KzEngineInvoke(h unsafe.Pointer, req unsafe.Pointer, reqLen C.int, outLen *C.int) unsafe.Pointer {
	var request []byte
	if req != nil && reqLen > 0 {
		request = unsafe.Slice((*byte)(req), int(reqLen))
	}
	response := capi.Invoke(h, request)
	if outLen != nil {
		*outLen = C.int(len(response))
	}
	return C.CBytes(response)
}

//export KzEngineFree
func KzEngineFree(p unsafe.Pointer) {
	if p != nil {
		C.free(p)
	}
}

//export KzEngineVersion
func KzEngineVersion() *C.char {
	return C.CString(capi.Version())
}

func main() {}
