package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// HPE iLO4 처럼 끝 "/" 없는 요청에 모두 308 을 주는 BMC 에서 점검·계정 생성이 끝까지 되어야 한다.
func TestAccountCreateSlashRedirect(t *testing.T) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, &mockbmc.AccountOptions{}
		o.SlashRedirect = true
	})
	env := acctEnvFor(t, "hpe")
	hs := env.probeCreateAll(acctTarget(t, s))
	if hs[0].Status != acctNeedCreate {
		t.Fatalf("점검 %s (%s)", hs[0].Status, hs[0].Detail)
	}
	env.createGroup(hs)
	if hs[0].Status != acctCreated {
		t.Fatalf("생성 %s (%s)", hs[0].Status, hs[0].Detail)
	}
}

// POST 는 끝 "/" 만 다른 같은 호스트일 때만 따라간다. 다른 호스트·다른 경로로는 본문을 보내지 않는다.
func TestPostRedirectSlashOnly(t *testing.T) {
	for name, loc := range map[string]string{"other-host": "https://evil.example/redfish/v1/SessionService/Sessions/", "other-path": "/redfish/v1/Sessions"} {
		n := 0
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n++
			w.Header().Set("Location", loc)
			w.WriteHeader(http.StatusPermanentRedirect)
		}))
		c := NewClient(ClientOpts{BaseURL: srv.URL, User: "u", Pass: "p", Insecure: true, Gap: -1})
		err := c.login()
		c.Close()
		srv.Close()
		if rfStatus(t, err) != StatusHTTPError || n != 1 || !strings.Contains(err.Error(), loc) {
			t.Errorf("%s: 요청 %d회 err=%v", name, n, err)
		}
	}
}

// Location 이 절대 URL 이고 기본 포트 :443 을 붙여 와도 같은 호스트다.
func TestRedirectDefaultPort(t *testing.T) {
	c := NewClient(ClientOpts{BaseURL: "https://10.0.0.1", User: "u", Pass: "p", Insecure: true})
	for loc, ok := range map[string]bool{"https://10.0.0.1/redfish/v1/": true, "https://10.0.0.1:443/redfish/v1/": true, "https://10.0.0.1:8443/redfish/v1/": false, "http://10.0.0.1:443/redfish/v1/": false} {
		if _, got := c.redirectTarget(loc); got != ok {
			t.Errorf("%s: %t, 기대 %t", loc, got, ok)
		}
	}
}
