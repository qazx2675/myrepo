package main

// -spec : 서버 사양 조사. 항목 목록(A~)을 보여주고 고른 항목만 모든 서버에서 읽어
// "호스트|항목1|항목2..." 표(화면 + <호스트파일>_spec.txt)로 낸다. "-spec AC" 처럼 바로 지정할 수도 있다.
// 항목마다 읽기 전용 셸 조각 하나이며, 실행·동시 접속·Ctrl+C·-J 는 -sv 의 실행기를 그대로 쓴다.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	sufSpecTxt   = "_spec.txt"
	specLastFile = ".gossh_spec_last" // 지난 선택(홈 디렉터리)
)

type specItem struct {
	name   string // 표 머리줄
	desc   string // 고르기 화면 설명
	script string // 원격 bash 조각(출력 한 줄)
}

// specHead 는 모든 조각 앞에 붙는다. PATH 는 뒤에 덧붙이기만 한다.
const specHead = `export LC_ALL=C PATH="$PATH:/usr/sbin:/sbin"
TO=""; command -v timeout >/dev/null 2>&1 && TO="timeout 60"
`

var specItems = []specItem{
	{"OS", "OS 버전", `if [ -r /etc/redhat-release ]; then cat /etc/redhat-release
else sed -n 's/^PRETTY_NAME=//p' /etc/os-release | tr -d '"'; fi`},

	{"커널", "커널 버전", `uname -r`},

	{"모델/BIOS", "서버 모델, BIOS 버전", `d=/sys/class/dmi/id
v=$(cat $d/sys_vendor 2>/dev/null); p=$(cat $d/product_name 2>/dev/null); b=$(cat $d/bios_version 2>/dev/null)
echo "${v:-?} ${p:-?}, BIOS ${b:-?}"`},

	{"CPU", "CPU 모델, 소켓 x 코어, 스레드 수", `lscpu | awk -F: '{gsub(/^[ \t]+|[ \t]+$/,"",$2)}
$1=="Model name"{m=$2} $1=="Socket(s)"{s=$2} $1=="Core(s) per socket"{c=$2} $1=="CPU(s)"{t=$2}
END{gsub(/[ \t]+/," ",m); printf "%s, %sx%sC, %sT\n", m, s, c, t}'`},

	{"HT", "하이퍼스레드 켜짐/꺼짐", `lscpu | awk -F: '$1=="Thread(s) per core"{n=$2+0} END{if(n>1) print "on"; else if(n==1) print "off"; else print "확인불가"}'`},

	{"NUMA", "NUMA 노드 수와 노드별 CPU", `lscpu | awk -F: '{gsub(/[ \t]/,"",$2)}
$1=="NUMA node(s)"{n=$2} $1 ~ /^NUMA node[0-9]+ CPU\(s\)$/{split($1,a," "); l=l (l?" ":"") a[2] "=" $2}
END{printf "%s개 (%s)\n", n, l}'`},

	{"메모리용량", "메인보드에 인식된 메모리(DIMM 합계·슬롯), OS 에서 보이는 용량", `os=$(awk '/^MemTotal:/{printf "%.0fGB", $2/1048576}' /proc/meminfo)
if out=$(dmidecode -t 17 2>/dev/null) && [ -n "$out" ]; then
  printf '%s\n' "$out" | awk -v os="$os" '
  /^Memory Device$/{slot++}
  /^[ \t]+Size:/ && $2 ~ /^[0-9]+$/ {g=$2; if($3=="MB") g=$2/1024; else if($3=="TB") g=$2*1024; tot+=g; n++; k=g "GB"; if(!(k in c)) o[++u]=k; c[k]++}
  END{ if(!n){print "확인불가, OS " os; exit}
       for(i=1;i<=u;i++) l=l (l?" ":"") o[i] "x" c[o[i]]
       printf "%gGB (%s, 슬롯 %d/%d), OS %s\n", tot, l, n, slot, os}'
else echo "DIMM 확인불가(root·dmidecode 필요), OS $os"; fi`},

	{"메모리속도", "장착된 메모리의 속도(DIMM 정격, 실제 동작)", `if out=$(dmidecode -t 17 2>/dev/null) && [ -n "$out" ]; then
  printf '%s\n' "$out" | awk '
  function add(){ if(inst){ r=rated?rated:"?"; if(!(r in rc)) ro[++ru]=r; rc[r]++; q=conf?conf:"?"; if(!(q in qc)) qo[++qu]=q; qc[q]++ } inst=0; rated=""; conf="" }
  /^Memory Device$/{add()}
  /^[ \t]+Size:/ && $2 ~ /^[0-9]+$/ {inst=1}
  /^[ \t]+Speed:/ && $2 ~ /^[0-9]+$/ {rated=$2 " " $3}
  /^[ \t]+Configured (Memory|Clock) Speed:/ && $4 ~ /^[0-9]+$/ {conf=$4 " " $5}
  END{add(); if(!ru){print "확인불가"; exit}
      for(i=1;i<=ru;i++) a=a (a?", ":"") ro[i] " x" rc[ro[i]]
      for(i=1;i<=qu;i++) b=b (b?", ":"") qo[i] " x" qc[qo[i]]
      printf "정격 %s / 동작 %s\n", a, b}'
else echo "확인불가(root·dmidecode 필요)"; fi`},

	{"디스크", "디스크 용량·종류(SSD/HDD/NVMe)", `lsblk -dn -b -o NAME,SIZE,TYPE,ROTA 2>/dev/null | awk '$3=="disk" && $2>=1000000000{
 g=$2/1000000000; s=(g>=1000)?sprintf("%.1fTB",g/1000):sprintf("%.0fGB",g)
 k=s " " ($1 ~ /^nvme/ ? "NVMe" : ($4==1?"HDD":"SSD")); if(!(k in c)) o[++u]=k; c[k]++}
END{if(!u){print "없음"; exit} for(i=1;i<=u;i++) l=l (l?", ":"") o[i] " x" c[o[i]]; print l}'`},

	{"NIC", "물리 NIC 이름·MAC·속도·상태", `l=""
for d in /sys/class/net/*; do
  [ -e "$d/device" ] || continue
  [ "$(cat $d/type 2>/dev/null)" = 1 ] || continue
  st=$(cat $d/operstate 2>/dev/null); sp=$(cat $d/speed 2>/dev/null)
  if [ "$st" = up ] && [ "${sp:-0}" -gt 0 ] 2>/dev/null; then sp=" $((sp/1000))G"; [ "$sp" = " 0G" ] && sp=" $(cat $d/speed)M"; else sp=""; fi
  l="$l${l:+, }${d##*/} $(cat $d/address) ${st}${sp}"
done
echo "${l:-없음}"`},

	{"GPU", "NVIDIA GPU 모델·장착 수", `if ! command -v lspci >/dev/null 2>&1; then echo "lspci 없음"; else
pci=$(lspci -nn -d 10de: 2>/dev/null | grep -E 'VGA compatible controller|3D controller')
if [ -z "$pci" ]; then echo "없음"; else
  n=$(printf '%s\n' "$pci" | wc -l); n=$((n))
  if names=$($TO nvidia-smi --query-gpu=name --format=csv,noheader 2>/dev/null) && [ -n "$names" ]; then
    d=$(printf '%s\n' "$names" | awk '{if(!($0 in c)) o[++u]=$0; c[$0]++} END{for(i=1;i<=u;i++) l=l (l?", ":"") o[i] " x" c[o[i]]; print l}')
    m=$(printf '%s\n' "$names" | wc -l); m=$((m))
    [ "$m" != "$n" ] && d="$d (PCI ${n}개 중 드라이버 인식 ${m}개)"
  else
    d=$(printf '%s\n' "$pci" | sed -e 's/^.*controller \[[0-9a-f]*\]: //' -e 's/ \[10de:[0-9a-f]*\].*$//' | awk '{if(!($0 in c)) o[++u]=$0; c[$0]++} END{for(i=1;i<=u;i++) l=l (l?", ":"") o[i] " x" c[o[i]]; print l}')
    d="$d (드라이버 응답 없음)"
  fi
  echo "$d"
fi; fi`},

	{"GPU드라이버", "GPU 드라이버·VBIOS·Fabric Manager 버전", `if q=$($TO nvidia-smi --query-gpu=driver_version,vbios_version --format=csv,noheader 2>/dev/null) && [ -n "$q" ]; then
  d=$(printf '%s\n' "$q" | awk -F', *' '{print $1; exit}')
  v=$(printf '%s\n' "$q" | awk -F', *' '{if(!($2 in c)) o[++u]=$2; c[$2]++} END{for(i=1;i<=u;i++) l=l (l?" ":"") o[i] (u>1?" x" c[o[i]]:""); print l}')
  r="드라이버 $d, VBIOS $v"
else r="드라이버 없음/응답 없음"; fi
fm=$(rpm -qa --qf '%{NAME} %{VERSION}\n' 2>/dev/null | awk '$1 ~ /^nvidia-?fabric-?manager(-[0-9]+)?$/{print $2; exit}')
if [ -n "$fm" ]; then r="$r, FM $fm $(systemctl is-active nvidia-fabricmanager 2>/dev/null)"; else r="$r, FM 없음"; fi
echo "$r"`},

	{"인피니밴드", "IB 카드·포트 상태·속도·FW (RoCE 는 Ethernet 으로 표시)", `l=""
for d in /sys/class/infiniband/*; do
  [ -d "$d" ] || continue
  fw=$(cat $d/fw_ver 2>/dev/null)
  for p in $d/ports/*; do
    [ -d "$p" ] || continue
    ll=$(cat $p/link_layer 2>/dev/null); [ "$ll" = InfiniBand ] && ll=IB
    st=$(sed 's/^[0-9]*: *//' $p/state 2>/dev/null); rt=$(cat $p/rate 2>/dev/null)
    l="$l${l:+, }${d##*/}/${p##*/} ${ll} ${st} ${rt} FW ${fw}"
  done
done
if [ -z "$l" ]; then
  n=$(lspci -d 15b3: 2>/dev/null | wc -l); n=$((n))
  if [ $n -gt 0 ]; then l="Mellanox 장치 ${n}개(sysfs 에 없음)"; else l="없음"; fi
fi
echo "$l"`},

	{"접속/가동", "현재 접속자와 가동 시간", `u=$(who 2>/dev/null | awk '{c[$1]++; n++} END{if(!n){print "접속 없음"; exit} for(k in c) l=l (l?",":"") k; printf "접속 %d (%s)\n", n, l}')
up=$(awk '{d=int($1/86400); h=int($1%86400/3600); printf "%d일 %d시간", d, h}' /proc/uptime)
echo "$u, 가동 $up"`},

	{"디스크여유", "로컬 파일시스템 남은 공간·사용률", `df -hPl 2>/dev/null | awk 'NR>1 && $1 !~ /^(tmpfs|devtmpfs|overlay|shm|none)$/ && $6 !~ /^\/(sys|proc|dev|run)(\/|$)/ {l=l (l?", ":"") $6 " " $4 " 남음(" $5 ")"} END{print l?l:"없음"}'`},

	{"GPU프로세스", "GPU 를 사용 중인 프로세스", `if ! command -v nvidia-smi >/dev/null 2>&1; then echo "nvidia-smi 없음"
elif q=$($TO nvidia-smi --query-compute-apps=pid,process_name --format=csv,noheader 2>/dev/null); then
  if [ -z "$q" ]; then echo "없음"; else printf '%s\n' "$q" | sed 's/, */ /' | awk '{l=l (l?", ":"") $0} END{print l}'; fi
else echo "확인불가"; fi`},
}

