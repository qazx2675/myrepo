#!/bin/bash
###############################################################################
# 시험용 가짜 gossh (test_change.sh 가 씀) — 실제 노드에 접속하지 않는다.
#   엔진이 보낸 명령을 풀어 호스트별 fixture($FAKE_BASE/<호스트>)에서만 실행한다. ROOT= 가 없는 명령은 실행하지 않는다.
#   FAKE_LOG     호출 기록 (비밀번호는 기록하지 않음)       FAKE_BIN    PATH 앞에 둘 가짜 hostname/df/getent 폴더
#   FAKE_PW_SHA  주면 -p 로 받은 비밀번호의 sha1 이 같을 때만 동작   FAKE_SLEEP  명령을 실행하기 전에 잠시 멈춤(초)
#   FAKE_IPS     "호스트 IP" 줄 파일 (IP 확인 요청에 응답)     FAKE_DOWN   응답하지 않을 호스트(공백으로 구분)
###############################################################################
hf=""; args=("$@"); n=$((${#args[@]}-1)); cmdline="${args[$n]}"; pw=""; haspw=0
i=0
while [ $i -lt $n ]; do
    case "${args[$i]}" in
        -w) hf="${args[$((i+1))]}"; i=$((i+1)) ;;
        -p) pw="${args[$((i+1))]}"; haspw=1; i=$((i+1)) ;;
        -u|-i|-P|-c|-t) i=$((i+1)) ;;
    esac
    i=$((i+1))
done
[ -n "$hf" ] || { echo "fakegossh: -w 가 없음" >&2; exit 2; }
inner="$(printf '%s' "$cmdline" | sed -e 's/^echo //' -e 's/ | tr -d .*$//' | tr -d ' ' | base64 -d 2>/dev/null)"
case "$inner" in *IPPROBE*) kind=probe ;; *ROOT=*) kind=apply ;; *) kind=other ;; esac
[ "$haspw" = 1 ] && pwtxt=" -p" || pwtxt=""
echo "$kind$pwtxt | $(tr '\n' ' ' < "$hf")" >> "$FAKE_LOG"
until mkdir "$FAKE_LOG.lock" 2>/dev/null; do sleep 0.1; done
trap 'rmdir "$FAKE_LOG.lock" 2>/dev/null' EXIT
while read -r h; do
    [ -n "$h" ] || continue
    case " ${FAKE_DOWN:-} " in *" $h "*) continue ;; esac
    if [ -n "${FAKE_PW_SHA:-}" ] && [ "$(printf '%s' "$pw" | sha1sum | cut -d' ' -f1)" != "$FAKE_PW_SHA" ]; then echo "$h: APPLY|FAIL|비밀번호가 맞지 않음(시험용)"; continue; fi
    [ -n "${FAKE_SLEEP:-}" ] && sleep "$FAKE_SLEEP"
    case "$kind" in
        probe)
            ip="$(awk -v h="$h" '$1==h{print $2}' "$FAKE_IPS" 2>/dev/null)"
            [ -n "$ip" ] && echo "$h: IPPROBE|10.9.9.9 51000 $ip 22" ;;
        apply)
            m="$(printf '%s' "$inner" | sed "s#ROOT=[^ ]*#ROOT=$FAKE_BASE/$h#")"
            FAKE_HOST=$h PATH="$FAKE_BIN:$PATH" bash -c "$m" 2>&1 </dev/null | sed "s/^/$h: /" ;;
        *)
            case "$cmdline" in
                "bash /root/mv_appl.sh") ROOT="$FAKE_BASE/$h" FAKE_HOST=$h PATH="$FAKE_BIN:$PATH" bash "$FAKE_BASE/$h/root/mv_appl.sh" 2>&1 </dev/null | sed "s/^/$h: /" ;;
                *) echo "$h: ROOT 없는 명령은 시험에서 실행하지 않습니다" ;;
            esac ;;
    esac
done < "$hf"