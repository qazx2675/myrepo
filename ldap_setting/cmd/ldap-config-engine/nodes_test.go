package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ldap-automation/internal/asset"
	"ldap-automation/internal/config"
	"ldap-automation/internal/remote"
)

func vipInfra(t *testing.T) config.Infra {
	t.Helper()
	d := t.TempDir()
	p := writeFile(t, d, "c.conf", `infra.n1.dns = 10.0.1.1
infra.n1.ntp = 10.0.2.1
infra.n1.uri1 = ldap://10.0.0.1/
infra.n1.binddn = uid=svc,dc=e
infra.n1.bindpw = CHANGE_ME
infra.n1.site.MR.uri_order = uri1
infra.n1.site.MR.storage = st
infra.n1.site.MR.mountpoint = /appl
infra.n1.vip.vip1.net = 10.1.10.0/24
infra.n1.vip.vip1.dns = 10.1.1.1
infra.n1.vip.vip1.ntp = 10.1.2.1
infra.n1.vip.vip2.net = 10.1.20.0/24
infra.n1.vip.vip2.dns = 10.2.1.1
infra.n1.vip.vip2.ntp = 10.2.2.1
`)
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c.Infras["n1"]
}

// -host-file 의 새 IP 는 자산현황, BM 이름, 기본 사이트 어느 쪽으로 사이트를 정해도 그대로 따라온다.
func TestLoadTargetsKeepsIP(t *testing.T) {
	d := t.TempDir()
	o := opts{
		infraName:    "new1",
		assetPath:    writeFile(t, d, "assets.txt", "svr001\tMR\nsvr002\tHPC\n"),
		hostListPath: writeFile(t, d, "hosts.txt", "svr001 10.1.10.5\nsvr002ev01\t10.1.20.7\nsvr003 10.9.9.9\nsvr004\n"),
	}
	got, err := loadTargets(o, "DSR-B", false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"svr001": "10.1.10.5", "svr002ev01": "10.1.20.7", "svr003": "10.9.9.9", "svr004": ""}
	for _, e := range got {
		if w, ok := want[e.Host]; !ok || e.IP != w {
			t.Errorf("%s: IP=%q, 기대 %q", e.Host, e.IP, w)
		}
	}
	// 롤백용(keepUnmatched)도 IP 를 무시할 뿐 같은 파일을 읽는다.
	if got, err := loadTargets(o, "", true); err != nil || len(got) != 4 {
		t.Errorf("롤백용 읽기: %v %+v", err, got)
	}
}

// 형식이 틀린 -host-file 은 어떤 노드도 만들지 않고 줄 번호와 함께 멈춘다.
func TestLoadTargetsBadHostFile(t *testing.T) {
	d := t.TempDir()
	hp := writeFile(t, d, "hosts.txt", "svr001 10.1.10.5\nsvr002 not-an-ip\n")
	got, err := loadTargets(opts{assetPath: writeFile(t, d, "assets.txt", "svr001\tMR\n"), hostListPath: hp}, "MR", false)
	if err == nil || got != nil || !strings.Contains(err.Error(), hp+":2: ") {
		t.Errorf("%v %+v", err, got)
	}
}