// specLetter 는 i 번째 항목의 글자(A~)다.
func specLetter(i int) string { return string(rune('A' + i)) }

// parseSpecSelection 은 "AC", "a,c", "a c", "A-C", "all" 을 항목 번호(오름차순, 중복 제거)로 바꾼다.
func parseSpecSelection(in string) ([]int, error) {
	s := strings.ToUpper(strings.TrimSpace(in))
	n := len(specItems)
	picked := make([]bool, n)
	if s == "ALL" {
		for i := range picked {
			picked[i] = true
		}
	}
	last := -1 // 직전 글자(범위의 시작)
	dash := false
	if s != "ALL" {
		for _, r := range s {
			switch {
			case r == ' ' || r == ',' || r == '\t':
				continue
			case r == '-':
				if last < 0 || dash {
					return nil, fmt.Errorf("범위는 A-C 처럼 적으세요")
				}
				dash = true
			case r >= 'A' && int(r-'A') < n:
				i := int(r - 'A')
				if dash {
					if i < last {
						return nil, fmt.Errorf("범위의 순서가 거꾸로입니다: %s-%s", specLetter(last), specLetter(i))
					}
					for k := last; k <= i; k++ {
						picked[k] = true
					}
					dash, last = false, -1
					continue
				}
				picked[i] = true
				last = i
			default:
				return nil, fmt.Errorf("없는 항목입니다: %q (A~%s, all)", string(r), specLetter(n-1))
			}
		}
	}
	if dash {
		return nil, fmt.Errorf("범위의 끝 글자가 없습니다")
	}
	var out []int
	for i, p := range picked {
		if p {
			out = append(out, i)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("고른 항목이 없습니다")
	}
	return out, nil
}

func specLetters(sel []int) string {
	var b strings.Builder
	for _, i := range sel {
		b.WriteString(specLetter(i))
	}
	return b.String()
}

func specLastPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, specLastFile)
}

