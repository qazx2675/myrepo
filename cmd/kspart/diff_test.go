package main

import (
	"math/rand"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gosh/internal/kspart"
)

const (
	delMark = "      지움  "
	addMark = "      넣음  "
)

// 어떤 입력이 와도 모든 줄이 정확히 한 번 묶음에 들어가고 화면에 나온다.
func TestGroupDiffKeepsEveryLine(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 20000; n++ {
		d := make([]kspart.DiffLine, r.Intn(12))
		for i := range d {
			// Text 는 일부러 겹치게 하고(빈 줄 포함), 번호는 순서를 지키지 않는다
			d[i] = kspart.DiffLine{Op: "-+"[r.Intn(2)], No: r.Intn(8), Text: []string{"", "a", "b"}[r.Intn(3)]}
		}
		i := 0
		var want, got []string
		for _, h := range groupDiff(d) {
			// 묶음은 입력의 이어지는 조각(지움 다음 넣음)이므로 차례로 대 본다
			for k, part := range [][]kspart.DiffLine{h.del, h.add} {
				for _, l := range part {
					if i >= len(d) || l != d[i] || l.Op != "-+"[k] {
						t.Fatalf("%v: %d번째 줄이 빠졌거나 겹쳤다: %v", d, i, l)
					}
					i++
				}
			}
			for _, l := range h.del {
				want = append(want, delMark+l.Text)
			}
			for _, l := range h.add {
				want = append(want, addMark+l.Text)
			}
		}
		if i != len(d) {
			t.Fatalf("%v: %d줄만 묶었다", d, i)
		}
		for _, l := range diffLines(d, "원본", "새") {
			if strings.HasPrefix(l.text, delMark) || strings.HasPrefix(l.text, addMark) {
				got = append(got, l.text)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%v:\n%q\nwant %q", d, got, want)
		}
	}
}

var headRe = regexp.MustCompile(`^  \[(추가|삭제|바뀜)\] (?:원본 )?(\d+)(?:~(\d+))?번 줄(?: → 새 (\d+)(?:~(\d+))?번 줄)?(?:에 새로 넣음|을 지움)?$`)

// applyScreen 은 화면에 나온 글(머리말 번호와 지움·넣음 줄)만 보고 before 를 고쳐 본다.
func applyScreen(t *testing.T, before []string, screen []line) []string {
	t.Helper()
	var out []string
	done := 0 // before 에서 처리한 줄 수
	for i := 0; i < len(screen); {
		m := headRe.FindStringSubmatch(screen[i].text)
		if m == nil {
			t.Fatalf("머리말이 아니다: %q", screen[i].text)
		}
		var del, add []string
		for i++; i < len(screen) && strings.HasPrefix(screen[i].text, "      "); i++ {
			if s := screen[i].text; strings.HasPrefix(s, delMark) {
				del = append(del, strings.TrimPrefix(s, delMark))
			} else {
				add = append(add, strings.TrimPrefix(s, addMark))
			}
		}
		from, _ := strconv.Atoi(m[2])
		to := from
		if m[3] != "" {
			to, _ = strconv.Atoi(m[3])
		}
		newFrom, newTo := from, to // "3번 줄" 처럼 하나만 적으면 옛 번호와 새 번호가 같다
		if m[4] != "" {
			newFrom, _ = strconv.Atoi(m[4])
			newTo = newFrom
			if m[5] != "" {
				newTo, _ = strconv.Atoi(m[5])
			}
		}
		// 이 묶음 앞의 안 바뀐 줄 수
		var same int
		if m[1] == "추가" {
			same = newFrom - 1 - len(out)
		} else {
			same = from - 1 - done
		}
		if same < 0 || done+same+len(del) > len(before) {
			t.Fatalf("번호가 파일을 벗어난다: %q", m[0])
		}
		out = append(out, before[done:done+same]...)
		done += same
		if len(del) > 0 {
			if to-from+1 != len(del) || !reflect.DeepEqual(before[done:done+len(del)], del) {
				t.Fatalf("%q: 지움 %q, 실제 %q", m[0], del, before[done:done+len(del)])
			}
			done += len(del)
		}
		if len(add) > 0 {
			if m[1] != "추가" && newFrom != len(out)+1 {
				t.Fatalf("%q: 새 번호 %d, 실제 %d", m[0], newFrom, len(out)+1)
			}
			if m[1] == "추가" {
				newTo = to
			}
			if newTo-newFrom+1 != len(add) {
				t.Fatalf("%q: 넣은 줄 %d개", m[0], len(add))
			}
			out = append(out, add...)
		}
	}
	return append(out, before[done:]...)
}

// 임의의 두 파일에서, 화면의 글만 따라 옛 파일을 고치면 새 파일이 된다(빠지거나 잘못 짝지은 줄이 없다).
func TestDiffScreenRebuildsFile(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	file := func() []string {
		s := make([]string, r.Intn(15))
		for i := range s {
			s[i] = []string{"", "a", "b", "c", "d"}[r.Intn(5)]
		}
		return s
	}
	join := func(s []string) []byte {
		var b strings.Builder
		for _, l := range s {
			b.WriteString(l + "\n")
		}
		return []byte(b.String())
	}
	for n := 0; n < 20000; n++ {
		a, b := file(), file()
		d := kspart.DiffLines(join(a), join(b))
		if len(d) == 0 {
			continue
		}
		if got := applyScreen(t, a, diffLines(d, "원본", "새")); string(join(got)) != string(join(b)) {
			t.Fatalf("before %q after %q: 화면대로 고치면 %q", a, b, got)
		}
	}
}

func TestDiffSentences(t *testing.T) {
	for _, c := range []struct{ before, after, want string }{
		{"a\nb\n", "h\na\nb\n", "  [추가] 1번 줄에 새로 넣음|      넣음  h"},
		{"a\nb\nc\n", "a\nx\nc\n", "  [바뀜] 2번 줄|      지움  b|      넣음  x"},
		// 앞에서 한 줄 늘어 번호가 밀린 바뀜
		{"a\nb\nc\n", "h\na\nx\ny\nc\n", "  [추가] 1번 줄에 새로 넣음|      넣음  h|  [바뀜] 원본 2번 줄 → 새 3~4번 줄|      지움  b|      넣음  x|      넣음  y"},
		// 목록에서는 이웃하지만 떨어진 자리: 바뀜으로 묶지 않는다
		{"a\nb\nc\n", "a\nc\nx\n", "  [삭제] 원본 2번 줄을 지움|      지움  b|  [추가] 3번 줄에 새로 넣음|      넣음  x"},
		{"a\n\nc\n", "a\nc\n", "  [삭제] 원본 2번 줄을 지움|      지움  "},
		{"a\n", "a\n", "    (바뀌는 줄 없음)"},
	} {
		var got []string
		for _, l := range diffLines(kspart.DiffLines([]byte(c.before), []byte(c.after)), "원본", "새") {
			got = append(got, l.text)
		}
		if s := strings.Join(got, "|"); s != c.want {
			t.Errorf("%q → %q:\n%q\nwant %q", c.before, c.after, s, c.want)
		}
	}
}
