package tui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ldap-automation/internal/config"
)

const suffix = "ou=user,ou=system,dc=example,dc=com"

const blankOrders = "site.MR.uri_order =\nsite.DSR-B.uri_order =\nsite.DSR-C.uri_order =\nsite.HPC.uri_order =\n"

// confText 는 시험용 인프라 base 하나가 있는 설정입니다. (찾을 내용, 바꿀 내용)을 차례로 넘겨 바꿔 씁니다.
func confText(replace ...string) string {
	s := blankOrders + "infra.base.uri1 = ldap://10.9.0.1/\n" +
		"infra.base.uri2 = ldap://10.9.0.2:1389/\n" +
		"infra.base.uri3 = ldap://10.9.0.3/\n" +
		"infra.base.binddn = uid=svc," + suffix + "\n" +
		"infra.base.bindpw = TEST_base\n" +
		"infra.base.dns = 10.9.1.1, 10.9.1.2\n" +
		"infra.base.ntp = 10.9.2.1\n" +
		"infra.base.default_site = a1\n" +
		"infra.base.vip.v1.net = 10.9.10.0/24\n" +
		"infra.base.vip.v1.dns = 10.9.11.1\n" +
		"infra.base.vip.v1.ntp = 10.9.12.1\n" +
		"infra.base.site.a1.uri_order = uri2,uri1,uri3\n" +
		"infra.base.site.a1.storage = stor1\n" +
		"infra.base.site.a1.mountpoint = /appl1\n" +
		"infra.base.site.a1.wappl_mount = /wappl1\n" +
		"infra.base.site.a2.uri_order = uri1,uri2,uri3\n" +
		"infra.base.site.a2.storage = stor2\n" +
		"infra.base.site.a2.mountpoint = /appl2\n"
	for i := 0; i+1 < len(replace); i += 2 {
		if !strings.Contains(s, replace[i]) {
			panic("설정에 없는 내용: " + replace[i])
		}
		s = strings.Replace(s, replace[i], replace[i+1], 1)
	}
	return s
}

func loadText(t *testing.T, s string) *config.Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "conf")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// newModel 은 base(빈 문자열이면 직접 입력)를 골라 2단계로 간 화면입니다.
func newModel(t *testing.T, conf, base string) *Model {
	t.Helper()
	m := New(loadText(t, conf), "")
	m.choice = 0
	for i, n := range m.names {
		if n == base {
			m.choice = i + 1
		}
	}
	press(m, KeyEnter)
	if m.step != stepLDAP {
		t.Fatalf("단계 %d", m.step)
	}
	return m
}

func press(m *Model, keys ...Key) (a Action) {
	for _, k := range keys {
		a = m.Update(Event{Key: k})
	}
	return a
}

func typ(m *Model, s string) Action { return m.Update(Event{KeyText, s}) }

// put 은 지금 칸의 값을 지우고 새 값을 넣은 뒤 Enter 를 누르는 일을 차례로 합니다.
func put(m *Model, vals ...string) {
	for _, s := range vals {
		f := m.current().f
		press(m, KeyEnd)
		for len(f.val) > 0 {
			press(m, KeyBackspace)
		}
		if s != "" {
			typ(m, s)
		}
		press(m, KeyEnter)
	}
}

const testPW = "TEST_=#'\""

func fillDirect(m *Model) {
	put(m, "10.0.0.11", "10.0.0.12", "", "svc", testPW)
	put(m, "10.0.1.1", "", "", "ntp1.example.com", "", "")
	press(m, KeyEnter) // VIP 없음
	for _, n := range []string{"mr", "dsrb", "dsrc", "hpc"} {
		press(m, KeyEnter)
		put(m, "uri2,uri1,uri3", "stor-"+n, "/appl_"+n, "")
	}
}

func screen(m *Model) string {
	var b strings.Builder
	for _, l := range m.View().Lines {
		b.WriteString(l.Text + "\n")
	}
	return b.String()
}

// mustShow 는 화면에 want 가 모두 있는지 봅니다. 줄이 나뉜 문장도 찾도록 공백은 하나로 줄여 비교합니다.
func mustShow(t *testing.T, m *Model, want ...string) {
	t.Helper()
	s := strings.Join(strings.Fields(screen(m)), " ")
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("화면에 %q 가 없습니다\n%s", w, screen(m))
		}
	}
}

