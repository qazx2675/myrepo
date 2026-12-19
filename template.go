// template.go - loop templates and conditions as data. A new template also needs a case in buildParts (loop.go).
package main

const (
	tplCount  = "count"
	tplRange  = "range"
	tplGossh  = "gossh"
	tplHosts  = "hostfile"
	tplValues = "values"
	tplFiles  = "files"
	tplVals   = "vals"
	tplRetry  = "retry"
	tplLines  = "lines"

	condOK     = "ok"
	condFail   = "fail"
	condWord   = "word"
	condNumber = "number"
	condExists = "exists"
	condSkip   = "skip"

	defaultEmpty = "조회실패"
)

// Templates gives the loop templates in screen order.
func Templates() []TemplateDef {
	all := []string{condOK, condFail, condWord, condNumber, condExists, condSkip}
	file := FieldDef{"file", "호스트 파일", "hosts.txt", "서버 이름을 한 줄에 하나씩 적은 파일. node[001-100] 처럼 범위로 적어도 됩니다. node01,node02 처럼 쉼표로 직접 적으면 파일을 만들어 줍니다", true}
	command := func(example, what string) FieldDef {
		return FieldDef{"command", "명령", "", "반복할 명령. {} 자리에 " + what + " 들어갑니다. 예: " + example, true}
	}
	return []TemplateDef{
		{tplCount, "숫자 0..N", "시작 번호부터 끝 번호까지 명령을 반복합니다",
			"0 부터 10 까지 echo {} → 0, 1, 2 ... 10 을 한 줄씩 출력 (11번)",
			[]FieldDef{
				{"start", "시작", "0", "첫 번호. 예: 0", true},
				{"end", "끝", "10", "마지막 번호. 이 번호까지 실행합니다. 예: 10", true},
				command("echo {}", "번호가"),
			}, all},
		{tplRange, "이름 범위", "server01 ~ server50 처럼 번호가 붙은 이름마다 명령을 실행합니다",
			"앞 글자 server, 범위 01-50, 명령 ping -c1 {} → ping -c1 server01 ... server50",
			[]FieldDef{
				{"prefix", "앞 글자", "", "번호 앞에 붙는 글자. 예: server (없으면 비워 둡니다)", false},
				{"range", "범위", "001-050", "시작-끝. 적은 자릿수를 그대로 씁니다. 001-050 은 001, 1-50 은 1 부터입니다", true},
				command("ping -c1 {}", "이름이"),
			}, all},
		{tplGossh, "호스트: gossh로", "각 서버에 접속해서 같은 명령을 실행합니다 (여러 대 동시)",
			"파일 hosts.txt, 명령 uptime → 모든 서버의 uptime 결과",
			[]FieldDef{
				file,
				{"command", "명령", "", "각 서버 안에서 실행할 명령. {} 는 쓰지 않습니다. 예: uptime", true},
				{"group", "결과 묶기", "", "y 를 적으면 결과가 같은 서버끼리 묶어서 보여 줍니다 (gossh -b)", false},
			}, []string{condOK, condFail, condWord, condNumber, condExists}},
		{tplHosts, "호스트: 여기서", "파일의 서버 이름마다 이 서버에서 명령을 실행합니다 (접속하지 않음)",
			"파일 hosts.txt, 명령 nslookup {} → 서버마다 '이름 IP' 한 줄",
			[]FieldDef{
				file,
				command("nslookup {}", "서버 이름이"),
				{"filter", "필터", "", "결과에서 필요한 부분만 남기는 명령. 드래그로 만들면 자동으로 채워집니다. 예: awk '{print $2}' (없으면 비워 둡니다)", false},
				{"output", "출력", "{} <결과>", "한 줄의 모양. {} 는 서버 이름, <결과> 는 명령의 결과입니다. 필터와 출력을 모두 비우면 명령의 출력이 그대로 나옵니다", false},
				{"empty", "없을 때", defaultEmpty, "결과가 없을 때 <결과> 자리에 나오는 글자", false},
			}, all},
		{tplValues, "값 목록", "직접 적은 값마다 명령을 실행합니다",
			"값 web db cache, 명령 systemctl status {} → 서비스 3개의 상태",
			[]FieldDef{
				{"values", "값", "", "띄어쓰기로 나눕니다. 값 안에 공백이 있으면 \"my file\" 처럼 따옴표로 묶습니다. 예: web db cache", false},
				command("systemctl status {}", "값이"),
			}, all},
		{tplFiles, "파일", "이름이 패턴과 맞는 파일마다 명령을 실행합니다",
			"패턴 /var/log/*.log, 명령 wc -l {} → 로그 파일마다 줄 수",
			[]FieldDef{
				{"pattern", "파일 패턴", "", "* 는 아무 글자나 뜻합니다. 패턴은 하나만 적습니다. 예: /var/log/*.log", true},
				command("wc -l {}", "파일 이름이"),
			}, all},
		{tplVals, "드래그한 값", "다른 명령의 결과에서 값을 뽑아 값마다 명령을 실행합니다",
			"값을 뽑을 명령 ps -ef, 필터 awk '/java/{print $2}', 명령 ls -l /proc/{}/cwd",
			[]FieldDef{
				{"source", "값을 뽑을 명령", "", "결과의 한 줄이 값 하나가 됩니다. 예: ps -ef", true},
				{"filter", "필터", "", "결과에서 값만 남기는 명령. 드래그로 만들면 자동으로 채워집니다. 예: awk '/java/{print $2}'", false},
				command("ls -l /proc/{}/cwd", "뽑은 값이"),
			}, all},
		{tplRetry, "재시도", "명령이 성공할 때까지 다시 실행합니다. 정한 횟수가 되면 멈춥니다",
			"최대 5번, 3초 간격, 명령 ping -c1 node01 → 응답이 오면 바로 끝",
			[]FieldDef{
				{"count", "최대 횟수", "5", "이 횟수만큼 실패하면 멈춥니다. 예: 5", true},
				{"delay", "쉬는 시간(초)", "3", "실패한 뒤 다시 하기 전에 쉬는 시간. 예: 3", true},
				command("ping -c1 node01", "몇 번째 시도인지 번호가"),
			}, all},
		{tplLines, "문자열 출력", "번호만 바뀌는 글자를 한 줄씩 출력합니다. 명령은 실행하지 않습니다",
			"글자 server{}, 범위 01-50 → server01 ... server50",
			[]FieldDef{
				{"text", "글자", "server{}", "{} 자리에 번호가 들어갑니다. 예: server{}", true},
				{"range", "범위", "01-50", "시작-끝. 적은 자릿수를 그대로 씁니다. 예: 01-50", true},
			}, nil},
	}
}

