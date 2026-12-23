package main

// ★ 대상 이름 해석. ssh 한 대와 비교해 느려지던 부분이라 두 가지를 줄인다.
//   - 예전엔 선행 조회로 이름을 풀고, TCP 연결 때 같은 이름을 한 번 더 조회했다 → 조회한 주소로 바로 연결한다.
//   - IPv4(A) 답이 왔는데도 IPv6(AAAA) 답을 끝까지 기다렸다 → IPv4 가 있으면 잠깐만 더 기다린다.

import (
	"bufio"
	"context"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const (
	dnsTryTimeout = 2 * time.Second        // 조회 한 번의 제한시간
	dnsRetryGap   = 250 * time.Millisecond // 재시도 간격
	dnsAAAAGrace  = 50 * time.Millisecond  // IPv4 답을 받은 뒤 IPv6 답을 더 기다리는 시간(RFC 8305 권장값)
)

// nsShift는 먼저 물어볼 DNS 서버를 몇 칸 미룰지다(응답 없는 DNS 서버를 건너뛸 때 늘림).
var nsShift int32

// useGoResolver는 Go 자체 순수 구현 리졸버를 쓰게 한다. glibc 리졸버는 대량 동시 조회 시 내부 스레드풀
// 제약으로 간헐적 실패/지연이 날 수 있다.
func useGoResolver() {
	net.DefaultResolver = newResolver(readNameservers("/etc/resolv.conf"))
}

// newResolver는 servers(resolv.conf 의 DNS 서버, 적힌 순서) 중 nsShift 칸 뒤의 서버에 먼저 묻는 리졸버다.
func newResolver(servers []string) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, shiftNameserver(address, servers, int(atomic.LoadInt32(&nsShift))))
	}}
}

func readNameservers(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	for sc := bufio.NewScanner(f); sc.Scan() && len(out) < 3; { // 리졸버가 쓰는 것도 앞의 3개까지
		if w := strings.Fields(sc.Text()); len(w) >= 2 && w[0] == "nameserver" {
			out = append(out, net.JoinHostPort(w[1], "53"))
		}
	}
	return out
}

// shiftNameserver는 리졸버가 고른 DNS 서버 주소를 shift 칸 뒤의 서버로 바꾼다.
func shiftNameserver(address string, servers []string, shift int) string {
	for i, s := range servers {
		if s == address {
			return servers[(i+shift)%len(servers)]
		}
	}
	return address
}

// resolveAddr는 target(호스트:포트)의 이름을 먼저 풀어 TCP 연결에 쓸 주소를 돌려준다. IP 로 적은 대상과,
// 주소가 여러 개이거나 IPv6 도 있는 이름은 target 을 그대로 돌려준다(여러 주소를 차례로 시도하는 것은 net.Dialer 가 함).
//
// 대량 동시 실행 시 간헐적으로 DNS 조회가 실패/타임아웃되는 경우가 있어(리졸버 혼잡), 실제 접속 타임아웃(-t, 기본
// 15초)만큼 기다리는 대신 250ms 간격으로 최대 2회만 짧게 재시도한다 — 진짜 접속불가 호스트에는
// 영향이 없고, DNS 혼잡으로 인한 오분류만 줄인다.
func resolveAddr(ctx context.Context, r *net.Resolver, dnsSem chan struct{}, target string) (string, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil || net.ParseIP(host) != nil {
		return target, nil
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case dnsSem <- struct{}{}:
		case <-ctx.Done():
			return "", &dnsLookupErr{ctx.Err()}
		}
		shift := atomic.LoadInt32(&nsShift)
		lctx, cancel := context.WithTimeout(ctx, dnsTryTimeout)
		ip, err := lookupSingleIP(lctx, r, host)
		timedOut := lctx.Err() == context.DeadlineExceeded
		cancel()
		<-dnsSem
		if err == nil {
			if ip == "" {
				return target, nil
			}
			return net.JoinHostPort(ip, port), nil
		}
		lastErr = err
		if timedOut {
			// 응답 없는 DNS 서버면 다음 시도(다른 호스트 포함)부터 다음 서버에 먼저 묻는다.
			// 같은 서버에서 동시에 시간초과된 호스트들이 여러 칸을 건너뛰지 않게 한 번만 옮긴다.
			atomic.CompareAndSwapInt32(&nsShift, shift, shift+1)
		}
		if attempt < 2 {
			select {
			case <-time.After(dnsRetryGap):
			case <-ctx.Done():
				return "", &dnsLookupErr{ctx.Err()}
			}
		}
	}
	return "", &dnsLookupErr{lastErr}
}

// lookupSingleIP는 A 와 AAAA 를 동시에 조회해, IPv4 주소가 딱 하나면 그 주소를 돌려준다.
// 풀리기는 하지만 그 밖의 경우(IPv6 있음, 주소 여러 개)면 "" 를 돌려준다.
func lookupSingleIP(ctx context.Context, r *net.Resolver, host string) (string, error) {
	type result struct {
		ips []net.IP
		err error
	}
	query := func(network string) chan result {
		ch := make(chan result, 1)
		go func() {
			ips, err := r.LookupIP(ctx, network, host)
			ch <- result{ips, err}
		}()
		return ch
	}
	v4, v6 := query("ip4"), query("ip6")
	r4 := <-v4
	if r4.err != nil {
		if r6 := <-v6; r6.err == nil {
			return "", nil
		}
		return "", r4.err
	}
	select {
	case r6 := <-v6:
		if r6.err == nil {
			return "", nil
		}
	case <-time.After(dnsAAAAGrace):
	}
	if len(r4.ips) != 1 {
		return "", nil
	}
	return r4.ips[0].String(), nil
}
