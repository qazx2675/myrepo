// Package dnscheck 는 IP 변경 전에 새 IP 의 DNS 역방향 조회(PTR)를 수행합니다.
//
// Go 표준 net.Resolver 는 /etc/hosts 를 함께 읽으므로 쓰지 않습니다.
// /etc/resolv.conf 의 nameserver 목록에 직접 RFC 1035 DNS PTR 질의(UDP,
// 응답이 잘리면 TCP 재시도)를 보내 DNS 등록 여부만 확인합니다.
// 외부 의존성 없이 표준 라이브러리만 사용하며 ping 은 수행하지 않습니다.
package dnscheck

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"ip-change/internal/target"
)

// State 는 새 IP 한 개의 DNS PTR 조회 결과 상태입니다.
type State string

const (
	StateFree       State = "FREE"       // DNS 미등록 (정상)
	StateRegistered State = "REGISTERED" // DNS PTR 등록됨 (호스트 이름 존재)
	StateUnknown    State = "UNKNOWN"    // 조회 실패 (시간 초과, SERVFAIL, 리졸버 없음 등)
)

const (
	DefaultResolvConf  = "/etc/resolv.conf"
	DefaultConcurrency = 16
	DefaultTimeout     = 3 * time.Second

	dnsTypeCNAME = 5
	dnsTypePTR   = 12
	dnsClassIN   = 1

	rcodeNoError  = 0
	rcodeFormErr  = 1
	rcodeServFail = 2
	rcodeNXDomain = 3
	rcodeNotImp   = 4
	rcodeRefused  = 5
)

// Result 는 대상 항목 한 개의 DNS PTR 사전 조회 결과입니다.
type Result struct {
	Host  string   // 목록 파일의 hostname
	IP    string   // 조회한 새 IP
	State State    // FREE / REGISTERED / UNKNOWN
	Names []string // REGISTERED 일 때 PTR 호스트 이름 목록 (끝 점 제거, 정렬·중복 제거)
	Err   string   // UNKNOWN 일 때 실패 사유
}

// Options 는 DNS 조회 설정입니다.
type Options struct {
	ResolvConf  string        // 비어 있으면 DefaultResolvConf ("/etc/resolv.conf")
	Servers     []string      // 직접 지정할 DNS 서버("host:port" 또는 IP). 비어 있으면 ResolvConf 에서 읽음
	Concurrency int           // 최대 동시 조회 워커 수 (<=0 이면 DefaultConcurrency)
	Timeout     time.Duration // IP 한 개당 조회 제한시간 (<=0 이면 DefaultTimeout)
}

// Check 는 대상 목록의 모든 새 IP 에 대해 DNS PTR 조회를 병렬로 수행합니다.
// 결과는 entries 와 같은 순서로 반환됩니다.
func Check(entries []target.Entry, opts Options) []Result {
	if len(entries) == 0 {
		return nil
	}

	servers, srvErr := resolveServers(opts)
	if srvErr != nil {
		out := make([]Result, len(entries))
		for i, e := range entries {
			out[i] = Result{
				Host:  e.Host,
				IP:    e.NewIP,
				State: StateUnknown,
				Err:   srvErr.Error(),
			}
		}
		return out
	}

	// 같은 새 IP 가 목록에 여러 번 있더라도 DNS 질의는 IP 당 한 번만 보냅니다.
	type ipOutcome struct {
		state State
		names []string
		err   string
	}
	uniqueIPs := make([]string, 0, len(entries))
	ipIndex := make(map[string]int, len(entries))
	for _, e := range entries {
		if _, ok := ipIndex[e.NewIP]; !ok {
			ipIndex[e.NewIP] = len(uniqueIPs)
			uniqueIPs = append(uniqueIPs, e.NewIP)
		}
	}

	outcomes := make([]ipOutcome, len(uniqueIPs))
	workers := opts.Concurrency
	if workers <= 0 {
		workers = DefaultConcurrency
	}
	if workers > len(uniqueIPs) {
		workers = len(uniqueIPs)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	jobs := make(chan int, len(uniqueIPs))
	for i := range uniqueIPs {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				st, names, reason := lookupIP(servers, uniqueIPs[idx], timeout)
				outcomes[idx] = ipOutcome{state: st, names: names, err: reason}
			}
		}()
	}
	wg.Wait()

	out := make([]Result, len(entries))
	for i, e := range entries {
		o := outcomes[ipIndex[e.NewIP]]
		var namesCopy []string
		if len(o.names) > 0 {
			namesCopy = append([]string(nil), o.names...)
		}
		out[i] = Result{
			Host:  e.Host,
			IP:    e.NewIP,
			State: o.state,
			Names: namesCopy,
			Err:   o.err,
		}
	}
	return out
}

