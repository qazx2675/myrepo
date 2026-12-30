// newhost_lookup.go - 신규 설치 양식: hostname 만 붙여넣은 줄을 채운다.
// ① `ipinfo -mac -w <목록>` 으로 DNS IP 와 DHCP 등록 MAC 을 조사하고
// ② DHCP 에 등록되지 않은 서버는 gossh 로 접속해 그 IP 를 쓰는 NIC 의 MAC 을 조사한다 (읽기 전용).
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// 조사 결과 종류
const (
	nhFromDHCP = iota + 1 // DHCP 에 등록되어 있음
	nhFromNIC             // DHCP 에 없어 서버의 NIC 에서 MAC 을 가져옴
	nhFailed              // IP 또는 MAC 을 알 수 없음
)

// nhFound: hostname 한 대의 조사 결과
type nhFound struct {
	Host, IP, MAC string
	Kind          int
	Unreg         bool   // DHCP 에 등록되어 있지 않음
	NIC           string // Kind=nhFromNIC: "eth0" 또는 "bond0 → ens1f0"
	Note          string // 실패 사유·참고
}

// newhostLookup: 조사 함수 (테스트에서 가짜 결과로 바꾼다)
var newhostLookup = lookupNewhosts

// ipinfoBin: ipinfo 위치 (PATH → auto_setup 과 같은 디렉터리 → /usr/local/bin)
func ipinfoBin() (string, error) {
	if p, err := exec.LookPath("ipinfo"); err == nil {
		return p, nil
	}
	var cand []string
	if exe, err := os.Executable(); err == nil {
		cand = append(cand, filepath.Join(filepath.Dir(exe), "ipinfo"))
	}
	cand = append(cand, "/usr/local/bin/ipinfo")
	for _, p := range cand {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0111 != 0 {
			return p, nil
		}
	}
	return "", errors.New("ipinfo 를 찾을 수 없습니다 (PATH 또는 auto_setup 과 같은 디렉터리에 두세요)")
}

// parseIPInfo: `ipinfo -mac` 출력 (`host ip mac` · `host ip [NO_DHCP]` · `host ip [NO_DHCP_FILE]` · `host - [DNS_FAIL]`)
func parseIPInfo(out string, hosts []string) []nhFound {
	lines := map[string][]string{}
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(stripANSI(l)); len(f) >= 3 {
			lines[strings.ToLower(f[0])] = f
		}
	}
	res := make([]nhFound, len(hosts))
	for i, h := range hosts {
		r := nhFound{Host: h, Kind: nhFailed}
		f := lines[strings.ToLower(h)]
		switch {
		case f == nil:
			r.Note = "ipinfo 결과에 없음"
		case net.ParseIP(f[1]) == nil || net.ParseIP(f[1]).To4() == nil:
			r.Note = "DNS 조회 실패"
		default:
			r.IP = f[1]
			switch mac, _, ok := nhNormMAC(f[2]); {
			case ok:
				r.MAC, r.Kind = mac, nhFromDHCP
			case f[2] == "[NO_DHCP]":
				r.Unreg = true
			case f[2] == "[NO_DHCP_FILE]":
				r.Unreg, r.Note = true, "DHCP 대역 파일 없음"
			default:
				r.Note = "ipinfo 결과를 해석할 수 없음: " + cleanText(f[2])
			}
		}
		res[i] = r
	}
	return res
}

