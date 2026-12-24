//go:build acctonly

package main

// 계정 전용 배포판(dist/): account 와 encrypt 만 있습니다. BIOS 점검·설정 코드는 여기서 부르지 않으므로
// 링커가 바이너리에서 뺍니다 (dist/make_dist.sh 가 확인).

const mainUsage = `사용법 (auth_info 의 계정 기능. 보통은 auth_info <명령> 으로 씁니다):
  auth_info create|verify|fix|passwd [옵션]   계정 생성 / 로그인 확인 / 조치 / 비밀번호 변경 (각 명령의 -h)
  auth_info encrypt [2 | rf [벤더] | rf-host [호스트]]   비밀번호를 암호화해 저장
  auth_info rf-conf                          관리자 계정 파일(rf.conf) 보기·바꾸기
`

func dispatch(cmd string, args []string) (known bool, err error) {
	switch cmd {
	case "account":
		return true, cmdAccount(args)
	case "handoff":
		return true, cmdHandoff(args)
	case "encrypt":
		return true, cmdEncrypt(args)
	case "secret-compare":
		return true, cmdSecretCompare(args)
	case "screen":
		return true, cmdScreen(args)
	case "rf-conf":
		return true, cmdRFConf(args)
	}
	return false, nil
}
