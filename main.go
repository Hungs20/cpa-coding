package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct {
	void* ptr;
	size_t len;
} cliproxy_buffer;

typedef int (*cliproxy_host_call_fn)(void*, const char*, const uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_host_free_fn)(void*, size_t);

typedef struct {
	uint32_t abi_version;
	void* host_ctx;
	cliproxy_host_call_fn call;
	cliproxy_host_free_fn free_buffer;
} cliproxy_host_api;

typedef int (*cliproxy_plugin_call_fn)(char*, uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_plugin_free_fn)(void*, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);

typedef struct {
	uint32_t abi_version;
	cliproxy_plugin_call_fn call;
	cliproxy_plugin_free_fn free_buffer;
	cliproxy_plugin_shutdown_fn shutdown;
} cliproxy_plugin_api;

static int cpa_call_host(const cliproxy_host_api* host, const char* method, const uint8_t* req, size_t req_len, cliproxy_buffer* resp) {
	if (host == NULL || host->call == NULL) {
		return -1;
	}
	return host->call(host->host_ctx, method, req, req_len, resp);
}

static void cpa_free_host_buffer(const cliproxy_host_api* host, void* ptr, size_t len) {
	if (host != NULL && host->free_buffer != NULL && ptr != NULL) {
		host->free_buffer(ptr, len);
	}
}

extern int cliproxyPluginCall(char*, uint8_t*, size_t, cliproxy_buffer*);
extern void cliproxyPluginFree(void*, size_t);
extern void cliproxyPluginShutdown(void);
*/
import "C"

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"

	"cpadashboard/internal/v8plugin"
)

//go:embed web/dist/index.html
var embeddedDashboardHTML []byte

const abiVersion uint32 = 1

var (
	hostMu  sync.RWMutex
	hostAPI *C.cliproxy_host_api
)

func init() {
	inst := v8plugin.GetInstance()
	inst.SetEmbeddedHTML(embeddedDashboardHTML)
	inst.SetHostCaller(callHostMethod)
}

func main() {}

func callHostMethod(method string, reqPayload []byte) ([]byte, error) {
	hostMu.RLock()
	h := hostAPI
	hostMu.RUnlock()

	if h == nil {
		return nil, fmt.Errorf("cliproxy host API is unavailable")
	}

	cMethod := C.CString(method)
	defer C.free(unsafe.Pointer(cMethod))

	var reqPtr *C.uint8_t
	if len(reqPayload) > 0 {
		cBuf := C.CBytes(reqPayload)
		defer C.free(cBuf)
		reqPtr = (*C.uint8_t)(cBuf)
	}

	var respBuf C.cliproxy_buffer
	rc := C.cpa_call_host(h, cMethod, reqPtr, C.size_t(len(reqPayload)), &respBuf)

	var respBytes []byte
	if respBuf.ptr != nil && respBuf.len > 0 {
		respBytes = C.GoBytes(respBuf.ptr, C.int(respBuf.len))
		C.cpa_free_host_buffer(h, respBuf.ptr, respBuf.len)
	}

	if len(respBytes) > 0 {
		var env v8plugin.Envelope
		if err := json.Unmarshal(respBytes, &env); err == nil {
			if !env.OK {
				if env.Error != nil {
					return nil, env.Error
				}
				return nil, fmt.Errorf("host callback %s failed", method)
			}
			return env.Result, nil
		}
	}

	if rc != 0 {
		return nil, fmt.Errorf("host callback %s returned code %d", method, int(rc))
	}
	return nil, nil
}

//export cliproxy_plugin_init
func cliproxy_plugin_init(host *C.cliproxy_host_api, pluginAPI *C.cliproxy_plugin_api) C.int {
	if pluginAPI == nil {
		return 1
	}
	hostMu.Lock()
	hostAPI = host
	hostMu.Unlock()

	pluginAPI.abi_version = C.uint32_t(abiVersion)
	pluginAPI.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	pluginAPI.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	pluginAPI.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, response *C.cliproxy_buffer) C.int {
	if response != nil {
		response.ptr = nil
		response.len = 0
	}
	if method == nil {
		writeResponse(response, errorEnvelope("invalid_method", "method name is required"))
		return 1
	}

	var requestBytes []byte
	if request != nil && requestLen > 0 {
		requestBytes = C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
	}

	methodStr := C.GoString(method)
	respBytes, err := v8plugin.GetInstance().HandleCall(methodStr, requestBytes)
	if err != nil {
		writeResponse(response, errorEnvelope("plugin_error", err.Error()))
		return 1
	}

	writeResponse(response, respBytes)
	return 0
}

//export cliproxyPluginFree
func cliproxyPluginFree(ptr unsafe.Pointer, _ C.size_t) {
	if ptr != nil {
		C.free(ptr)
	}
}

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() {
	_, _ = v8plugin.GetInstance().HandleCall("plugin.shutdown", nil)
	hostMu.Lock()
	hostAPI = nil
	hostMu.Unlock()
}

func writeResponse(response *C.cliproxy_buffer, raw []byte) {
	if response == nil || len(raw) == 0 {
		return
	}
	ptr := C.CBytes(raw)
	if ptr == nil {
		return
	}
	response.ptr = ptr
	response.len = C.size_t(len(raw))
}

func errorEnvelope(code, message string) []byte {
	env := v8plugin.Envelope{
		OK: false,
		Error: &v8plugin.EnvelopeError{
			Code:    code,
			Message: message,
		},
	}
	raw, _ := json.Marshal(env)
	return raw
}