func TestDirectInput(t *testing.T) {
	m := newModel(t, confText(), "")
	if got := m.siteNames(); !reflect.DeepEqual(got, config.StandardSites) {
		t.Fatalf("시작 사이트 %v", got)
	}
	fillDirect(m)
	if m.step != stepDefault {
		t.Fatalf("단계 %d\n%s", m.step, screen(m))
	}
	press(m, KeyDown, KeyEnter)
	if m.step != stepReview {
		t.Fatalf("단계 %d\n%s", m.step, screen(m))
	}
	typ(m, "y")
	typ(m, "base")
	if press(m, KeyEnter) != ActNone {
		t.Error("이미 있는 이름으로 저장하면 안 됩니다")
	}
	mustShow(t, m, "이미 있는 이름입니다", "예: new1")
	for range "base" {
		press(m, KeyBackspace)
	}
	typ(m, "new1")
	if press(m, KeyEnter) != ActSave {
		t.Fatalf("저장하지 않음\n%s", screen(m))
	}
	d := m.draft
	if err := d.Check(m.cfg); err != nil {
		t.Fatal(err)
	}
	in := d.Infra
	if in.Name != "new1" || in.BindDN != "uid=svc,"+suffix || in.BindPW != testPW || in.URI["uri3"] != "NONE" ||
		in.DefaultSite != "DSR-B" || len(d.Own) != 0 || len(d.Common) != 4 {
		t.Errorf("%+v", d)
	}
}

func TestStartSitesFromCommonKeys(t *testing.T) {
	m := newModel(t, confText(blankOrders, "site.X1.uri_order =\n"), "")
	if got := m.siteNames(); !reflect.DeepEqual(got, []string{"X1"}) {
		t.Errorf("공통 순서 키의 이름으로 시작해야 합니다: %v", got)
	}
	m.step = stepSite
	press(m, KeyFill)
	if got := m.siteNames(); !reflect.DeepEqual(got, []string{"X1", "MR", "DSR-B", "DSR-C", "HPC"}) {
		t.Errorf("빠진 사이트를 추가해야 합니다: %v", got)
	}
	m = newModel(t, confText(blankOrders, ""), "")
	if got := m.siteNames(); !reflect.DeepEqual(got, config.StandardSites) {
		t.Errorf("공통 순서 키가 없으면 네 사이트로 시작해야 합니다: %v", got)
	}
}

