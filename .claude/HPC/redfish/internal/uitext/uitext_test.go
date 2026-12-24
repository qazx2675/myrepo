package uitext

import (
	"regexp"
	"strings"
	"testing"
)

// 뜻이 다른 두 코드가 같은 한글이면 화면에서 구별할 수 없다. 같은 뜻으로 정한 것만 예외.
func TestNamesDistinct(t *testing.T) {
	same := map[string]bool{"FAIL|DIFF": true, "DIFF|FAIL": true, "NEED_CREATE|FALLBACK": true, "FALLBACK|NEED_CREATE": true, "MISSING|NO_ACCOUNT": true, "NO_ACCOUNT|MISSING": true}
	for _, m := range []map[string]string{Names, AcctNames} {
		at := map[string]string{}
		for c, n := range m {
			if o, ok := at[n]; ok && !same[o+"|"+c] {
				t.Errorf("%s 와 %s 가 모두 %q", o, c, n)
			}
			at[n] = c
			if n == "" || regexp.MustCompile(`[A-Z]{3,}_|^[A-Z_/]+$`).MatchString(n) {
				t.Errorf("%s: 한글 이름이 아님 %q", c, n)
			}
		}
	}
	for c, n := range AcctNames {
		if o, ok := Names[c]; ok && o != n && c != "CHANGED" {
			t.Errorf("%s 의 이름이 두 표에서 다름: %q / %q", c, o, n)
		}
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"DIFF [재부팅하면 Enabled]":            "기준과 다름 [재부팅하면 Enabled]",
		"PENDING_EXISTS; MAPPING_MISSING": "다른 변경이 재부팅 대기 중; 이 서버에 맞는 속성 없음",
		"메모: ERROR from BMC, HTTP_ERROR":  "메모: ERROR from BMC, 요청 오류",
		"SYS_UNKNOWN_THING":               "SYS_UNKNOWN_THING",
		"":                                "",
	} {
		if got := Text(in, Status); got != want {
			t.Errorf("%q → %q, 기대 %q", in, got, want)
		}
	}
	if Acct("CHANGED") == Status("CHANGED") {
		t.Error("CHANGED 는 뜻이 달라 이름도 달라야 함")
	}
}

// 나온 코드만, 많은 순으로 세 가지까지 설명한다.
func TestHTTPLines(t *testing.T) {
	if l := HTTPLines(Count(false, "정상", "HTTP 200", "값 HTTP/1.1")); len(l) != 0 {
		t.Errorf("오류가 없는데 설명이 나옴: %q", l)
	}
	l := HTTPLines(Count(true, "거부 (HTTP 403)", "HTTP 403 · HTTP 403", "HTTP 500", "HTTP 404", "HTTP 429"))
	if len(l) != 7 || l[0] != "HTTP 403  권한 없음" || !strings.Contains(l[1], "라이선스 부족") || !strings.Contains(l[6], "1가지") {
		t.Errorf("%q", l)
	}
	for c := 300; c < 600; c++ {
		if n, w := HTTPNote(c, false); n == "" || w == "" {
			t.Errorf("HTTP %d 설명 없음", c)
		}
	}
}

func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"[CREATED] 3대": "[생성됨] 3대",
		"  svr001    10.0.0.1   user1=FALLBACK user2=MISSING":   "  svr001    10.0.0.1   user1 생성 필요 user2 계정 없음",
		"  h1   user1=OK user2=UNREACHABLE  dial tcp":           "  h1   user1 정상 user2 응답 없음  dial tcp",
		"[OK] 5대 / [FAIL 상세] 2건":                                "[정상] 5대 / [기준과 다름 상세] 2건",
		"병합본 전체 7대: AUTH_FAIL 1, BMC_ERROR 1, FAIL 1, OK 3":     "병합본 전체 7대: 로그인 거부 1, BMC 내부 오류 1, 기준과 다름 1, 정상 3",
		"  ProcCStates  FAIL        기대=Enabled 현재=OK":           "  ProcCStates  기준과 다름 기대=Enabled 현재=OK",
		"속성 SYS_PROFILE=Enabled 값 MEMTEST":                      "속성 SYS_PROFILE=Enabled 값 MEMTEST",
		"BMC 원문: Base.1.0.InsufficientPrivilege ERROR occurred": "BMC 원문: Base.1.0.InsufficientPrivilege ERROR occurred",
		"  svr1  성공  mgmt1 CREATED, mgmt2 CREATED — 다시 확인 OK":   "  svr1  성공  mgmt1 생성됨, mgmt2 생성됨 — 다시 확인 정상",
		"(BMC Pending 까지만 설정, 재부팅 없음)":                          "(BMC 예약값까지만 설정, 재부팅 없음)",
		"[완료] Pending 목표값 확인 1/1건":                              "[완료] 예약값 확인 1/1건",
		"재조회 Pending=Disabled 확인":                               "재조회 예약값=Disabled 확인",
		"남의 Pending 이 있는 장비, 남의 Pending/Job":                    "남이 예약한 값이 있는 장비, 남이 예약한 값/Job",
		"허용목록(Bios/Settings·Bios/Pending) 밖":                    "허용목록(Bios/Settings·Bios/Pending) 밖",
		"PendingBoot=1 값 이 Pending":                             "PendingBoot=1 값 이 예약값",
		"OK 3 / difference 1 / N/A 0":                           "정상 3 / 다름 1 / 확인 불가 0",
	} {
		if got := Line(in, Acct); got != want {
			t.Errorf("%q\n→ %q\n기대 %q", in, got, want)
		}
	}
	var b strings.Builder
	n, err := Writer{&b, Status}.Write([]byte("[OK] 1대\n묻는 말 [Y/n]: "))
	if err != nil || n != len("[OK] 1대\n묻는 말 [Y/n]: ") || b.String() != "[정상] 1대\n묻는 말 [Y/n]: " {
		t.Errorf("%d %v %q", n, err, b.String())
	}
}

func TestNet(t *testing.T) {
	for in, want := range map[string]string{
		"dial tcp 192.0.2.8:443: connect: connection refused":                        "연결 거부 (포트가 닫혀 있음)",
		`Get "https://192.0.2.8/redfish/v1": dial tcp 192.0.2.8:443: i/o timeout`:    "시간 초과 (응답 없음)",
		"dial tcp 192.0.2.8:443: connect: no route to host":                          "가는 길 없음 (서버가 꺼졌거나 망이 다름)",
		"context deadline exceeded (Client.Timeout exceeded while awaiting headers)": "시간 초과",
		"SysProfile: PerfOptimized":                                                  "SysProfile: PerfOptimized",
	} {
		if g := Net(in); g != want {
			t.Errorf("%q → %q", in, g)
		}
	}
}
