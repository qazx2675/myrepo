//go:build !linux

package config

import "errors"

// 수동 입력과 저장은 Linux 관리 서버에서만 지원합니다.

var errUnsupported = errors.New("이 OS 에서는 수동 입력을 지원하지 않습니다")

func ReadForInput(string) (*Config, error) { return nil, errUnsupported }

func CheckWritable(string) error { return errUnsupported }

func (d Draft) Save(string) (backup, warn string, err error) { return "", "", errUnsupported }

func (d Draft) WriteOnce(_, _ string) error { return errUnsupported }

func ErrorText(err error) string { return err.Error() }
