package config

import (
	"net/netip"
	"strings"
	"testing"
)

const vipTwo = `infra.n1.vip.vip1.net = 10.1.10.0/24
infra.n1.vip.vip1.dns = 10.1.1.1, 10.1.1.2, 10.1.1.3
infra.n1.vip.vip1.ntp = 10.1.2.1, 10.1.2.2, 10.1.2.3
infra.n1.vip.vip_2-b.net = 10.1.20.0/24
infra.n1.vip.vip_2-b.dns = 10.2.1.1
infra.n1.vip.vip_2-b.ntp = 10.2.2.1, 10.2.2.2
`

// 대역은 몇 개든 읽고, 대역마다 따로 DNS/NTP 를 가진다. VIP 가 없는 인프라는 대역이 없다 (V-08).
func TestVIPLoad(t *testing.T) {
	c, _, err := loadText(t, tplBase()+vipTwo)
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["n1"]
	if !in.HasVIP() || len(in.VIPs) != 2 || c.Infras["n2"].HasVIP() {
		t.Fatalf("대역: %+v", in.VIPs)
	}
	v1, v2 := in.VIPs[0], in.VIPs[1]
	if v1.Name != "vip1" || v1.Net.String() != "10.1.10.0/24" || len(v1.DNS) != 3 || len(v1.NTP) != 3 ||
		v2.Name != "vip_2-b" || len(v2.DNS) != 1 || len(v2.NTP) != 2 {
		t.Errorf("값이 다릅니다: %+v %+v", v1, v2)
	}
	if got := in.WithVIP(v2); strings.Join(got.DNS, ",") != "10.2.1.1" || strings.Join(in.DNS, ",") != "10.1.1.1" {
		t.Errorf("WithVIP 이 원본을 바꿨거나 값이 다릅니다: %v / %v", got.DNS, in.DNS)
	}
}

// 대역의 첫 주소와 마지막 주소는 안, 바로 밖은 기본값이다 (V-02). IPv4 로 바꿀 수 있는 IPv6 도 같다.
func TestVIPFor(t *testing.T) {
	c, _, err := loadText(t, tplBase()+vipTwo)
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["n1"]
	for ip, want := range map[string]string{
		"10.1.10.0": "vip1", "10.1.10.255": "vip1", "10.1.10.77": "vip1",
		"10.1.9.255": "", "10.1.11.0": "", "10.1.19.255": "",
		"10.1.20.0": "vip_2-b", "10.1.20.255": "vip_2-b", "10.1.21.0": "",
		"::ffff:10.1.10.5": "vip1", "192.168.0.1": "",
	} {
		v, ok := in.VIPFor(netip.MustParseAddr(ip))
		if v.Name != want || ok != (want != "") {
			t.Errorf("%s: %q,%v 기대 %q", ip, v.Name, ok, want)
		}
	}
}

