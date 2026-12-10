// rpm.go - rpm 으로 설치된 드라이버 판정, 삭제 확인, .run 설치 전 rpm 삭제 (PLAN.md 12)
package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"time"
)

// rpm 삭제 제한시간. dkms 모듈 삭제·scriptlet 이 느릴 수 있어 넉넉히 잡는다.
const rpmRemoveTimeout = 30 * time.Minute

// 같은 버전이 rpm 으로 설치돼 건너뛸 때의 Skip 사유
const skipSameRpm = "같은 버전 rpm 설치됨"

// rpm 삭제를 승인하지 않은 서버의 Fail 사유 (fail_list.retry 로 다시 실행하면 다시 묻는다)
const failRpmKept = "rpm driver(not removed)"

// fmRecordFile 은 rpm 을 삭제하기 전에 설치돼 있던 fabricmanager 패키지를 적어 두는 대상 서버의 파일이다.
// Fabric Manager 설치 단계에서 "기존에 fabricmanager 가 있던 서버" 판단에 쓴다.
const fmRecordFile = "/var/lib/gpu_install/fabricmanager_removed"

// rpmClassFunc 는 패키지 이름($1)을 PLAN.md 12.2 기준으로 나눠 cls 에 넣는 bash 함수다.
// body: 드라이버 본체, rm: 함께 지우는 것, fm: fabricmanager, cuda: CUDA toolkit(남김), keep: 남기는 것, "": 무관.
// 현황 수집과 rpm 삭제 스크립트가 같은 함수를 쓴다.
const rpmClassFunc = `gi_rpm_class() {
  cls=""
  case "$1" in
    nvidia-container*|libnvidia-container*|nvidia-docker*|datacenter-gpu-manager*) cls=keep ;;
    nvidia-fabricmanager*|nvidia-fabric-manager*|cuda-drivers-fabricmanager*) cls=fm ;;
    nvidia-kmod-common) cls=rm ;;
    nvidia-driver|nvidia-driver-latest*|kmod-nvidia*|dkms-nvidia*|akmod-nvidia*|nvidia-kmod*) cls=body ;;
    xorg-x11-drv-nvidia*|cuda-drivers|cuda-drivers-[0-9]*|nvidia-open*) cls=body ;;
    nvidia-driver-*|libnvidia-*|nvidia-modprobe|nvidia-persistenced|nvidia-settings|nvidia-xconfig) cls=rm ;;
    nvidia-libXNVCtrl*|xorg-x11-nvidia) cls=rm ;;
    cuda|cuda-[0-9]*|cuda-toolkit*|cuda-nvcc*|cuda-libraries*|cuda-devel*|cuda-runtime*) cls=cuda ;;
  esac
}
`

// rpmSurveyScript 는 현황 수집에서 관련 rpm 을 "GI_RPM=분류:이름" 으로 찍는다(keep 은 찍지 않는다).
const rpmSurveyScript = rpmClassFunc + `for n in $(rpm -qa --qf '%{NAME}\n' 2>/dev/null | sort -u); do
  gi_rpm_class "$n"
  case "$cls" in body|rm|fm|cuda) echo "GI_RPM=$cls:$n" ;; esac
done
`

