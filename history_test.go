package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// synthHist 는 가짜 과거 업무량 n 줄이다. 같은 seed 면 같은 결과다.
func synthHist(n int, refs []RefRow) []HistRow {
	rnd := rand.New(rand.NewPCG(1, 2))
	things := strings.Fields("서버 스토리지 네트워크 방화벽 계정 디스크 메모리 전원 LDAP DNS NTP 백업 인증서 커널 펌웨어 스위치 콘솔 볼륨 라이선스 모니터링 배치 세션 로그 큐 GPU")
	acts := strings.Fields("점검 교체 증설 변경 생성 삭제 재설치 재기동 이관 회수 적용 확인 복구 설정 등록 해제 갱신 분리 연결 초기화")
	tails := []string{"완료", "진행", "후 정상 확인", "요청 처리", "및 결과 공유", "작업 지원", "조치 완료", "(담당자 확인)"}
	pick := func(l []string) string { return l[rnd.IntN(len(l))] }
	out := make([]HistRow, n)
	for i := range out {
		r := refs[rnd.IntN(len(refs))]
		out[i] = HistRow{Gubun: r.Gubun, Detail: r.Detail, No: fmt.Sprintf("REQ%07d", 1000000+i), Infra: pick([]string{"x86", "Storage", "네트워크"}), Minutes: 10 * (1 + rnd.IntN(12)),
			User: fmt.Sprintf("사용자%c%c", '가'+rnd.IntN(40), '가'+rnd.IntN(40)), Dept: fmt.Sprintf("개발%d팀", rnd.IntN(60)),
			Work: fmt.Sprintf("web%03d 등 %d대 %s %s %s %s 및 %s %s %s", rnd.IntN(900), 1+rnd.IntN(40), r.Detail, pick(things), pick(things), pick(acts), pick(things), pick(acts), pick(tails))}
	}
	return out
}

// nearHist 는 두세 글자만 다른 줄이다. 색인 목록이 가장 길어진다.
func nearHist(n int, refs []RefRow) []HistRow {
	out := make([]HistRow, n)
	for i := range out {
		r := refs[i%len(refs)]
		out[i] = HistRow{Gubun: r.Gubun, Detail: r.Detail, No: fmt.Sprintf("REQ%07d", 1000000+i), Minutes: 30,
			Work: fmt.Sprintf("서버 운영체제 보안 패치 적용 후 재기동 및 서비스 정상 동작 확인 완료 %c%c%c", '가'+i%50, '가'+i/50%50, '가'+i/2500)}
	}
	return out
}

func synthRefs(n int) []RefRow {
	out := make([]RefRow, n)
	acts := strings.Fields("점검 교체 증설 변경 생성 삭제 재설치 재기동 이관 회수")
	things := strings.Fields("서버 스토리지 네트워크 방화벽 계정 디스크 메모리 LDAP DNS 백업 인증서 펌웨어")
	for i := range out {
		d := things[i%len(things)] + " " + acts[i/len(things)%len(acts)]
		out[i] = RefRow{fmt.Sprintf("구분%d", i%5), d, "OO 등 OO대 OO인프라 " + d + " (OO)", ""}
	}
	return out
}

// synthDetails 는 약 runes 글자의 상세 내용 n 개다.
func synthDetails(n, runes int, hist []HistRow) []string {
	out := make([]string, n)
	for i := range out {
		b := strings.Builder{}
		fmt.Fprintf(&b, "안녕하세요. 개발1팀 홍길동입니다.\nREQ%07d 관련 요청입니다.\n", 1112222+i)
		for k := 0; ; k++ {
			fmt.Fprintf(&b, "%s 부탁드립니다. %d번째 항목입니다.\n", hist[(i*977+k*31)%len(hist)].Work, k)
			if len([]rune(b.String())) >= runes {
				break
			}
		}
		b.WriteString("감사합니다.\n홍길동 드림")
		out[i] = b.String()
	}
	return out
}

// ---------- 저장과 이전 ----------

// oldData 는 v0.2.0 이 쓰던 자료 파일이다.
func oldData(t *testing.T, dir string, hist []HistRow, histTime string) string {
	t.Helper()
	p := filepath.Join(dir, "worklog-data.json")
	b, _ := json.Marshal(map[string]any{"refPath": `C:\a\기준.xlsx`, "histPath": `C:\a\과거.xlsx`, "histTime": histTime,
		"refs": testRefs(), "hist": hist, "learned": []Learned{}, "known": []string{"REQ1112222"}})
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func open(t *testing.T, p string) *Store {
	t.Helper()
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func hasHist(t *testing.T, p string) bool {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), `"hist"`)
}