// 5.4 의 URI 순서 저장 규칙입니다.
func TestOrderRules(t *testing.T) {
	// 공통 순서가 있고 전용 순서가 없음: 미리 채우고, 그대로면 공통, 고치면 전용입니다.
	m := newModel(t, confText("site.MR.uri_order =", "site.MR.uri_order = uri1,uri2,uri3",
		"infra.base.site.a1.uri_order = uri2,uri1,uri3\n", "", "default_site = a1", "default_site = MR",
		"site.a1.storage", "site.MR.storage", "site.a1.mountpoint", "site.MR.mountpoint", "site.a1.wappl", "site.MR.wappl"), "base")
	s := m.sites[0]
	if s.own || s.order.value() != "uri1,uri2,uri3" || s.order.mark() != "<공통값>" {
		t.Errorf("공통 순서를 미리 채워야 합니다: %q %q", s.order.value(), s.order.mark())
	}
	if d := m.Draft("n"); d.Own["MR"] || len(d.Common["MR"]) > 0 {
		t.Errorf("그대로 두면 공통 순서를 써야 합니다: %+v", d)
	}
	s.order.set("uri1, uri2 ,uri3")
	if d := m.Draft("n"); d.Own["MR"] {
		t.Error("공백만 다르면 공통 순서를 써야 합니다")
	}
	s.order.set("uri3,uri2,uri1")
	if d := m.Draft("n"); !d.Own["MR"] || len(d.Common["MR"]) > 0 {
		t.Errorf("고치면 전용 순서로 저장해야 합니다: %+v", d)
	}

	// 기준 인프라에 전용 순서가 있고 공통 순서가 빔: 전용 값을 유지하고 공통 순서를 따로 입력받습니다.
	m = newModel(t, confText(), "base")
	m.sites = m.sites[:1]
	s = m.sites[0]
	s.name.set("MR")
	if !m.needsCommon(s) || s.order.value() != "uri2,uri1,uri3" {
		t.Fatalf("전용 순서를 채우고 공통 순서도 물어야 합니다: %v %q", m.needsCommon(s), s.order.value())
	}
	if m.validStep(stepSite) || s.common.err == "" {
		t.Error("비어 있는 공통 순서를 입력해야 합니다")
	}
	s.common.set("uri1,uri2,uri3")
	if !m.validStep(stepSite) {
		t.Errorf("%q %q", s.order.err, s.common.err)
	}
	d := m.Draft("n")
	if !d.Own["MR"] || strings.Join(d.Common["MR"], ",") != "uri1,uri2,uri3" ||
		strings.Join(d.Infra.Sites["MR"].URIOrder, ",") != "uri2,uri1,uri3" {
		t.Errorf("전용과 공통을 따로 저장해야 합니다: %+v", d)
	}

	// 기준 인프라의 전용 순서는 공통 순서와 같아도 전용으로 저장합니다.
	m = newModel(t, confText("site.HPC.uri_order =", "site.HPC.uri_order =\nsite.a1.uri_order = uri2,uri1,uri3"), "base")
	if m.needsCommon(m.sites[0]) || !m.Draft("n").Own["a1"] {
		t.Error("기준 인프라에 전용 순서가 있으면 전용으로 저장해야 합니다")
	}

	// 이름을 바꾸면 손대지 않은 자동 값만 새 이름의 공통 순서로 바뀝니다.
	m = newModel(t, confText("site.MR.uri_order =", "site.MR.uri_order = uri2,uri1"), "")
	s = m.addSite("")
	s.name.set("MR")
	m.syncOrder(s)
	if s.order.value() != "uri2,uri1" {
		t.Errorf("이름에 맞는 공통 순서를 채워야 합니다: %q", s.order.value())
	}
	s.order.set("uri1,uri2")
	s.name.set("HPC")
	m.syncOrder(s)
	if s.order.value() != "uri1,uri2" {
		t.Errorf("직접 고친 순서는 그대로 둬야 합니다: %q", s.order.value())
	}
}

func TestOrderValues(t *testing.T) {
	m := newModel(t, confText(), "")
	m.ldap[0].set("10.0.0.1")
	m.ldap[1].set("10.0.0.2")
	s := m.sites[0]
	for _, c := range []struct {
		uri3, order string
		ok          bool
	}{
		{"", "uri1,uri2", true},
		{"", "uri3,uri1,uri2", true}, // uri3 이 NONE 이어도 순서에는 쓸 수 있습니다.
		{"", "uri1", false},
		{"10.0.0.3", "uri1,uri2", false},
		{"10.0.0.3", "uri3,uri2,uri1", true},
		{"", "uri1,uri1,uri2", false},
		{"", "uri1,uri2,uri4", false},
		{"", ",", false},
		{"", "uri1 uri2", false},
	} {
		m.ldap[2].set(c.uri3)
		s.order.set(c.order)
		if got := m.validate(stepSite, slot{&s.order, 0}); got != c.ok {
			t.Errorf("uri3=%q order=%q: %v (%s)", c.uri3, c.order, got, s.order.err)
		}
	}
}

// 양식에 맞지 않는 기준값은 바꿔 넣지 않고 원래 값과 이유를 보여줍니다.
func TestBaseValuesThatDoNotFit(t *testing.T) {
	for _, v := range []string{"ldaps://10.9.0.3/", "ldap://10.9.0.3", "ldap://10.9.0.3/dc=x", "ldap://a b/", "ldap:///"} {
		m := newModel(t, confText("infra.base.uri3 = ldap://10.9.0.3/", "infra.base.uri3 = "+v), "base")
		f := &m.ldap[2]
		if f.value() != "" || !strings.Contains(f.note, v) {
			t.Errorf("%s: 값 %q 안내 %q", v, f.value(), f.note)
		}
		mustShow(t, m, "[확인] 가져오지 않음: "+v)
		m.focus[stepLDAP] = 2
		press(m, KeyEnter)
		if m.focus[stepLDAP] != 2 || f.err == "" {
			t.Errorf("%s: 비워 두는 것을 확인하지 않고 넘어감", v)
		}
		press(m, KeyEnter)
		if m.focus[stepLDAP] != 3 {
			t.Errorf("%s: 확인한 뒤에는 넘어가야 합니다", v)
		}
	}
	for _, v := range []string{"cn=svc," + suffix, "uid=svc,ou=other,dc=x", "uid=a,ou=b," + suffix, "uid=," + suffix} {
		m := newModel(t, confText("uid=svc,"+suffix, v), "base")
		f := &m.ldap[3]
		if f.value() != "" || !strings.Contains(f.note, v) {
			t.Errorf("%s: 값 %q 안내 %q", v, f.value(), f.note)
		}
		if m.validStep(stepLDAP) {
			t.Errorf("%s: binddn 없이 통과", v)
		}
	}
}

