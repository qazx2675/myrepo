package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ldap-automation/internal/asset"
	"ldap-automation/internal/config"
	"ldap-automation/internal/remote"
)

func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// 자산현황에 있는 노드, ev 접미사로 BM 을 찾는 노드, 자산현황에 없는 노드를 섞어
// 사이트를 어디서 찾았는지(Source) 확인한다 (C-07).
func TestLoadTargetsSources(t *testing.T) {
	d := t.TempDir()
	o := opts{
		infraName:    "new1",
		assetPath:    writeFile(t, d, "assets.txt", "svr001\tMR\nsvr002\tHPC\n"),
		hostListPath: writeFile(t, d, "hosts.txt", "svr001\nsvr002ev01\nsvr003\n"),
	}
	got, err := loadTargets(o, "DSR-B", false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"svr001":     {"MR", asset.FromAsset},
		"svr002ev01": {"HPC", asset.FromBM},
		"svr003":     {"DSR-B", asset.FromDefault},
	}
	if len(got) != len(want) {
		t.Fatalf("대상 %d개: %+v", len(got), got)
	}
	for _, e := range got {
		w, ok := want[e.Host]
		if !ok || e.Site != w[0] || e.Source != w[1] {
			t.Errorf("%s: site=%q source=%q, 기대 %v", e.Host, e.Site, e.Source, w)
		}
	}
}

// 기본 사이트가 필요한데 없으면 한 대도 돌려주지 않고 오류로 멈춘다 (C-07).
func TestLoadTargetsStopsWithoutDefaultSite(t *testing.T) {
	d := t.TempDir()
	o := opts{
		infraName:    "new1",
		assetPath:    writeFile(t, d, "assets.txt", "svr001\tMR\n"),
		hostListPath: writeFile(t, d, "hosts.txt", "svr001\nsvr003\n"),
	}
	got, err := loadTargets(o, "", false)
	if err == nil {
		t.Fatalf("기본 사이트가 없는데 멈추지 않았습니다: %+v", got)
	}
	if got != nil {
		t.Errorf("오류인데 대상이 반환됐습니다: %+v", got)
	}
	for _, want := range []string{"svr003", "default_site", "infra.new1.default_site"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("오류에 %q 가 없습니다: %v", want, err)
		}
	}

	// 롤백은 사이트가 필요 없으므로 자산현황에 없는 노드도 그대로 포함한다.
	got, err = loadTargets(o, "", true)
	if err != nil || len(got) != 2 {
		t.Errorf("롤백용(keepUnmatched)은 두 대 모두 포함해야 합니다: %v %+v", err, got)
	}
}

// 인프라에 없는 기본 사이트는 실제로 필요한 노드가 있을 때만 멈추고, 그 노드를 알려준다 (3.2).
func TestCheckDefaultSite(t *testing.T) {
	in := config.Infra{Name: "new1", Sites: map[string]config.Site{"MR": {Name: "MR"}}}
	known := asset.Entry{Host: "svr001", Site: "MR", Source: asset.FromAsset}
	if err := checkDefaultSite([]asset.Entry{known, {Host: "svr002", Site: "MR", Source: asset.FromDefault}}, in); err != nil {
		t.Errorf("정상인데 멈췄습니다: %v", err)
	}
	// 자산현황의 잘못된 사이트는 기본 사이트 문제가 아니다(run 이 따로 검사한다).
	if err := checkDefaultSite([]asset.Entry{known, {Host: "svr003", Site: "X", Source: asset.FromAsset}}, in); err != nil {
		t.Errorf("기본 사이트를 쓰지 않는데 멈췄습니다: %v", err)
	}
	err := checkDefaultSite([]asset.Entry{known, {Host: "svr009", Site: "ZZ", Source: asset.FromDefault}}, in)
	if err == nil || !strings.Contains(err.Error(), "svr009") || !strings.Contains(err.Error(), "ZZ") ||
		strings.Contains(err.Error(), "svr001") {
		t.Errorf("기본 사이트가 필요한 노드를 알려주지 않습니다: %v", err)
	}
}

// 묶음마다 대표 1대의 양식 diff 만 보여준다. 실패한 노드와 바뀔 내용이 없는 노드는 건너뛴다.
func TestPrintTemplateDiff(t *testing.T) {
	results := []remote.Result{
		{Host: "n1", Lines: []string{"TDIFF|failed-node", "RESULT|n1|FAIL|x"}},
		{Host: "n2", Lines: []string{"DIFF|legacy", "RESULT|n2|NOCHANGE|x"}},
		{Host: "n3", Lines: []string{"TDIFF|-old", "DIFF|legacy", "TDIFF|+new", "RESULT|n3|OK|x"}},
		{Host: "n4", Lines: []string{"TDIFF|+other", "RESULT|n4|OK|x"}},
	}
	show := func(rs []remote.Result) string {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		saved := os.Stdout
		os.Stdout = w
		printTemplateDiff("MR", rs)
		os.Stdout = saved
		w.Close()
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := show(results); !strings.Contains(got, "대표 노드 n3") || !strings.HasSuffix(got, ":\n    -old\n    +new\n") {
		t.Errorf("대표 노드의 diff 가 다릅니다:\n%s", got)
	}
	if got := show(results[:2]); !strings.Contains(got, "대표 노드 n2") || !strings.Contains(got, "바뀌는 내용 없음") {
		t.Errorf("바뀔 내용이 없을 때의 안내가 다릅니다:\n%s", got)
	}
	if got := show(results[:1]); !strings.Contains(got, "표시할 수 없습니다") {
		t.Errorf("성공한 노드가 없을 때의 안내가 다릅니다:\n%s", got)
	}
}

// 자산현황에는 있지만 -site 로 걸러진 노드는 기본 사이트도, 오류도 만들지 않는다.
func TestLoadTargetsFilteredHostIsNotMissing(t *testing.T) {
	d := t.TempDir()
	o := opts{
		infraName:    "new1",
		onlySite:     "MR",
		assetPath:    writeFile(t, d, "assets.txt", "svr001\tMR\nsvr002\tHPC\n"),
		hostListPath: writeFile(t, d, "hosts.txt", "svr001\nsvr002\n"),
	}
	got, err := loadTargets(o, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Host != "svr001" {
		t.Errorf("MR 노드 하나만 남아야 합니다: %+v", got)
	}
}
