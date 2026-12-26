package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"gosh/internal/kspart"
	"gosh/internal/width"
)

func testUnit(t *testing.T) *unit {
	t.Helper()
	ks, err := kspart.ParseKickstart([]byte(testKS))
	if err != nil {
		t.Fatal(err)
	}
	un := &unit{ks: ks, rows: newRows(ks.Parts), group: kspart.Group{Tag: "data", Hosts: []string{"192.0.2.11"}, Originals: []string{"/user/a.cfg"}}}
	un.move(cell{})
	return un
}

// press 는 키를 하나씩 천천히 누른 것과 같다.
func press(un *unit, keys ...interface{}) (msg string) {
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			for _, r := range k {
				msg = un.handle(key{kind: kRune, r: r}, 5)
			}
		case keyKind:
			msg = un.handle(key{kind: k}, 5)
		case int:
			msg = un.handle(key{kind: kF, r: rune(k)}, 5)
		}
	}
	return msg
}

func mustPass(t *testing.T, un *unit) kspart.GroupEdit {
	t.Helper()
	un.settle()
	ge, _, why := un.check()
	if why != "" {
		t.Fatalf("막혔다: %s", why)
	}
	return ge
}

// 고친 적 없는 표는 예전과 똑같은 값을 넘긴다. 칸을 지나다녀도 같다.
func TestUntouchedTable(t *testing.T) {
	// 단위로 떨어지지 않는 크기, 50M 보다 작은 행, 크기가 있는 --grow 행, --maxsize 행
	src := strings.NewReplacer("--size=20480", "--size=20001", "--size=500 ", "--size=20 ", "--size=1 --grow", "--size=777 --grow").Replace(testKS)
	src = strings.Replace(src, "%packages", "part /opt --size=100 --grow --maxsize=30001 --ondisk=sda\n%packages", 1)
	ks, err := kspart.ParseKickstart([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	un := &unit{ks: ks, rows: newRows(ks.Parts)}
	var want []kspart.Part
	for _, p := range ks.Parts {
		p.Disk = ""
		want = append(want, p)
	}
	check := func() {
		t.Helper()
		if ge := mustPass(t, un); !reflect.DeepEqual(ge, kspart.GroupEdit{Layout: kspart.Layout{Parts: want}}) {
			t.Errorf("바뀌었다: %+v", ge)
		}
	}
	check()
	for range un.rows {
		press(un, kRight, kLeft, kEnter)
	}
	press(un, kTab, kEnter, kEnter, kTab, kHome)
	check()
	r, err := kspart.RewriteKickstart([]byte(src), "/user/a.cfg", mustPass(t, un).Layout)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(src), "\n") {
		if !strings.Contains(string(r.Data), l+"\n") {
			t.Errorf("줄이 바뀌었다: %q", l)
		}
	}
}

func TestCellTyping(t *testing.T) {
	un := testUnit(t)
	size := func(i int) string { s, _ := un.rows[i].sizeCell(); return s }

	// 처음 치면 덮어쓰고 이어진다. 단위 없는 숫자는 해석값이 보이고, 떠나면 단위가 붙는다
	press(un, kDown, kRight, "30720")
	if un.text() != "30720" || un.sizeNow() != "= 30720G" {
		t.Errorf("치는 중: %q %q", un.text(), un.sizeNow())
	}
	press(un, kEnter)
	if size(1) != "30720G" || un.rows[1].part.SizeMiB != 30720*1024 || un.at != (cell{row: 2, col: 1}) {
		t.Errorf("떠난 뒤: %q %+v", size(1), un.at)
	}
	// Backspace 는 끝 글자부터
	press(un, kBack)
	if un.text() != "20" || un.sizeNow() != "= 20G" {
		t.Errorf("Backspace: %q %q", un.text(), un.sizeNow())
	}
	// 지웠다가 다시 치면 나머지 전부는 그대로다
	press(un, kBack, kBack, kBack, "500M", kEnter)
	if size(2) != "500M" || !un.rows[3].part.Rest || un.rows[3].need {
		t.Errorf("다시 친 뒤: %q %+v", size(2), un.rows[3])
	}
	// 비우고 떠나면 옮겨 간다
	press(un, kUp, kDel, kUp)
	if size(2) != "나머지 전부" || size(3) != "크기 필요" {
		t.Errorf("비운 뒤: %q %q", size(2), size(3))
	}
	// 크기 필요인 줄은 지나가기만 하면 그대로이고, 비우면 나머지 전부가 된다
	press(un, kEnd, kHome)
	if size(3) != "크기 필요" {
		t.Errorf("지나간 뒤: %q", size(3))
	}
	press(un, kEnd, kDel, kUp)
	if size(2) != "크기 필요" || size(3) != "나머지 전부" {
		t.Errorf("다시 비운 뒤: %q %q", size(2), size(3))
	}
	press(un, "20", kUp)
	if ge := mustPass(t, un); ge.Layout.Parts[2].SizeMiB != 20480 || !ge.Layout.Parts[3].Rest {
		t.Errorf("%+v", ge.Layout.Parts)
	}
}

func TestRowsAddDelete(t *testing.T) {
	for _, in := range []string{"data", "/data"} { // / 를 다시 쳐도 된다
		un := testUnit(t)
		press(un, 3)
		if un.text() != "/" || un.at != (cell{row: 4}) || !un.rows[4].need {
			t.Fatalf("새 행: %+v %+v", un.at, un.rows)
		}
		press(un, in)
		if msg := press(un, "한 *"); un.text() != "/data" || !strings.Contains(msg, "영문") {
			t.Errorf("마운트 = %q, %q", un.text(), msg)
		}
		press(un, kRight, "10")
		if p := mustPass(t, un).Layout.Parts[4]; p.Mount != "/data" || p.SizeMiB != 10240 {
			t.Errorf("%+v", p)
		}
		press(un, kTab)
		if msg := press(un, 4); len(un.rows) != 5 || !strings.Contains(msg, "표에서") {
			t.Errorf("설정에서 F4: %q", msg)
		}
		press(un, kTab, 4)
		if len(un.rows) != 4 {
			t.Errorf("F4 뒤 %d행", len(un.rows))
		}
	}
	un := testUnit(t)
	press(un, 4, 4, 4, 4, 4, "x", kBack, kDel, kLeft, kRight, kPgDn) // 빈 표에서도 멈추지 않는다
	if len(un.rows) != 0 {
		t.Errorf("%+v", un.rows)
	}
	un.screen(0, 1, 24, 79, "")
	press(un, 5)
	if got := un.rows; len(got) != 2 || got[0].part.SizeMiB != 500 || !got[1].part.Rest {
		t.Errorf("루트 통짜: %+v", got)
	}
	// 크기를 잃은 /boot 는 원본 크기로 돌아온다
	un = testUnit(t)
	press(un, kRight, kDel, 5)
	if mustPass(t, un); un.rows[0].part.SizeMiB != 500 {
		t.Errorf("루트 통짜: %+v", un.rows)
	}
}

// F12 관문: 거부하는 조건마다 이유와 옮겨 갈 칸. 미리보기(RewriteKickstart)도 같은 값을 거부하는지 함께 본다.
func TestCheckGate(t *testing.T) {
	size := func(row int) cell { return cell{row: row, col: 1} }
	for _, c := range []struct {
		name string
		keys []interface{}
		at   cell
		why  string
	}{
		{"빈 마운트", []interface{}{kEnd, kDel}, cell{row: 3}, "비었습니다"},
		{"/ 없는 마운트", []interface{}{kEnd, "data"}, cell{row: 3}, "쓸 수 없는 마운트"},
		{"정리되지 않은 경로", []interface{}{kEnd, "/data/"}, cell{row: 3}, "쓸 수 없는 마운트"},
		{"상위 경로", []interface{}{kEnd, "/a/../b"}, cell{row: 3}, "쓸 수 없는 마운트"},
		{"중복 마운트", []interface{}{kEnd, "/var"}, cell{row: 3}, "두 번"},
		{"/ 행 없음", []interface{}{kDown, "/data"}, cell{row: 1}, "/ 행"},
		{"크기 필요", []interface{}{kRight, kDel}, size(3), "크기가 필요한 줄이 1개 있습니다: /tmp"},
		{"새 행 크기 필요", []interface{}{3, "data"}, size(4), "크기가 필요한 줄이 1개 있습니다: /data"},
		{"읽을 수 없는 크기", []interface{}{kRight, "10K"}, size(0), "읽을 수 없습니다: 10K"},
		{"크기 0", []interface{}{kRight, "0"}, size(0), "읽을 수 없습니다: 0"},
		{"나머지 0개", []interface{}{kEnd, kRight, "10"}, size(3), "나머지 전부를 받을 줄이 없습니다"},
		{"너무 작은 크기", []interface{}{kRight, "5M"}, size(0), "크기를 확인"},
		{"따로 둘 수 없는 마운트", []interface{}{kEnd, "/etc"}, cell{row: 3}, "쓸 수 없는 마운트"},
		{"디스크", []interface{}{kTab, "/dev/sda"}, cell{set: true, row: optDisk}, "디스크"},
		{"스왑", []interface{}{kTab, kDown, "abc"}, cell{set: true, row: optSwap}, "스왑"},
		{"스왑 너무 큼", []interface{}{kTab, kDown, "99999999"}, cell{set: true, row: optSwap}, "스왑"},
		{"블랙리스트", []interface{}{kTab, kEnd, "a b"}, cell{set: true, row: optBlack}, "모듈"},
	} {
		un := testUnit(t)
		press(un, c.keys...)
		un.settle()
		if _, at, why := un.check(); at != c.at || !strings.Contains(why, c.why) {
			t.Errorf("%s: %+v %q", c.name, at, why)
		}
	}
	// 원본의 나머지 줄이 둘이면 하나를 정해야 한다
	un := testUnit(t)
	un.rows[2].part.Rest = true
	if _, at, why := un.check(); at != size(3) || !strings.Contains(why, "2줄") {
		t.Errorf("나머지 2개: %+v %q", at, why)
	}

	// 미리보기 쪽의 거부
	part := func(m string, n int64) kspart.Part { return kspart.Part{Mount: m, SizeMiB: n} }
	root := kspart.Part{Mount: "/", Rest: true}
	for name, lay := range map[string]kspart.Layout{
		"빈 마운트":  {Parts: []kspart.Part{root, part("", 1000)}},
		"상대 경로":  {Parts: []kspart.Part{root, part("data", 1000)}},
		"끝 /":    {Parts: []kspart.Part{root, part("/data/", 1000)}},
		"중복":     {Parts: []kspart.Part{root, part("/var", 1000), part("/var", 1000)}},
		"/ 없음":   {Parts: []kspart.Part{{Mount: "/var", Rest: true}}},
		"크기 0":   {Parts: []kspart.Part{root, part("/data", 0)}},
		"나머지 0개": {Parts: []kspart.Part{part("/", 1000)}},
		"나머지 2개": {Parts: []kspart.Part{root, {Mount: "/var", Rest: true}}},
		"디스크":    {Parts: []kspart.Part{root}, Disk: "/dev/sda"},
		"스왑":     {Parts: []kspart.Part{root}, Swap: kspart.Swap{Mode: kspart.SwapSet}},
	} {
		if _, err := kspart.RewriteKickstart([]byte(testKS), "/user/a.cfg", lay); err == nil {
			t.Errorf("미리보기가 거부하지 않는다: %s", name)
		}
	}
	if _, err := kspart.RewritePXE([]byte("label a\n  kernel v\n  append ks=nfs:192.0.2.1:/user/a.cfg\n"), "/user/b.cfg", []string{"a b"}); err == nil {
		t.Error("미리보기가 거부하지 않는다: 블랙리스트")
	}
}

func TestSettings(t *testing.T) {
	un := testUnit(t)
	press(un, kTab, "sdb", kEnter, "199", kEnter, "nouveau, ast,", kEnter)
	if want := [optCount]string{"sdb", "200G", "nouveau,ast"}; un.opts != want {
		t.Errorf("%q", un.opts)
	}
	ge := mustPass(t, un)
	if ge.Layout.Disk != "sdb" || ge.Layout.Swap != (kspart.Swap{Mode: kspart.SwapSet, SizeMiB: 200 * 1024}) || !reflect.DeepEqual(ge.Modules, []string{"nouveau", "ast"}) {
		t.Errorf("%+v", ge)
	}
	press(un, kUp, "0", kUp, kDel, kEnd, kDel)
	ge = mustPass(t, un)
	if ge.Layout.Disk != "" || ge.Layout.Swap.Mode != kspart.SwapRemove || ge.Modules != nil {
		t.Errorf("%+v", ge)
	}
	press(un, kUp, kDel)
	if ge = mustPass(t, un); ge.Layout.Swap.Mode != kspart.SwapKeep {
		t.Errorf("%+v", ge)
	}
}

func TestPaste(t *testing.T) {
	for _, bracket := range []bool{true, false} {
		un := testUnit(t)
		free := string(pasted([]byte(testFree)).text)
		for _, c := range []int{0, 1} { // 표
			un.move(cell{row: 1, col: c})
			before := append([]row(nil), un.rows...)
			if msg := un.paste(free, bracket); !strings.Contains(msg, "무시") || !reflect.DeepEqual(un.rows, before) || un.at != (cell{row: 1, col: c}) {
				t.Errorf("표: %q %+v", msg, un.rows)
			}
		}
		for i := 0; i < optCount; i++ {
			at := cell{set: true, row: i}
			un.move(at)
			un.paste(free, bracket)
			if un.at != at {
				t.Errorf("칸이 옮겨졌다: %+v", un.at)
			}
		}
		if want := [optCount]string{"", "200G", ""}; un.opts != want {
			t.Errorf("설정: %q", un.opts)
		}
		// Swap: 줄이 없으면 그대로다
		un.move(cell{set: true, row: optSwap})
		if msg := un.paste("Mem: 1Gi\n12\n", bracket); un.opts[optSwap] != "200G" || !strings.Contains(msg, "그대로") {
			t.Errorf("%q %q", un.opts, msg)
		}
	}
	// 느린 접속에서 밀려 온 타자는 받는다. 끝의 Enter 로 칸을 옮기지 않는다
	un := testUnit(t)
	press(un, kRight)
	un.paste("30\n", false)
	if un.text() != "30" || un.at != (cell{col: 1}) {
		t.Errorf("%q %+v", un.text(), un.at)
	}
}

// burst 는 조각나 오는 글을 끝까지 모으고, 글자가 아닌 키는 돌려준다.
func TestBurst(t *testing.T) {
	in := make(chan []byte, 8)
	u := &ui{in: in, view: func() {}}
	in <- []byte("ab")
	k := u.key()
	time.AfterFunc(burstQuiet/4, func() { in <- []byte("c\rd\r\x1b[B9") })
	text, next := u.burst(k)
	if text != "abc\nd\n" || next == nil || next.kind != kDown {
		t.Fatalf("%q %+v", text, next)
	}
	if text, next = u.burst(u.key()); text != "9" || next != nil {
		t.Fatalf("%q %+v", text, next)
	}
}

// 넓은 창은 나란히, 좁은 창은 설정이 아래로 간다. 어디서든 고른 칸과 해석값이 보이고 폭을 넘지 않는다.
func TestPartScreen(t *testing.T) {
	for _, sz := range [][2]int{{24, 80}, {15, 60}, {15, 79}, {40, 160}, {24, 200}, {10, 40}, {5, 20}} {
		rows, cols := sz[0], sz[1]
		draw := func(un *unit) string {
			var out bytes.Buffer
			u := &ui{out: &out, size: func() (int, int) { return rows, cols }}
			u.draw(un.screen(0, 2, rows, cols-1, ""), &un.top)
			ls := strings.Split(strings.TrimPrefix(out.String(), "\x1b[?25l\x1b[H"), "\r\n")
			if len(ls) != rows {
				t.Errorf("%v: %d줄", sz, len(ls))
			}
			for _, l := range ls {
				if w := width.String(width.StripANSI(l)); w > cols-1 {
					t.Errorf("%v: 폭 %d: %q", sz, w, l)
				}
			}
			return out.String()
		}
		un := testUnit(t)
		for i := 0; i < 12; i++ {
			press(un, 3, "d"+itoa(i), kRight, "10")
		}
		press(un, "30720")
		all := draw(un)
		if !strings.Contains(all, "> ") {
			t.Errorf("%v: 고른 줄이 없다: %q", sz, all)
		}
		if cols >= 60 && (!strings.Contains(all, "/d11") || !strings.Contains(all, "1030720_") || !strings.Contains(all, "= 1030720G")) {
			t.Errorf("%v: 고른 칸이나 해석값이 없다: %q", sz, all)
		}
		press(un, kTab, kEnd, "nouveau")
		if all = draw(un); !strings.Contains(all, "> ") || (cols >= 60 && !strings.Contains(all, "nouveau_")) {
			t.Errorf("%v: 고른 설정이 없다: %q", sz, all)
		}
	}
	// 60x15: 설정은 표의 마지막 줄 아래에 있고, 설정으로 가면 보인다
	low := testUnit(t)
	press(low, kTab)
	at := map[string]int{}
	for i, l := range low.screen(0, 1, 15, 59, "").body {
		for _, w := range []string{"/tmp", "설정", "블랙리스트"} {
			if strings.Contains(l.text, w) {
				at[w] = i
			}
		}
	}
	if !(0 < at["/tmp"] && at["/tmp"] < at["설정"] && at["설정"] < at["블랙리스트"]) {
		t.Errorf("좁은 창의 순서: %v", at)
	}
	un := testUnit(t)
	side := func(w int) bool {
		for _, l := range un.screen(0, 1, 24, w, "").body {
			if strings.Contains(l.text, "파티션") {
				return strings.Contains(l.text, "설정")
			}
		}
		return false
	}
	if !side(79) || side(78) || side(59) {
		t.Error("나란히/아래 배치가 다르다")
	}
}
