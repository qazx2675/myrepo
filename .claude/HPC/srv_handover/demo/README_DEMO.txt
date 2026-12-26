srv_handover 데모 (/root/srv_handover-demo)

[시작]  터미널 크기 120x30 이상, UTF-8, TERM=xterm-256color 권장
  /root/srv_handover-demo/srv_handover_os8
  키: r 점검, i 이관 기록, c 확인 요청 문구, m 메모, s 현황 요약, Enter 다음 단계,
      1 2 3 탭, [ ] 일자, h 완료 숨김, b 그래프 글자, q 종료
  마우스: 탭·서버 줄·일자 줄·◀▶·아래 키 안내 누르기, 휠
  점검 1회만:  /root/srv_handover-demo/srv_handover_os8 check

[접속되는 서버 바꾸기]  데모는 가짜 gossh 를 쓰며 실제 서버에 접속하지 않는다.
  vi /root/srv_handover-demo/up.txt       접속되는 hostname 을 한 줄에 하나씩
  vi /root/srv_handover-demo/ht_on.txt    HT 가 ON 인 hostname
  vi /root/srv_handover-demo/delay.txt    점검이 걸리는 시간(초)
  바꾼 뒤 화면에서 r 을 누르면 반영된다.
  목록은 servers.txt 를 고치면 화면에 2초 안에 반영된다.

[두 사람 시험]  터미널 2개로 서버에 접속해 둘 다 같은 시작 명령을 실행한다.
  1) 한쪽에서 r  -> 다른 쪽에 "점검 중" 표시. 그때 다른 쪽에서 r 을 누르면 거절된다.
  2) 한쪽에서 m (메모 입력 창을 연 채로 둔다) -> 다른 쪽에 "수정 중" 표시,
     같은 서버의 m 은 거절된다.
  3) 한쪽에서 저장하면 다른 쪽 화면에 바로 바뀐다.

[처음 상태로]  화면을 모두 q 로 닫은 뒤
  /root/srv_handover-demo/demo.sh
  (가장 최근에 빌드한 바이너리도 다시 설치한다. 날짜는 실행한 날 기준이다.)

[삭제]
  rm -rf /root/srv_handover-demo

[주의]
  데모 폴더에서 "srv_handover_os8 cron install" 을 실행하지 않는다. root 의 실제 crontab 에 등록된다.
  (실수로 등록했으면: /root/srv_handover-demo/srv_handover_os8 cron remove)
  cron 을 등록하지 않았으므로, 데모를 만든 뒤 08:00 14:00 16:30(한국 시간)이 지나면
  "점검 누락" 경고가 나올 수 있다. 정상 동작이다.
