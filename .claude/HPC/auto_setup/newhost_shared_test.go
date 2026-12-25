// newhost_shared_test.go - 공용 템플릿: 배포 파일 내용, 이름(순서 무관·예전 이름)·검색, 추천·기존 번호에 영향 없음, TUI 흐름.
package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const nhSharedFile = "conf/" + newhostSharedName

func nhLoadShipped(t *testing.T) []nhShared {
	t.Helper()
	list, problems := loadNewhostShared(nhSharedFile)
	if len(problems) != 0 || len(list) != 160 {
		t.Fatalf("공용 템플릿 %d개, 문제 %v (160개·문제 없음이어야 함)", len(list), problems)
	}
	return list
}

func TestNewhostSharedFindAndSearch(t *testing.T) {
	list, infras := nhLoadShipped(t), strings.Fields(newhostInfraDef)
	for ref, want := range map[string][2]string{
		"sda_7.9_480_eth0":            {"sda_7.9_480_eth0", ""},
		"SEC_sda_7.9_480_eth0":        {"sda_7.9_480_eth0", "SEC"},
		"eth0_480_sec_sda_7.9":        {"sda_7.9_480_eth0", "SEC"},
		"MDP_sda_7.9_480_eth0_legacy": {"sda_7.9_480_eth0_legacy", "MDP"},
		"legacy_eth0_480_7.9_sda":     {"sda_7.9_480_eth0_legacy", ""},
	} {
		i, infra, ok := nhFindShared(list, infras, ref)
		if !ok || list[i].Name != want[0] || infra != want[1] {
			t.Errorf("%s → ok=%v infra=%q, 원함 %v", ref, ok, infra, want)
		}
	}
	for _, ref := range []string{"sda_7.9", "ABC_sda_7.9_480_eth0", "SEC_MDP_sda_7.9_480_eth0", "3"} {
		if _, _, ok := nhFindShared(list, infras, ref); ok {
			t.Errorf("%s 는 없어야 함", ref)
		}
	}
	all, infra := nhSearchShared(list, infras, "")
	if len(all) != 160 || infra != "" {
		t.Fatalf("빈 검색: %d %q", len(all), infra)
	}
	a, infra := nhSearchShared(list, infras, "SEC sda 9.6")
	b, _ := nhSearchShared(list, infras, `"9.6" sda sec`)
	if infra != "SEC" || len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Fatalf("단어 순서 무관 검색: %d/%d %q", len(a), len(b), infra)
	}
	for _, i := range a {
		if e := list[i].T; e.Disk != "sda" || e.OS != "9.6" {
			t.Fatalf("검색 결과에 다른 값: %s", list[i].Name)
		}
	}
	both, _ := nhSearchShared(list, infras, "sda|nvme0n1")
	if len(both) != 160 {
		t.Fatalf("| 검색: %d", len(both))
	}
}

// 이력 파일이 같으면 공용 템플릿 파일이 있든 없든 추천이 같아야 하고, 파일은 이력으로 읽히지 않아야 한다
func TestNewhostSharedNoEffectOnRecommend(t *testing.T) {
	state, awx := t.TempDir(), t.TempDir()
	hist := filepath.Join(state, "newhost", "u", "history")
	os.MkdirAll(hist, 0700)
	os.WriteFile(filepath.Join(hist, "20260101.txt"), []byte("tmp tmp SEC svr001 10.0.0.1 aa:bb:cc:dd:ee:01 bond sda sda5 500 8.10 uefi\n"), 0600)
	os.WriteFile(filepath.Join(awx, "u.txt"), []byte("tmp tmp MDP web001 10.0.0.2 aa:bb:cc:dd:ee:02 eth0 nvme0n1 nvme0n1p8 960 9.6 uefi\n"), 0600)
	rec := func() (out []string) {
		x := loadNewhostHistory(newhostHistFiles(state, awx))
		for _, h := range []string{"svr001", "svr099", "web002", "zzz", "sda_7.9_480_eth0"} {
			v, ok := x.recommend(h)
			out = append(out, h, v.Host, v.T.Spec())
			if !ok {
				out = append(out, "-")
			}
		}
		return out
	}
	before := rec()
	data, err := os.ReadFile(nhSharedFile)
	if err != nil {
		t.Fatal(err)
	}
	// awx_dir·conf 디렉터리가 겹치는 최악의 경우
	p := filepath.Join(awx, newhostSharedName)
	os.WriteFile(p, data, 0600)
	for _, f := range newhostHistFiles(state, awx) {
		if f == p {
			t.Fatal("공용 템플릿 파일이 이력 목록에 있음")
		}
	}
	if after := rec(); !reflect.DeepEqual(before, after) {
		t.Fatalf("추천이 달라짐:\n%v\n%v", before, after)
	}
}

// nhSharedConf: 배포 파일을 conf 디렉터리에 둔다
func nhSharedConf(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(nhSharedFile)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, newhostSharedName), data, 0644)
	old, oldInfra := confLoadedFrom, newhost_infra
	confLoadedFrom, newhost_infra = filepath.Join(dir, confFileName), ""
	t.Cleanup(func() { confLoadedFrom, newhost_infra = old, oldInfra })
}