// rpmRemoveScript 는 대상 서버에서 rpm 드라이버를 삭제한다. Go 쪽에서 받는 값이 없고, 삭제할 패키지는
// 대상 서버에서 다시 계산한다.
//   - 대상 = 본체 + 함께 지우는 것 + fabricmanager. 본체가 없으면 아무것도 지우지 않는다.
//   - rpm -e --test 의 "is needed by (installed)" 로 의존 패키지를 모은다. NVIDIA 드라이버 계열 이름만 함께 지우고,
//     그 밖의 패키지(CUDA toolkit, container toolkit, DCGM, 시스템 패키지 등)가 하나라도 의존하면 의존 패키지는
//     지우지 않고 대상 패키지만 --nodeps 로 삭제한다.
//   - rpm -e → --nodeps → --nodeps --noscripts 순으로 시도한다(시도마다 아직 남은 패키지만).
//   - 삭제 뒤 본체 패키지가 남아 있으면 실패(GI_WHY=). 성공하면 /usr/lib/nvidia/alternate-install-* 를 지운다.
//   - fabricmanager 가 있으면 삭제 전에 fmRecordFile 에 패키지 목록을 적는다.
//   - 화면에 보일 줄은 GI_SAY= 로 찍는다.
const rpmRemoveScript = `(
export LC_ALL=C
fm_rec=` + fmRecordFile + `
alt_dir=/usr/lib/nvidia
` + rpmClassFunc + `# dep_ok 는 대상 패키지에 의존하는 패키지($1)를 함께 지워도 되는지 본다.
dep_ok() {
  gi_rpm_class "$1"
  case "$cls" in
    body|rm|fm) return 0 ;;
    keep|cuda) return 1 ;;
  esac
  case "$1" in
    nvidia-*|libnvidia-*|kmod-nvidia*|dkms-nvidia*|akmod-nvidia*) return 0 ;;
  esac
  return 1
}
# installed 는 인자 중 아직 설치된 패키지 이름만 찍는다.
installed() {
  for p in "$@"; do rpm -q "$p" >/dev/null 2>&1 && printf ' %s' "$p"; done
}
all=$(rpm -qa --qf '%{NAME}\n' 2>&1) || { echo "$all"; echo "GI_WHY=rpm -qa 실패"; exit 1; }
target="" body="" fm="" cuda=""
for n in $(printf '%s\n' "$all" | sort -u); do
  gi_rpm_class "$n"
  case "$cls" in
    body) body="$body $n"; target="$target $n" ;;
    rm) target="$target $n" ;;
    fm) fm="$fm $n"; target="$target $n" ;;
    cuda) cuda="$cuda $n" ;;
  esac
done
if [ -z "$body" ]; then
  echo "GI_SAY=rpm 드라이버 본체 패키지가 없어 삭제하지 않습니다"
  exit 0
fi
echo "GI_SAY=삭제 대상:$target"
[ -n "$cuda" ] && echo "GI_SAY=[경고] CUDA toolkit rpm 은 남깁니다:$cuda"
if [ -n "$fm" ]; then
  mkdir -p "${fm_rec%/*}" && rpm -q $fm >"$fm_rec" || { echo "GI_WHY=fabricmanager 기록 실패 ($fm_rec)"; exit 1; }
  echo "GI_SAY=fabricmanager 를 삭제합니다:$fm (기록: $fm_rec)"
fi
# 의존 패키지 모으기: rpm -e --test 가 통과할 때까지 "is needed by (installed)" 패키지를 더한다.
set_="$target" deps="" protected="" i=0
while [ $i -lt 20 ]; do
  i=$((i + 1))
  out=$(rpm -e --test --allmatches $set_ 2>&1) && break
  new=""
  for nvra in $(printf '%s\n' "$out" | sed -n 's/.*is needed by (installed) //p' | cut -d' ' -f1 | sort -u); do
    # 실제 rpm 은 epoch 를 붙여 찍는다(예: nvidia-driver-cuda-3:550.54.14-1.el8.x86_64). rpm -q 에는 epoch 를 빼고 묻고,
    # 이름을 알 수 없으면 남길 패키지로 본다("package ... is not installed" 를 이름으로 쓰지 않는다).
    n=$(rpm -q --qf '%{NAME}\n' "$(printf '%s' "$nvra" | sed 's/-[0-9][0-9]*:/-/')" 2>/dev/null) || n=""
    n=$(printf '%s\n' "$n" | head -n 1)
    [ -n "$n" ] || { protected="$protected $nvra"; continue; }
    case " $set_ $new $protected " in *" $n "*) continue ;; esac
    if dep_ok "$n"; then new="$new $n"; else protected="$protected $n"; fi
  done
  [ -n "$protected" ] && break
  [ -z "$new" ] && { printf '%s\n' "$out"; break; }
  set_="$set_$new" deps="$deps$new"
done
if [ -n "$protected" ]; then
  echo "GI_SAY=[경고] 남길 패키지가 드라이버 rpm 에 의존합니다:$protected → 대상 패키지만 --nodeps 로 삭제합니다"
  set_="$target"
elif [ -n "$deps" ]; then
  echo "GI_SAY=의존 패키지도 함께 삭제합니다:$deps"
fi
# try 는 남은 패키지를 rpm -e 옵션($@)으로 삭제한다. 남은 것이 없으면 성공.
try() {
  left=$(installed $set_)
  [ -z "$left" ] && return 0
  echo "--- rpm -e $* --allmatches$left"
  rpm -e "$@" --allmatches $left && return 0
  echo "GI_SAY=rpm -e $* 실패, 다음 방법으로 다시 시도합니다"
  return 1
}
if [ -n "$protected" ]; then
  try --nodeps || try --nodeps --noscripts
else
  try || try --nodeps || try --nodeps --noscripts
fi
left="" rest=""
all=$(rpm -qa --qf '%{NAME}\n' 2>&1) || { echo "$all"; echo "GI_WHY=삭제 후 rpm -qa 실패(삭제 결과를 확인하지 못함)"; exit 1; }
for n in $(printf '%s\n' "$all" | sort -u); do
  gi_rpm_class "$n"
  case "$cls" in
    body) left="$left $n" ;;
    rm|fm) rest="$rest $n" ;;
  esac
done
if [ -n "$left" ]; then
  echo "GI_WHY=삭제 후에도 rpm 드라이버 본체 패키지가 남아 있습니다:$left"
  exit 1
fi
[ -n "$rest" ] && echo "GI_SAY=[경고] 삭제되지 않은 패키지:$rest"
rm -fv "$alt_dir"/alternate-install-*
echo "GI_SAY=rpm 드라이버 삭제 완료"
exit 0
)`

