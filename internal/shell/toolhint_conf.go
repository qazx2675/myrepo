package shell

import (
	"path/filepath"
	"strings"
)

// 컨플루언스에 올린 사내 도구의 회색 안내. toolHints 와 달리 hl 로 지정한 것만 안내한다.
// 도구·툴 문서를 새로 넣으면 여기와 toolhint_conf_test.go 의 confDocTools 를 함께 고친다.
//
// 지킬 것: 여기서는 글자열 비교만 한다. 키를 칠 때마다 파일을 stat·read 하면 NFS 가 멈출 때
// 입력이 같이 멈춘다. 도구는 어떤 경우에도 실행하지 않는다.
//
// 표의 키는 파일 이름(basename)이다. VM_setup 과 V2 에 같은 이름이 있으면 V2 옵션을 적었다.

const confDefault = "옵션 없이 실행하면 기본값으로 실행 · 아래 옵션 참고"

// 옵션이 하나도 없는 도구
const confNoOpt = "옵션 없이 실행하면 기본값으로 실행"

// 여러 이름이 같은 안내를 쓰는 것
var (
	confAWX01 = toolHint{usage: confNoOpt, note: "묻는 것: user · nodeinfo 사용 여부", first: "[옵션 없음]", noArgs: true}
	confAWX02 = toolHint{usage: confDefault, note: "묻는 것: user · yml (이어서 invsync·dhcp·pxe 실행)", first: "[user]", opts: []hintOpt{
		{"--all=<yml>", "", "전체에 같은 yml"},
	}}
	confAutoSetup = toolHint{usage: confDefault, screen: true, note: "인자 없이: 상태 보고 (터미널이면 화면)", opts: []hintOpt{
		{"status", "", "상태 보기"},
		{"--plain", "", "화면 없이 표 출력"},
		{"newhost", "", "신규 설치 등록"},
		{"start", "", "데몬 시작"},
		{"stop", "", "데몬 중지"},
		{"restart", "", "데몬 재시작"},
		{"-user", "이름", "user 지정"},
		{"cancel", "jobid", "작업 취소"},
		{"done", "host...", "완료 처리"},
		{"s", "", "요약 화면"},
		{"--admin", "", "관리자 보기"},
		{"snapshot", "", "현재 상태 저장·출력"},
		{"ldap-test", "목록", "LDAP 시험"},
		{"request", "종류", "작업 요청"},
		{"code", "NNNN", "코드 입력"},
		{"probe", "", "stdin 호스트 점검"},
		{"ensure", "", "(cron) 데몬 확인"},
		{"-h", "", "도움말"},
	}}
	confPM = toolHint{usage: "꼭 넣을 값: 호스트파일 (--status 는 생략 가능)", first: "호스트파일", opts: []hintOpt{
		{"--status", "", "진행 상태 보기"},
		{"--stop", "호스트파일", "데몬 중지"},
		{"-c", "설정파일", "설정 파일 지정"},
		{"-f", "", "포그라운드 실행"},
	}}
	confAuth = toolHint{usage: confDefault, screen: true, note: "인자 없이: 최근 결과 화면 (읽기 전용)",
		rec: "create·verify·fix·passwd 는 -dry-run 먼저", opts: []hintOpt{
			{"create", "", "계정 생성"},
			{"verify", "", "로그인 확인"},
			{"fix", "", "남은 서버 조치"},
			{"passwd", "", "user1 비밀번호 변경"},
			{"-dry-run", "", "쓰기 없이 계획만"},
			{"encrypt", "[2|rf]", "비밀번호 암호화"},
			{"rf-conf", "", "관리자 계정 파일"},
			{"hw", "", "하드웨어 상태"},
			{"-J", "경유서버", "SSH 통로로 접속"},
			{"-h", "[명령]", "도움말"},
			{"-user", "파일", "대상 목록"},
			{"-conf", "파일", "설정 파일"},
			{"-w", "파일", "결과 파일 지정"},
			{"-hosts", "파일", "hosts 파일"},
			{"-verify", "", "create: 로그인 확인"},
			{"-user2", "", "user2 도 처리"},
			{"-role", "", "권한도 비교"},
			{"-cron", "", "verify: cron 모드"},
			{"-j", "N", "동시 처리 수 (100)"},
		}}
	confIPEngine = []hintOpt{
		{"-check", "", "바꿀 내용만 보기"},
		{"-rollback", "", "되돌리기"},
		{"-p", "", "SSH 비밀번호 입력"},
		{"-ignore-dns", "", "DNS 확인은 경고만"},
		{"-fix-gateway", "", "옛 GW 도 함께 수정"},
		{"-bond-mode", "모드", "새 bond 모드"},
		{"-config", "파일", "설정 파일"},
		{"-h", "", "도움말"},
		{"-rollback-to", "STAMP", "되돌릴 백업 지정"},
		{"-targets", "파일", "대상 목록 파일"},
		{"-u", "계정", "SSH 계정 (root)"},
		{"-P", "포트", "SSH 포트 (22)"},
		{"-i", "파일", "SSH 키 파일"},
		{"-c", "N", "gossh 동시 접속 수"},
		{"-t", "초", "접속 타임아웃"},
		{"-gossh", "경로", "gossh 경로"},
		{"-remote-path", "경로", "원격 작업 경로"},
		{"-monitor", "", "60초 뒤 진행 화면"},
	}
	// 계정 스크립트: auth_info 의 해당 명령과 같은 옵션 (account.go 가 명령별로 받는 것만)
	confAccCreate = toolHint{usage: confDefault, note: "auth_info create 와 같음 (계정 생성)", rec: "-dry-run 먼저", first: "[-dry-run]", opts: []hintOpt{
		{"-dry-run", "", "쓰기 없이 계획만"},
		{"-verify", "", "로그인까지 확인"},
		{"-user", "파일", "대상 목록"},
		{"-h", "", "도움말"},
		{"-conf", "파일", "설정 파일"},
		{"-ucsm", "", "Cisco UCSM 대상"},
		{"-J", "경유서버", "SSH 통로로 접속"},
		{"-j", "N", "동시 처리 수 (100)"},
	}}
	confAccVerify = toolHint{usage: confDefault, note: "auth_info verify 와 같음 (로그인 확인)", rec: "-dry-run 먼저", first: "[-dry-run]", opts: []hintOpt{
		{"-dry-run", "", "쓰기 없이 계획만"},
		{"-user2", "", "user2 도 확인"},
		{"-role", "", "권한도 비교"},
		{"-h", "", "도움말"},
		{"-cron", "", "cron 모드 (읽기)"},
		{"-cron-line", "", "crontab 줄 출력"},
		{"-window", "HH:MM", "cron 시간창 끝"},
		{"-from", "파일", "todo 파일에서 대상"},
		{"-user", "파일", "대상 목록"},
		{"-J", "경유서버", "SSH 통로로 접속"},
	}}
	confAccFix = toolHint{usage: confDefault, note: "auth_info fix 와 같음 (남은 서버 조치)", rec: "-dry-run 먼저", first: "[-dry-run]", opts: []hintOpt{
		{"-dry-run", "", "쓰기 없이 계획만"},
		{"-user2", "", "user2 도 조치"},
		{"-role", "", "권한도 비교"},
		{"-h", "", "도움말"},
		{"-user", "파일", "대상 목록"},
		{"-J", "경유서버", "SSH 통로로 접속"},
	}}
)