func TestHistoryMigration(t *testing.T) {
	dir := t.TempDir()
	hist := synthHist(500, testRefs())
	p := oldData(t, dir, hist, "2026-12-20 09:00")
	a, b := open(t, p), open(t, p) // 둘째 창은 옛 기록을 메모리에 들고 있다
	if a.Snapshot().histCount() != 500 {
		t.Errorf("옮기기 전 개수 = %d", a.Snapshot().histCount())
	}
	// 옮기기 전에 저장해도 옛 기록은 남는다
	if err := b.Update(func(d *Data) { d.Known = append(d.Known, "REQ1112223") }); err != nil || !hasHist(t, p) {
		t.Fatalf("옮기기 전 저장: %v", err)
	}
	rows, notice := a.LoadHistory()
	if notice != "" || !slices.Equal(rows, hist) || hasHist(t, p) || a.Snapshot().OldHist != nil {
		t.Fatalf("이전 결과 %d줄, %q", len(rows), notice)
	}
	if d := a.Snapshot(); d.HistCount != 500 || d.HistPath != `C:\a\과거.xlsx` || len(d.Known) != 2 || len(d.Refs) != 4 {
		t.Errorf("이전 뒤 = %+v", d.HistCount)
	}
	// 둘째 창이 저장하거나 뒤늦게 옮겨도 옛 기록이 돌아오지 않고, 새 파일도 그대로다
	if err := a.SaveHistory(`C:\a\새파일.xlsx`, "2026-12-21 10:00", hist[:10]); err != nil {
		t.Fatal(err)
	}
	if err := b.Update(func(d *Data) { d.Known = append(d.Known, "REQ1112224") }); err != nil || hasHist(t, p) {
		t.Errorf("둘째 창 저장 뒤 옛 기록이 돌아옴 %v", err)
	}
	if rows, _ := b.LoadHistory(); len(rows) != 10 || hasHist(t, p) {
		t.Errorf("둘째 창 = %d줄", len(rows))
	}
	c := open(t, p)
	if rows, notice := c.LoadHistory(); len(rows) != 10 || notice != "" || c.Snapshot().HistPath != `C:\a\새파일.xlsx` {
		t.Errorf("다시 켬 = %d줄 %q", len(rows), notice)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 2 {
		t.Errorf("파일 = %v", ents)
	}
}

func TestHistoryMigrationCrash(t *testing.T) {
	hist := synthHist(20, testRefs())
	// 새 파일을 쓴 뒤 옛 자료를 지우기 전에 꺼진 경우
	p := oldData(t, t.TempDir(), hist, "2026-12-20 09:00")
	st := open(t, p)
	if err := writeHistFile(st.histPath(), histFile{`C:\a\과거.xlsx`, "2026-12-20 09:00", hist}); err != nil {
		t.Fatal(err)
	}
	if rows, _ := st.LoadHistory(); !slices.Equal(rows, hist) || hasHist(t, p) {
		t.Errorf("%d줄", len(rows))
	}
	// v0.2.0 으로 돌아가 새 과거 파일을 읽은 뒤 다시 올린 경우: 나중에 읽은 것이 이긴다
	os.Remove(p)
	p = oldData(t, filepath.Dir(p), hist[:3], "2026-12-21 09:00")
	if rows, _ := open(t, p).LoadHistory(); len(rows) != 3 || hasHist(t, p) {
		t.Errorf("나중 자료 = %d줄", len(rows))
	}
	// 새 파일을 쓰지 못하면 옛 자료가 그대로 남고, 기록은 쓸 수 있다
	p = oldData(t, t.TempDir(), hist, "2026-12-20 09:00")
	st = open(t, p)
	os.MkdirAll(filepath.Join(st.histPath(), "막음"), 0o700)
	if rows, notice := st.LoadHistory(); len(rows) != 20 || notice == "" || !hasHist(t, p) {
		t.Errorf("쓰기 실패 = %d줄 %q", len(rows), notice)
	}
	// 자료 파일만 옛것인 경우(기록 파일을 쓴 직후 꺼짐)에는 기록 파일의 경로와 시각을 따른다
	p = oldData(t, t.TempDir(), nil, "2026-12-20 09:00")
	st = open(t, p)
	writeHistFile(st.histPath(), histFile{`C:\a\새것.xlsx`, "2026-12-22 09:00", hist})
	st.LoadHistory()
	if d := st.Snapshot(); d.HistPath != `C:\a\새것.xlsx` || d.HistTime != "2026-12-22 09:00" || d.HistCount != 20 {
		t.Errorf("경로 맞춤 = %+v", d)
	}
}

func TestHistoryBroken(t *testing.T) {
	p := oldData(t, t.TempDir(), nil, "2026-12-20 09:00")
	st := open(t, p)
	os.WriteFile(st.histPath(), []byte(`{"rows":[{깨짐`), 0o600)
	rows, notice := st.LoadHistory()
	if len(rows) != 0 || !strings.Contains(notice, "다시 읽") {
		t.Errorf("%d줄 %q", len(rows), notice)
	}
	if m, _ := filepath.Glob(st.histPath() + ".broken-*"); len(m) != 1 {
		t.Errorf("옮긴 파일 = %v", m)
	}
	// 사용자가 기록 파일을 지운 경우
	st.Update(func(d *Data) { d.HistCount = 9 })
	if rows, notice := st.LoadHistory(); len(rows) != 0 || notice == "" || st.Snapshot().HistCount != 0 {
		t.Errorf("지운 뒤 %d줄 %q %d", len(rows), notice, st.Snapshot().HistCount)
	}
	// 처음 쓰는 사람에게는 알림이 없다
	if _, notice := open(t, filepath.Join(t.TempDir(), "worklog-data.json")).LoadHistory(); notice != "" {
		t.Errorf("처음 = %q", notice)
	}
}

// ---------- 색인 ----------

// plainDice 는 색인 없이 두 글을 비교한 유사도다.
func plainDice(a, b map[uint64]bool, w func(uint64) float64) float64 {
	var both, all float64
	for k := range a {
		all += w(k)
		if b[k] {
			both += w(k)
		}
	}
	for k := range b {
		all += w(k)
	}
	if all == 0 {
		return 0
	}
	return 2 * both / all
}

func TestPastSimilarEqualsFullScan(t *testing.T) {
	refs := synthRefs(60)
	hist := append(synthHist(1500, refs), nearHist(500, refs)...)
	past := NewPast(hist)
	set := func(s string) map[uint64]bool {
		m := map[uint64]bool{}
		for _, k := range unitKeys(textItems(s)) {
			m[k] = true
		}
		return m
	}
	// 같은 줄(정규화한 글과 구분·세부내용이 같음)을 하나로 줄인 목록을 따로 만든다
	var rows []map[uint64]bool
	var label []int32
	seen, df := map[string]bool{}, map[uint64]int{}
	for _, h := range hist {
		k := pairKey(h.Gubun, h.Detail) + "\x00" + normalize(h.Work)
		if seen[k] {
			continue
		}
		seen[k] = true
		s := set(h.Work)
		rows, label = append(rows, s), append(label, past.pairs[pairKey(h.Gubun, h.Detail)])
		for u := range s {
			df[u]++
		}
	}
	if len(rows) != len(past.rows.label) || !slices.Equal(label, past.rows.label) {
		t.Fatalf("줄 수 %d, 색인 %d", len(rows), len(past.rows.label))
	}
	w := func(u uint64) float64 { return float64(unitBase(u) * rarity(len(rows), max(df[u], 1))) }

	rnd := rand.New(rand.NewPCG(3, 4))
	acc := make([]float32, len(rows))
	for i := range 500 {
		q := hist[rnd.IntN(len(hist))].Work + " " + hist[rnd.IntN(len(hist))].Work
		rs := []rune(q)
		a := rnd.IntN(len(rs) / 2)
		q = string(rs[a : a+len(rs)/3])
		past.rows.idx.similar(unitsOf(textItems(q), nil), acc)
		qs := set(q)
		for r, s := range rows {
			if full := plainDice(qs, s, w); math.Abs(full-float64(acc[r])) > 1e-4 {
				t.Fatalf("%d번째 %q: %d번째 줄 색인 %.5f, 전체 비교 %.5f", i, q, r, acc[r], full)
			}
		}
	}
}

func TestPastRows(t *testing.T) {
	hist := []HistRow{
		{Gubun: "가", Detail: "나 다", Work: "web01 OS 패치", No: "REQ1112222, REQ1112223", Minutes: 30},
		{Gubun: "가", Detail: "나 다", Work: "web02 os패치", No: "req1112224", Minutes: 60},
		{Gubun: "가", Detail: "나 다", Work: "점검", No: "REQ1112225", Minutes: 60},
		{Gubun: "가", Detail: "나 다", Work: "점검", Minutes: 30},
		{Gubun: "라", Detail: "마", Work: "점검"},
	}
	p := NewPast(hist)
	if len(p.rows.label) != 3 || p.rows.count[0] != 2 || p.total != 5 {
		t.Errorf("같은 줄 줄이기 = %+v", p.rows)
	}
	for _, no := range []string{"REQ1112222", "REQ1112223", "REQ1112224", "REQ1112225"} { // 줄인 줄의 번호도 남는다
		if _, ok := p.nums[no]; !ok {
			t.Errorf("%s 없음: %v", no, p.nums)
		}
	}
	m := newMatcher(nil, p, nil, Settings{})
	if n, ok := m.Minutes("가", "나다"); !ok || n != 30 { // 30분과 60분이 두 번씩. 나중 것이 이긴다
		t.Errorf("시간 = %d %v", n, ok)
	}
	if n, ok := m.Minutes("라", "마"); ok || n != 0 {
		t.Errorf("시간 없음 = %d %v", n, ok)
	}
	if _, ok := m.Minutes("없음", ""); ok {
		t.Error("없는 항목에 시간이 있음")
	}
	learned := []Learned{{Work: "점검", Gubun: "가", Detail: "나 다", Minutes: 60}, {Work: "교체", Gubun: "새", Detail: "것", Minutes: 15}}
	m = newMatcher(nil, p, learned, Settings{})
	if n, _ := m.Minutes("가", "나 다"); n != 60 {
		t.Errorf("학습한 시간 = %d", n)
	}
	if n, ok := m.Minutes("새", "것"); !ok || n != 15 {
		t.Errorf("학습만 있는 항목 = %d %v", n, ok)
	}
}

// ---------- 서버: 준비 상태 ----------

func isReady(t *testing.T, s *Server) (bool, string) {
	t.Helper()
	st := get(t, s, "/api/state")
	return st["ready"].(bool), st["histError"].(string)
}

func TestServerNotReady(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail), 200)
	hold := make(chan struct{})
	s.startPast(func() ([]HistRow, string) { <-hold; return f.hist, "" })

	if ready, _ := isReady(t, s); ready {
		t.Error("준비 전인데 ready")
	}
	// 기다리지 않는 요청
	post(t, s, "/api/draft", map[string]any{"rows": []any{}, "rev": 0}, 200)
	get(t, s, "/api/draft")
	get(t, s, "/api/settings")
	post(t, s, "/api/settings", map[string]any{"target": 450}, 200)
	post(t, s, "/api/slots", map[string]any{"detail": "", "template": "OO"}, 200)
	post(t, s, "/api/heartbeat", nil, 200)
	upload(t, s, "b.csv", csvBody("REQ1112223|홍길동|점검"), 200)
	if s.shouldExit(time.Now().Add(24 * time.Hour)) {
		t.Error("준비하는 동안 종료하려 함")
	}
	// 색인이 필요한 요청은 기다린다
	done := make(chan rowsReply, 1)
	go func() { done <- rowsOf(t, s, "REQ1112222\nREQ-1002") }()
	select {
	case <-done:
		t.Fatal("준비 전에 답함")
	case <-time.After(100 * time.Millisecond):
	}
	close(hold)
	if out := <-done; out.Rows[0].Ref == nil || !out.Rows[1].DupPast {
		t.Errorf("준비 뒤 = %+v", out.Rows)
	}
	if ready, msg := isReady(t, s); !ready || msg != "" {
		t.Errorf("준비 뒤 상태 = %v %q", ready, msg)
	}
	if s.shouldExit(time.Now().Add(time.Minute)) || !s.shouldExit(time.Now().Add(24*time.Hour)) {
		t.Error("준비 뒤 종료 조건이 틀림")
	}
}

