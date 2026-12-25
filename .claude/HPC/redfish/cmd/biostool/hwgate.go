package main

import "regexp"

// hwgate.go — hw_info(-tags hwonly)만 읽을 수 있는 BMC 장애 기록 경로입니다.
// biostool·auth_info 빌드에서는 hwBuild 가 false 라 지금까지처럼 로그 경로를 전혀 읽지 않습니다.
// 읽기(GET)뿐이고 ClearLog 같은 Actions, 다른 로그(Lclog, IEL, 감사 기록 등)는 여기에 없으므로 나가지 않습니다.

var (
	// 기록 서비스 목록과, 하드웨어 장애가 남는 기록·그 항목
	reHWLog = regexp.MustCompile(`^/redfish/v1/(systems|managers|chassis)/[^/]+/logservices(/` + hwLogIDs + `(/entries(/[^/]+)?)?)?$`)
	// 쪽 넘기기를 붙일 수 있는 곳은 항목 목록뿐
	reHWEntries = regexp.MustCompile(`^/redfish/v1/(systems|managers|chassis)/[^/]+/logservices/` + hwLogIDs + `/entries$`)
	reHWQuery   = regexp.MustCompile(`^(\$expand=\.|\$skip=[0-9]{1,6})$`)
)

// hwLogIDs 는 읽는 기록의 이름입니다 (소문자): HPE IML, Dell Sel·FaultList, Lenovo ActiveLog·PlatformLog, Supermicro Log1, Cisco SEL.
const hwLogIDs = `(iml|sel|faultlist|activelog|platformlog|log1)`
