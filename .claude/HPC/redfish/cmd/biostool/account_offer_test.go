//go:build acctonly

package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// 점검 → 계정 단계 → 재점검을 한 번에 돌리는 시험용 함수입니다 (실제로는 bios.sh 와 auth_info 가 나눠 함).

// offerAccountCreate 는 check 결과에서 계정이 빠진 호스트를 모아 계정 생성을 제안합니다 (위 1·2·3).
// 대상이 없거나 덤프 읽기면 아무것도 하지 않습니다.
func offerAccountCreate(rc *runContext, run *checkRun, dryRun, noPrompt, stdinOK bool, in *os.File, w io.Writer, o reportOpts) error {
	changed, err := offerAccountCreateP(rc, run, dryRun, noPrompt, newTermPrompter(in, w, stdinOK), o)
	// 바뀐 호스트 전부(user2 만 만든 호스트 포함)를 다시 점검해 원래 결과 파일을 갱신한다 (TUI 는 accountStep 이 TUI 안에서 한다).
	if !dryRun && len(changed) > 0 {
		if rerr := recheckChanged(rc, run, changed, w, o.Color); rerr != nil {
			fmt.Fprintln(w, "경고: 재점검 결과 기록 중 오류: "+rerr.Error())
		}
	}
	return err
}

// checkAndProbe 는 점검한 뒤 auth_info 처럼 user2 가 있는지 계정 목록을 읽어 채웁니다.
func checkAndProbe(rc *runContext, o checkOpts) (*checkRun, error) {
	run, err := doCheck(rc, o)
	if run != nil && rc.Conf.User2 != "" {
		probeHandoffUser2(rc, run.Hosts, 4, io.Discard)
	}
	return run, err
}

// HPE iLO4 처럼 끝 "/" 없는 요청에 모두 308 을 주는 BMC 에서 점검·계정 생성이 끝까지 되어야 한다.
func TestAccountCreateSlashRedirect(t *testing.T) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, &mockbmc.AccountOptions{}
		o.SlashRedirect = true
		o.BadLogin400 = true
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

func TestWriteBriefKeepsMessageID(t *testing.T) {
	c := NewClient(ClientOpts{BaseURL: "https://10.0.0.1", User: "u", Pass: "p", Insecure: true})
	err := c.statusErr(400, "/x", false, []byte(`{"error":{"@Message.ExtendedInfo":[{"MessageId":"iLO.0.10.InvalidPasswordLength"}],"message":"See @Message.ExtendedInfo"}}`))
	// REJECTED 행의 detail 을 만드는 함수도 MessageId 를 남겨야 한다.
	if got := writeBrief(400, err); !strings.HasPrefix(got, "HTTP 400: InvalidPasswordLength | See @Message") {
		t.Errorf("writeBrief: %q", got)
	}
}