func TestBaseMarksAndBack(t *testing.T) {
	m := newModel(t, confText(), "base")
	mustShow(t, m, "<기준값>", "기준 인프라 base 에서 가져왔습니다. 꼭 확인하십시오")
	press(m, KeyEnd, KeyBackspace)
	typ(m, "7")
	if m.ldap[0].value() != "10.9.0.7" || m.ldap[0].mark() != "<수정함>" {
		t.Errorf("%q %q", m.ldap[0].value(), m.ldap[0].mark())
	}
	press(m, KeyDown, KeyDown, KeyDown, KeyDown, KeyEnter) // bindpw 에서 다음 단계
	if m.step != stepNet {
		t.Fatalf("단계 %d\n%s", m.step, screen(m))
	}
	press(m, KeyEsc)
	if m.step != stepLDAP || m.ldap[0].value() != "10.9.0.7" {
		t.Errorf("이전 단계로 가도 값이 남아야 합니다: %d %q", m.step, m.ldap[0].value())
	}
	press(m, KeyEsc, KeyEnter)
	if m.step != stepLDAP || m.ldap[0].value() != "10.9.0.7" {
		t.Errorf("같은 시작 방법이면 값이 남아야 합니다: %q", m.ldap[0].value())
	}
	press(m, KeyEsc, KeyUp, KeyEnter)
	if m.dlg != dlgBase {
		t.Fatal("시작 방법을 바꾸면 확인해야 합니다")
	}
	typ(m, "n")
	if m.ldap[0].value() != "10.9.0.7" {
		t.Error("바꾸지 않으면 값이 남아야 합니다")
	}
	press(m, KeyEnter)
	typ(m, "y")
	if m.step != stepLDAP || m.ldap[0].value() != "" {
		t.Errorf("직접 입력은 빈칸에서 시작해야 합니다: %q", m.ldap[0].value())
	}
	press(m, KeyEsc, KeyEsc)
	if !m.cancel {
		t.Fatal("첫 단계의 Esc 는 취소를 물어야 합니다")
	}
	typ(m, "n")
	if m.cancel || press(m, KeyCtrlC) != ActNone || typ(m, "yy") != ActNone || !m.cancel {
		t.Error("한꺼번에 들어온 글자로 취소하면 안 됩니다")
	}
	if m.Update(Event{KeyPaste, "y"}) != ActNone || typ(m, "y") != ActCancel {
		t.Error("y 로만 취소해야 합니다")
	}
}

