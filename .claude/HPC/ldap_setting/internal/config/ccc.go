package config

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	// KindCCC 는 CCC 전용 인프라의 kind 값입니다(infra.<이름>.kind = ccc).
	// kind 를 지정하지 않으면(빈 문자열) 일반 인프라입니다.
	KindCCC = "ccc"

	// CCCPlaceholder 는 CCC 인프라의 binddn/bindpw 양식에서 숫자로 바뀔 자리표시자입니다.
	CCCPlaceholder = "{N}"
)

var cccNumberRe = regexp.MustCompile(`^[0-9]{1,3}$`)

// IsCCC 는 이 인프라가 CCC 전용 인프라(kind = ccc)인지 돌려줍니다.
func (in Infra) IsCCC() bool {
	return in.Kind == KindCCC
}

// CheckCCCNumber 는 CCC 실행 시 입력하는 숫자(1~3자리 숫자)가 올바른지 검사합니다.
func CheckCCCNumber(s string) error {
	if !cccNumberRe.MatchString(s) {
		return fmt.Errorf("CCC 숫자는 1~3자리 숫자여야 합니다: %q", s)
	}
	return nil
}

// WithCCCNumber 는 binddn 과 bindpw 의 모든 {N} 을 숫자 n 으로 바꾼 인프라 사본을 돌려줍니다.
// 원본 Infra 는 바꾸지 않습니다. 일반 인프라에 호출하면 오류를 돌려줍니다.
func (in Infra) WithCCCNumber(n string) (Infra, error) {
	if !in.IsCCC() {
		return Infra{}, fmt.Errorf("infra %q: CCC 인프라(kind = ccc)가 아닙니다", in.Name)
	}
	if err := CheckCCCNumber(n); err != nil {
		return Infra{}, err
	}
	if !strings.Contains(in.BindDN, CCCPlaceholder) {
		return Infra{}, fmt.Errorf("infra %q: binddn 에 숫자 자리 %s 가 없습니다", in.Name, CCCPlaceholder)
	}
	in.BindDN = strings.ReplaceAll(in.BindDN, CCCPlaceholder, n)
	in.BindPW = strings.ReplaceAll(in.BindPW, CCCPlaceholder, n)
	return in, nil
}