// Problems 는 REGISTERED 또는 UNKNOWN 인 결과만 순서대로 돌려줍니다.
func Problems(results []Result) []Result {
	var out []Result
	for _, r := range results {
		if r.State == StateRegistered || r.State == StateUnknown {
			out = append(out, r)
		}
	}
	return out
}

// HasProblems 는 등록되었거나 확인 불가인 항목이 하나라도 있는지 알려줍니다.
func HasProblems(results []Result) bool {
	for _, r := range results {
		if r.State == StateRegistered || r.State == StateUnknown {
			return true
		}
	}
	return false
}

func resolveServers(opts Options) ([]string, error) {
	if len(opts.Servers) > 0 {
		out := make([]string, 0, len(opts.Servers))
		seen := make(map[string]bool, len(opts.Servers))
		for _, s := range opts.Servers {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			addr := s
			if _, _, err := net.SplitHostPort(s); err != nil {
				addr = net.JoinHostPort(s, "53")
			}
			if !seen[addr] {
				seen[addr] = true
				out = append(out, addr)
			}
		}
		if len(out) == 0 {
			return nil, errors.New("사용할 DNS 서버가 없습니다")
		}
		return out, nil
	}
	path := opts.ResolvConf
	if path == "" {
		path = DefaultResolvConf
	}
	return LoadServers(path)
}

// LoadServers 는 resolv.conf 파일에서 nameserver 목록을 읽습니다.
func LoadServers(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s 를 읽을 수 없습니다: %v", path, err)
	}
	defer f.Close()

	servers, err := ParseResolvConf(f)
	if err != nil {
		return nil, fmt.Errorf("%s 읽기 실패: %v", path, err)
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("%s 에 nameserver 가 없습니다", path)
	}
	return servers, nil
}

// ParseResolvConf 는 resolv.conf 내용에서 유효한 nameserver 주소를 "ip:53" 목록으로 뽑습니다.
func ParseResolvConf(r io.Reader) ([]string, error) {
	sc := bufio.NewScanner(r)
	seen := map[string]bool{}
	var out []string
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		rawAddr := fields[1]
		ipPart, _, _ := strings.Cut(rawAddr, "%")
		if net.ParseIP(ipPart) == nil {
			continue
		}
		addr := net.JoinHostPort(rawAddr, "53")
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ReverseIPv4Name 은 IPv4 주소를 in-addr.arpa 역방향 도메인 이름으로 바꿉니다.
func ReverseIPv4Name(ip string) (string, error) {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return "", fmt.Errorf("유효한 IPv4 가 아닙니다: %q", ip)
	}
	ip4 := parsed.To4()
	if ip4 == nil {
		return "", fmt.Errorf("유효한 IPv4 가 아닙니다: %q", ip)
	}
	return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa", ip4[3], ip4[2], ip4[1], ip4[0]), nil
}

func lookupIP(servers []string, ip string, timeout time.Duration) (State, []string, string) {
	qname, err := ReverseIPv4Name(ip)
	if err != nil {
		return StateUnknown, nil, err.Error()
	}

	overallDeadline := time.Now().Add(timeout)
	var lastErr error
	for i, srv := range servers {
		rem := time.Until(overallDeadline)
		if rem <= 0 {
			if lastErr == nil {
				lastErr = context.DeadlineExceeded
			}
			break
		}
		// 여러 nameserver 가 있을 때 첫 서버가 응답하지 않아도 남은 서버를 시도할 수 있도록
		// 남은 제한시간을 남은 서버 수로 나눕니다 (앞 서버가 즉시 실패하면 뒤 서버가 남은 시간을 다 씁니다).
		left := len(servers) - i
		tryTimeout := rem / time.Duration(left)
		if tryTimeout <= 0 {
			tryTimeout = rem
		}
		ctx, cancel := context.WithTimeout(context.Background(), tryTimeout)
		names, qErr := queryServerPTR(ctx, srv, qname)
		cancel()
		if qErr == nil {
			if len(names) > 0 {
				return StateRegistered, names, ""
			}
			return StateFree, nil, ""
		}
		lastErr = qErr
	}
	return StateUnknown, nil, describeError(lastErr)
}