func TestErrors(t *testing.T) {
	m := newModel(t, confText(), "")
	for _, v := range []string{"ldap://10.0.0.1/", "10.0.0.256", "host:0", "host:70000", "a b", "-x", "[10.0.0.1]", "fe80::1"} {
		put(m, v)
		if m.focus[stepLDAP] != 0 || m.ldap[0].err == "" {
			t.Fatalf("uri1=%q 이 통과함", v)
		}
	}
	mustShow(t, m, "[오류]", "예: 10.0.0.11")
	for i, v := range []string{"ldap1.example.com:389", "[fd00::1]:389", "", "svc", "pw"} {
		put(m, v)
		if i < 4 && m.focus[stepLDAP] != i+1 {
			t.Fatalf("%q: %s", v, m.ldap[i].err)
		}
	}
	put(m, "10.0.1.1", "", "10.0.1.3")
	if m.focus[stepNet] != 2 || !strings.Contains(m.net[2].err, "DNS 2") {
		t.Errorf("중간 칸을 비울 수 없어야 합니다: %q", m.net[2].err)
	}
	put(m, "", "10.0.2.1", "", "")
	if m.step != stepVIP {
		t.Fatalf("단계 %d\n%s", m.step, screen(m))
	}
	press(m, KeyAdd)
	put(m, "Default")
	if m.focus[stepVIP] != 0 {
		t.Error("VIP 이름으로 default 를 쓸 수 없어야 합니다")
	}
	put(m, "v1", "10.1.10.5/24")
	if m.focus[stepVIP] != 1 || !strings.Contains(m.vips[0].net.err, "10.1.10.0/24") {
		t.Errorf("호스트 비트를 알려야 합니다: %q", m.vips[0].net.err)
	}
	put(m, "10.1.10.0/24", "10.1.1.1", "", "", "10.1.2.1", "")
	press(m, KeyAdd)
	put(m, "v1")
	if m.vips[1].name.err == "" {
		t.Error("VIP 이름 중복을 알려야 합니다")
	}
	put(m, "v2", "10.1.0.0/16")
	if !strings.Contains(m.vips[1].net.err, "겹칩니다") {
		t.Errorf("대역 겹침을 알려야 합니다: %q", m.vips[1].net.err)
	}
	press(m, KeyRemove)
	typ(m, "y")
	if len(m.vips) != 1 || m.vips[0].name.value() != "v1" {
		t.Errorf("현재 대역만 삭제해야 합니다: %d", len(m.vips))
	}

	m.step = stepSite
	m.sites[0].order.set("uri1,uri2")
	m.sites[0].storage.set("s1")
	m.sites[0].mountpoint.set("appl")
	m.sites[1].storage.set("s1")
	m.sites[1].name.set("MR")
	m.validStep(stepSite)
	if m.sites[0].mountpoint.err == "" || m.sites[1].name.err == "" {
		t.Error("경로 형식, 사이트 이름 중복을 알려야 합니다")
	}
	if m.sites[1].storage.err != "" || m.sites[1].storage.warn == "" {
		t.Errorf("storage 중복은 막지 않고 주의만 보여야 합니다: err=%q warn=%q", m.sites[1].storage.err, m.sites[1].storage.warn)
	}
	// 삭제하면 그 자리로 온 다음 사이트로 갑니다. 마지막 사이트를 삭제하면 바로 앞 사이트로 갑니다.
	m.sites[1].name.set("B")
	m.focusGroup(1)
	for _, want := range []string{"DSR-C", "HPC", "MR"} {
		press(m, KeyRemove)
		typ(m, "y")
		if got := m.sites[m.current().group].name.value(); got != want {
			t.Errorf("삭제한 뒤의 사이트 %q, 기대 %q", got, want)
		}
	}
	press(m, KeyRemove)
	typ(m, "y")
	press(m, KeyEnter)
	mustShow(t, m, "사이트가 1개 이상 필요합니다")
	press(m, KeyFill)
	if len(m.sites) != 4 {
		t.Error("네 사이트를 한 번에 추가해야 합니다")
	}
}

