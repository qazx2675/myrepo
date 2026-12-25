package kspart

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// SwapMode 는 swap 입력의 뜻이다.
type SwapMode int

const (
	SwapKeep   SwapMode = iota // 빈 입력: 원본 swap 줄 유지
	SwapRemove                 // 0: swap 줄 제거
	SwapSet                    // SizeMiB 로 바꿈
)

// Swap 은 swap 입력을 읽은 결과다. SizeMiB 는 SwapSet 일 때만 0 이 아니다.
type Swap struct {
	Mode    SwapMode
	SizeMiB int64
}

const (
	swapLineMiB = 100 * 1024 // swap 줄 하나의 최대 크기
	swapMaxG    = 64 * 1024  // 오타로 줄이 끝없이 늘지 않게 64T 에서 막는다
)

// ParseSwap 은 크기(16, 16Gi, 1Ti) 또는 free -gh 출력(Swap: 줄)을 읽는다.
// 1G 단위로 반올림하고, 100G 배수에서 2G 이내면 그 배수로 맞춘다.
func ParseSwap(input string) (Swap, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return Swap{Mode: SwapKeep}, nil
	}
	tok := s
	for _, line := range strings.Split(s, "\n") {
		if f := strings.Fields(line); len(f) > 1 && strings.EqualFold(f[0], "Swap:") {
			tok = f[1]
			break
		}
	}
	bad := fmt.Errorf("swap 값을 읽지 못했습니다(예: 16, 16Gi, 1Ti, free -gh 의 Swap: 줄): %q", tok)
	// free 는 swap 이 없으면 0B 로 적는다.
	if tok == "0B" {
		return Swap{Mode: SwapRemove}, nil
	}
	m := sizeRe.FindStringSubmatch(tok)
	if m == nil {
		return Swap{}, bad
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return Swap{}, bad
	}
	if v == 0 {
		return Swap{Mode: SwapRemove}, nil
	}
	switch strings.ToUpper(m[2]) {
	case "M":
		v /= 1024
	case "", "G":
	case "T":
		v *= 1024
	default:
		return Swap{}, bad
	}
	if v > swapMaxG {
		return Swap{}, fmt.Errorf("swap 값이 너무 큽니다: %q", tok)
	}
	g := int64(math.Round(v))
	if g == 0 {
		return Swap{}, fmt.Errorf("swap 값이 1G 보다 작습니다. 제거하려면 0 을 넣으세요: %q", tok)
	}
	if near := (g + 50) / 100 * 100; near >= 100 && g-near <= 2 && near-g <= 2 {
		g = near
	}
	return Swap{Mode: SwapSet, SizeMiB: g * 1024}, nil
}

// SplitSwap 은 전체 크기(MiB)를 100G 이하의 줄 크기로 나눈다.
func SplitSwap(totalMiB int64) []int64 {
	var out []int64
	for ; totalMiB > swapLineMiB; totalMiB -= swapLineMiB {
		out = append(out, swapLineMiB)
	}
	if totalMiB > 0 {
		out = append(out, totalMiB)
	}
	return out
}
