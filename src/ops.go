package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var errNoLock = errors.New("수정 잠금이 없습니다")

// inList 는 지금 목록에 있는 서버의 저장 값을 돌려준다.
func inList(st *State, host string) (*Record, bool) {
	for _, r := range st.Rows {
		if r.Host == host {
			rec := st.Hosts[host]
			return rec, rec != nil
		}
	}
	return nil, false
}

// SetMemo 는 LockHosts(host) 를 가진 상태에서 부른다.
func (e *Engine) SetMemo(l *HostLocks, host, memo string) error {
	if !l.Has(host) {
		return errNoLock
	}
	return e.apply(func(st *State) error {
		rec, ok := inList(st, host)
		if !ok {
			return fmt.Errorf("목록에 없는 hostname 입니다: %s", host)
		}
		rec.Memo = strings.TrimSpace(memo)
		e.act(st, host, "메모 저장")
		return nil
	})
}

// ConfirmEngineer 는 '확인 필요' 서버를 '인시던트 대기' 로 바꾼다. LockHosts(host) 가 필요하다.
func (e *Engine) ConfirmEngineer(l *HostLocks, host string) error {
	if !l.Has(host) {
		return errNoLock
	}
	return e.apply(func(st *State) error {
		rec, ok := inList(st, host)
		if !ok {
			return fmt.Errorf("목록에 없는 hostname 입니다: %s", host)
		}
		if statusOf(rec.Info, rec.HostData, e.today()) != Ready {
			return fmt.Errorf("%s: 확인 필요 상태가 아닙니다", host)
		}
		rec.Confirmed = true
		e.act(st, host, "엔지니어 확인")
		return nil
	})
}

// Entry 는 'hostname 인시던트명' 한 줄이다.
type Entry struct {
	Line      int
	Host, Inc string
}

var entryRe = regexp.MustCompile(`^(\S+)(?:\s+(.*))?$`)

// ParseRecord 는 이관 기록 입력(여러 줄)을 읽는다.
func ParseRecord(text string) []Entry {
	var out []Entry
	for i, line := range strings.Split(text, "\n") {
		m := entryRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || strings.HasPrefix(m[1], "#") {
			continue
		}
		out = append(out, Entry{i + 1, m[1], strings.TrimSpace(strings.ReplaceAll(m[2], "\t", " "))})
	}
	return out
}

// RecordResult 는 기록 결과다. Saved 는 HT 조사와 가동 요청 코멘트의 대상이다.
type RecordResult struct {
	Lines []RecordLine
	Saved []string
}

type RecordLine struct {
	Host, Text string
	Saved      bool
}

// Text 는 화면에 보일 줄이다. 저장한 서버에는 지금의 HT 조사 결과를 붙인다.
func (r RecordResult) Text(s *Snapshot) []string {
	var out []string
	for _, l := range r.Lines {
		t := l.Text
		if h, ok := s.Host(l.Host); ok && l.Saved {
			t += " · HT " + h.HTText()
		}
		out = append(out, t)
	}
	return out
}

// Record 는 이관 완료(또는 취소)를 오늘 날짜로 기록한다. 대상 서버를 모두 잠그고 한 번에 저장한다.
// 하나라도 다른 사용자가 수정 중이면 아무것도 바꾸지 않고 *BusyError.
// held 는 입력 중 이미 잡은 잠금이다 (nil 가능). held 는 풀지 않는다.
// HT 조사는 따로 LockCheck + RunHT 를 부른다.
func (e *Engine) Record(held *HostLocks, entries []Entry) (RecordResult, error) {
	var res RecordResult
	s := e.read()
	var need []string
	for _, en := range entries {
		if _, ok := s.Host(en.Host); ok && !held.Has(en.Host) {
			need = append(need, en.Host)
		}
	}
	l, err := e.LockHosts(need...)
	if err != nil {
		return res, err
	}
	defer l.Release()

	err = e.apply(func(st *State) error {
		res = RecordResult{}
		for _, en := range entries {
			line := func(saved bool, format string, a ...any) {
				res.Lines = append(res.Lines, RecordLine{en.Host, fmt.Sprintf(format, a...), saved})
			}
			rec, ok := inList(st, en.Host)
			switch {
			case !ok || !(held.Has(en.Host) || l.Has(en.Host)):
				line(false, "%d번째 줄: 목록에 없는 hostname 입니다: %s", en.Line, en.Host)
			case en.Inc == "취소" && rec.IDate == "" && statusOf(rec.Info, rec.HostData, e.today()) == Incident:
				rec.Confirmed = false
				e.act(st, en.Host, "확인 완료 취소")
				line(false, "%s: 확인 완료를 취소했습니다 (확인 필요)", en.Host)
			case en.Inc == "취소" && rec.IDate == "":
				line(false, "%s: 취소할 이관 기록이 없습니다", en.Host)
			case en.Inc == "취소":
				rec.Inc, rec.IDate, rec.HTReal = "", "", ""
				e.act(st, en.Host, "이관 기록 취소")
				line(false, "%s: 이관 기록을 취소했습니다", en.Host)
			case rec.Inc != "" && en.Inc == "":
				line(false, "%s: 이미 인시던트명이 있어 바꾸지 않았습니다 (%s)", en.Host, rec.Inc)
			default:
				rec.Inc, rec.IDate = en.Inc, e.today()
				name, what := en.Inc, "완료"
				if name == "" {
					name, what = NeedRecord, "완료(기록필요)"
				}
				e.act(st, en.Host, "이관 기록: "+name)
				res.Saved = append(res.Saved, en.Host)
				line(true, "%s: %s", en.Host, what)
			}
		}
		return nil
	})
	if err != nil {
		return RecordResult{}, err
	}
	return res, nil
}