// NTP 를 비우면 DNS 를, 두 번째 사이트부터 mountpoint/wappl_mount 를 비우면 첫 사이트 값을 씁니다.
// storage 가 같아도 저장은 막지 않고 주의만 보입니다.
func TestAutoFollow(t *testing.T) {
	m := newModel(t, confText(), "base")
	for i := 3; i < 6; i++ {
		m.net[i].set("")
	}
	for i := range m.vips[0].ntp {
		m.vips[0].ntp[i].set("")
	}
	if m.sites[0].name.value() != "a1" || m.sites[1].name.value() != "a2" {
		t.Fatalf("사이트 순서: %s %s", m.sites[0].name.value(), m.sites[1].name.value())
	}
	m.sites[1].mountpoint.set("")
	m.sites[1].storage.set("stor1")
	for _, s := range m.sites {
		s.common.set("uri1,uri2,uri3")
	}
	for _, step := range []int{stepNet, stepVIP, stepSite} {
		if !m.validStep(step) {
			var errs []string
			for _, s := range m.slots(step) {
				if s.f.err != "" {
					errs = append(errs, s.f.label+": "+s.f.err)
				}
			}
			t.Fatalf("%d 단계가 통과하지 않았습니다: %v", step, errs)
		}
	}
	if m.net[3].follow == "" || m.vips[0].ntp[0].follow == "" || m.sites[1].mountpoint.follow == "" || m.sites[1].wappl.follow == "" {
		t.Error("비워 두면 따라갈 값을 알려야 합니다")
	}
	if m.sites[0].mountpoint.follow != "" || !m.sites[0].mountpoint.required {
		t.Error("첫 사이트는 따라갈 값이 없고 mountpoint 가 필수여야 합니다")
	}
	if m.sites[1].storage.warn == "" {
		t.Error("storage 가 같다는 주의가 있어야 합니다")
	}
	d := m.Draft("new1")
	if got := strings.Join(d.Infra.NTP, ","); got != "10.9.1.1,10.9.1.2" {
		t.Errorf("NTP 가 DNS 를 따라가지 않았습니다: %s", got)
	}
	if got := strings.Join(d.Infra.VIPs[0].NTP, ","); got != "10.9.11.1" {
		t.Errorf("VIP NTP 가 DNS 를 따라가지 않았습니다: %s", got)
	}
	a2 := d.Infra.Sites["a2"]
	if a2.Mountpoint != "/appl1" || a2.WapplMount != "/wappl1" {
		t.Errorf("a2 가 첫 사이트 값을 따라가지 않았습니다: %+v", a2)
	}
	if !m.followed(1, siteMount) || !m.followed(1, siteWappl) || m.followed(0, siteMount) {
		t.Error("최종 확인의 자동 표시가 맞지 않습니다")
	}
	// 직접 넣은 값은 그대로 씁니다.
	m.sites[1].mountpoint.set("/appl2")
	m.net[3].set("10.9.2.9")
	d = m.Draft("new1")
	if d.Infra.Sites["a2"].Mountpoint != "/appl2" || strings.Join(d.Infra.NTP, ",") != "10.9.2.9" {
		t.Errorf("직접 넣은 값을 쓰지 않았습니다: %+v %v", d.Infra.Sites["a2"], d.Infra.NTP)
	}
}

func TestTextInput(t *testing.T) {
	m := newModel(t, confText(), "")
	m.focus[stepLDAP] = 4
	f := &m.ldap[4]
	typ(m, "가나다")
	press(m, KeyLeft, KeyBackspace)
	if f.value() != "가다" {
		t.Errorf("한글을 한 글자씩 지워야 합니다: %q", f.value())
	}
	press(m, KeyHome, KeyDelete)
	if f.value() != "다" {
		t.Errorf("%q", f.value())
	}
	for _, s := range []string{"a\nb", "a\rb", "a\tb", "a\x1b[A", "\x00", "\xff",
		"a\xe2\x80\x8b" /* 폭 없는 공백 */, "a\xc2\xa0" /* 특수 공백 */, "a\xe2\x80\xa8b" /* 유니코드 줄바꿈 */, "a\xc2\x85" /* C1 줄바꿈 */} {
		m.Update(Event{KeyPaste, s})
		if f.value() != "다" || !strings.Contains(m.msg, "입력하지 않았습니다") {
			t.Errorf("%q: 값 %q 안내 %q", s, f.value(), m.msg)
		}
	}
	m.Update(Event{KeyPaste, strings.Repeat("x", maxValue)})
	if f.value() != "다" {
		t.Error("너무 긴 값을 막아야 합니다")
	}
	for _, v := range []string{" a", "a ", "  "} {
		f.set(v)
		if m.validate(stepLDAP, slot{f, 0}) {
			t.Errorf("앞뒤 공백을 막아야 합니다: %q", v)
		}
	}
	for _, v := range []string{"=a", "#a", "'a'", "\"a", "a = b # c", "@end", "\\", "{dns1}", "비밀"} {
		f.set(v)
		if !m.validate(stepLDAP, slot{f, 0}) {
			t.Errorf("%q: %s", v, f.err)
		}
	}
}

