package dnscheck

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ip-change/internal/target"
)

type fakeDNSAnswer struct {
	rcode     int
	ptrs      []string
	cname     string // RFC 2317 CNAME -> PTR 시험용
	compress  bool   // RFC 1035 압축 포인터 시험용
	truncate  bool   // UDP 에서 TC=1 응답 시험용
	delay     time.Duration
	drop      bool // 응답을 보내지 않음 (타임아웃 시험용)
	rawPacket []byte
}

type fakeDNSServer struct {
	addr      string
	udpConn   *net.UDPConn
	tcpLn     net.Listener
	wg        sync.WaitGroup
	queryCnt  int64
	inFlight  int64
	maxFlight int64
}

func startFakeDNS(t *testing.T, withTCP bool, handler func(qname string, overTCP bool) fakeDNSAnswer) *fakeDNSServer {
	t.Helper()
	udpAddr, err := net.ResolveUDPAddr("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udpConn, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeDNSServer{
		addr:    udpConn.LocalAddr().String(),
		udpConn: udpConn,
	}

	if withTCP {
		// 같은 포트로 TCP 도 열어야 TC=1 재시도가 같은 주소로 붙습니다.
		tcpLn, err := net.Listen("tcp4", s.addr)
		if err != nil {
			udpConn.Close()
			t.Fatal(err)
		}
		s.tcpLn = tcpLn
	}

	recordFlight := func() func() {
		cur := atomic.AddInt64(&s.inFlight, 1)
		for {
			prev := atomic.LoadInt64(&s.maxFlight)
			if cur <= prev || atomic.CompareAndSwapInt64(&s.maxFlight, prev, cur) {
				break
			}
		}
		return func() { atomic.AddInt64(&s.inFlight, -1) }
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		buf := make([]byte, 4096)
		for {
			n, raddr, err := udpConn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			pkt := append([]byte(nil), buf[:n]...)
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				done := recordFlight()
				defer done()
				atomic.AddInt64(&s.queryCnt, 1)

				id, qname, qRaw, ok := parseFakeQuestion(pkt)
				if !ok {
					return
				}
				ans := handler(qname, false)
				if ans.delay > 0 {
					time.Sleep(ans.delay)
				}
				if ans.drop {
					return
				}
				var resp []byte
				if len(ans.rawPacket) > 0 {
					resp = ans.rawPacket
				} else {
					resp = buildFakeResponse(id, qname, qRaw, ans)
				}
				_, _ = udpConn.WriteToUDP(resp, raddr)
			}()
		}
	}()

	if s.tcpLn != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			for {
				conn, err := s.tcpLn.Accept()
				if err != nil {
					return
				}
				s.wg.Add(1)
				go func(c net.Conn) {
					defer s.wg.Done()
					defer c.Close()
					var lb [2]byte
					if _, err := io.ReadFull(c, lb[:]); err != nil {
						return
					}
					ql := int(binary.BigEndian.Uint16(lb[:]))
					pkt := make([]byte, ql)
					if _, err := io.ReadFull(c, pkt); err != nil {
						return
					}
					id, qname, qRaw, ok := parseFakeQuestion(pkt)
					if !ok {
						return
					}
					ans := handler(qname, true)
					if ans.delay > 0 {
						time.Sleep(ans.delay)
					}
					if ans.drop {
						return
					}
					resp := buildFakeResponse(id, qname, qRaw, ans)
					frame := make([]byte, 2+len(resp))
					binary.BigEndian.PutUint16(frame[0:2], uint16(len(resp)))
					copy(frame[2:], resp)
					_, _ = c.Write(frame)
				}(conn)
			}
		}()
	}

	t.Cleanup(func() {
		_ = udpConn.Close()
		if s.tcpLn != nil {
			_ = s.tcpLn.Close()
		}
		s.wg.Wait()
	})
	return s
}

func parseFakeQuestion(pkt []byte) (id uint16, qname string, qRaw []byte, ok bool) {
	if len(pkt) < 12 {
		return 0, "", nil, false
	}
	id = binary.BigEndian.Uint16(pkt[0:2])
	name, next, err := decodeName(pkt, 12)
	if err != nil || next+4 > len(pkt) {
		return 0, "", nil, false
	}
	return id, strings.ToLower(name), pkt[12 : next+4], true
}