func TestServerPastPanic(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail), 200)
	s.startPast(func() ([]HistRow, string) { panic("비밀 내용") })
	if out := rowsOf(t, s, "REQ1112222"); out.Rows[0].Ref == nil {
		t.Errorf("패닉 뒤 행 = %+v", out.Rows[0])
	}
	if ready, msg := isReady(t, s); !ready || msg == "" || strings.Contains(msg, "비밀") {
		t.Errorf("패닉 뒤 상태 = %v %q", ready, msg)
	}
	// 다시 읽으면 낫는다
	post(t, s, "/api/pick", map[string]string{"kind": "hist", "path": `C:\a\b.xlsx`}, 200)
	if out := rowsOf(t, s, "REQ-1002"); !out.Rows[0].DupPast {
		t.Error("다시 읽은 기록을 쓰지 않음")
	}
	if ready, msg := isReady(t, s); !ready || msg != "" {
		t.Errorf("다시 읽은 뒤 = %v %q", ready, msg)
	}
}

// 준비하는 동안 새 파일을 읽으면, 늦게 끝난 옛 준비가 새 기록을 덮지 않는다.
func TestServerPastSuperseded(t *testing.T) {
	s, _, f := newTestServer(t)
	hold := make(chan struct{})
	s.startPast(func() ([]HistRow, string) { <-hold; return []HistRow{{No: "REQ-9009"}}, "옛 알림" })
	old := s.past.done
	s.startPast(func() ([]HistRow, string) { return f.hist, "" })
	if !rowsOf(t, s, "REQ-1002").Rows[0].DupPast {
		t.Error("새 기록을 쓰지 않음")
	}
	close(hold)
	<-old
	if out := rowsOf(t, s, "REQ-1002\nREQ-9009"); !out.Rows[0].DupPast || out.Rows[1].DupPast {
		t.Error("옛 준비가 새 기록을 덮음")
	}
	if ready, msg := isReady(t, s); !ready || msg != "" {
		t.Errorf("상태 = %v %q", ready, msg)
	}
}

