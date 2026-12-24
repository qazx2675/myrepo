//go:build acctonly

package main

// 계정 전용 배포판(dist/): account 와 encrypt 만 있습니다. BIOS 점검·설정 코드는 여기서 부르지 않으므로
// 링커가 바이너리에서 뺍니다 (dist/make_dist.sh 가 확인).

const mainUsage = `사용법 (계정 전용 배포판):
  biostool account create|change|verify|fix [옵션]  계정 생성 / 비밀번호 변경 / 로그인 확인 / 조치 (biostool account -h)
  biostool encrypt [-key key.bin] [-out pass.enc]   표준입력의 비밀번호를 암호화 (bash encrypt.sh)
  biostool encrypt -rf <벤더>|host:<호스트> [-key key.bin] [-out rf.enc]
                                                    관리자 계정 비밀번호를 rf.enc 의 그 항목에만 저장 (bash encrypt.sh rf | rf-host)
`

func dispatch(cmd string, args []string) (known bool, err error) {
	switch cmd {
	case "account":
		return true, cmdAccount(args)
	case "encrypt":
		return true, cmdEncrypt(args)
	}
	return false, nil
}
