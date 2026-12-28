package main

/*
#cgo CFLAGS: -I.
#cgo LDFLAGS: -ldl
#include <stdlib.h>
#include "ort_bridge.h"
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

type OrtEnv struct {
	ptr     *C.LayaOrtEnv
	version string
}

func NewOrtEnv(soPath string, logSeverity int) (*OrtEnv, error) {
	cPath := C.CString(soPath)
	defer C.free(unsafe.Pointer(cPath))

	errBuf := make([]byte, 1024)
	ptr := C.laya_ort_init(cPath, C.int(logSeverity), (*C.char)(unsafe.Pointer(&errBuf[0])), C.int(len(errBuf)))
	if ptr == nil {
		return nil, fmt.Errorf("ORT init (%s): %s", soPath, cStrFromBuf(errBuf))
	}
	ver := C.GoString(C.laya_ort_version(ptr))
	return &OrtEnv{ptr: ptr, version: ver}, nil
}

func (e *OrtEnv) Close() {
	if e != nil && e.ptr != nil {
		C.laya_ort_free_env(e.ptr)
		e.ptr = nil
	}
}

func (e *OrtEnv) Version() string {
	return e.version
}

type OrtSession struct {
	ptr *C.LayaOrtSession
}

func (e *OrtEnv) NewSession(modelPath string, intraOp, interOp int) (*OrtSession, error) {
	cModel := C.CString(modelPath)
	defer C.free(unsafe.Pointer(cModel))

	errBuf := make([]byte, 1024)
	ptr := C.laya_ort_session_create(
		e.ptr, cModel, C.int(intraOp), C.int(interOp),
		(*C.char)(unsafe.Pointer(&errBuf[0])), C.int(len(errBuf)),
	)
	if ptr == nil {
		return nil, fmt.Errorf("ORT session create (%s): %s", modelPath, cStrFromBuf(errBuf))
	}
	return &OrtSession{ptr: ptr}, nil
}

func (s *OrtSession) Close() {
	if s != nil && s.ptr != nil {
		C.laya_ort_session_free(s.ptr)
		s.ptr = nil
	}
}

func (s *OrtSession) Run(seq EncodedSequence) ([]float32, [2]float32, error) {
	var act [2]float32
	if len(seq.InputIDs) == 0 || len(seq.MarkerPos) == 0 {
		return nil, act, fmt.Errorf("empty sequence or markers")
	}
	numMarkers := len(seq.MarkerPos)
	logits := make([]float32, numMarkers)
	errBuf := make([]byte, 1024)

	rc := C.laya_ort_run(
		s.ptr,
		(*C.int64_t)(unsafe.Pointer(&seq.InputIDs[0])),
		(*C.int64_t)(unsafe.Pointer(&seq.AttentionMask[0])),
		C.int64_t(len(seq.InputIDs)),
		(*C.int64_t)(unsafe.Pointer(&seq.MarkerPos[0])),
		(*C.uint8_t)(unsafe.Pointer(&seq.MarkerMask[0])),
		C.int64_t(numMarkers),
		C.int64_t(seq.QType),
		(*C.float)(unsafe.Pointer(&logits[0])),
		(*C.float)(unsafe.Pointer(&act[0])),
		(*C.char)(unsafe.Pointer(&errBuf[0])),
		C.int(len(errBuf)),
	)
	if rc != 0 {
		return nil, act, fmt.Errorf("ORT run: %s", cStrFromBuf(errBuf))
	}
	return logits, act, nil
}

// SessionPool holds N independent OrtSessions (e.g. 4 workers x 2 intra_op threads = 8 physical cores).
type SessionPool struct {
	ch       chan *OrtSession
	sessions []*OrtSession
	mu       sync.Mutex
	closed   bool
}

func NewSessionPool(env *OrtEnv, modelPath string, workers, intraOp, interOp int) (*SessionPool, error) {
	if workers < 1 {
		workers = 1
	}
	pool := &SessionPool{
		ch:       make(chan *OrtSession, workers),
		sessions: make([]*OrtSession, 0, workers),
	}
	for i := 0; i < workers; i++ {
		sess, err := env.NewSession(modelPath, intraOp, interOp)
		if err != nil {
			pool.Close()
			return nil, fmt.Errorf("worker %d/%d: %w", i+1, workers, err)
		}
		pool.sessions = append(pool.sessions, sess)
		pool.ch <- sess
	}
	return pool, nil
}

func (p *SessionPool) Acquire() *OrtSession {
	return <-p.ch
}

func (p *SessionPool) Release(s *OrtSession) {
	p.ch <- s
}

func (p *SessionPool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	for _, s := range p.sessions {
		s.Close()
	}
}

func cStrFromBuf(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}