func buildFakeResponse(id uint16, qname string, qRaw []byte, ans fakeDNSAnswer) []byte {
	flags := uint16(0x8180) | uint16(ans.rcode&0x0F)
	if ans.truncate {
		flags |= 0x0200
	}
	var anCount uint16
	var answers []byte

	if !ans.truncate && ans.rcode == rcodeNoError {
		ptrOwner := qname
		if ans.cname != "" {
			anCount++
			ownerBytes, _ := encodeName(qname)
			cnameBytes, _ := encodeName(ans.cname)
			answers = appendRR(answers, ownerBytes, dnsTypeCNAME, cnameBytes)
			ptrOwner = ans.cname
		}
		for _, ptr := range ans.ptrs {
			anCount++
			var ownerBytes []byte
			if ans.compress && ans.cname == "" {
				// 0xC00C 는 헤더(12바이트) 바로 뒤의 질의 QNAME 을 가리키는 압축 포인터입니다.
				ownerBytes = []byte{0xC0, 0x0C}
			} else {
				ownerBytes, _ = encodeName(ptrOwner)
			}
			ptrBytes, _ := encodeName(ptr)
			answers = appendRR(answers, ownerBytes, dnsTypePTR, ptrBytes)
		}
	}

	out := make([]byte, 12)
	binary.BigEndian.PutUint16(out[0:2], id)
	binary.BigEndian.PutUint16(out[2:4], flags)
	binary.BigEndian.PutUint16(out[4:6], 1)
	binary.BigEndian.PutUint16(out[6:8], anCount)
	out = append(out, qRaw...)
	out = append(out, answers...)
	return out
}

func appendRR(dst, owner []byte, rtype uint16, rdata []byte) []byte {
	dst = append(dst, owner...)
	var meta [10]byte
	binary.BigEndian.PutUint16(meta[0:2], rtype)
	binary.BigEndian.PutUint16(meta[2:4], dnsClassIN)
	binary.BigEndian.PutUint32(meta[4:8], 60)
	binary.BigEndian.PutUint16(meta[8:10], uint16(len(rdata)))
	dst = append(dst, meta[:]...)
	dst = append(dst, rdata...)
	return dst
}

func TestCheckRegisteredNotRegisteredAndCNAME(t *testing.T) {
	srv := startFakeDNS(t, false, func(qname string, _ bool) fakeDNSAnswer {
		switch qname {
		case "11.1.77.10.in-addr.arpa":
			// 대상 호스트 자기 자신의 이름이어도 REGISTERED 로 보고해야 합니다.
			return fakeDNSAnswer{rcode: rcodeNoError, ptrs: []string{"node01.example.test."}, compress: true}
		case "12.1.77.10.in-addr.arpa":
			// 복수 PTR + 중복 + 비정렬 -> 정렬·중복 제거되어 반환
			return fakeDNSAnswer{rcode: rcodeNoError, ptrs: []string{"b.example.test.", "a.example.test.", "A.EXAMPLE.TEST."}}
		case "13.1.77.10.in-addr.arpa":
			return fakeDNSAnswer{rcode: rcodeNXDomain}
		case "14.1.77.10.in-addr.arpa":
			// NOERROR + 0 answers (NODATA) -> 미등록
			return fakeDNSAnswer{rcode: rcodeNoError}
		case "15.1.77.10.in-addr.arpa":
			// RFC 2317 CNAME -> PTR 위임
			return fakeDNSAnswer{
				rcode: rcodeNoError,
				cname: "15.0-25.1.77.10.in-addr.arpa",
				ptrs:  []string{"delegated.example.test"},
			}
		default:
			return fakeDNSAnswer{rcode: rcodeNXDomain}
		}
	})

	entries := []target.Entry{
		{Host: "node01.example.test", NewIP: "10.77.1.11"},
		{Host: "node02", NewIP: "10.77.1.12"},
		{Host: "node03", NewIP: "10.77.1.13"},
		{Host: "node04", NewIP: "10.77.1.14"},
		{Host: "node05", NewIP: "10.77.1.15"},
	}
	res := Check(entries, Options{Servers: []string{srv.addr}, Timeout: time.Second})
	if len(res) != len(entries) {
		t.Fatalf("len(res) = %d, want %d", len(res), len(entries))
	}

	if res[0].State != StateRegistered || !reflect.DeepEqual(res[0].Names, []string{"node01.example.test"}) {
		t.Errorf("node01(자기 이름): got %+v", res[0])
	}
	if res[1].State != StateRegistered || !reflect.DeepEqual(res[1].Names, []string{"a.example.test", "b.example.test"}) {
		t.Errorf("node02(복수 PTR): got %+v", res[1])
	}
	if res[2].State != StateFree || len(res[2].Names) != 0 {
		t.Errorf("node03(NXDOMAIN): got %+v", res[2])
	}
	if res[3].State != StateFree || len(res[3].Names) != 0 {
		t.Errorf("node04(NODATA): got %+v", res[3])
	}
	if res[4].State != StateRegistered || !reflect.DeepEqual(res[4].Names, []string{"delegated.example.test"}) {
		t.Errorf("node05(CNAME->PTR): got %+v", res[4])
	}
}

