//go:build !acctonly && !hwonly

package main

const mainUsage = usageText

// dispatch 는 서브커맨드를 실행합니다. 모르는 이름이면 known=false.
// 계정 전용 배포판(-tags acctonly)은 dispatch_acctonly.go 를 씁니다.
func dispatch(cmd string, args []string) (known bool, err error) {
	switch cmd {
	case "check":
		err = cmdCheck(args)
	case "allcheck":
		err = cmdAllCheck(args)
	case "bios":
		err = cmdBios(args)
	case "dump":
		err = cmdDump(args)
	case "encrypt":
		err = cmdEncrypt(args)
	case "screen":
		err = cmdScreen(args)
	case "rf-conf":
		err = cmdRFConf(args)
	case "ucsm":
		err = cmdUcsm(args)
	case "auth-dir":
		err = cmdAuthDir(args)
	case "profile":
		err = cmdProfile(args)
	case "trs":
		err = cmdTrs(args)
	case "trs-cisco":
		err = cmdTrsCisco(args)
	default:
		return false, nil
	}
	return true, err
}