var confHints = map[string]toolHint{
	// awx_script
	"01.AWX_nodeinfo_V2.sh": confAWX01,
	"02.source_dhcp_pxe.sh": confAWX02,

	// auto_setup
	"auto_setup": confAutoSetup,
	"os6_truble.sh": {usage: confDefault, note: "os6_mgmt 경유 문제 점검 (읽기 전용)", first: "[conf 경로]", opts: []hintOpt{
		{"-t", "호스트", "gossh 시험 대상"},
		{"-p", "N", "병렬 접속 시험 (8)"},
		{"-h", "", "도움말"},
	}},

	// pm_monitor
	"install_mn":     confPM,
	"install_mn.sh":  confPM,
	"install_mn_os8": confPM,

	// setup_check
	"new_setup.sh": {usage: "꼭 넣을 값: 호스트파일 (-run 은 설정 변경·부하 실행)", first: "호스트파일", opts: []hintOpt{
		{"-c", "설정파일", "설정 파일 지정"},
		{"-er", "장애목록", "비고 열 장애 사유"},
		{"-std", "정상값", "커널·H/T 비교"},
		{"-doctor", "", "읽기 전용 점검"},
		{"-run", "", "설정 수정까지 자동"},
		{"-new", "", "-run 상태 새로"},
		{"-auto", "", "-run 무인 진행"},
		{"-user", "이름", "-run 의 user"},
		{"-host", "호스트", "-doctor: 한 대만"},
		{"-check", "", "-doctor -host 점검"},
		{"-h", "", "도움말"},
	}},
	"troubleshoot.sh": {usage: confDefault, note: "new_setup 읽기 전용 진단", first: "[호스트파일]", opts: []hintOpt{
		{"-c", "설정파일", "설정 파일 지정"},
		{"-host", "호스트", "한 대만 점검"},
		{"-check", "", "config_check 점검도"},
		{"-user", "이름", "user 지정"},
		{"-h", "", "도움말"},
	}},

	// gpu_install
	"gpu_install.sh": {usage: "꼭 넣을 값: autofs 경로 (스크립트에 비었을 때) · user 를 묻습니다",
		first: "[list파일] [autofs경로]", opts: []hintOpt{
			{"-p", "N", "동시 대수 (100)"},
			{"--skip-dcgm", "", "DCGM 설치 안 함"},
			{"-h", "", "도움말"},
		}},

	// config_check
	"config_check.sh": {usage: confDefault, note: "묻는 것: user · 진행과 수정 여부", first: "[-auto-check]", opts: []hintOpt{
		{"-auto-check", "user 파일", "무인 점검만 (읽기)"},
		{"-auto", "user 파일", "무인 점검+수정"},
	}},

	// OS 환경설정 체크
	"os_check_final_annotated.sh": {usage: confDefault, note: "묻는 것: 진행 여부 (select_user 를 채워야 동작)",
		first: "[-auto-check]", opts: []hintOpt{
			{"-auto-check", "user 파일", "무인 점검만"},
			{"-auto", "user 파일", "무인 실행"},
		}},

	// GPU 체크스크립트
	"check-gpu-power-limit.sh": {usage: confNoOpt, note: "GPU 전력 제한·서비스 상태 점검 (읽기 전용)", first: "[옵션 없음]", noArgs: true},

	// ldap_check
	"ldap_check.sh": {usage: confNoOpt, note: "이 서버의 LDAP 설정 점검 (읽기 전용)", first: "[옵션 없음]", noArgs: true},

	// RHEL log check
	"health_check.sh": {usage: confDefault, note: "묻는 것: user 선택과 질문 몇 개", first: "[옵션]", opts: []hintOpt{
		{"-y", "", "질문 없이 실행"},
		{"--hosts", "파일", "대상 목록"},
		{"hw", "", "하드웨어 상태만"},
		{"--hw", "", "이어서 hw_info"},
		{"--from", "날짜", "sar 시작일"},
		{"--to", "날짜", "sar 종료일"},
		{"--threshold", "%", "경보 임계값 (90)"},
		{"--no-sar", "", "sar 점검 생략"},
		{"--out", "파일", "리포트 저장 경로"},
		{"--config", "파일", "설정 JSON"},
		{"--gossh", "경로", "gossh 경로"},
		{"--color", "모드", "auto·always·never"},
		{"--no-compare", "", "지난 점검 비교 안함"},
		{"-J", "[경유서버]", "BMC 경유 (--hw)"},
		{"-h", "", "도움말"},
	}},

	// stress-test
	"stress_run.sh": {usage: "꼭 넣을 값: 입력파일 (옵션은 입력파일 뒤에)", first: "입력파일", opts: []hintOpt{
		{"-retry", "N", "미실행 서버 재실행"},
		{"-er", "파일", "장애 목록"},
		{"-conf", "파일", "설정 파일"},
		{"-ignore-offline", "", "접속 실패 서버도"},
	}},
	"stress-test": {usage: "꼭 넣을 값: -hosts 파일", first: "-hosts 파일", opts: []hintOpt{
		{"-hosts", "파일", "입력 파일 (필수)"},
		{"-user", "이름", "user"},
		{"-steps", "a|b|ab", "cpu · stress"},
		{"-end", "y,m,d,h,min", "stress 종료 시각"},
		{"-batch", "", "질문 없이"},
		{"-inspect", "", "AWX 설정 점검(읽기)"},
		{"-retry", "N", "미실행 서버 재실행"},
		{"-er", "파일", "장애 목록"},
		{"-conf", "파일", "설정 파일"},
		{"-ignore-offline", "", "접속 실패 서버도"},
		{"-yaml-state", "", "인벤토리 yml 보기"},
		{"-h", "", "도움말"},
	}},

	// 조사 (survey)
	"run_survey.sh": {usage: confDefault, note: "conf/conf.toml 필요", first: "[--debug]", opts: []hintOpt{
		{"--debug", "", "상세 로그·폴더 보존"},
		{"-d", "", "--debug 와 같음"},
	}},
	"survey": {usage: "옵션 없음 · 실행하면 바로 전체 조사 (-h 를 붙여도 조사 시작)", first: "[옵션 없음]", noArgs: true},

	// ip_change
	"ip_change.sh": {usage: confDefault, note: "묻는 것: 계정 선택 · 적용 여부 (y/N)", first: "[-check]",
		rec: "-check 로 바꿀 내용 먼저 보기", opts: confIPEngine},
	"ip-change-engine_os8": {usage: "꼭 넣을 값: 목록파일", first: "목록파일",
		rec: "-check 로 바꿀 내용 먼저 보기", opts: confIPEngine},
	"run_ip_change.sh": {usage: confDefault, note: "select_user_context 를 채워야 동작", first: "[-check]",
		rec: "-check 로 바꿀 내용 먼저 보기", opts: []hintOpt{
			{"-check", "", "바꿀 내용만 보기"},
			{"-p", "", "SSH 비밀번호 입력"},
			{"-ignore-dns", "", "DNS 확인은 경고만"},
			{"-fix-gateway", "", "옛 GW 도 함께 수정"},
			{"-bond-mode", "모드", "새 bond 모드"},
			{"-config", "파일", "설정 파일"},
			{"-h", "", "도움말"},
		}},

	// ldap_setting
	"ldap_change.sh": {usage: confDefault, note: "묻는 것: 대상 확인 · 인프라 · 재시작 여부", first: "[-check]", opts: []hintOpt{
		{"-check", "", "일치 점검만"},
		{"-rollback", "", "최근 백업으로 복원"},
		{"-hosts", "파일", "대상 목록 지정"},
		{"-p", "", "SSH 비밀번호 입력"},
		{"--preview", "인프라", "설정 미리보기"},
		{"--import-base", "el8 el7", "표준 설정 가져오기"},
		{"-h", "[주제]", "도움말"},
	}},
	"add_infra_from_ldapconf.sh": {usage: "꼭 넣을 값: 인프라이름 · ldap.conf 경로 [conf 경로]", first: "인프라이름 ldap.conf경로", noArgs: true},

	// vm-ip-change
	"vm-ip-change": {usage: "옵션 없이 실행하면 확인 없이 바로 IP 변경 (vcenter.txt·list.txt)",
		note: "환경변수 4개 필요: VC_USER·VC_PASSWORD·GUEST_USER·GUEST_PASSWORD", first: "[-vcenter 파일]", opts: []hintOpt{
			{"-vcenter", "파일", "vCenter 목록"},
			{"-list", "파일", "호스트/새 IP 목록"},
			{"-h", "", "도움말"},
		}},

	// redfish
	"bios.sh": {usage: confDefault, screen: true, note: "대상 입력·프로파일 선택은 화면에서", opts: []hintOpt{
		{"-plain", "", "화면 없이 점검"},
		{"-profile", "이름", "프로파일 지정"},
		{"-user", "파일", "대상 목록"},
		{"-J", "경유서버", "SSH 통로로 접속"},
		{"-auto-check", "user 파일", "무인 점검"},
		{"-h", "[주제]", "도움말"},
		{"-ref", "hostname", "전체 비교 기준서버"},
		{"-diff", "파일", "비교 기준 목록"},
		{"-ignore", "파일", "비교 제외 속성"},
		{"-ref-json", "파일", "비교 기준 JSON"},
		{"-user2", "", "user2 계정도 확인"},
		{"-role", "", "user2 권한 비교"},
		{"-auto", "user 파일", "무인 점검(postapply)"},
		{"-conf", "파일", "설정 파일"},
		{"-hosts", "파일", "이름 해석 hosts"},
		{"-user-xml", "파일", "Cisco XML 대상"},
		{"-from-dump", "폴더", "덤프로 점검"},
		{"trs", "", "BMC 접속 진단"},
		{"trs-cisco", "", "Cisco 접속 진단"},
		{"dump", "대상", "사전조사 덤프"},
		{"export", "비교서버", "BIOS 값 JSON"},
		{"ucsm", "", "Cisco UCSM 점검"},
		{"check", "", "옛 점검(재시도)"},
		{"allcheck", "", "옛 전체 비교"},
		{"encrypt", "[2|rf]", "비밀번호 암호화"},
		{"rf-conf", "", "관리자 계정 파일"},
		{"profile", "add", "프로파일 행 추가"},
		{"hw", "", "hw_info 하드웨어"},
		{"update", "[ZIP]", "설치 폴더 갱신"},
		{"korean", "", "한글 화면 선택"},
	}},
	"trs.sh": {usage: confDefault, note: "BMC 접속 장애 진단 (읽기 전용) · user.txt", first: "[-targets IP]", opts: []hintOpt{
		{"-targets", "IP", "대상 직접 지정"},
		{"-user", "파일", "대상 목록"},
		{"-path", "경로", "추가 GET 경로"},
		{"-J", "경유서버", "SSH 통로로 접속"},
		{"-conf", "파일", "설정 파일"},
		{"-hosts", "파일", "hosts 파일"},
		{"-rf-conf", "파일", "관리자 계정 파일"},
	}},
	"trs_cisco.sh": {usage: confDefault, note: "Cisco 조사 장애 진단 (읽기 전용) · user.txt", first: "[-targets IP]", opts: []hintOpt{
		{"-targets", "IP", "대상 직접 지정"},
		{"-J", "경유서버", "SSH 통로로 접속"},
	}},
	"xml.sh": {usage: "옵션 없이 실행하면 user.txt 전체를 덤프", note: "사전조사 덤프 (결과는 JSON)", first: "[대상...]"},
	"bios_export.sh": {usage: "꼭 넣을 값: 비교서버 (대상 없으면 user.txt) · 읽기 전용", first: "비교서버 [대상...]", opts: []hintOpt{
		{"-conf", "파일", "설정 파일"},
	}},
	"ucsm_check.sh": {usage: confDefault, note: "Cisco UCSM BIOS 점검 (읽기 전용) · user.txt", first: "[-user 파일]", opts: []hintOpt{
		{"-user", "파일", "대상 목록"},
		{"-list-max", "N", "나열할 호스트 수"},
	}},
	"bios_check.sh": {usage: confDefault, note: "프로파일을 번호 메뉴로 묻습니다", first: "[--profile 이름]", opts: []hintOpt{
		{"--profile", "이름", "메뉴 생략"},
		{"-no-prompt", "", "묻지 않고 목록만"},
	}},
	"all_bios_check.sh": {usage: confDefault, note: "터미널이면 bios.sh 화면으로 넘어감", first: "[-ref 비교서버]", opts: []hintOpt{
		{"-ref", "비교서버", "기준서버와 비교"},
		{"-user", "파일", "대상 목록"},
	}},

	// auth_info
	"auth_info":              confAuth,
	"auth_info.sh":           confAuth,
	"account_create.sh":      confAccCreate,
	"account_verify.sh":      confAccVerify,
	"account_fix_crontab.sh": confAccFix,
	"encrypt.sh": {usage: confDefault, note: "인자 없으면 user 비밀번호 -> pass.enc", first: "[2 | rf]", opts: []hintOpt{
		{"2", "", "user2 비밀번호"},
		{"rf", "벤더", "2순위 계정(rf.conf)"},
		{"-h", "", "도움말"},
	}},

	// V2
	"vm_setup.sh": {usage: confDefault, note: "묻는 것: user · vCenter · OS/인프라", first: "[-n]",
		rec: "-n 으로 계획 먼저 보기", opts: []hintOpt{
			{"-n", "", "계획만 보기 (변경X)"},
			{"-u", "user", "작업 이름"},
			{"-v", "vCenter", "vCenter"},
			{"-h", "", "도움말"},
			{"-id", "계정", "vCenter 계정"},
			{"-s", "폴더", "SPEC_DIR"},
			{"-w", "vswitch", "대상 가상 스위치"},
			{"-c", "N", "동시 처리 수"},
			{"-del_affinity", "", "affinity 삭제 실행"},
			{"-del_lpage", "", "lpage 삭제 실행"},
		}},
	"passwd_update.sh": {usage: confDefault, note: "저장 비밀번호 갱신 (V2)", first: "[-esxi]", opts: []hintOpt{
		{"-esxi", "", "ESXi 암호"},
		{"-vcenter", "", "vCenter 암호"},
		{"-list", "", "저장 목록"},
		{"-h", "", "도움말"},
	}},
	"01.vm_setting_check_insert.sh": {usage: confDefault, note: "묻는 것: user (-u 로 지정 가능)", first: "[-u user]", opts: []hintOpt{
		{"-u", "user", "대상 user"},
		{"-fix", "", "실패 항목 수정"},
		{"-id", "계정", "vCenter 계정"},
		{"-specFolder", "폴더", "스펙 폴더"},
		{"-expectNoLpage", "", "lpage 없음 기대"},
		{"-expectNoAffinity", "", "affinity 없음 기대"},
	}},
	"vm-param-check": {usage: confDefault, note: "VM 설정 점검 (-fix 는 수정)", first: "[옵션]", opts: []hintOpt{
		{"-f", "파일", "대상 지정"},
		{"-onlyFail", "", "실패만 출력"},
		{"-fix", "", "실패 항목 수정"},
		{"-h", "", "도움말"},
		{"-specFolder", "폴더", "스펙 폴더"},
		{"-vcenterList", "파일", "vCenter 목록"},
		{"-ht", "on|off", "HT 상태"},
		{"-expectNoLpage", "", "lpage 없음 기대"},
	}},
	"result_cleanup.sh": {usage: "옵션 없음 · 실행하면 바로 결과 파일 삭제 (-h 도 삭제)",
		note: "삭제 없이 보기: 환경변수 DRY_RUN=1", first: "[옵션 없음]", noArgs: true},
	"vswitch_pgname.sh": {usage: "꼭 넣을 값: vswitch_<user>.txt (파일을 바꾸고 .bak 남김)", first: "vswitch_user.txt", noArgs: true},

	// VM_setup 개별 도구 (V2 판 옵션)
	"affinity_setting": confVC(
		hintOpt{"-worklistFile", "파일", "작업 목록"}, hintOpt{"-vm_cnt", "N", "호스트당 VM 수"},
		hintOpt{"-affinityFile01", "파일", "ev01 affinity"},
		hintOpt{"-affinityFile02", "파일", "ev02 affinity"}, hintOpt{"-affinityFile03", "파일", "ev03 affinity"}, hintOpt{"-ht", "ON|OFF", "H/T 모드"},
		hintOpt{"-concurrency", "N", "동시 처리 수"}, hintOpt{"-del_affinity", "", "affinity 삭제"},
		hintOpt{"-del_affinity_evs", "목록", "삭제할 ev 지정"}),
	"license_assign": confVC(hintOpt{"-worklistFile", "파일", "작업 목록"}),
	"lpage_setting": {usage: "꼭 넣을 값: -vcTargetIP · -ev01Cores·Sockets (삭제 때는 제외)", first: "-vcTargetIP IP", opts: []hintOpt{
		{"-vcTargetIP", "IP", "vCenter IP (필수)"},
		{"-ev01Cores", "N", "ev01 코어 수"},
		{"-ev01Sockets", "N", "ev01 소켓 수"},
		{"-ev01Numa", "N", "ev01 NUMA 수"},
		{"-worklistFile", "파일", "작업 목록"},
		{"-del_lpage", "", "lpage 삭제"},
		{"-del_lpage_evs", "목록", "삭제할 ev 지정"},
		{"-applyTopology", "true|false", "CPU 토폴로지 적용"},
		{"-concurrency", "N", "동시 처리 수"},
		{"-id", "계정", "vCenter 계정"},
		{"-h", "", "도움말"},
	}},
	"mac_info": {usage: "꼭 넣을 값: -vcTargetIP · -arg1 · -argInt · -argStr", first: "-vcTargetIP IP", opts: []hintOpt{
		{"-vcTargetIP", "IP", "vCenter IP (필수)"},
		{"-arg1", "문자", "배포 인자1 (필수)"},
		{"-argInt", "N", "정수 인자 (필수)"},
		{"-argStr", "문자", "문자 인자 (필수)"},
		{"-worklistFile", "파일", "작업 목록"},
		{"-id", "계정", "vCenter 계정"},
	}},
	// VM_setup 판은 -h 를 붙여도 바로 호스트 등록을 시작하므로 -h 를 안내하지 않는다
	"main_conn": {usage: "꼭 넣을 값: -vcTargetIP (V2 판 기준)", note: "주의: VM_setup 판은 옵션과 상관없이 바로 호스트 등록", first: "-vcTargetIP IP", opts: []hintOpt{
		{"-vcTargetIP", "IP", "vCenter IP (필수)"},
		{"-worklistFile", "파일", "작업 목록"},
		{"-folderName", "이름", "폴더 이름"},
		{"-datacenter", "이름", "데이터센터"},
		{"-domain", "값", "도메인"},
		{"-concurrency", "N", "동시 처리 수"},
		{"-id", "계정", "vCenter 계정"},
	}},
	"numa_preferht_setting": {usage: "꼭 넣을 값: -vc vCenterIP", first: "-vc IP", opts: []hintOpt{
		{"-vc", "IP", "vCenter IP (필수)"},
		{"-f", "파일", "VM 이름 목록"},
		{"-concurrency", "N", "동시 처리 수"},
		{"-id", "계정", "vCenter 계정"},
		{"-h", "", "도움말"},
	}},
	"tag_setting": confVC(
		hintOpt{"-hostListFile", "파일", "BM 목록"}, hintOpt{"-vmCount", "N", "BM당 VM 수"},
		hintOpt{"-deptNames", "목록", "DEPT_NAME 값"}, hintOpt{"-purposes", "목록", "PURPOSE 값"},
		hintOpt{"-vmTypes", "목록", "VM_TYPE 값"}),
	"vm-param-fix": {usage: "꼭 넣을 값: -checkResult CSV", first: "-checkResult CSV", opts: []hintOpt{
		{"-checkResult", "CSV", "체크 CSV (필수)"},
		{"-vcTargetIP", "IP", "vCenter IP"},
		{"-out", "파일", "재검증 CSV"},
		{"-h", "", "도움말"},
		{"-id", "계정", "vCenter 계정"},
		{"-workDir", "폴더", "worklist 저장"},
		{"-affinityFile", "파일", "affinity 기대값"},
		{"-affinityTool", "경로", "affinity 도구"},
		{"-lpageTool", "경로", "lpage 도구"},
		{"-powerTool", "경로", "power 도구"},
		{"-recheckTool", "경로", "재검증 도구"},
	}},
	"vm_create": confVC(
		hintOpt{"-worklistFile", "파일", "작업 목록"}, hintOpt{"-vmCount", "N", "VM 개수"},
		hintOpt{"-mapFile", "파일", "네트워크 매핑"}, hintOpt{"-firmware", "bios|efi", "펌웨어"},
		hintOpt{"-guestId", "ID", "게스트 OS"}, hintOpt{"-datacenter", "이름", "데이터센터"},
		hintOpt{"-prepConcurrency", "N", "사전조사 동시 수"}, hintOpt{"-taskConcurrency", "N", "작업 동시 수"}),
	"vswitch_setting": confVC(
		hintOpt{"-worklistFile", "파일", "작업 목록"}, hintOpt{"-targetVSwitch", "이름", "대상 vSwitch"},
		hintOpt{"-concurrency", "N", "동시 처리 수"}),
	"nic_assign":      confVC(hintOpt{"-mapFile", "파일", "NIC 매핑"}, hintOpt{"-concurrency", "N", "동시 처리 수"}),
	"pci_passthrough": confVC(hintOpt{"-worklistFile", "파일", "작업 목록"}, hintOpt{"-mmioSizeGB", "GB", "MMIO 크기"}, hintOpt{"-concurrency", "N", "동시 처리 수"}),
	"power_setting":   confVC(hintOpt{"-worklistFile", "파일", "작업 목록"}, hintOpt{"-concurrency", "N", "동시 처리 수"}),

	// dirmap
	"dirmap.sh": {usage: confDefault + " (깊이 2)", first: "[경로] [깊이] [제외패턴]", opts: []hintOpt{
		{"<경로>", "", "탐색할 폴더"},
		{"<깊이>", "", "탐색 깊이"},
		{"<제외패턴>", "", "제외 폴더 정규식"},
	}},
}

