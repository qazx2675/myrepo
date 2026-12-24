//go:build acctonly

package main

import (
	"io"

	"biostool/internal/uitext"
)

// acctHTTPNotes 는 계정 작업 결과 끝에 거기 나온 HTTP 코드의 설명을 냅니다.
func acctHTTPNotes(w io.Writer, groups ...[]*acctHost) {
	var hits []uitext.HTTPHit
	for _, h := range flattenAcct(groups) {
		hits = append(hits, uitext.Count(h.Status != StatusAuthFail, h.Detail)...)
	}
	printNotesFor(w, hits)
}
