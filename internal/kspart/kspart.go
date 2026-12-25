// Package kspart 는 kspart 의 입력 파서(호스트 파일, df -h, swap, blacklist), kickstart·PXE 재작성,
// PXE 서버 작업(스캔, 적용, 되돌리기)이다. 화면은 여기에 두지 않는다.
//
// PXE 서버와의 연결은 remote.go 의 Runner 뒤에만 있다. 나머지 파서와 재작성은 순수 함수다.
package kspart

// Part 는 파티션 표의 한 행이다. kickstart 재작성이 이 값으로 part 줄을 만든다.
type Part struct {
	Mount   string // 마운트 위치
	SizeMiB int64  // 크기(MiB). Rest 이면 참고용이며 쓰지 않는다
	Rest    bool   // 남은 공간 전부(--size=1 --grow). 표에서 한 행만 true
	Disk    string // 디스크 이름(sda, nvme0n1). --ondisk 값
}
