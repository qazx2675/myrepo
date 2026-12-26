package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// templates/confirm.txt, templates/ask.txt 가 있으면 그 내용을 쓴다. {count} {today} {list} 를 바꿔 넣는다.
const (
	confirmTemplate = "아래서버 {count}대는 현재 접속가능한 것으로 확인됩니다. 해당장비들 서비스 가능여부 확인부탁드립니다.\n\n{list}"
	askTemplate     = "안녕하세요. CF 담당자 님\n해당장비들 서비스일자에 hw 장애로인해 이관되지못한 장비들로 서비스 가동요청드립니다.\n서비스투입일 : {today}\nhostname|job종류|사업부\n{list}"
)

func (e *Engine) render(name, def string, list []string) (string, error) {
	t := def
	b, err := os.ReadFile(filepath.Join(e.Cfg.Dir, "templates", name))
	switch {
	case err == nil:
		t = strings.TrimRight(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"), "\n")
	case !errors.Is(err, os.ErrNotExist):
		return "", err
	}
	return strings.NewReplacer("{count}", fmt.Sprint(len(list)), "{today}", e.today(), "{list}", strings.Join(list, "\n")).Replace(t), nil
}

var ErrNoReady = errors.New("확인 필요 서버가 없습니다")

// ConfirmRequest 는 '확인 요청 문구'(c 키)다. 점검 중이면 *BusyError.
func (e *Engine) ConfirmRequest() (string, error) {
	l, err := e.LockCheck()
	if err != nil {
		return "", err
	}
	defer l.Release()
	var list []string
	for _, h := range e.read().Hosts {
		if h.Status == Ready {
			list = append(list, fmt.Sprintf("- %s / %s %s, %s (%s, HT %s) / 서비스일자 %s / 접속 확인 %s", h.Host, h.Vendor, h.Model, h.BU, h.Job, h.HT, h.Date, h.SeenAt))
		}
	}
	if len(list) == 0 {
		return "", ErrNoReady
	}
	return e.render("confirm.txt", confirmTemplate, list)
}

// EDM 은 EDM 문서 끝의 3개 셀이다: 서비스 투입 여부, 인시던트명, 이관 일자.
func EDM(h Host) []string {
	if h.IDate != "" && h.Inc == "" {
		return []string{"Y", NeedRecord, NeedRecord}
	}
	return []string{"Y", h.Inc, h.IDate}
}

func ExcelText(list []Host) string {
	var out []string
	for _, h := range list {
		out = append(out, strings.Join(EDM(h), "\t"))
	}
	return strings.Join(out, "\n")
}

// ExcelChoice 는 e 키의 선택지다. one 은 선택 서버(완료일 때), today 는 오늘 기록.
// 둘 다 있고 서로 다르면 화면에서 물어본다.
func (s *Snapshot) ExcelChoice(selected string) (one *Host, today []Host) {
	if h, ok := s.Host(selected); ok && h.IsDone() {
		one = &h
	}
	return one, s.filter(func(h Host) bool { return h.IDate == s.Today })
}

// Summary 는 메신저에 붙일 현황 글이다(s 키). 서버 이름은 넣지 않는다.
func (s *Snapshot) Summary(now time.Time) string {
	out := []string{
		"서버 이관 현황 (" + now.In(kst).Format("2006-01-02 15:04") + ")",
		fmt.Sprintf("전체 %d대 · HW장애 %d대 · 서비스 전 %d대", len(s.Hosts), s.Faults(), s.Count(Plan)+s.Count(PlanOK)),
		"",
		"[상태별]",
	}
	for _, st := range Statuses {
		out = append(out, fmt.Sprintf("%s %d대", st.Full(), s.Count(st)))
	}
	out = append(out, fmt.Sprintf("HT 불일치 %d대", s.HTMismatch()), "", "[서비스 일자별 완료/전체]")
	for _, d := range s.DateStats() {
		tail := "완료"
		switch d.Rank {
		case 0:
			tail = fmt.Sprintf("장애 %d", d.Fault)
		case 1:
			tail = fmt.Sprintf("예정 %d", d.Total-d.Done)
		}
		out = append(out, fmt.Sprintf("%s %s %d/%d %s", d.Date, DPlus(s.Today, d.Date), d.Done, d.Total, tail))
	}
	last := "점검 기록 없음"
	if l := s.LastCheck; l != nil {
		last = fmt.Sprintf("마지막 점검 %s (접속 %d/%d)", l.At, l.OK, l.Target)
	}
	return strings.Join(append(out, "", last), "\n")
}

// SaveOut 은 복사용 글을 out/ 에 저장하고 경로를 돌려준다. kind 예: confirm, ask, excel.
func (e *Engine) SaveOut(kind, text string) (string, error) {
	dir := filepath.Join(e.Cfg.Dir, "out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := e.now().In(kst).Format("20060102-150405") + "-" + kind
	for i := 1; ; i++ {
		name := base + ".txt"
		if i > 1 {
			name = fmt.Sprintf("%s-%d.txt", base, i)
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(text + "\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return f.Name(), err
	}
}