// loadSpecLast 는 지난 선택을 읽는다(없거나 못 쓰는 값이면 전부).
func loadSpecLast(path string) []int {
	if b, err := os.ReadFile(path); err == nil {
		if sel, err := parseSpecSelection(string(b)); err == nil {
			return sel
		}
	}
	sel, _ := parseSpecSelection("all")
	return sel
}

func printSpecMenu() {
	var b strings.Builder
	b.WriteString("\n[조사 항목]\n")
	for i, it := range specItems {
		fmt.Fprintf(&b, "  %s  %s %s\n", specLetter(i), padRight(it.name, 12), it.desc)
	}
	fmt.Fprint(os.Stderr, b.String())
}

// askSpecSelection 은 목록을 보여주고 선택을 받는다. 엔터는 지난 선택(처음엔 전부).
func askSpecSelection(last []int) []int {
	printSpecMenu()
	lastLabel := specLetters(last)
	if len(last) == len(specItems) {
		lastLabel = "전부"
	}
	for {
		fmt.Fprintf(os.Stderr, "항목 글자 (예 AC, a,c, A-C, all / 엔터=%s) : ", lastLabel)
		line, ok := readSurveyLine()
		if !ok {
			fmt.Fprintln(os.Stderr, "\n입력이 끝나 조사를 중단합니다.")
			os.Exit(1)
		}
		if strings.TrimSpace(line) == "" {
			return last
		}
		sel, err := parseSpecSelection(line)
		if err == nil {
			return sel
		}
		fmt.Fprintln(os.Stderr, err)
	}
}

