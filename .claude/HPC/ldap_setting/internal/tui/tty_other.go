//go:build !linux

package tui

import "errors"

// 수동 입력 화면은 Linux 관리 서버에서만 지원합니다.

// TTY 는 이 프로세스의 제어 터미널입니다.
type TTY struct{}

func Open() (*TTY, error) {
	return nil, errors.New("이 OS 에서는 수동 입력을 지원하지 않습니다")
}

func (t *TTY) Close() {}

func Run(*TTY, *Model, Backend, bool) (Action, error) {
	return ActCancel, errors.New("이 OS 에서는 수동 입력을 지원하지 않습니다")
}