// Conds gives the conditions. The command of the template runs if the condition is true.
func Conds() []CondDef {
	check := func(example string) FieldDef {
		return FieldDef{"check", "검사할 명령", "", "조건을 알아볼 때 실행할 명령. {} 를 쓸 수 있습니다. 예: " + example, true}
	}
	other := FieldDef{"else", "아니면", "", "조건이 맞지 않을 때 실행할 명령. 없으면 비워 둡니다. 예: echo \"{} 건너뜀\"", false}
	return []CondDef{
		{condOK, "명령이 성공하면", "검사할 명령이 성공하면 위의 명령을 실행합니다. 예: ping -c1 {} 가 되는 서버만",
			[]FieldDef{check("ping -c1 {}"), other}},
		{condFail, "명령이 실패하면", "검사할 명령이 실패하면 위의 명령을 실행합니다. 예: ping -c1 {} 가 안 되는 서버만",
			[]FieldDef{check("ping -c1 {}"), other}},
		{condWord, "결과에 글자가 있으면", "검사할 명령의 결과에 글자가 있으면 위의 명령을 실행합니다. 예: systemctl status {} 결과에 running 이 있을 때만",
			[]FieldDef{check("systemctl status {}"), {"word", "찾을 글자", "", "적은 글자 그대로 찾습니다. 대소문자를 구분합니다. 예: running", true}, other}},
		{condNumber, "숫자가 크거나 작으면", "검사할 명령의 결과(정수)를 비교해서 맞으면 위의 명령을 실행합니다. 예: 줄 수가 90 이상일 때만. 정수가 아니면 알려 주고 다음으로 넘어갑니다",
			[]FieldDef{check("grep -c error {}"),
				{"op", "비교", ">=", ">= 이상, > 초과, <= 이하, < 미만, = 같음", true},
				{"number", "기준 숫자", "", "정수만 적습니다. 예: 90", true}, other}},
		{condExists, "파일이 있으면", "파일이나 디렉터리가 있으면 위의 명령을 실행합니다. 예: /data/{} 가 있을 때만",
			[]FieldDef{{"path", "경로", "", "파일이나 디렉터리 하나. {} 를 쓸 수 있습니다. 예: /data/{}", true}, other}},
		{condSkip, "이 값은 건너뛰기", "값이 같으면 아무것도 하지 않고 다음 값으로 넘어갑니다. 예: node03 만 빼고 실행",
			[]FieldDef{{"value", "건너뛸 값", "", "값 하나를 그대로 적습니다. 예: node03", true}}},
	}
}
