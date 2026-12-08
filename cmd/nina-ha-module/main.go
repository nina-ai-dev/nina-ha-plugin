//go:build wasip1

// nina-ha-module: the home-assistant plugin as a WASM module on Nina's contract (nina-live wasmplug/ABI.md), loaded
// into her own process (TinyGo: tinygo build -target=wasip1 -buildmode=c-shared; plain Go: GOOS=wasip1 GOARCH=wasm
// go build -buildmode=c-shared). This file is the edge: her facilities (imports, module "nina") as the plugin's Host,
// and its exports over buffers made once. The plugin itself is package hamod.
package main

import (
	"errors"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"github.com/nina-ai-dev/nina-ha-plugin/hamod"
)

func main() {} // a reactor: Nina calls its exports

var (
	in  [512 << 10]byte // Nina writes a request here (nina_in): a socket's message (256 KB at most), a tool's arguments
	out [1 << 20]byte   // an answer (the home's map and its discovery's report)
	why [4 << 10]byte   // a facility's reason
	p   *hamod.P
)

func ptr(b []byte) uint32 {
	if cap(b) == 0 {
		return 0
	}
	return uint32(uintptr(unsafe.Pointer(unsafe.SliceData(b[:1]))))
}

func sptr(s string) uint32 {
	if len(s) == 0 {
		return 0
	}
	return uint32(uintptr(unsafe.Pointer(unsafe.StringData(s))))
}

func answer(b []byte) uint64 { return uint64(ptr(out[:]))<<32 | uint64(copy(out[:], b)) }

func fail(reason string) uint64 {
	return 1<<63 | uint64(ptr(out[:]))<<32 | uint64(copy(out[:], reason))
}

//go:wasmexport nina_in
func ninaIn(n uint32) uint32 {
	if int(n) > len(in) {
		return 0
	}
	return ptr(in[:])
}

//go:wasmexport nina_start
func ninaStart() uint64 {
	p = hamod.New(host{})
	if err := p.Start(); err != nil {
		return fail(err.Error())
	}
	return answer(nil)
}

//go:wasmexport nina_tick
func ninaTick(now int64) { p.Tick(time.UnixMilli(now)) }

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	s, err := p.Tool(string(in[:nlen]), in[nlen:nlen+alen])
	if err != nil {
		return fail(err.Error())
	}
	if len(s) > len(out) {
		return fail("its answer is larger than its buffer")
	}
	return answer(unsafe.Slice(unsafe.StringData(s), len(s)))
}

//go:wasmexport nina_recv
func ninaRecv(id, kind, n uint32) uint64 {
	p.Recv(id, int(kind), in[:n])
	return answer(nil)
}

//go:wasmexport nina_ui
func ninaUI(n uint32) uint64 {
	code, body := p.UI("", "", nil)
	o := strconv.AppendInt(out[:0], int64(code), 10)
	o = append(o, '\n')
	o = append(o, body...)
	return uint64(ptr(out[:]))<<32 | uint64(len(o))
}

// Nina's facilities (those it uses).

//go:wasmimport nina http
func hostHTTP(reqP, reqN, outP, outCap uint32) int64

//go:wasmimport nina http_start
func hostHTTPStart(reqP, reqN, outP, outCap uint32) int32

//go:wasmimport nina mcp
func hostMCP(reqP, reqN, outP, outCap uint32) int32

//go:wasmimport nina sock_open
func hostSockOpen(specP, specN, outP, outCap uint32) int32

//go:wasmimport nina sock_send
func hostSockSend(id, p, n uint32) int32

//go:wasmimport nina sock_close
func hostSockClose(id uint32) int32

//go:wasmimport nina sock_recv
func hostSockRecv(id, waitMS, outP, outCap uint32) int64

//go:wasmimport nina taste
func hostTaste(reqP, reqN, outP, outCap uint32) int32

//go:wasmimport nina clock
func hostClock(outP, outCap uint32) int32

//go:wasmimport nina tell
func hostTell(actP, actN, argP, argN, outP, outCap uint32) int32

//go:wasmimport nina log
func hostLog(p, n uint32)

type host struct{}

func n32(b []byte) uint32 { return uint32(len(b)) }

// result is a facility's length, or its reason (in the buffer it wrote into) as an error.
func result(n int32, buf []byte) (int, error) {
	if n < 0 {
		return 0, errors.New(string(buf[:min(int(-n), len(buf))]))
	}
	return int(n), nil
}

func (host) HTTP(req, o []byte) (int, int, error) {
	r := hostHTTP(ptr(req), n32(req), ptr(o), n32(o))
	runtime.KeepAlive(req)
	if r < 0 {
		_, err := result(int32(r), o)
		return 0, 0, err
	}
	return int(r >> 32), int(uint32(r)), nil
}

func (host) HTTPStart(req []byte) (uint32, error) {
	n := hostHTTPStart(ptr(req), n32(req), ptr(why[:]), n32(why[:]))
	runtime.KeepAlive(req)
	id, err := result(n, why[:])
	return uint32(id), err
}

func (host) MCP(req, o []byte) (int, error) {
	n := hostMCP(ptr(req), n32(req), ptr(o), n32(o))
	runtime.KeepAlive(req)
	return result(n, o)
}

func (host) SockOpen(spec []byte) (uint32, error) {
	n := hostSockOpen(ptr(spec), n32(spec), ptr(why[:]), n32(why[:]))
	runtime.KeepAlive(spec)
	id, err := result(n, why[:])
	return uint32(id), err
}

func (host) SockSend(id uint32, frame []byte) error {
	n := hostSockSend(id, ptr(frame), n32(frame))
	runtime.KeepAlive(frame)
	switch {
	case n == -1:
		return errors.New("the socket is closed")
	case n < 0:
		return errors.New("the frame was refused (her log says why)")
	}
	return nil
}

func (host) SockClose(id uint32) { hostSockClose(id) }

func (host) SockRecv(id uint32, waitMS int, o []byte) (int, int, error) {
	r := hostSockRecv(id, uint32(waitMS), ptr(o), n32(o))
	if r < 0 {
		_, err := result(int32(r), o)
		return 0, 0, err
	}
	return int(r >> 32), int(uint32(r)), nil
}

func (host) Taste(req, o []byte) (int, error) {
	n := hostTaste(ptr(req), n32(req), ptr(o), n32(o))
	runtime.KeepAlive(req)
	return result(n, o)
}

func (host) Clock(o []byte) (int, error) { return result(hostClock(ptr(o), n32(o)), o) }

func (host) Tell(action string, arg []byte) error {
	_, err := result(hostTell(sptr(action), uint32(len(action)), ptr(arg), n32(arg), ptr(why[:]), n32(why[:])), why[:])
	runtime.KeepAlive(arg)
	return err
}

func (host) Log(line string) { hostLog(sptr(line), uint32(len(line))); runtime.KeepAlive(line) }

func (host) Env(key string) string { v, _ := syscall.Getenv(key); return v }
