package asset

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadTabSeparated(t *testing.T) {
	e, err := Load(write(t, "# 주석\n\nsvr001\ta1\nsvr002\ta3\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(e) != 2 || e[0].Host != "svr001" || e[1].Site != "a3" {
		t.Fatalf("파싱 결과: %+v", e)
	}
}

// 구분자는 탭이든 공백이든(섞이거나 여러 개여도) 같게 읽어야 합니다.
func TestSpaceOrTabSeparated(t *testing.T) {
	e, err := Load(write(t, "svr001 a1\nsvr002\t a2\n  svr003   \t\ta3  \nsvr004\ta4\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"svr001=a1", "svr002=a2", "svr003=a3", "svr004=a4"}
	if len(e) != len(want) {
		t.Fatalf("파싱 결과: %+v", e)
	}
	for i, w := range want {
		if got := e[i].Host + "=" + e[i].Site; got != w {
			t.Fatalf("%d 번째: %s, 기대 %s", i, got, w)
		}
	}
}

// 칸이 하나뿐이면 오류이고, 공백과 탭을 눈에 보이게 표시해야 합니다.
func TestWrongColumnCountRejected(t *testing.T) {
	for _, body := range []string{"svr001\n", " \tsvr001\n"} {
		if _, err := Load(write(t, body)); err == nil {
			t.Fatalf("칸 수가 틀렸는데 통과했습니다: %q", body)
		}
	}
	_, err := Load(write(t, " \tsvr001\n"))
	if err == nil || !strings.Contains(err.Error(), "·→svr001") {
		t.Fatalf("공백과 탭을 눈에 보이게 표시하지 않았습니다: %v", err)
	}
}

// 셋째 칸부터는 설명·비고라 무시합니다(탭·공백 섞여도, 칸이 많아도).
func TestExtraColumnsIgnored(t *testing.T) {
	body := "svr001\ta1\t2층 랙 3\nsvr002 a2 비고 메모 여러 칸\nsvr003  a3\n"
	e, err := Load(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(e) != 3 || e[0].Site != "a1" || e[1].Site != "a2" || e[2].Site != "a3" {
		t.Fatalf("셋째 칸을 무시하지 않았습니다: %+v", e)
	}
	s, err := LoadSiteFile(write(t, "zz1 MR 설명\nzz1\tMR\n"))
	if err != nil || len(s) != 1 || s[0].Site != "MR" {
		t.Fatalf("LoadSiteFile 이 셋째 칸을 무시하지 않았습니다: %+v %v", s, err)
	}
}

// 같은 호스트가 여러 줄 있으면 마지막 줄이 이깁니다 (오류로 막지 않음).
func TestDuplicateHostLastWins(t *testing.T) {
	e, err := Load(write(t, "svr001\ta1\nsvr002\ta2\nsvr001\ta3\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(e) != 2 {
		t.Fatalf("중복이 병합되지 않았습니다: %+v", e)
	}
	if e[0].Host != "svr001" || e[0].Site != "a3" {
		t.Fatalf("svr001 의 site 가 마지막 줄(a3)이 아닙니다: %+v", e[0])
	}
	if e[1].Host != "svr002" {
		t.Fatalf("두 번째 항목 순서가 어긋났습니다: %+v", e[1])
	}
}

func TestStripEV(t *testing.T) {
	cases := []struct {
		in, base string
		ok       bool
	}{
		{"svr001ev01", "svr001", true},
		{"svr001ev02", "svr001", true},
		{"svr001ev03", "svr001", true},
		{"svr001ev04", "", false},
		{"svr001", "", false},
		{"ev01", "", false}, // 떼면 빈 문자열 → false
	}
	for _, c := range cases {
		base, ok := StripEV(c.in)
		if base != c.base || ok != c.ok {
			t.Errorf("StripEV(%q) = %q,%v; want %q,%v", c.in, base, ok, c.base, c.ok)
		}
	}
}

func TestLoadHostList(t *testing.T) {
	list, err := LoadHostList(write(t, "# 주석\n\nsvr001\nsvr002\n  svr003  \n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0] != "svr001" || list[2] != "svr003" {
		t.Fatalf("호스트 목록 파싱 결과: %v", list)
	}
}

// 같은 호스트가 여러 번 있어도 한 번만 남아야 합니다 (중복 SSH 방지).
func TestLoadHostListDedup(t *testing.T) {
	list, err := LoadHostList(write(t, "svr001\nsvr001\nsvr002\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("중복 제거 실패: %v", list)
	}
}

func TestLoadHostListEmpty(t *testing.T) {
	if _, err := LoadHostList(write(t, "\n# 주석뿐\n")); err == nil {
		t.Fatal("빈 목록인데 오류가 나지 않았습니다")
	}
}

// 두 번째 열은 새 IP 이므로, 자산현황 형식(hostname\tsite)을 넣으면 site 를 IP 로 읽지 못해
// 줄 번호와 함께 오류로 멈춥니다 — 이 파일에 site 를 넣는 것은 잘못된 사용이므로
// 조용히 파싱해주지 않고 사용자가 바로 알아채게 합니다.
func TestLoadHostListRejectsSiteColumn(t *testing.T) {
	p := write(t, "svr000\nsvr001\ta1\n")
	_, err := LoadHostList(p)
	if err == nil || !strings.Contains(err.Error(), p+":2: ") || !strings.Contains(err.Error(), "svr001") {
		t.Fatalf("자산현황 형식을 넣었는데 줄 번호와 함께 멈추지 않았습니다: %v", err)
	}
}

// -host-file 은 'hostname' 또는 'hostname 새IP' 이고, 한 줄 열의 구분은 공백이나 탭이다.
func TestLoadHostIPs(t *testing.T) {
	list, err := LoadHostIPs(write(t, "# 주석\nsvr001\nsvr002 10.1.10.5\n  svr003\t10.1.20.7  \nsvr002   10.1.10.5\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []HostIP{{"svr001", "", 2}, {"svr002", "10.1.10.5", 3}, {"svr003", "10.1.20.7", 4}}
	if len(list) != len(want) {
		t.Fatalf("%+v", list)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("%d: %+v, 기대 %+v", i, list[i], want[i])
		}
	}
}

// 잘못된 IP, 열이 많은 줄, 같은 호스트의 서로 다른 IP 는 줄 번호와 함께 오류다.
func TestLoadHostIPsErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		line int
	}{
		"IP 형식":         {"svr001\nsvr002 10.1.10.999\n", 2},
		"IP 아님":         {"svr001 vip1\n", 1},
		"IPv6":          {"svr001\nsvr002\nsvr003 fe80::1\n", 3},
		"열이 세 개":        {"svr001 10.1.10.5 extra\n", 1},
		"같은 호스트 다른 IP":  {"svr001 10.1.10.5\nsvr002\nsvr001 10.1.10.6\n", 3},
		"IP 있는 줄과 없는 줄": {"svr001 10.1.10.5\nsvr001\n", 2},
	} {
		p := write(t, tc.text)
		_, err := LoadHostIPs(p)
		if err == nil || !strings.HasPrefix(err.Error(), fmt.Sprintf("%s:%d: ", p, tc.line)) {
			t.Errorf("%s: 줄 %d 의 오류가 필요합니다: %v", name, tc.line, err)
		}
	}
}

func TestGroupBySite(t *testing.T) {
	e, err := Load(write(t, "s1\ta1\ns2\ta1\ns3\ta2\n"))
	if err != nil {
		t.Fatal(err)
	}
	g := GroupBySite(e)
	if len(g["a1"]) != 2 || len(g["a2"]) != 1 {
		t.Fatalf("그룹 결과: %v", g)
	}
}

// 자산현황에서 읽은 항목은 사이트의 출처가 자산현황이다 (기본 사이트·BM 이름은 호출한 쪽이 표시).
func TestLoadSetsSource(t *testing.T) {
	p := filepath.Join(t.TempDir(), "assets.txt")
	if err := os.WriteFile(p, []byte("svr001\tMR\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	es, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].Source != FromAsset {
		t.Errorf("Source = %+v", es)
	}
}

func TestLoadSiteFile(t *testing.T) {
	p := write(t, "# 이번 실행 전용 사이트\n\nzz1 MR\nzz2\tHPC\nzz1   MR\n")
	es, err := LoadSiteFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 2 || es[0].Host != "zz1" || es[0].Site != "MR" || es[0].Source != FromSiteFile ||
		es[1].Host != "zz2" || es[1].Site != "HPC" || es[1].Source != FromSiteFile {
		t.Fatalf("LoadSiteFile 결과: %+v", es)
	}
}

func TestLoadSiteFileErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		line int
	}{
		"칸 하나":          {"zz1\n", 1},
		"같은 호스트 다른 사이트": {"zz1 MR\nzz2 HPC\nzz1 DSR-B\n", 3},
	} {
		p := write(t, tc.text)
		_, err := LoadSiteFile(p)
		if err == nil || !strings.HasPrefix(err.Error(), fmt.Sprintf("%s:%d: ", p, tc.line)) {
			t.Errorf("%s: 줄 %d 의 오류가 필요합니다: %v", name, tc.line, err)
		}
	}
	if _, err := LoadSiteFile(write(t, "\n# 주석뿐\n")); err == nil {
		t.Fatal("빈 파일인데 오류가 나지 않았습니다")
	}
}