// 과거 파일을 바꾸면 새 기록만 쓴다. 기준표를 바꾸거나 학습하면 과거 색인은 그대로다.
func TestServerPastReplace(t *testing.T) {
	s, st, f := newTestServer(t)
	pick := func(kind string) {
		t.Helper()
		post(t, s, "/api/pick", map[string]string{"kind": kind, "path": `C:\a\b.xlsx`}, 200)
	}
	dup := func(no string) bool { return rowsOf(t, s, no).Rows[0].DupPast }
	pick("hist")
	if !dup("REQ-1002") {
		t.Fatal("과거 번호가 아님")
	}
	first, _ := s.index(t.Context())
	pick("ref")
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail), 200)
	if rowsOf(t, s, "REQ1112222").Rows[0].Ref == nil {
		t.Error("새 기준표를 쓰지 않음")
	}
	histInfo, _ := os.Stat(st.histPath())
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ1112222", Detail: osDetail, Ref: &f.refs[2]}}}, 200)
	if !dup("REQ1112222") {
		t.Error("만든 번호가 표시되지 않음")
	}
	ix, _ := s.index(t.Context())
	if ix.past != first.past || len(ix.m.learned.label) != 1 {
		t.Error("학습하면서 과거 색인을 다시 만듦")
	}
	if now, _ := os.Stat(st.histPath()); !now.ModTime().Equal(histInfo.ModTime()) {
		t.Error("학습하면서 과거 기록 파일을 다시 씀")
	}
	f.hist = []HistRow{{Gubun: "인시던트관리", Detail: "장애 점검", Work: "x", No: "REQ-2002"}}
	pick("hist")
	if dup("REQ-1002") || !dup("REQ-2002") {
		t.Error("옛 과거 기록이 남음")
	}
	// 다시 켜도 남아 있다
	s = reopen(t, s, f)
	if !dup("REQ-2002") || get(t, s, "/api/state")["hist"].(map[string]any)["count"] != 1.0 {
		t.Error("다시 켠 뒤 과거 기록이 없음")
	}
}