// confVC 는 -vcTargetIP 가 꼭 필요한 vCenter 도구의 안내를 만든다.
func confVC(opts ...hintOpt) toolHint {
	all := append([]hintOpt{{"-vcTargetIP", "IP", "vCenter IP (필수)"}}, opts...)
	all = append(all, hintOpt{"-id", "계정", "vCenter 계정"}, hintOpt{"-h", "", "도움말"})
	return toolHint{usage: "꼭 넣을 값: -vcTargetIP (비밀번호는 VC_PASSWORD)", first: "-vcTargetIP IP", opts: all}
}

// confScript 는 줄에서 실행 대상 낱말을 찾는다. "bash [플래그] 스크립트 ..." 또는 "실행파일 ...".
// words[0] 은 대상 낱말 그대로이고 뒤는 그 인자다.
func confScript(words []string) []string {
	if words[0] != "bash" && words[0] != "sh" {
		return words
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "--":
			if i+1 < len(words) {
				return words[i+1:]
			}
			return nil
		case w == "--rcfile" || w == "--init-file":
			i++
		case strings.HasPrefix(w, "--"):
		case len(w) > 1 && (w[0] == '-' || w[0] == '+'):
			// -c 는 뒤가 명령 글자열, -s 는 표준입력 실행이라 스크립트 인자가 아니다
			if w[0] == '-' && strings.ContainsAny(w, "cs") {
				return nil
			}
			if last := w[len(w)-1]; last == 'o' || last == 'O' {
				i++ // -o pipefail
			}
		default:
			return words[i:]
		}
	}
	return nil
}