// buildSpecTable 은 고른 항목의 표를 만든다. 칸 안의 | 는 구분자와 겹치지 않게 / 로 바꾼다.
func buildSpecTable(sel []int, hosts []string, res map[string]surveyHost) [][]string {
	names := make([]string, len(sel))
	for k, i := range sel {
		names[k] = specItems[i].name
	}
	rows := buildSurveyTable(names, hosts, res, true)
	for _, row := range rows {
		for c := range row {
			row[c] = strings.ReplaceAll(row[c], "|", "/")
		}
	}
	return rows
}

// runSpec 은 -spec 전체를 진행한다. arg 가 비면 물어보고, 있으면 바로 실행한다.
// hostFile 은 결과 파일 이름에 쓴다. 종료코드를 돌려준다.
func runSpec(hosts []string, hostFile, arg, lastPath string, run surveyRunFunc) int {
	outPath := hostFile + sufSpecTxt
	var sel []int
	asked := arg == ""
	if asked {
		sel = askSpecSelection(loadSpecLast(lastPath))
	} else {
		var err error
		if sel, err = parseSpecSelection(arg); err != nil {
			fmt.Fprintf(os.Stderr, "-spec 값이 올바르지 않습니다: %v\n", err)
			return 1
		}
	}
	os.Remove(outPath)
	if lastPath != "" {
		_ = os.WriteFile(lastPath, []byte(specLetters(sel)+"\n"), 0644) // 저장 실패해도 조사는 진행
	}
	if asked {
		fmt.Fprintf(os.Stderr, "다음부터 바로 실행: gossh -w %s -spec %s\n", hostFile, specLetters(sel))
	}

	cmds := make([]string, len(sel))
	for k, i := range sel {
		cmds[k] = specHead + specItems[i].script
	}
	start := time.Now()
	res := run(hosts, cmds, true)

	text := renderSurveyTable(buildSpecTable(sel, hosts, res), "|")
	fmt.Fprint(os.Stdout, text)
	if err := os.WriteFile(outPath, []byte(text), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "결과 파일 저장 실패 (%s): %v\n", outPath, err)
	}
	var down, canceled []string
	for _, h := range hosts {
		r, ok := res[h]
		switch {
		case ok && r.canceled:
			canceled = append(canceled, h)
		case !ok || !r.reachable:
			down = append(down, h)
		}
	}
	if len(down) > 0 {
		fmt.Fprintf(os.Stderr, "\n접속불가 %d대 (모든 칸 -): %s\n", len(down), surveyHostSample(down, 10))
	}
	printSurveyCanceled(canceled)
	fmt.Fprintf(os.Stderr, "\n결과 파일 (| 구분): %s\n소요 시간: %s\n", outPath, fmtDuration(time.Since(start)))
	return 0
}