func TestNodeLineAndGroups(t *testing.T) {
	nodes := newNodes([]asset.Entry{
		{Host: "b", Site: "MR", Source: asset.FromAsset, IP: "10.1.10.5"},
		{Host: "a", Site: "MR", Source: asset.FromDefault},
		{Host: "c", Site: "HPC", Source: asset.FromBM, IP: "10.9.9.9"},
		{Host: "d", Site: "MR", Source: asset.FromAsset, IP: "10.1.20.1"},
	})
	if nodes[0].Host != "a" {
		t.Fatalf("호스트 순서로 정렬해야 합니다: %s", nodes[0].Host)
	}
	nodes[0].failMsg = "IP 확인 실패"
	in := vipInfra(t)
	resolveVIPs(nodes[1:], in, remote.Options{}) // 모두 IP 가 있어 gossh 를 부르지 않는다
	want := []string{
		"NODE|a|site=MR|site_src=default|ip=-|ip_src=none|vip=none",
		"NODE|b|site=MR|site_src=asset|ip=10.1.10.5|ip_src=file|vip=vip1",
		"NODE|c|site=HPC|site_src=bm|ip=10.9.9.9|ip_src=file|vip=default",
		"NODE|d|site=MR|site_src=asset|ip=10.1.20.1|ip_src=file|vip=vip2",
	}
	for i, n := range nodes {
		if n.line() != want[i] {
			t.Errorf("%s\n%s", n.line(), want[i])
		}
	}
	gs := groupNodes(nodes)
	var labels []string
	for _, g := range gs {
		labels = append(labels, g.label()+"="+strings.Join(g.hosts, ","))
	}
	if !reflect.DeepEqual(labels, []string{"HPC=c", "MR/vip1=b", "MR/vip2=d"}) {
		t.Errorf("묶음: %v (IP 를 확인하지 못한 a 는 빠져야 합니다)", labels)
	}
	// VIP 대역이 없으면 묶음은 사이트와 같고 이름도 사이트 그대로다.
	for _, n := range nodes {
		n.failMsg, n.vip = "", ""
	}
	gs = groupNodes(nodes)
	if len(gs) != 2 || gs[0].label() != "HPC" || gs[1].label() != "MR" || len(gs[1].hosts) != 3 {
		t.Errorf("%+v", gs)
	}
}

// 가짜 gossh: -w 파일의 호스트마다 FAKE_IPS 파일(호스트 IP 줄)에 따라 SSH_CONNECTION 을 흉내 낸 결과를 낸다.
// 호출 때마다 받은 인자 전체를 FAKE_LOG 에 남긴다.
const fakeProbeGossh = `#!/bin/bash
echo "$*" >> "$FAKE_LOG"
hf=""; while [ $# -gt 0 ]; do case "$1" in -w) hf="$2"; shift ;; esac; shift; done
while read -r h; do
    ip="$(awk -v h="$h" '$1==h{print $2}' "$FAKE_IPS")"
    echo "$h: Last login: Mon"
    case "$ip" in
        "") ;;                                   # 응답 없음
        EMPTY) echo "$h: IPPROBE|" ;;
        *) echo "$h: IPPROBE|10.9.9.9 51000 $ip 22" ;;
    esac
done < "$hf"
`