// 섞인 인시던트에서 2위 행을 고르면 그 행을 받쳐 주는 줄을 학습한다.
func TestLearnChosenRow(t *testing.T) {
	s, st, _ := newTestServer(t)
	refs := mixRefs()
	st.Update(func(d *Data) { d.Refs = refs })
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{
		{No: "REQ1112222", Detail: equalMix, Ref: &refs[rowLDAP]},
		{No: "REQ1112223", Detail: equalMix, Ref: &refs[rowPatch]},
	}}, 200)
	l := st.Snapshot().Learned
	if len(l) != 2 || !strings.Contains(l[0].Work, "ldap") || strings.Contains(l[0].Work, "패치") || !strings.Contains(l[1].Work, "패치") {
		t.Errorf("학습 = %+v", l)
	}
}

// ---------- 속도와 메모리 ----------

const manyRows = 50000

// within 은 계획의 한도(limit)의 세 배 안에 끝나는지 본다.
func within(t *testing.T, name string, limit time.Duration, fn func()) {
	t.Helper()
	start := time.Now()
	fn()
	took := time.Since(start)
	t.Logf("%s: %v (한도 %v)", name, took.Round(10*time.Microsecond), limit)
	if took > 3*limit {
		t.Errorf("%s 이(가) 너무 느림: %v", name, took)
	}
}

