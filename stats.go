package main

import (
	"io"
	"os"
	"strings"
	"time"
)

// statsTailMax is how much of the end of the stats file is read.
const statsTailMax = 4 << 20

// Stats is the count of moves per dir.conf key, read from the shared stats file.
type Stats struct {
	Count map[string]int
}

// Ranked is one entry of Top: an index into Conf.Items and its count.
type Ranked struct{ Idx, Count int }

// LoadStats reads the stats file (the last 4 MiB at most). An empty path or a file
// that cannot be read gives an empty Stats.
func LoadStats(path string) *Stats {
	s := &Stats{Count: map[string]int{}}
	if path == "" {
		return s
	}
	f, err := os.Open(path)
	if err != nil {
		return s
	}
	defer f.Close()
	truncated := false
	if st, err := f.Stat(); err == nil && st.Size() > statsTailMax {
		if _, err := f.Seek(-statsTailMax, io.SeekEnd); err != nil {
			return s
		}
		truncated = true
	}
	data, err := io.ReadAll(io.LimitReader(f, statsTailMax+(1<<20)))
	if err != nil && len(data) == 0 {
		return s
	}
	text := string(data)
	if truncated { // the first line is probably cut in the middle
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		} else {
			text = ""
		}
	}
	for _, line := range strings.Split(text, "\n") {
		i := strings.IndexByte(line, '\t')
		if i < 0 || i+1 >= len(line) {
			continue
		}
		s.Count[line[i+1:]]++
	}
	return s
}

// RecordMove appends one line "<time>\t<key>\n" to the stats file. It never creates
// the file and ignores every error: a move must work without the file.
func RecordMove(path, key string) {
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return
	}
	key = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(key)
	_, _ = f.WriteString(time.Now().Format("2006-01-02T15:04") + "\t" + key + "\n") // one write call
	_ = f.Close()
}

// Top ranks the path items of c by move count: count descending, ties in list order,
// zero counts dropped, at most n. total is the sum over all path items of c.
func (s *Stats) Top(c *Conf, n int) (top []Ranked, total int) {
	if s == nil || s.Count == nil || c == nil {
		return nil, 0
	}
	var all []Ranked
	for i, it := range c.Items {
		if !it.IsPath {
			continue
		}
		if n := s.Count[it.Key]; n > 0 {
			total += n
			all = append(all, Ranked{Idx: i, Count: n})
		}
	}
	// stable insertion sort by count descending keeps the list order of ties
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].Count > all[j-1].Count; j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	if len(all) > n {
		all = all[:n]
	}
	return all, total
}
