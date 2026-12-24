package main

// korean.go — 결과 코드·열 이름을 화면에서만 한글로 보입니다. 결과 파일과 저장하는 파일은 코드 그대로입니다.

import (
	"os"
	"strings"

	"biostool/internal/uitext"
)

// asciiScreen 은 한글을 보일 수 없는 화면입니다 (BIOS_SCREEN=ascii): 결과를 영어 코드로 둡니다.
var asciiScreen = os.Getenv("BIOS_SCREEN") == "ascii"

func koName(code string) string {
	if asciiScreen {
		return code
	}
	if code == "OK" {
		return "정상"
	}
	return uitext.Acct(code)
}

// koResult 는 상태 칸입니다: "user1=OK user2=NEED_CREATE" → "user1 정상 · user2 생성 필요".
func koResult(s string) string {
	if asciiScreen {
		return s
	}
	parts := strings.Fields(s)
	for i, p := range parts {
		name, codes, ok := strings.Cut(p, "=")
		if !ok {
			name, codes = "", p
		}
		cs := strings.Split(codes, ",")
		for j, c := range cs {
			cs[j] = koName(c)
			if name != "" {
				cs[j] = strings.TrimPrefix(cs[j], name+" ")
			}
		}
		if parts[i] = strings.Join(cs, ", "); name != "" {
			parts[i] = name + " " + parts[i]
		}
	}
	return strings.Join(parts, " · ")
}

// koDetail 은 사유 글 안의 코드와 통신 오류 원문을 바꿉니다.
func koDetail(s string) string {
	if asciiScreen {
		return s
	}
	return uitext.Text(s, koName)
}

var koHeads = map[string]string{"hostname": "호스트 이름", "ip": "관리 IP", "vendor": "벤더", "model": "모델", "op": "작업", "method": "방법",
	"result": "결과", "rollback": "되돌림", "detail": "상세", "warn": "주의", "account": "계정", "role": "권한", "tag": "태그"}

var koOps = map[string]string{"create": "생성", "change": "비밀번호 변경", "verify": "확인", "reset": "비밀번호 재설정"}

// koCell 은 상세 화면의 한 줄(열 이름, 값)입니다.
func koCell(name, v string) (string, string) {
	if asciiScreen {
		return name, v
	}
	switch name {
	case "result", "rollback":
		v = koName(v)
	case "detail", "warn":
		v = koDetail(v)
	case "op":
		if n, ok := koOps[v]; ok {
			v = n
		}
	}
	if h, ok := koHeads[name]; ok {
		name = h
	}
	return name, v
}

// hostShown 은 태그가 있으면 "svr001 [태그]" 입니다.
func hostShown(r row) string {
	for _, x := range r.sub {
		if x.tag != "" && x.tag != "-" {
			return r.host + " [" + x.tag + "]"
		}
	}
	return r.host
}

// httpNotes 는 지금 보이는 서버들의 사유에 나온 HTTP 코드 설명입니다 (화면 오른쪽 아래, 오류가 없으면 0줄).
func httpNotes(rows []row, w int) []string {
	if asciiScreen {
		return nil
	}
	var hits []uitext.HTTPHit
	for _, s := range rows {
		seen := map[string]bool{}
		for _, r := range s.sub {
			if classify(r.result) == catOK || seen[r.detail] {
				continue
			}
			seen[r.detail] = true
			hits = append(hits, uitext.Count(r.result != "AUTH_FAIL", r.detail)...)
		}
	}
	ls := uitext.HTTPLines(uitext.Merge(hits))
	max := 0
	for _, l := range ls {
		if n := tuiStrWidth(l); n > max {
			max = n
		}
	}
	for i, l := range ls {
		pad := " "
		if w >= 100 {
			pad = strings.Repeat(" ", w-max-1)
		}
		if l = tuiTrunc(pad+l, w); i%2 == 0 {
			l = tuiPaint(true, "33", l)
		}
		ls[i] = l
	}
	return ls
}