// SkipSameRpm 은 요청 버전과 같은 드라이버가 rpm 으로 설치된 서버를 항상 건너뛴다(재설치 목록에 넣지 않는다).
func SkipSameRpm(out io.Writer, ts []*Target) {
	var hs []string
	for _, t := range ts {
		if t.Fail != "" || t.Skip != "" || !t.Status.RpmBody || t.Status.Driver != t.Version {
			continue
		}
		t.Skip = skipSameRpm
		hs = append(hs, t.Host)
	}
	if len(hs) > 0 {
		fmt.Fprintf(out, yellow+"같은 버전이 rpm 으로 설치된 서버 %d대는 건너뜁니다 (%s)"+reset+"\n", len(hs), strings.Join(hs, " "))
	}
}

// ConfirmRpm 은 드라이버를 설치할 서버 중 rpm 드라이버가 있는 서버의 삭제할 패키지를 보여 주고 한 번만 묻는다.
// y 면 설치 직전에 rpm 을 삭제하고, 그 밖의 입력(EOF 포함)이면 그 서버들은 설치하지 않고 fail 로 둔다.
func ConfirmRpm(in *bufio.Reader, out io.Writer, ts []*Target) {
	var cand []*Target
	for _, t := range ts {
		if t.Fail == "" && t.Skip == "" && t.Status.GPUs > 0 && t.Status.RpmBody {
			cand = append(cand, t)
		}
	}
	if len(cand) == 0 {
		return
	}
	fmt.Fprintln(out, red+"rpm 으로 드라이버가 설치된 서버입니다. .run 설치 직전에 아래 rpm 을 삭제합니다:")
	for _, t := range cand {
		st := t.Status
		fmt.Fprintf(out, "  %s\n    %s\n", t.Host, strings.Join(append(append([]string{}, st.RpmDriver...), st.RpmFM...), " "))
		if len(st.RpmFM) > 0 {
			fmt.Fprintf(out, "    [안내] fabricmanager 도 삭제합니다 (%s). 삭제 전 목록은 대상 서버의 %s 에 남깁니다\n",
				strings.Join(st.RpmFM, " "), fmRecordFile)
		}
		if len(st.RpmCuda) > 0 {
			fmt.Fprintf(out, "    [경고] CUDA toolkit rpm 은 남깁니다 (%s). 드라이버 rpm 에 의존하면 드라이버 패키지만 --nodeps 로 삭제합니다\n",
				strings.Join(st.RpmCuda, " "))
		}
	}
	fmt.Fprintln(out, "드라이버 rpm 에 의존하는 NVIDIA 드라이버 패키지도 함께 삭제합니다. container toolkit, DCGM, CUDA toolkit 은 삭제하지 않습니다.")
	fmt.Fprintln(out, "삭제한 뒤 .run 설치가 실패하면 그 서버는 드라이버가 없는 상태가 됩니다.")
	fmt.Fprintln(out, "y 가 아니면 위 서버는 삭제도 설치도 하지 않습니다."+reset)
	fmt.Fprintf(out, "위 %d대의 rpm 드라이버를 삭제하고 설치할까요? (y/n): ", len(cand))
	s, _ := in.ReadString('\n')
	yes := strings.TrimSpace(s) == "y" || strings.TrimSpace(s) == "Y"
	for _, t := range cand {
		if yes {
			t.RemoveRpm = true
		} else {
			t.Fail = failRpmKept
		}
	}
}

// removeRpm 은 .run 설치 직전에 rpm 드라이버를 삭제한다. 실패하면 t.Fail 을 채우고 rc!=0 을 돌려준다.
// rc<0 이면 삭제가 아직 돌고 있을 수 있다.
func removeRpm(cfg *Config, t *Target, l *hostLog) int {
	l.say("rpm 드라이버 삭제 중")
	out, rc := l.run(cfg, "rpm 드라이버 삭제", rpmRemoveScript, rpmRemoveTimeout)
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "GI_SAY="); ok {
			l.say("  %s", v)
		}
	}
	switch {
	case rc < 0:
		t.Fail = "rpm remove result unknown"
		l.say("fail: rpm 삭제 결과를 받지 못했습니다. 삭제가 아직 실행 중일 수 있어 설치하지 않습니다(대상 서버를 확인하세요)")
	case rc != 0:
		t.Fail = "rpm remove failed"
		l.say("fail: rpm 드라이버를 삭제하지 못했습니다(rc=%d)", rc)
		l.sayWhy(out)
	}
	return rc
}