func TestCheckTimeoutAndServFail(t *testing.T) {
	srv := startFakeDNS(t, false, func(qname string, _ bool) fakeDNSAnswer {
		switch qname {
		case "21.1.77.10.in-addr.arpa":
			return fakeDNSAnswer{drop: true}
		case "22.1.77.10.in-addr.arpa":
			return fakeDNSAnswer{rcode: rcodeServFail}
		case "23.1.77.10.in-addr.arpa":
			return fakeDNSAnswer{rcode: rcodeRefused}
		default:
			return fakeDNSAnswer{rcode: rcodeNXDomain}
		}
	})

	entries := []target.Entry{
		{Host: "to-node", NewIP: "10.77.1.21"},
		{Host: "sf-node", NewIP: "10.77.1.22"},
		{Host: "rf-node", NewIP: "10.77.1.23"},
	}
	res := Check(entries, Options{Servers: []string{srv.addr}, Timeout: 200 * time.Millisecond})
	if res[0].State != StateUnknown || !strings.Contains(res[0].Err, "시간 초과") {
		t.Errorf("timeout: got %+v", res[0])
	}
	if res[1].State != StateUnknown || !strings.Contains(res[1].Err, "SERVFAIL") {
		t.Errorf("SERVFAIL: got %+v", res[1])
	}
	if res[2].State != StateUnknown || !strings.Contains(res[2].Err, "REFUSED") {
		t.Errorf("REFUSED: got %+v", res[2])
	}
}

