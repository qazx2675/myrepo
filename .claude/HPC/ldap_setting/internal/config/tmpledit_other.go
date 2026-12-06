//go:build !linux

package config

import "time"

// 공통 양식 저장은 Linux 관리 서버에서만 지원합니다.
func SaveCommonTemplate(_, _, _ string, _ time.Time) (string, error) { return "", errUnsupported }
