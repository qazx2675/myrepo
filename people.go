package main

// 요청자 이름을 치면 과거 업무량과 첨부한 목록에 나온 부서를 권한다.

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
)

const maxPeople = 6

type person struct {
	User  string `json:"user"`
	Dept  string `json:"dept"`
	count int
}

// addPerson 은 이름과 부서를 센다. 비었거나 확인 필요인 값은 뺀다.
func addPerson(m map[string]map[string]int, user, dept string) {
	user, dept = strings.TrimSpace(user), strings.TrimSpace(dept)
	if user == "" || dept == "" || user == needCheck || dept == needCheck {
		return
	}
	if m[user] == nil {
		m[user] = map[string]int{}
	}
	m[user][dept]++
}

// findPeople 은 이름이 name 으로 시작하는 사람의 부서를 준다. 이름이 똑같은 것, 많이 나온 것이 앞이다.
func findPeople(name string, sources ...map[string]map[string]int) []person {
	name = strings.TrimSpace(name)
	out := []person{}
	if name == "" {
		return out
	}
	total := map[person]int{}
	for _, src := range sources {
		for user, depts := range src {
			if strings.HasPrefix(user, name) {
				for dept, n := range depts {
					total[person{User: user, Dept: dept}] += n
				}
			}
		}
	}
	for p, n := range total {
		p.count = n
		out = append(out, p)
	}
	exact := func(p person) int {
		if p.User == name {
			return 0
		}
		return 1
	}
	slices.SortFunc(out, func(a, b person) int {
		return cmp.Or(exact(a)-exact(b), b.count-a.count, cmp.Compare(a.User, b.User), cmp.Compare(a.Dept, b.Dept))
	})
	return out[:min(len(out), maxPeople)]
}

// people 은 첨부한 목록의 요청자와 부서다.
func (p *Pool) people() map[string]map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := map[string]map[string]int{}
	for _, it := range p.items {
		addPerson(m, it.User, it.Dept)
	}
	return m
}

func (s *Server) handlePeople(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name string }
	if !readBody(w, r, &req) {
		return
	}
	past, ok := s.waitPast(r.Context())
	if !ok {
		return
	}
	reply(w, http.StatusOK, map[string]any{"people": findPeople(req.Name, past.people, s.pool.people())})
}

// handleInfra 는 과거 업무량에 나온 인프라구분을 많이 쓴 순서로 준다. 인프라 칸의 목록에 쓴다.
func (s *Server) handleInfra(w http.ResponseWriter, r *http.Request) {
	past, ok := s.waitPast(r.Context())
	if !ok {
		return // 기다리는 동안 화면이 요청을 거두었다
	}
	list := showEntries(past.comp.infra, s.st.Snapshot().Cfg().InfraOnpremName)
	slices.SortStableFunc(list, func(a, b entry) int { return int(b.n) - int(a.n) })
	out := []string{}
	for _, e := range list[:min(len(list), maxInfra)] {
		out = append(out, e.text)
	}
	reply(w, http.StatusOK, map[string]any{"infra": out})
}
