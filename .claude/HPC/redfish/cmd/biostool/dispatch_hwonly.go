//go:build hwonly

package main

// 하드웨어 상태 전용 배포판(hwdist/): 읽기만 합니다. BIOS 점검·설정과 계정 명령은 여기서 부르지 않으므로
// 링커가 바이너리에서 뺍니다 (hwdist/make_dist.sh 가 확인).

const mainUsage = hwUsage

func dispatch(cmd string, args []string) (known bool, err error) {
	switch cmd {
	case "hw":
		return true, cmdHW(args)
	case "encrypt": // bios.sh 없이 쓸 때의 비밀번호 저장 (encrypt.sh)
		return true, cmdEncrypt(args)
	case "rf-conf":
		return true, cmdRFConf(args)
	case "screen":
		return true, cmdScreen(args)
	}
	return false, nil
}