func describeError(err error) string {
	if err == nil {
		return "조회 실패"
	}
	if isTimeoutErr(err) {
		return "조회 시간 초과"
	}
	return err.Error()
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func randomTxID() uint16 {
	var b [2]byte
	if _, err := rand.Read(b[:]); err == nil {
		return binary.BigEndian.Uint16(b[:])
	}
	return uint16(time.Now().UnixNano())
}

func queryServerPTR(ctx context.Context, server, qname string) ([]string, error) {
	id := randomTxID()
	req, err := buildPTRQuery(qname, id)
	if err != nil {
		return nil, err
	}

	names, truncated, err := exchangeUDP(ctx, server, req, id, qname)
	if err != nil {
		return nil, err
	}
	if truncated {
		return exchangeTCP(ctx, server, req, id, qname)
	}
	return names, nil
}

func exchangeUDP(ctx context.Context, server string, req []byte, id uint16, qname string) ([]string, bool, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", server)
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write(req); err != nil {
		return nil, false, err
	}

	buf := make([]byte, 4096)
	for attempts := 0; attempts < 8; attempts++ {
		n, err := conn.Read(buf)
		if err != nil {
			return nil, false, err
		}
		if n < 12 {
			continue
		}
		if binary.BigEndian.Uint16(buf[0:2]) != id {
			continue
		}
		names, truncated, _, err := parsePTRResponse(buf[:n], id, qname)
		return names, truncated, err
	}
	return nil, false, errors.New("일치하는 DNS 응답을 받지 못했습니다")
}

func exchangeTCP(ctx context.Context, server string, req []byte, id uint16, qname string) ([]string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	frame := make([]byte, 2+len(req))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(req)))
	copy(frame[2:], req)
	if _, err := conn.Write(frame); err != nil {
		return nil, err
	}

	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return nil, err
	}
	respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	if respLen < 12 {
		return nil, errors.New("TCP DNS 응답이 너무 짧습니다")
	}
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return nil, err
	}
	names, truncated, _, err := parsePTRResponse(resp, id, qname)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errors.New("TCP DNS 응답이 잘렸습니다")
	}
	return names, nil
}

func buildPTRQuery(qname string, id uint16) ([]byte, error) {
	nameBytes, err := encodeName(qname)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 12+len(nameBytes)+4)
	binary.BigEndian.PutUint16(buf[0:2], id)
	binary.BigEndian.PutUint16(buf[2:4], 0x0100) // RD=1, 표준 질의
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT=1
	copy(buf[12:], nameBytes)
	off := 12 + len(nameBytes)
	binary.BigEndian.PutUint16(buf[off:off+2], dnsTypePTR)
	binary.BigEndian.PutUint16(buf[off+2:off+4], dnsClassIN)
	return buf, nil
}

func encodeName(name string) ([]byte, error) {
	trimmed := strings.TrimSuffix(strings.TrimSpace(name), ".")
	if trimmed == "" {
		return []byte{0}, nil
	}
	labels := strings.Split(trimmed, ".")
	var out []byte
	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > 63 {
			return nil, fmt.Errorf("잘못된 DNS 라벨: %q", lbl)
		}
		out = append(out, byte(len(lbl)))
		out = append(out, lbl...)
	}
	out = append(out, 0)
	return out, nil
}

func decodeName(msg []byte, offset int) (string, int, error) {
	const maxJumps = 128
	var labels []string
	jumped := false
	endOffset := offset
	jumps := 0

	for {
		if offset < 0 || offset >= len(msg) {
			return "", 0, errors.New("DNS 응답이 잘렸습니다")
		}
		l := msg[offset]
		if l == 0 {
			if !jumped {
				endOffset = offset + 1
			}
			break
		}
		if l&0xC0 == 0xC0 {
			if offset+1 >= len(msg) {
				return "", 0, errors.New("DNS 압축 포인터가 잘렸습니다")
			}
			ptr := int(l&0x3F)<<8 | int(msg[offset+1])
			if ptr >= len(msg) {
				return "", 0, errors.New("DNS 압축 포인터가 범위를 벗어났습니다")
			}
			if !jumped {
				endOffset = offset + 2
				jumped = true
			}
			jumps++
			if jumps > maxJumps {
				return "", 0, errors.New("DNS 압축 포인터가 순환합니다")
			}
			offset = ptr
			continue
		}
		if l&0xC0 != 0 {
			return "", 0, errors.New("지원하지 않는 DNS 라벨 형식입니다")
		}
		length := int(l)
		if offset+1+length > len(msg) {
			return "", 0, errors.New("DNS 라벨이 응답 끝을 넘습니다")
		}
		labels = append(labels, string(msg[offset+1:offset+1+length]))
		offset += 1 + length
		if !jumped {
			endOffset = offset
		}
	}
	return strings.Join(labels, "."), endOffset, nil
}