func TestCheckNoResolverTreatedAsUnknown(t *testing.T) {
	dir := t.TempDir()
	emptyConf := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(emptyConf, []byte("# no nameservers\nsearch example.test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []target.Entry{{Host: "node01", NewIP: "10.77.1.30"}}

	resEmpty := Check(entries, Options{ResolvConf: emptyConf})
	if len(resEmpty) != 1 || resEmpty[0].State != StateUnknown || !strings.Contains(resEmpty[0].Err, "nameserver") {
		t.Fatalf("빈 resolv.conf 결과: %+v", resEmpty)
	}

	resMissing := Check(entries, Options{ResolvConf: filepath.Join(dir, "missing.conf")})
	if len(resMissing) != 1 || resMissing[0].State != StateUnknown {
		t.Fatalf("없는 resolv.conf 결과: %+v", resMissing)
	}
}

// /etc/hosts 에 127.0.0.1 (localhost) 이 등록돼 있더라도 DNS 서버가 NXDOMAIN 을 주면
// 미등록(FREE)으로 판정해야 합니다 (Go 표준 리졸버처럼 /etc/hosts 를 읽지 않음).
func TestCheckHostsFileEntryIgnored(t *testing.T) {
	if raw, err := os.ReadFile("/etc/hosts"); err == nil {
		if !strings.Contains(string(raw), "127.0.0.1") {
			t.Log("참고: /etc/hosts 에 127.0.0.1 항목이 없습니다")
		}
	}

	srv := startFakeDNS(t, false, func(qname string, _ bool) fakeDNSAnswer {
		if qname == "1.0.0.127.in-addr.arpa" {
			return fakeDNSAnswer{rcode: rcodeNXDomain}
		}
		return fakeDNSAnswer{rcode: rcodeServFail}
	})

	res := Check([]target.Entry{{Host: "loop-target", NewIP: "127.0.0.1"}}, Options{
		Servers: []string{srv.addr},
		Timeout: time.Second,
	})
	if len(res) != 1 || res[0].State != StateFree {
		t.Fatalf("/etc/hosts 의 127.0.0.1 항목을 무시해야 합니다: got %+v", res)
	}
	if atomic.LoadInt64(&srv.queryCnt) != 1 {
		t.Errorf("가짜 DNS 서버로 질의가 가지 않았습니다: queryCnt=%d", srv.queryCnt)
	}
}

func TestCheckFailoverToSecondServer(t *testing.T) {
	bad := startFakeDNS(t, false, func(string, bool) fakeDNSAnswer {
		return fakeDNSAnswer{rcode: rcodeServFail}
	})
	good := startFakeDNS(t, false, func(qname string, _ bool) fakeDNSAnswer {
		if qname == "41.1.77.10.in-addr.arpa" {
			return fakeDNSAnswer{rcode: rcodeNoError, ptrs: []string{"srv2.example.test"}}
		}
		return fakeDNSAnswer{rcode: rcodeNXDomain}
	})

	entries := []target.Entry{
		{Host: "h1", NewIP: "10.77.1.41"},
		{Host: "h2", NewIP: "10.77.1.42"},
	}
	res := Check(entries, Options{Servers: []string{bad.addr, good.addr}, Timeout: time.Second})
	if res[0].State != StateRegistered || !reflect.DeepEqual(res[0].Names, []string{"srv2.example.test"}) {
		t.Errorf("h1 failover: %+v", res[0])
	}
	if res[1].State != StateFree {
		t.Errorf("h2 failover: %+v", res[1])
	}
}

func TestCheckBoundedParallelWorkers(t *testing.T) {
	srv := startFakeDNS(t, false, func(qname string, _ bool) fakeDNSAnswer {
		return fakeDNSAnswer{rcode: rcodeNXDomain, delay: 60 * time.Millisecond}
	})

	var entries []target.Entry
	for i := 1; i <= 9; i++ {
		entries = append(entries, target.Entry{
			Host:  "node-" + string(rune('a'+i-1)),
			NewIP: net.IPv4(10, 77, 2, byte(i)).String(),
		})
	}
	const limit = 3
	start := time.Now()
	res := Check(entries, Options{
		Servers:     []string{srv.addr},
		Concurrency: limit,
		Timeout:     2 * time.Second,
	})
	elapsed := time.Since(start)

	if len(res) != len(entries) {
		t.Fatalf("len(res) = %d, want %d", len(res), len(entries))
	}
	for i, r := range res {
		if r.Host != entries[i].Host || r.State != StateFree {
			t.Errorf("res[%d] = %+v, want host=%s FREE", i, r, entries[i].Host)
		}
	}
	if got := atomic.LoadInt64(&srv.maxFlight); got > limit {
		t.Errorf("동시 질의 수 %d 가 상한 %d 를 넘었습니다", got, limit)
	}
	if got := atomic.LoadInt64(&srv.maxFlight); got < 2 {
		t.Errorf("병렬로 실행되지 않았습니다: maxFlight=%d", got)
	}
	// 9개 * 60ms = 540ms 순차 대비 동시 3개면 대략 ~180ms (여유 있게 480ms 미만 확인)
	if elapsed >= 500*time.Millisecond {
		t.Errorf("병렬 실행 시간이 예상보다 깁니다: %v", elapsed)
	}
}

func TestCheckTruncatedUDPFallsBackToTCP(t *testing.T) {
	srv := startFakeDNS(t, true, func(qname string, overTCP bool) fakeDNSAnswer {
		if !overTCP {
			return fakeDNSAnswer{rcode: rcodeNoError, truncate: true}
		}
		return fakeDNSAnswer{rcode: rcodeNoError, ptrs: []string{"big1.example.test", "big2.example.test"}}
	})

	res := Check([]target.Entry{{Host: "big", NewIP: "10.77.1.50"}}, Options{
		Servers: []string{srv.addr},
		Timeout: time.Second,
	})
	if len(res) != 1 || res[0].State != StateRegistered || !reflect.DeepEqual(res[0].Names, []string{"big1.example.test", "big2.example.test"}) {
		t.Fatalf("TCP 폴백 실패: %+v", res)
	}
}

func TestCheckDuplicateIPQueriesOnce(t *testing.T) {
	srv := startFakeDNS(t, false, func(string, bool) fakeDNSAnswer {
		return fakeDNSAnswer{rcode: rcodeNoError, ptrs: []string{"shared.example.test"}}
	})
	entries := []target.Entry{
		{Host: "h1", NewIP: "10.77.1.60"},
		{Host: "h2", NewIP: "10.77.1.60"},
	}
	res := Check(entries, Options{Servers: []string{srv.addr}, Timeout: time.Second})
	if atomic.LoadInt64(&srv.queryCnt) != 1 {
		t.Errorf("같은 IP 를 %d 번 질의했습니다 (기대 1)", srv.queryCnt)
	}
	if len(res) != 2 || res[0].Host != "h1" || res[1].Host != "h2" {
		t.Fatalf("unexpected res: %+v", res)
	}
}

func TestParseResolvConf(t *testing.T) {
	sample := `
# comment
; semicolon comment
search corp.example.test
options ndots:2 timeout:2
nameserver 10.0.0.2   # primary
nameserver 10.0.0.3 ; secondary
nameserver 10.0.0.2
nameserver not-an-ip
nameserver ::1
`
	got, err := ParseResolvConf(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.2:53", "10.0.0.3:53", "[::1]:53"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseResolvConf = %v, want %v", got, want)
	}
}
