//go:build go1.22 && !go1.27

// Go 1.22+ 는 기본 TLS 암호스위트에서 RSA 키교환을 제외하므로,
// 구형 HPE iLO 5 펌웨어 호환을 위해 tlsrsakex=1 을 활성화한다.
//go:debug tlsrsakex=1

package main