// nhNICScript: ips 중 하나를 가진 인터페이스의 MAC 을 `==NIC <ip> <iface> <물리 NIC> <mac>` 으로 출력한다.
// bond 는 현재 active slave(없으면 첫 slave)의 고유(Permanent) MAC 을 쓴다.
func nhNICScript(ips []string) string {
	return "export PATH=$PATH:/sbin:/usr/sbin\nWANT=' " + strings.Join(ips, " ") + ` '
ip -o -4 addr show 2>/dev/null | awk '{split($4,a,"/"); print $2, a[1]}' | while read -r i a; do
  case "$WANT" in *" $a "*) ;; *) continue ;; esac
  i=${i%%@*}
  p=$i
  if [ ! -e /proc/net/bonding/$p ]; then q=${p%%.*}; [ -e /proc/net/bonding/$q ] && p=$q; fi
  if [ -d /sys/class/net/$p/bridge ]; then
    for b in /sys/class/net/$p/brif/*; do
      n=${b##*/}
      if [ -e /proc/net/bonding/$n ] || [ -e /sys/class/net/$n/device ]; then p=$n; break; fi
    done
  fi
  if [ -r /proc/net/bonding/$p ]; then
    s=$(awk -F': ' '/^Currently Active Slave/{print $2}' /proc/net/bonding/$p)
    case "$s" in ""|None) s=$(awk -F': ' '/^Slave Interface/{print $2; exit}' /proc/net/bonding/$p) ;; esac
    m=$(awk -F': ' -v s="$s" '/^Slave Interface/{f=($2==s)} f && /^Permanent HW addr/{print $2; exit}' /proc/net/bonding/$p)
    p=$s
  else
    m=$(cat /sys/class/net/$p/address 2>/dev/null)
  fi
  echo "==NIC $a $i ${p:--} ${m:--}"
  break
done
echo "==DONE"
`
}

// applyNIC: gossh 응답으로 DHCP 미등록 서버의 MAC 을 채운다
func applyNIC(r *nhFound, lines []string, why string) {
	done := false
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) == 1 && f[0] == "==DONE" {
			done = true
		}
		if len(f) != 5 || f[0] != "==NIC" || f[1] != r.IP {
			continue
		}
		mac, _, ok := nhNormMAC(f[4])
		if !ok || mac == "00:00:00:00:00:00" {
			r.Note = fmt.Sprintf("NIC %s 의 MAC 을 읽지 못함", f[2])
			return
		}
		r.MAC, r.Kind, r.NIC = mac, nhFromNIC, f[2]
		if f[3] != f[2] {
			r.NIC = f[2] + " → " + f[3]
		}
		return
	}
	switch {
	case done:
		r.Note = "서버에 " + r.IP + " 를 쓰는 NIC 이 없음"
	case why != "":
		r.Note = cleanText(why)
	default:
		r.Note = "서버 응답 없음"
	}
}

// lookupNewhosts: ipinfo 조사 → DHCP 미등록 서버만 NIC 조사 (gossh 직접, 응답 없으면 os6_mgmt 경유)
func lookupNewhosts(hosts []string) ([]nhFound, error) {
	bin, err := ipinfoBin()
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp("", "as_ipinfo_")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(hostList(hosts))
	f.Close()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-mac", "-w", f.Name())
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.Output() // 하나라도 실패하면 종료 코드 1 — 출력은 그대로 쓴다
	if ctx.Err() != nil {
		return nil, errors.New("ipinfo 시간 초과")
	}
	var xe *exec.ExitError
	if err != nil && !(errors.As(err, &xe) && xe.ExitCode() == 1) {
		return nil, fmt.Errorf("ipinfo 실행 실패: %v", err)
	}
	res := parseIPInfo(string(out), hosts)

	routes := []string{"local"}
	if os6_mgmt != "" && os6_gossh != "" {
		routes = append(routes, "os6")
	}
	for _, route := range routes {
		var names, ips []string
		for _, r := range res {
			if r.Unreg && r.MAC == "" {
				names, ips = append(names, r.Host), append(ips, r.IP)
			}
		}
		if len(names) == 0 {
			break
		}
		lines, why, gerr := gosshBatchWhy(route, names, buildRemoteCmd(nhNICScript(ips)), 60*time.Second)
		for i := range res {
			r := &res[i]
			if !r.Unreg || r.MAC != "" {
				continue
			}
			w := why[r.Host]
			if w == "" && gerr != nil {
				w = gerr.Error()
			}
			applyNIC(r, lines[r.Host], w)
		}
	}
	return res, nil
}