func TestNewhostSharedKeepsNumbers(t *testing.T) {
	nhSharedConf(t)
	h := nhSetup(t, "kim")
	h.keys("w2")
	n := h.n()
	if len(n.shared) != 160 || len(n.tpls) != 3 {
		t.Fatalf("shared=%d tpls=%d", len(n.shared), len(n.tpls))
	}
	for ref, label := range map[string]string{"1": "1 [A]", "a": "1 [A]", "mec": "2 [mec]", "3": "3"} {
		if v, _, ok := n.lookupTpl(ref); !ok || v.Label != label {
			t.Errorf("%s → %q ok=%v", ref, v.Label, ok)
		}
	}
	if f := h.frame(); strings.Contains(f, "sda_7.9_480_eth0") || !strings.Contains(f, "160") {
		t.Errorf("공용 템플릿은 나열하지 않고 개수만:\n%s", f)
	}
}

func TestNewhostSharedFlow(t *testing.T) {
	nhSharedConf(t)
	h := nhSetup(t, "kim")
	h.keys("w2")
	// 붙여넣기 4번째 칸: 예전 이름(순서 무관)
	h.keys("svr001 10.0.0.1 aa:bb:cc:dd:ee:01 eth0_SEC_sda_480_7.9\r" +
		"svr002 10.0.0.2 aa:bb:cc:dd:ee:02\r" +
		"web001 10.0.0.3 aa:bb:cc:dd:ee:03\r\r")
	n := h.n()
	if n.step != nhConfirm || !strings.Contains(h.frame(), "SEC_sda_7.9_480_eth0") {
		t.Fatalf("step=%d\n%s", n.step, h.frame())
	}
	h.keys("y")
	// ? 검색 → 번호 선택(↓) → 인프라 번호
	h.keys("svr002 web001 ?nvme 9.6 960 legacy bond0\r")
	if n.pick == nil || !strings.Contains(h.frame(), "템플릿 검색") {
		t.Fatalf("검색 화면이 아님 (msg=%q)\n%s", n.msg, h.frame())
	}
	h.keys("\x1b[B\x1b[A\r")
	if n.pick == nil || !n.pick.infra {
		t.Fatalf("인프라 선택이 아님\n%s", h.frame())
	}
	h.keys("9\r")
	if n.pick == nil || !n.msgErr {
		t.Fatal("없는 번호는 거부")
	}
	h.keys("4\r")
	if n.pick != nil {
		t.Fatalf("검색 화면이 안 닫힘 (msg=%q)", n.msg)
	}
	for _, r := range n.rows[1:] {
		v := n.eff(r)
		if v.T.Infra != "MDP" || v.T.Size != "960" || v.T.OS != "9.6" || v.T.Boot != "legacy" || v.T.NIC != "bond0" || !nhComplete(v.T) {
			t.Fatalf("%s: %+v", r.Host, v)
		}
	}
	if v := n.eff(n.rows[0]); v.T.Infra != "SEC" || v.T.NIC != "eth0" || v.T.Part != "sda5" {
		t.Fatalf("svr001: %+v", v)
	}
	// 검색어에 인프라를 쓰면 바로 지정, Esc 는 닫기만
	h.keys("? slsi sda 8.6 1200 eth0 uefi\r\r")
	if n.pick != nil || n.eff(n.rows[0]).T.Infra != "SLSI" {
		t.Fatalf("인프라 검색어: pick=%v %+v", n.pick != nil, n.eff(n.rows[0]))
	}
	h.keys("?\r\x1b")
	if n.pick != nil || n.step != nhAssign {
		t.Fatalf("Esc: step=%d", n.step)
	}
	// 지정 입력에 이름을 바로 써도 된다 (인프라 없으면 값 부족으로 남음)
	h.keys("*=nvme_7.9_480_eth0\r")
	if nhComplete(n.eff(n.rows[0]).T) || !strings.Contains(n.msg, "infra=") {
		t.Fatalf("인프라 없는 지정: %q", n.msg)
	}
	h.keys("* infra=SEC\r")
	if !nhComplete(n.eff(n.rows[0]).T) {
		t.Fatalf("infra 열 지정: %+v", n.eff(n.rows[0]))
	}
	h.keys("\r")
	h.waitStep(nhPreview)
	if !strings.Contains(h.frame(), "tmp tmp SEC svr001 10.0.0.1 aa:bb:cc:dd:ee:01 eth0 nvme0n1 nvme0n1p8 480 7.9 uefi") {
		t.Fatalf("12필드 줄:\n%s", h.frame())
	}
}

// 파일이 없으면 화면은 종전 그대로
func TestNewhostSharedAbsent(t *testing.T) {
	old := confLoadedFrom
	confLoadedFrom = filepath.Join(t.TempDir(), confFileName)
	t.Cleanup(func() { confLoadedFrom = old })
	h := nhSetup(t, "kim")
	h.keys("w2")
	if len(h.n().shared) != 0 || strings.Contains(h.frame(), "공용 템플릿") {
		t.Fatalf("파일이 없는데 공용 템플릿 표시:\n%s", h.frame())
	}
}