func TestFailuresKeepValues(t *testing.T) {
	ready := func() *Model {
		m := newModel(t, confText(), "")
		fillDirect(m)
		press(m, KeyEnter)
		typ(m, "y")
		typ(m, "new1")
		if press(m, KeyEnter) != ActSave {
			t.Fatalf("저장하지 않음\n%s", screen(m))
		}
		return m
	}
	m := ready()
	m.Failed(errors.New("x"), nil, "디스크 공간이 부족합니다")
	mustShow(t, m, "디스크 공간이 부족합니다", "설정 파일과 입력한 값은 그대로 있습니다", "r 다시 시도", "o 이번만 사용", "c 취소")
	if press(m, KeyEnter) != ActNone || typ(m, "r") != ActSave || m.draft.Infra.Name != "new1" || m.ldap[0].value() != "10.0.0.11" {
		t.Error("값을 유지하고 같은 이름으로 다시 저장해야 합니다")
	}
	m.Failed(errors.New("x"), nil, "이유")
	if typ(m, "o") != ActOnce || m.draft.Infra.Name != "manual" {
		t.Error("이번만 사용으로 바꿀 수 있어야 합니다")
	}
	m.Failed(errors.New("x"), nil, "이유")
	mustShow(t, m, "임시 설정 만들기에 실패했습니다")
	if typ(m, "r") != ActOnce {
		t.Error("이번만 사용을 다시 시도해야 합니다")
	}

	m = ready()
	m.Failed(&config.DupNameError{Name: "new1"}, nil, "")
	mustShow(t, m, "이미 있는 이름입니다")
	if m.name.value() != "new1" {
		t.Error("입력한 이름이 남아야 합니다")
	}

	// 다른 사람이 공통 순서를 다르게 저장하면 다시 확인하고, 이 인프라의 전용 순서가 됩니다.
	m = ready()
	c := loadText(t, confText("site.MR.uri_order =", "site.MR.uri_order = uri1,uri2,uri3"))
	m.Failed(&config.StaleError{What: []string{"사이트 MR"}}, c, "")
	mustShow(t, m, "다른 사람이 설정 파일을 바꿨습니다", "사이트 MR")
	press(m, KeyEnter)
	if d := m.Draft("n"); m.step != stepReview || !d.Own["MR"] || len(d.Common) != 3 || m.ldap[4].value() != testPW {
		t.Errorf("단계 %d, %+v", m.step, d)
	}
	mustShow(t, m, "이 인프라 전용으로 저장")

	// LDAP 값이 같은 인프라는 저장하지 않고 이번만 쓸 수 있습니다.
	m = newModel(t, confText(), "base")
	m.step = stepReview
	typ(m, "y")
	mustShow(t, m, "인프라 base 와 URI, binddn, bindpw 가 모두 같습니다", "이미 있는 인프라 base 를 쓰십시오")
	if typ(m, "o") != ActOnce {
		t.Error("이번만 사용은 할 수 있어야 합니다")
	}
}

func TestNotice(t *testing.T) {
	m := New(loadText(t, confText()), "쓰기 권한이 없습니다")
	mustShow(t, m, "지금은 설정 파일에 저장할 수 없습니다", "쓰기 권한이 없습니다", "이번만 사용")
	press(m, KeyEsc)
	if !m.cancel {
		t.Error("Esc 는 취소를 물어야 합니다")
	}
	typ(m, "n")
	mustShow(t, m, "쓰기 권한이 없습니다")
	press(m, KeyEnter)
	if m.dlg != dlgNone || m.step != stepStart {
		t.Error("Enter 는 계속해야 합니다")
	}
}

// 모든 단계의 모든 칸이 80x24 에서 보이고, 화면 밖으로 나가는 줄이 없어야 합니다(U-09).
func TestEveryFieldVisible(t *testing.T) {
	long := strings.Repeat("가a", 60)
	for _, size := range [][2]int{{80, 24}, {100, 30}, {200, 60}} {
		for _, mode := range []string{"그대로", "긴 값", "오류"} {
			m := newModel(t, confText("uid=svc,", "cn=svc,", "ldap://10.9.0.3/", "ldaps://10.9.0.3/"), "base")
			m.SetSize(size[0], size[1])
			m.addVIP()
			m.sites[1].name.set("MR")
			for m.step = stepLDAP; m.step <= stepSite; m.step++ {
				for i := range m.slots(m.step) {
					s := m.slots(m.step)[i]
					if mode != "그대로" {
						s.f.set(long)
					}
					if mode == "오류" {
						m.validStep(m.step)
					}
					m.focus[m.step] = i
					v := m.View()
					checkBounds(t, m, v)
					if v.Row < 1 || v.Row > m.h || v.Col < 1 || v.Col > m.w {
						t.Fatalf("%v %s 단계 %d 칸 %d: 커서 위치 %d,%d\n%s", size, mode, m.step, i, v.Row, v.Col, screen(m))
					}
					shown := false
					for _, l := range v.Lines {
						shown = shown || l.Style == Focus && strings.HasPrefix(l.Text, "> "+s.f.label) && strings.Contains(l.Text, need(s.f))
					}
					if !shown {
						t.Fatalf("%v %s 단계 %d 칸 %d(%s)가 보이지 않습니다\n%s", size, mode, m.step, i, s.f.label, screen(m))
					}
					if mode == "오류" && s.f.err != "" {
						mustShow(t, m, "[오류]")
					}
					mustShow(t, m, "/7]", "뜻: ", "예: ", "미리보기", "쓸 수 있는 키")
				}
			}
			for m.step = stepDefault; m.step <= stepReview; m.step++ {
				checkBounds(t, m, m.View())
				mustShow(t, m, "/7]", "뜻: ", "예: ", "미리보기", "[필수]", "쓸 수 있는 키")
			}
			m.step = stepReview
			for m.dlg = dlgNone; m.dlg <= dlgFail; m.dlg++ {
				m.text = long
				checkBounds(t, m, m.View())
			}
		}
	}
}

