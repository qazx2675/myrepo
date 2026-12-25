//go:build !acctonly && !hwonly
// +build !acctonly,!hwonly

package main

const (
	rfConfCmd   = "bash bios.sh rf-conf"
	rfConfUsage = `사용법: bash bios.sh rf-conf [-conf bios.conf]
  관리자 계정 파일(rf.conf)을 메뉴에서 고릅니다. bios.sh, auth_info, cron 이 고른 파일만 씁니다.
  -conf <파일>   설정 파일 (기본 bios.conf). 고른 파일을 여기의 rf_conf 줄에 저장합니다
  -path          지금 쓰는 파일 경로만 출력 (묻지 않음)
`
)
