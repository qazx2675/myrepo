package main

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeDNS는 이름마다 정해 둔 답을 주는 DNS 서버(UDP)다. 답이 없는 이름은 NXDOMAIN, silent 면 응답하지 않는다.
type fakeDNS struct {
	addr    string
	a, aaaa map[string][]net.IP
	silent  func(name string, qtype uint16) bool
	queries int32
}

func startDNS(t *testing.T, set func(d *fakeDNS)) *fakeDNS {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	d := &fakeDNS{addr: pc.LocalAddr().String(), a: map[string][]net.IP{}, aaaa: map[string][]net.IP{}}
	set(d) // 답은 서버를 돌리기 전에 정한다
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			q := b[12:n]
			i := 0
			var labels []string
			for q[i] != 0 {
				l := int(q[i])
				labels = append(labels, string(q[i+1:i+1+l]))
				i += l + 1
			}
			name, qtype := strings.Join(labels, "."), binary.BigEndian.Uint16(q[i+1:])
			question := append([]byte{}, q[:i+5]...)
			atomic.AddInt32(&d.queries, 1)
			if d.silent != nil && d.silent(name, qtype) {
				continue
			}
			ips := d.a[name]
			if qtype == 28 {
				ips = d.aaaa[name]
			}
			rcode := byte(0)
			if d.a[name] == nil && d.aaaa[name] == nil {
				rcode = 3
			}
			out := []byte{b[0], b[1], 0x85, 0x80 | rcode, 0, 1, 0, byte(len(ips)), 0, 0, 0, 0}
			out = append(out, question...)
			for _, ip := range ips {
				if ip4 := ip.To4(); ip4 != nil {
					ip = ip4
				}
				out = append(out, 0xc0, 12, 0, byte(qtype), 0, 1, 0, 0, 0, 60, 0, byte(len(ip)))
				out = append(out, ip...)
			}
			pc.WriteTo(out, from)
		}
	}()
	return d
}

// testResolver는 servers 순서로 묻는 리졸버다. 시스템 resolv.conf 의 첫 서버를 servers[0] 으로 본다.
func testResolver(t *testing.T, servers ...string) *net.Resolver {
	atomic.StoreInt32(&nsShift, 0)
	t.Cleanup(func() { atomic.StoreInt32(&nsShift, 0) })
	r := newResolver(servers)
	dial := r.Dial
	r.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx, "udp", servers[0]) }
	return r
}

func resolveTest(r *net.Resolver, name string) (string, time.Duration, error) {
	start := time.Now()
	a, err := resolveAddr(context.Background(), r, make(chan struct{}, 1), name)
	return a, time.Since(start), err
}

func TestResolveAddr(t *testing.T) {
	d := startDNS(t, func(d *fakeDNS) {
		d.a["one.test"] = []net.IP{net.IPv4(10, 0, 0, 1)}
		d.a["two.test"] = []net.IP{net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2)}
		d.a["dual.test"] = []net.IP{net.IPv4(10, 0, 0, 1)}
		d.aaaa["dual.test"] = []net.IP{net.ParseIP("fd00::1")}
		d.aaaa["six.test"] = []net.IP{net.ParseIP("fd00::1")}
	})
	r := testResolver(t, d.addr)
	for in, want := range map[string]string{
		"one.test.:22":   "10.0.0.1:22", // 주소가 하나면 그 주소로 바로 연결(두 번째 조회 없음)
		"one.test.:2222": "10.0.0.1:2222",
		"two.test.:22":   "two.test.:22", // 여러 개·IPv6 가 있으면 예전처럼 net.Dialer 가 차례로 시도
		"dual.test.:22":  "dual.test.:22",
		"six.test.:22":   "six.test.:22",
		"10.1.1.1:22":    "10.1.1.1:22",
		"[fd00::2]:22":   "[fd00::2]:22",
	} {
		if got, _, err := resolveTest(r, in); err != nil || got != want {
			t.Errorf("resolveAddr(%q) = %q %v, want %q", in, got, err, want)
		}
	}
	// 없는 이름: 예전과 같은 문구, 재시도 2번
	atomic.StoreInt32(&d.queries, 0)
	_, el, err := resolveTest(r, "none.test.:22")
	var de *dnsLookupErr
	if !errors.As(err, &de) || !strings.HasPrefix(err.Error(), "DNS 조회 실패: lookup none.test.") || !strings.Contains(err.Error(), "no such host") {
		t.Errorf("없는 이름 오류 = %v", err)
	}
	if n := atomic.LoadInt32(&d.queries); n != 6 || el < 2*dnsRetryGap {
		t.Errorf("없는 이름 조회 %d번(%v), 3회x(A,AAAA)=6번이어야 함", n, el)
	}
}

// IPv6(AAAA) 질문에 답하지 않는 DNS 서버여도 IPv4 답을 받으면 바로 접속한다.
func TestResolveAAAASilent(t *testing.T) {
	d := startDNS(t, func(d *fakeDNS) {
		d.a["one.test"] = []net.IP{net.IPv4(10, 0, 0, 1)}
		d.silent = func(_ string, qtype uint16) bool { return qtype == 28 }
	})
	r := testResolver(t, d.addr)
	got, el, err := resolveTest(r, "one.test.:22")
	if err != nil || got != "10.0.0.1:22" || el > 500*time.Millisecond {
		t.Errorf("= %q %v (%v)", got, err, el)
	}
}

// 첫 DNS 서버가 응답하지 않으면 다음 시도부터 두 번째 서버에 묻고, 그 뒤 호스트는 기다리지 않는다.
func TestResolveDeadFirstNameserver(t *testing.T) {
	dead := startDNS(t, func(d *fakeDNS) { d.silent = func(string, uint16) bool { return true } })
	d := startDNS(t, func(d *fakeDNS) { d.a["one.test"] = []net.IP{net.IPv4(10, 0, 0, 1)} })
	r := testResolver(t, dead.addr, d.addr)
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ { // 동시에 시간초과돼도 한 칸만 옮겨야 한다
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, err := resolveAddr(context.Background(), r, make(chan struct{}, 1), "one.test.:22")
			if err != nil || a != "10.0.0.1:22" {
				t.Errorf("= %q %v", a, err)
			}
		}()
	}
	wg.Wait()
	if _, el, err := resolveTest(r, "one.test.:22"); err != nil || el > 500*time.Millisecond {
		t.Errorf("다음 호스트: %v %v", el, err)
	}
}

func TestReadNameservers(t *testing.T) {
	f := filepath.Join(t.TempDir(), "resolv.conf")
	os.WriteFile(f, []byte("# nameserver 9.9.9.9\nsearch a.b\nnameserver 10.0.0.1\nnameserver\tfd00::1\nnameserver 10.0.0.3\nnameserver 10.0.0.4\n"), 0600)
	want := []string{"10.0.0.1:53", "[fd00::1]:53", "10.0.0.3:53"}
	if got := readNameservers(f); !reflect.DeepEqual(got, want) {
		t.Errorf("= %v, want %v", got, want)
	}
	if a := shiftNameserver("10.0.0.3:53", want, 1); a != "10.0.0.1:53" {
		t.Errorf("shift = %s", a)
	}
	if a := shiftNameserver("1.1.1.1:53", want, 1); a != "1.1.1.1:53" {
		t.Errorf("모르는 서버는 그대로: %s", a)
	}
}