func parsePTRResponse(msg []byte, expectedID uint16, qname string) (names []string, truncated bool, rcode int, err error) {
	if len(msg) < 12 {
		return nil, false, 0, errors.New("DNS 응답이 너무 짧습니다")
	}
	if binary.BigEndian.Uint16(msg[0:2]) != expectedID {
		return nil, false, 0, errors.New("DNS 응답 ID 가 일치하지 않습니다")
	}
	flags := binary.BigEndian.Uint16(msg[2:4])
	if flags&0x8000 == 0 {
		return nil, false, 0, errors.New("DNS 응답 플래그(QR)가 아닙니다")
	}
	truncated = flags&0x0200 != 0
	rcode = int(flags & 0x000F)
	if truncated {
		return nil, true, rcode, nil
	}
	if rcode == rcodeNXDomain {
		return nil, false, rcode, nil
	}
	if rcode != rcodeNoError {
		return nil, false, rcode, fmt.Errorf("DNS 오류 (%s)", rcodeName(rcode))
	}

	qdcount := int(binary.BigEndian.Uint16(msg[4:6]))
	ancount := int(binary.BigEndian.Uint16(msg[6:8]))

	off := 12
	for i := 0; i < qdcount; i++ {
		_, next, err := decodeName(msg, off)
		if err != nil {
			return nil, false, rcode, err
		}
		if next+4 > len(msg) {
			return nil, false, rcode, errors.New("DNS 질의 섹션이 잘렸습니다")
		}
		off = next + 4
	}

	type rr struct {
		owner  string
		rtype  uint16
		target string
	}
	var cnames []rr
	var ptrs []rr

	for i := 0; i < ancount; i++ {
		owner, next, err := decodeName(msg, off)
		if err != nil {
			return nil, false, rcode, err
		}
		if next+10 > len(msg) {
			return nil, false, rcode, errors.New("DNS 응답 레코드 헤더가 잘렸습니다")
		}
		rtype := binary.BigEndian.Uint16(msg[next : next+2])
		rclass := binary.BigEndian.Uint16(msg[next+2 : next+4])
		rdlen := int(binary.BigEndian.Uint16(msg[next+8 : next+10]))
		rdataStart := next + 10
		if rdataStart+rdlen > len(msg) {
			return nil, false, rcode, errors.New("DNS 응답 데이터가 잘렸습니다")
		}
		if rclass == dnsClassIN && (rtype == dnsTypePTR || rtype == dnsTypeCNAME) {
			targetName, rdataEnd, err := decodeName(msg, rdataStart)
			if err != nil {
				return nil, false, rcode, err
			}
			if rdataEnd > rdataStart+rdlen {
				return nil, false, rcode, errors.New("DNS 응답 이름이 레코드 길이를 넘습니다")
			}
			rec := rr{
				owner:  canonDomain(owner),
				rtype:  rtype,
				target: strings.TrimSuffix(targetName, "."),
			}
			if rtype == dnsTypeCNAME {
				cnames = append(cnames, rec)
			} else {
				ptrs = append(ptrs, rec)
			}
		}
		off = rdataStart + rdlen
	}

	// RFC 2317 클래스리스 역방향 위임(CNAME -> PTR)을 포함해 질의 대상과 연결된 PTR 을 모읍니다.
	wanted := map[string]bool{canonDomain(qname): true}
	for progress := true; progress; {
		progress = false
		for _, c := range cnames {
			t := canonDomain(c.target)
			if wanted[c.owner] && t != "" && !wanted[t] {
				wanted[t] = true
				progress = true
			}
		}
	}

	seen := map[string]bool{}
	for _, p := range ptrs {
		if !wanted[p.owner] || p.target == "" {
			continue
		}
		key := strings.ToLower(p.target)
		if !seen[key] {
			seen[key] = true
			names = append(names, p.target)
		}
	}
	sort.Strings(names)
	return names, false, rcode, nil
}

func canonDomain(s string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
}

func rcodeName(rcode int) string {
	switch rcode {
	case rcodeNoError:
		return "NOERROR"
	case rcodeFormErr:
		return "FORMERR"
	case rcodeServFail:
		return "SERVFAIL"
	case rcodeNXDomain:
		return "NXDOMAIN"
	case rcodeNotImp:
		return "NOTIMP"
	case rcodeRefused:
		return "REFUSED"
	default:
		return fmt.Sprintf("RCODE=%d", rcode)
	}
}