func checkBounds(t *testing.T, m *Model, v Frame) {
	t.Helper()
	if len(v.Lines) > m.h {
		t.Fatalf("줄 %d개 > %d", len(v.Lines), m.h)
	}
	for _, l := range v.Lines {
		if width(l.Text) > m.w {
			t.Fatalf("폭 %d: %q", width(l.Text), l.Text)
		}
		if strings.ContainsAny(l.Text, "\x1b\r\n") {
			t.Fatalf("제어문자: %q", l.Text)
		}
	}
}

func TestSmallWindow(t *testing.T) {
	m := newModel(t, confText(), "")
	typ(m, "abc")
	for _, size := range [][2]int{{79, 24}, {80, 23}, {40, 10}, {10, 3}, {1, 1}} {
		m.SetSize(size[0], size[1])
		checkBounds(t, m, m.View())
		typ(m, "x")
		press(m, KeyEnter)
		if m.ldap[0].value() != "abc" || m.focus[stepLDAP] != 0 {
			t.Errorf("%v: 작은 창에서는 입력을 받지 않아야 합니다: %q", size, m.ldap[0].value())
		}
	}
	m.SetSize(60, 20)
	mustShow(t, m, "창이 너무 작습니다", "60x20", "80x24")
	press(m, KeyCtrlC)
	mustShow(t, m, "취소할까요")
	typ(m, "n")
	m.SetSize(0, 0) // 크기를 알 수 없는 터미널은 80x24 로 봅니다.
	mustShow(t, m, "abc", "[2/7]")
}

// 색이 없어도 현재 칸과 오류를 글자로 구분할 수 있어야 합니다(NO_COLOR).
func TestNoColor(t *testing.T) {
	m := newModel(t, confText(), "")
	press(m, KeyEnter)
	plain := Paint(m.View(), m.h, false)
	if strings.Contains(plain, "\x1b[1;3") || strings.Contains(plain, "\x1b[33m") || strings.Contains(plain, "\x1b[2m") {
		t.Error("색을 쓰면 안 됩니다")
	}
	for _, w := range []string{"> uri1", "[오류] 값이 필요합니다"} {
		if !strings.Contains(plain, w) {
			t.Errorf("%q 가 없습니다", w)
		}
	}
	if !strings.Contains(Paint(m.View(), m.h, true), "\x1b[1;31m") {
		t.Error("색을 켜면 오류가 빨간색이어야 합니다")
	}
}

func TestLongList(t *testing.T) {
	conf := confText()
	base := strings.Replace(conf, blankOrders, "", 1)
	for i := 0; i < 40; i++ {
		conf += strings.ReplaceAll(base, "infra.base.", "infra.x"+strings.Repeat("y", i)+".")
	}
	m := New(loadText(t, conf), "")
	for i := 0; i < len(m.names)+2; i++ {
		shown := false
		for _, l := range m.View().Lines {
			shown = shown || l.Style == Focus
		}
		if !shown {
			t.Fatalf("고른 줄 %d 이 보이지 않습니다\n%s", m.choice, screen(m))
		}
		press(m, KeyDown)
	}
}