// 잘못된 설정은 이유를 알리고 읽기를 멈춘다 (V-06). 여러 오류는 한꺼번에 모두 알린다.
func TestVIPErrors(t *testing.T) {
	ok := func(n, v string) string {
		return "infra.n1.vip." + n + ".dns = 10.0.0.1\ninfra.n1.vip." + n + ".ntp = 10.0.0.2\ninfra.n1.vip." + n + ".net = " + v + "\n"
	}
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"겹침":            {ok("a", "10.1.0.0/16") + ok("b", "10.1.10.0/24"), []string{"vip.a.net 과", "vip.b.net 이 겹칩니다"}},
		"같은 대역 두 번":     {ok("a", "10.1.0.0/24") + ok("b", "10.1.0.0/24"), []string{"겹칩니다"}},
		"CIDR 아님":       {ok("a", "10.1.0.0"), []string{"vip.a.net", "IPv4 CIDR 형식이 아닙니다"}},
		"잘못된 길이":        {ok("a", "10.1.0.0/33"), []string{"vip.a.net", "IPv4 CIDR"}},
		"IPv6":          {ok("a", "fe80::/64"), []string{"vip.a.net", "IPv4 CIDR"}},
		"호스트 비트":        {ok("a", "10.1.10.5/24"), []string{"vip.a.net", "호스트 비트", "10.1.10.0/24"}},
		"쉼표 목록":         {ok("a", "10.1.0.0/24, 10.2.0.0/24"), []string{"vip.a.net", "하나만"}},
		"DNS 4개":        {"infra.n1.vip.a.net = 10.1.0.0/24\ninfra.n1.vip.a.dns = 1.1.1.1, 1.1.1.2, 1.1.1.3, 1.1.1.4\ninfra.n1.vip.a.ntp = 2.2.2.2\n", []string{"vip.a.dns", "1~3개", "4개"}},
		"NTP 4개":        {"infra.n1.vip.a.net = 10.1.0.0/24\ninfra.n1.vip.a.dns = 1.1.1.1\ninfra.n1.vip.a.ntp = 1,2,3,4\n", []string{"vip.a.ntp", "4개"}},
		"NTP 없음":        {"infra.n1.vip.a.net = 10.1.0.0/24\ninfra.n1.vip.a.dns = 1.1.1.1\n", []string{"vip.a.ntp", "없습니다"}},
		"DNS 비어 있음":     {"infra.n1.vip.a.net = 10.1.0.0/24\ninfra.n1.vip.a.dns =\ninfra.n1.vip.a.ntp = 2.2.2.2\n", []string{"vip.a.dns"}},
		"net 없음":        {"infra.n1.vip.a.dns = 1.1.1.1\ninfra.n1.vip.a.ntp = 2.2.2.2\n", []string{"vip.a.net", "없습니다"}},
		"모르는 항목(오타)":    {ok("a", "10.1.0.0/24") + "infra.n1.vip.a.dsn = 1.1.1.1\n", []string{"vip.a.dsn", "알 수 없는 항목"}},
		"키 모양이 틀림":      {ok("a", "10.1.0.0/24") + "infra.n1.vip.a = 1\ninfra.n1.vip = 2\ninfra.n1.vip.a.net.x = 3\n", []string{"infra.n1.vip.a:", "infra.n1.vip:", "vip.a.net.x:"}},
		"이름이 default":   {ok("default", "10.1.0.0/24"), []string{"vip.default.net", "쓸 수 없습니다"}},
		"이름이 none":      {ok("NONE", "10.1.0.0/24"), []string{"vip.NONE.net", "쓸 수 없습니다"}},
		"이름에 쓸 수 없는 글자": {"infra.n1.vip.a$b.net = 10.1.0.0/24\n", []string{"a$b", "영문, 숫자"}},
	} {
		_, _, err := loadText(t, tplBase()+tc.text)
		if err == nil {
			t.Errorf("%s: 오류가 나지 않았습니다", name)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: 오류에 %q 가 없습니다:\n%v", name, w, err)
			}
		}
	}

	// 서로 다른 오류와 다른 인프라의 오류까지 한 번에 모두 알린다.
	_, _, err := loadText(t, tplBase()+
		ok("a", "10.1.10.5/24")+ok("b", "bad")+"infra.n2.vip.c.net = 10.3.0.0/24\ninfra.n2.vip.c.dns = 1,2,3,4\ninfra.n2.vip.c.typo = 1\n")
	if err == nil {
		t.Fatal("오류가 나지 않았습니다")
	}
	for _, w := range []string{"vip.a.net", "vip.b.net", "vip.c.dns", "vip.c.ntp", "vip.c.typo"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("한꺼번에 알리지 않았습니다. %q 가 없습니다:\n%v", w, err)
		}
	}
}

// 서로 겹치지 않는 대역과 다른 인프라의 같은 대역은 오류가 아니다. 경계에 붙은 대역도 겹치지 않는다.
func TestVIPNoFalseOverlap(t *testing.T) {
	_, _, err := loadText(t, tplBase()+vipTwo+
		"infra.n1.vip.edge.net = 10.1.11.0/24\ninfra.n1.vip.edge.dns = 1.1.1.1\ninfra.n1.vip.edge.ntp = 2.2.2.2\n"+
		"infra.n2.vip.vip1.net = 10.1.10.0/24\ninfra.n2.vip.vip1.dns = 1.1.1.1\ninfra.n2.vip.vip1.ntp = 2.2.2.2\n")
	if err != nil {
		t.Error(err)
	}
}
