package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	defaultConcurrency = 200
	autofsSafeCap      = 200

	sizeTierSmallMax  = 1 << 20         // 1MB
	sizeTierMediumMax = 50 << 20        // 50MB
	sizeTierLargeMax  = 500 << 20       // 500MB
	capTierSmall      = 200             // < 1MB
	capTierMedium     = 50              // 1MB ~ <50MB
	capTierLarge      = 10              // 50MB ~ <500MB
	capTierHuge       = 3               // >= 500MB
)

var autofsUserPathRegex = regexp.MustCompile(`(^|[\s"']|/)/user(/|$)`)

// calcEffectiveConcurrency는 총 전송 용량과 로컬 /user/ 경로 여부를 바탕으로
// 안전한 동시 접속 수를 결정한다. -cf > 0 이면 모든 자동 제한을 무시한다.
func calcEffectiveConcurrency(requested, force int, totalBytes int64, localSources []string) (effective int, notice string) {
	if force > 0 {
		return force, ""
	}
	if requested <= 0 {
		requested = defaultConcurrency
	}

	var capLimit int
	var tierLabel string
	switch {
	case totalBytes < sizeTierSmallMax:
		capLimit = capTierSmall
		tierLabel = "1MB 미만"
	case totalBytes < sizeTierMediumMax:
		capLimit = capTierMedium
		tierLabel = "1MB~50MB 미만"
	case totalBytes < sizeTierLargeMax:
		capLimit = capTierLarge
		tierLabel = "50MB~500MB 미만"
	default:
		capLimit = capTierHuge
		tierLabel = "500MB 이상 대용량"
	}

	hasLocalAutofs := false
	for _, src := range localSources {
		slashed := filepath.ToSlash(src)
		if strings.HasPrefix(slashed, "/user/") || slashed == "/user" {
			hasLocalAutofs = true
			break
		}
	}
	if hasLocalAutofs && capLimit > autofsSafeCap {
		capLimit = autofsSafeCap
	}

	if requested > capLimit {
		effective = capLimit
		if hasLocalAutofs && totalBytes < sizeTierSmallMax {
			notice = fmt.Sprintf("[안전장치] 로컬 원본에 \"/user/\" 경로가 감지되어 동시 전송 수를 %d대로 제한합니다. (원래 지정값: -c %d, 강제 지정: -cf <숫자>)", effective, requested)
		} else {
			notice = fmt.Sprintf("[안전장치] 전송 용량(%s, %s)에 따라 동시 전송 수를 %d대로 자동 제한합니다. (원래 지정값: -c %d, 강제 지정: -cf <숫자>)", formatBytes(totalBytes), tierLabel, effective, requested)
		}
		return effective, notice
	}
	return requested, ""
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2fGB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.2fMB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%dB", b)
	}
}