func TestSpeedManyRows(t *testing.T) {
	if testing.Short() {
		t.Skip("속도 시험")
	}
	refs := synthRefs(120)
	for _, c := range []struct {
		name string
		hist []HistRow
	}{{"여러 가지", synthHist(manyRows, refs)}, {"거의 같음", nearHist(manyRows, refs)}} {
		t.Run(c.name, func(t *testing.T) {
			s, st, _ := newTestServer(t)
			st.Update(func(d *Data) {
				d.Refs = refs
				for i := range maxLearned {
					d.Learned = append(d.Learned, Learned{Work: normalize(c.hist[i].Work) + fmt.Sprintf("%c%c", '가'+i%50, '가'+i/50), Gubun: refs[0].Gubun, Detail: refs[0].Detail, Template: refs[0].Template})
				}
			})
			if err := st.SaveHistory(`C:\a\과거.xlsx`, "2026-12-20 09:00", c.hist); err != nil {
				t.Fatal(err)
			}
			info, _ := os.Stat(st.histPath())
			t.Logf("기록 파일 %.1fMB", float64(info.Size())/1e6)
			details := synthDetails(50, 300, c.hist)
			long := synthDetails(50, 2000, c.hist)
			c.hist = nil

			var peak runtime.MemStats
			within(t, "시작(창이 열리기 전)", time.Second, func() {
				st = open(t, st.path)
				s = NewServer(st, s.xl, testToken, testHost, s.outDir)
			})
			var ix *index
			within(t, "색인 준비", 3*time.Second, func() { ix, _ = s.index(t.Context()) })
			runtime.ReadMemStats(&peak)
			for _, d := range []struct {
				name string
				text []string
			}{{"인시던트 50건 제안(300자)", details}, {"인시던트 50건 제안(2,000자)", long}} {
				within(t, d.name, time.Second, func() {
					if !eachParallel(len(d.text), func(i int) { s.analyze(ix.m, d.text[i]) }) {
						t.Error("패닉")
					}
				})
			}
			for _, text := range []string{"서", "서버 운", "web01 등 3대 서버", "점", "없는글자", "가나다 재"} {
				within(t, "자동완성 "+text, 5*time.Millisecond, func() {
					post(t, s, "/api/complete", map[string]string{"field": "work", "text": text}, 200)
				})
			}
			within(t, "설정 저장", 100*time.Millisecond, func() { post(t, s, "/api/settings", map[string]any{"target": 450}, 200) })
			within(t, "설정 저장 뒤 첫 요청", 100*time.Millisecond, func() { s.index(t.Context()) })
			within(t, "초안 저장", 100*time.Millisecond, func() {
				post(t, s, "/api/draft", map[string]any{"text": "2026-12-18 REQ1112222", "rows": []any{}, "rev": 0}, 200)
			})
			within(t, "자료 저장", 100*time.Millisecond, func() { st.Update(func(d *Data) { d.Known = append(d.Known, "REQ1112222") }) })
			if now, _ := os.Stat(st.histPath()); !now.ModTime().Equal(info.ModTime()) {
				t.Error("저장하면서 과거 기록 파일을 다시 씀")
			}

			var m runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m)
			t.Logf("메모리: 색인 직후 힙 %dMB, 정리 뒤 힙 %dMB, OS 에서 받은 양 %dMB", peak.HeapAlloc>>20, m.HeapAlloc>>20, m.Sys>>20)
			if m.HeapAlloc > 300<<20 || m.Sys > 900<<20 {
				t.Error("메모리를 너무 많이 씀")
			}
			runtime.KeepAlive(ix)
		})
	}
}
