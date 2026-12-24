//go:build !acctonly

package main

import (
	"errors"
)

// noaccount.go — BIOS 용 biostool 에는 계정을 만들거나 바꾸는 코드가 없습니다 (계정은 auth_info 가 함).
// 계정 쓰기 요청은 요청 검사(redfish.go checkAllowed)에서도 막습니다.

// accountBuild 는 계정 기능이 들어 있는 빌드(auth_info_core, -tags acctonly)인지입니다.
const accountBuild = false

var errNoAccount = errors.New("biostool 은 계정을 바꾸지 않습니다 (auth_info 를 쓰십시오)")

func checkAccountRolePatchBody([]byte) ([]byte, error) { return nil, errNoAccount }
func checkAccountCreateBody([]byte) ([]byte, error)    { return nil, errNoAccount }
func checkAccountPatchBody([]byte) ([]byte, error)     { return nil, errNoAccount }