// hlDesignated 는 친 낱말이 hl 로 지정한 대상인지 본다. 글자열만 비교한다 (stat 하지 않음).
func (s *Session) hlDesignated(word string) bool {
	if len(s.hlEntries) == 0 || strings.HasSuffix(word, "/") {
		return false
	}
	slash := strings.ContainsRune(word, '/')
	p := s.expandTilde(word)
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.shellCwd(), p) // shellCwd 는 /proc 링크 읽기라 NFS 를 건드리지 않는다
	}
	p = filepath.Clean(p)
	for _, e := range s.hlEntries {
		if e.cmd != "" {
			if !slash && e.cmd == word {
				return true
			}
		} else if e.path == p {
			return true
		}
	}
	return false
}

// confLookup 은 hl 로 지정한 사내 도구의 안내를 찾는다. words[0] 은 파일 이름이다.
func (s *Session) confLookup(line string) (t toolHint, words []string, spaced, ok bool) {
	if len(s.hlEntries) == 0 || strings.ContainsAny(line, "|;&<>`\"'") {
		return
	}
	f := strings.Fields(line)
	if len(f) == 0 {
		return
	}
	if f = confScript(f); len(f) == 0 {
		return
	}
	name := f[0][strings.LastIndexByte(f[0], '/')+1:]
	if t, ok = confHints[name]; !ok {
		return
	}
	if !s.hlDesignated(f[0]) {
		return toolHint{}, nil, false, false
	}
	words = append([]string{name}, f[1:]...)
	spaced = strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t")
	return
}

// anyHint 는 기본 도구 안내를 먼저 보고, 없으면 hl 로 지정한 사내 도구를 본다.
func (s *Session) anyHint(line string) (t toolHint, words []string, spaced, ok bool) {
	if t, words, spaced, ok = hintLookup(line); ok {
		return
	}
	return s.confLookup(line)
}
