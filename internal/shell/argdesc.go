package shell

// builtinDescs 는 Tab 목록에 보일 짧은 한글 설명이다 (A).
// 형식: desc 명령[|명령] 항목[|항목] 설명…   (etc/complete.conf 에 같은 형식으로 덧붙이거나 고칠 수 있음)
// 끄기: etc/complete.conf 에 "desc off" 한 줄.
const builtinDescs = `
desc systemctl status 상태 보기
desc systemctl start 시작
desc systemctl stop 멈춤
desc systemctl restart 다시 시작
desc systemctl reload 설정 다시 읽기
desc systemctl try-restart 켜져 있을 때만 다시 시작
desc systemctl reload-or-restart 다시 읽기, 안 되면 다시 시작
desc systemctl enable 부팅 때 켜기
desc systemctl disable 부팅 때 끄기
desc systemctl reenable 끄고 다시 켜기 등록
desc systemctl is-active 켜져 있는지
desc systemctl is-enabled 부팅 때 켜지는지
desc systemctl is-failed 실패했는지
desc systemctl mask 아예 못 켜게 막기
desc systemctl unmask 막은 것 풀기
desc systemctl cat 유닛 파일 내용
desc systemctl edit 덮어쓰기 설정 편집
desc systemctl show 속성 모두 보기
desc systemctl kill 프로세스에 신호 보내기
desc systemctl list-units 올라온 유닛 목록
desc systemctl list-unit-files 유닛 파일과 켜짐 설정 목록
desc systemctl list-dependencies 의존 관계
desc systemctl list-timers 타이머 목록
desc systemctl list-sockets 소켓 목록
desc systemctl list-jobs 진행 중 작업
desc systemctl reset-failed 실패 표시 지우기
desc systemctl daemon-reload 유닛 파일 다시 읽기
desc systemctl daemon-reexec systemd 다시 실행
desc systemctl preset 기본 켜짐 설정으로
desc systemctl set-property 속성 바꾸기
desc systemctl set-default 기본 부팅 대상 정하기
desc systemctl get-default 기본 부팅 대상 보기
desc systemctl isolate 그 대상으로 전환
desc systemctl poweroff 전원 끄기
desc systemctl reboot 재부팅
desc systemctl rescue 복구 모드
desc systemctl emergency 응급 모드
desc systemctl help 유닛 도움말
desc systemctl -a|--all 멈춘 것까지 모두
desc systemctl -t|--type 종류로 거르기
desc systemctl --state 상태로 거르기
desc systemctl -l|--full 줄이지 않고 전부
desc systemctl --no-pager 한 화면씩 끊지 않기
desc systemctl --no-legend 머리·꼬리 줄 빼기
desc systemctl --now enable·disable 과 함께 바로 시작·멈춤
desc systemctl -q|--quiet 출력 줄이기
desc systemctl --user 사용자 유닛
desc systemctl --system 시스템 유닛
desc systemctl -H|--host 다른 서버(ssh)
desc systemctl --failed 실패한 것만
desc systemctl -r|--recursive 컨테이너 유닛까지
desc systemctl -p|--property 볼 속성 고르기
desc systemctl --value 속성 값만
desc systemctl -f|--force 강제로
desc systemctl --runtime 재부팅하면 사라지게
desc systemctl --reverse 거꾸로 (의존 관계)
desc systemctl --plain 나무 모양 없이
desc systemctl -o|--output 출력 형식
desc journalctl -u|--unit 유닛 로그만
desc journalctl -f|--follow 새 로그 계속 보기
desc journalctl -b|--boot 이번 부팅 (또는 번호)
desc journalctl -n|--lines 마지막 N줄
desc journalctl -p|--priority 중요도 이상만
desc journalctl -S|--since 이 때부터
desc journalctl -U|--until 이 때까지
desc journalctl -k|--dmesg 커널 메시지만
desc journalctl -e|--pager-end 끝부터 보기
desc journalctl -r|--reverse 최신 먼저
desc journalctl -o|--output 출력 형식
desc journalctl --no-pager 한 화면씩 끊지 않기
desc journalctl -x|--catalog 설명 덧붙이기
desc journalctl -t|--identifier 프로그램 이름으로 거르기
desc journalctl -g|--grep 글자로 거르기
desc journalctl --list-boots 부팅 목록
desc journalctl --disk-usage 로그 용량
desc journalctl --vacuum-size 이 크기만 남기고 지우기
desc journalctl --vacuum-time 이 기간만 남기고 지우기
desc journalctl --vacuum-files 이 파일 수만 남기기
desc journalctl -q|--quiet 안내 줄 빼기
desc journalctl --utc UTC 시각
desc journalctl --no-hostname 호스트 이름 빼기
desc journalctl -a|--all 긴 줄·특수 문자도 그대로
desc journalctl -D|--directory 이 폴더의 로그
desc journalctl --file 이 로그 파일
desc journalctl --flush 메모리 로그를 디스크로
desc journalctl --rotate 로그 파일 넘기기
desc journalctl --verify 로그 파일 검사
desc service start|stop|restart|status|reload 서비스 시작·멈춤·다시 시작·상태·다시 읽기
desc hostnamectl status 호스트 정보
desc hostnamectl set-hostname 호스트 이름 바꾸기
desc timedatectl status 시각·NTP 상태
desc timedatectl set-time 시각 맞추기
desc timedatectl set-timezone 시간대 바꾸기
desc timedatectl list-timezones 시간대 목록
desc timedatectl set-ntp NTP 켜기·끄기
desc firewall-cmd --state 동작 중인지
desc firewall-cmd --reload 설정 다시 읽기
desc firewall-cmd --permanent 영구 설정에
desc firewall-cmd --zone 대상 영역
desc firewall-cmd --list-all 지금 영역 설정 모두
desc firewall-cmd --list-services 열린 서비스
desc firewall-cmd --list-ports 열린 포트
desc firewall-cmd --add-service 서비스 열기
desc firewall-cmd --remove-service 서비스 닫기
desc firewall-cmd --add-port 포트 열기
desc firewall-cmd --remove-port 포트 닫기
desc firewall-cmd --get-active-zones 쓰는 영역과 장치
desc firewall-cmd --get-default-zone 기본 영역
desc firewall-cmd --runtime-to-permanent 지금 설정을 영구로
desc nmcli general 전체 상태
desc nmcli networking 네트워킹 켜기·끄기
desc nmcli connection|con|c 연결(설정) 관리
desc nmcli device|dev|d 장치 관리
desc nmcli show 보기
desc nmcli up 연결 올리기
desc nmcli down 연결 내리기
desc nmcli add 새로 만들기
desc nmcli modify 설정 바꾸기
desc nmcli delete 지우기
desc nmcli reload 설정 파일 다시 읽기
desc nmcli status 장치 상태
desc nmcli connect 장치 연결
desc nmcli disconnect 장치 끊기
desc ip address|addr|a 주소
desc ip link|l 장치 (링크)
desc ip route|r 경로
desc ip neighbour|neigh|n ARP 이웃
desc ip rule|ru 정책 경로 규칙
desc ip show 보기
desc ip add 더하기
desc ip del|delete 지우기
desc ip set 바꾸기
desc ip flush 모두 지우기
desc ip -br|-brief 한 줄씩 짧게
desc ip -c|-color 색
desc ip -s|-stats 통계
desc ip -4 IPv4 만
desc ip -6 IPv6 만
desc dnf|yum install 설치
desc dnf|yum remove|erase 지우기
desc dnf|yum reinstall 다시 설치
desc dnf|yum update|upgrade 업데이트
desc dnf|yum downgrade 낮은 버전으로
desc dnf|yum check-update 업데이트 있는지
desc dnf|yum list 패키지 목록
desc dnf|yum info 패키지 정보
desc dnf|yum search 이름·설명에서 찾기
desc dnf|yum provides|whatprovides 이 파일을 주는 패키지
desc dnf|yum history 작업 기록
desc dnf|yum repolist 저장소 목록
desc dnf|yum makecache 메타데이터 받기
desc dnf|yum clean 캐시 지우기
desc dnf|yum group 패키지 묶음
desc dnf|yum module 모듈
desc dnf|yum autoremove 안 쓰는 의존 패키지 지우기
desc dnf|yum -y|--assumeyes 묻지 않고 예
desc dnf|yum -q|--quiet 출력 줄이기
desc dnf|yum --enablerepo 이 저장소 켜고
desc dnf|yum --disablerepo 이 저장소 끄고
desc dnf|yum --nogpgcheck 서명 검사 안 함
desc dnf|yum --downloadonly 받기만
desc dnf|yum -C|--cacheonly 캐시만 쓰기 (오프라인)
desc dnf|yum --showduplicates 모든 버전 보기
desc ls -a|--all 숨김 파일까지
desc ls -A|--almost-all . .. 빼고 숨김 파일까지
desc ls -l 긴 목록 (권한·크기·날짜)
desc ls -h|--human-readable 크기를 K·M·G 로
desc ls -t 바뀐 시간 순
desc ls -r 거꾸로
desc ls -R 하위 폴더까지
desc ls -S 크기 순
desc ls -d 폴더 자체만
desc ls -i inode 번호
desc ls -n 숫자 UID·GID
desc ls -1 한 줄에 하나
desc ls -F 종류 표시 (/ * @)
desc ls -G 그룹 빼기
desc ls -Z SELinux 문맥
desc ls --color 색 (auto·always·never)
desc ls --time-style 날짜 모양
desc ls --sort 정렬 기준
desc ls --full-time 날짜·시각 전부
desc ls --group-directories-first 폴더 먼저
desc grep|egrep|fgrep -i|--ignore-case 대소문자 무시
desc grep|egrep|fgrep -v|--invert-match 맞지 않는 줄
desc grep|egrep|fgrep -r|--recursive 하위 폴더까지
desc grep|egrep|fgrep -R 하위 폴더까지 (링크 따라감)
desc grep|egrep|fgrep -n|--line-number 줄 번호
desc grep|egrep|fgrep -l|--files-with-matches 맞는 파일 이름만
desc grep|egrep|fgrep -L 안 맞는 파일 이름만
desc grep|egrep|fgrep -c|--count 맞는 줄 수
desc grep|egrep|fgrep -w|--word-regexp 단어로만
desc grep|egrep|fgrep -x 줄 전체가 같을 때
desc grep|egrep|fgrep -E 확장 정규식
desc grep|egrep|fgrep -F 정규식 아닌 글자 그대로
desc grep|egrep|fgrep -o|--only-matching 맞는 부분만
desc grep|egrep|fgrep -q 출력 없이 결과 코드만
desc grep|egrep|fgrep -A 뒤 N줄 함께
desc grep|egrep|fgrep -B 앞 N줄 함께
desc grep|egrep|fgrep -C 앞뒤 N줄 함께
desc grep|egrep|fgrep -e 찾을 글자 (여러 개)
desc grep|egrep|fgrep --color 색
desc grep|egrep|fgrep --include 이 이름 파일만
desc grep|egrep|fgrep --exclude 이 이름 파일 빼기
desc grep|egrep|fgrep --exclude-dir 이 폴더 빼기
desc tar -c|--create 묶기
desc tar -x|--extract 풀기
desc tar -t|--list 목록 보기
desc tar -v|--verbose 파일 이름 보이기
desc tar -f|--file 묶음 파일 이름
desc tar -z|--gzip gzip (.tar.gz)
desc tar -j|--bzip2 bzip2 (.tar.bz2)
desc tar -J|--xz xz (.tar.xz)
desc tar -C|--directory 이 폴더에서
desc tar -p|--preserve-permissions 권한 그대로
desc tar --exclude 빼기
desc tar --strip-components 앞 폴더 N단계 떼기
desc rpm -q|--query 설치됐는지·버전
desc rpm -qa|-a|--all 설치된 패키지 모두
desc rpm -i|--info 패키지 정보 (-q 와 함께)
desc rpm -l|--list 패키지의 파일 목록
desc rpm -f|--file 이 파일의 패키지
desc rpm -U|--upgrade 설치·업그레이드
desc rpm -e|--erase 지우기
desc rpm -V|--verify 설치 파일 검사
desc rpm --nodeps 의존성 무시
desc rpm --import 서명 키 넣기
desc virsh list VM 목록
desc virsh start VM 켜기
desc virsh shutdown VM 정상 종료
desc virsh destroy VM 강제 종료
desc virsh reboot VM 재부팅
desc virsh console VM 콘솔
desc virsh dominfo VM 정보
desc virsh dumpxml VM 설정 XML
desc ipmitool chassis 섀시 (전원·부팅)
desc ipmitool power 전원
desc ipmitool lan BMC 네트워크
desc ipmitool sel 이벤트 로그
desc ipmitool sdr 센서 목록
desc ipmitool sensor 센서 값
desc ipmitool fru 부품 정보
desc ipmitool mc BMC 자체
desc ipmitool user BMC 사용자
desc ipmitool status 상태
desc ipmitool on 켜기
desc ipmitool off 끄기 (강제)
desc ipmitool cycle 껐다 켜기
desc ipmitool reset 리셋
desc ipmitool soft OS 에 종료 요청
desc tuned-adm list 프로필 목록
desc tuned-adm active 지금 프로필
desc tuned-adm profile 프로필 바꾸기
desc tuned-adm recommend 추천 프로필
desc tuned-adm off 끄기
desc chronyc tracking 시각 동기 상태
desc chronyc sources 시각 서버 목록
desc chronyc sourcestats 시각 서버 통계
desc chronyc makestep 시각 바로 맞추기
desc git status 바뀐 파일
desc git log 기록
desc git diff 바뀐 내용
desc git pull 받아서 합치기
desc git push 올리기
desc git commit 커밋
desc git checkout 브랜치·파일 바꾸기
desc git branch 브랜치
desc git clone 저장소 복사
desc ssh -min 최소 셸로 (autofs·NFS 멈춘 서버)
desc ssh -l 사용자 이름
desc ssh -p 포트
desc ssh -i 키 파일
desc ssh -o 설정 항목
desc ssh -t 터미널 붙이기
desc ssh -v 자세히 (문제 찾기)
desc ssh -X|-Y X11 화면 전달
desc ssh -L 로컬 포트 전달
desc ssh -R 원격 포트 전달
desc ssh -J 거쳐 갈 서버
desc ss -t|--tcp TCP
desc ss -u|--udp UDP
desc ss -l|--listening 듣는 포트
desc ss -a|--all 모두
desc ss -n|--numeric 숫자로
desc ss -p|--processes 프로세스
desc ss -s|--summary 요약
desc mount -a fstab 모두 마운트
desc mount -t 파일시스템 종류
desc mount -o 마운트 옵션
desc mount -r 읽기 전용
desc mount --bind 폴더를 다른 곳에 붙이기
desc umount -l|--lazy 쓰는 중이면 나중에
desc umount -f|--force 강제로
desc chmod|chown|chgrp -R|--recursive 하위까지
desc chmod|chown|chgrp -v|--verbose 바꾼 것 보이기
desc kill|pkill|killall -l 신호 목록
desc kill|pkill|killall -9|-KILL 강제 종료
desc kill|pkill|killall -15|-TERM 정상 종료 요청
desc kill|pkill|killall -HUP|-1 다시 읽기 (데몬)
desc sysctl -a|--all 모두 보기
desc sysctl -w|--write 값 바꾸기
desc sysctl -p|--load 파일에서 읽어 적용
desc sysctl --system 모든 설정 파일 적용
desc crontab -l 목록
desc crontab -e 편집
desc crontab -r 모두 지우기
desc crontab -u 다른 사용자
desc useradd|usermod -u|--uid UID
desc useradd|usermod -g|--gid 기본 그룹
desc useradd|usermod -G|--groups 추가 그룹
desc useradd|usermod -d|--home 홈 폴더
desc useradd|usermod -s|--shell 셸
desc useradd|usermod -m|--create-home 홈 폴더 만들기
desc useradd|usermod -a|--append 기존 그룹에 더하기 (-G 와 함께)
desc useradd|usermod -L|--lock 잠그기
desc useradd|usermod -U|--unlock 잠금 풀기
desc fastfind daemon 상주 데몬 실행
desc fastfind search 색인 검색 (생략 가능)
desc fastfind status 데몬 상태 보기
desc fastfind reindex 지금 다시 색인
desc fastfind index 1회 색인 파일 만들기
desc fastfind -i 대소문자 무시
desc fastfind -E 정규식(RE2) 검색
desc fastfind -F 글자 그대로 검색
desc fastfind -r grep -r 호환 (항상 하위까지)
desc fastfind -a 색인 전체에서 검색
desc fastfind -n 파일명/경로 필터
desc fastfind -name 파일명/경로 필터
desc fastfind -text 글자 그대로 검색
desc fastfind -regex 정규식(RE2) 검색
desc fastfind -A 이후 N줄
desc fastfind -B 이전 N줄
desc fastfind -C 전후 N줄
desc fastfind -l 파일 경로만
desc fastfind -c 파일별 건수만
desc fastfind -color 색 표시 방식
desc fastfind -max 최대 출력 건수
desc fastfind -roots 색인할 폴더 (콤마 구분)
desc fastfind -idx 색인 파일
desc fastfind -sock Unix 소켓
desc fastfind -interval 갱신 주기 (예: 10m)
desc fastfind -no-nfs NFS 마운트 제외
desc fastfind -xdev 한 파일시스템만
desc fastfind -max-size-mb 내용 색인 파일 크기 한도
desc fastfind -local-workers 로컬 읽기 작업 수
desc fastfind -nfs-workers NFS 읽기 작업 수
desc fastfind -nfs-timeout NFS 파일당 제한 시간
desc fastfind -nfs-delay NFS 읽기 사이 쉬는 시간
desc fastfind -exclude-dirs 제외 폴더
desc fastfind -exclude-exts 제외 확장자
desc fastfind -v 데몬 동작 로그
desc fastfind -out 만들 색인 파일
desc fastfind -wait 끝날 때까지 기다림
desc kspart -h 도움말
desc kspart -version 버전
desc srv_handover check 점검 1회 (화면 없음)
desc srv_handover cron 자동 점검 등록·해제
desc srv_handover --auto 화면 + 2시간마다 재조사
desc srv_handover --reset 점검 상태만 초기화
desc srv_handover -v 버전
desc srv_handover -h 도움말
desc srv_handover install 08:00·14:00·16:30 자동 점검 등록
desc srv_handover remove 자동 점검 해제
`