// IP 를 모르는 노드만 gossh 로 확인하고, 확인하지 못한 노드는 기본값 대신 실패로 표시한다 (V-04 의 엔진 부분, V-05).
func TestResolveVIPsProbe(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	d := t.TempDir()
	gossh := writeFile(t, d, "gossh", fakeProbeGossh)
	if err := os.Chmod(gossh, 0o755); err != nil {
		t.Fatal(err)
	}
	ips := writeFile(t, d, "ips", "p1 10.1.10.5\np2 10.1.20.255\np3 10.1.30.1\np4 ::ffff:10.1.10.9\np5 fe80::1\np6 EMPTY\n")
	log := filepath.Join(d, "log")
	t.Setenv("FAKE_IPS", ips)
	t.Setenv("FAKE_LOG", log)

	nodes := newNodes([]asset.Entry{
		{Host: "f1", Site: "MR", IP: "10.1.20.1"}, // 파일 IP: 확인하지 않는다
		{Host: "p1", Site: "MR"}, {Host: "p2", Site: "MR"}, {Host: "p3", Site: "MR"}, {Host: "p4", Site: "MR"},
		{Host: "p5", Site: "MR"}, {Host: "p6", Site: "MR"}, {Host: "p7", Site: "MR"},
	})
	ro := remote.Options{GosshPath: gossh, User: "root", Password: "pw", KeyPath: "/k", Port: "2222", Concurrency: 3, TimeoutSec: 9}
	resolveVIPs(nodes, vipInfra(t), ro)

	got := map[string]string{}
	for _, n := range nodes {
		got[n.Host] = strings.TrimPrefix(n.line(), "NODE|"+n.Host+"|site=MR|site_src=|")
	}
	want := map[string]string{
		"f1": "ip=10.1.20.1|ip_src=file|vip=vip2",
		"p1": "ip=10.1.10.5|ip_src=probe|vip=vip1",
		"p2": "ip=10.1.20.255|ip_src=probe|vip=vip2",
		"p3": "ip=10.1.30.1|ip_src=probe|vip=default",
		"p4": "ip=10.1.10.9|ip_src=probe|vip=vip1",
		"p5": "ip=-|ip_src=none|vip=none",
		"p6": "ip=-|ip_src=none|vip=none",
		"p7": "ip=-|ip_src=none|vip=none",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n%v\n%v", got, want)
	}
	for _, h := range []string{"p5", "p6", "p7"} {
		for _, n := range nodes {
			if n.Host == h && n.failMsg == "" {
				t.Errorf("%s: 확인하지 못했는데 실패 표시가 없습니다", h)
			}
		}
	}
	calls, _ := os.ReadFile(log)
	if c := string(calls); strings.Count(c, "\n") != 1 || !strings.Contains(c, "-u root -p pw -i /k -P 2222 -c 3 -t 9") {
		t.Errorf("접속 옵션이 같아야 하고 gossh 는 한 번만 불러야 합니다: %q", c)
	}
}

// -show-sites: 노드가 쓰는 사이트마다 SITE 줄을 한 번씩, 사이트 이름순으로 만든다 (bindpw 는 없음).
func TestSiteLines(t *testing.T) {
	d := t.TempDir()
	p := writeFile(t, d, "c.conf", `infra.n1.dns = 10.0.1.1
infra.n1.ntp = 10.0.2.1
infra.n1.uri1 = ldap://10.0.0.1/
infra.n1.uri2 = ldap://10.0.0.2/
infra.n1.uri3 = NONE
infra.n1.binddn = uid=svc,dc=e
infra.n1.bindpw = SECRET_PW
infra.n1.site.MR.uri_order = uri2,uri1,uri3
infra.n1.site.MR.storage = st-mr
infra.n1.site.MR.mountpoint = /appl_mr
infra.n1.site.MR.wappl_mount = /wappl_mr
infra.n1.site.HPC.uri_order = uri1,uri2
infra.n1.site.HPC.storage = st-hpc
infra.n1.site.HPC.mountpoint = /appl_hpc
`)
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["n1"]
	nodes := []*node{
		{Entry: asset.Entry{Host: "a", Site: "MR"}},
		{Entry: asset.Entry{Host: "b", Site: "HPC"}},
		{Entry: asset.Entry{Host: "c", Site: "MR"}},
		{Entry: asset.Entry{Host: "d", Site: "ZZ"}}, // 설정에 없는 사이트는 건너뜀(엔진이 그 전에 멈춤)
	}
	got := siteLines(in, nodes)
	want := []string{
		"SITE|HPC|order=uri1,uri2|uris=ldap://10.0.0.1/ ldap://10.0.0.2/|storage=st-hpc|mountpoint=/appl_hpc|wappl_mount=-",
		"SITE|MR|order=uri2,uri1,uri3|uris=ldap://10.0.0.2/ ldap://10.0.0.1/|storage=st-mr|mountpoint=/appl_mr|wappl_mount=/wappl_mr",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("siteLines =\n%q\n기대\n%q", got, want)
	}
	for _, l := range got {
		if strings.Contains(l, "SECRET_PW") {
			t.Errorf("SITE 줄에 bindpw 가 있음: %s", l)
		}
	}
}
