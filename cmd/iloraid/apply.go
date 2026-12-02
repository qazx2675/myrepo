package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ApplyResult struct {
	IP             string `json:"ip"`
	Model          string `json:"model"`
	Generation     string `json:"generation"`
	PowerState     string `json:"power_state"`
	Backend        string `json:"backend"`
	Status         string `json:"status"` // "APPLIED" | "REBOOT_REQUIRED" | "SKIPPED" | "FAILED"
	Stage          string `json:"stage,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
	RebootRequired bool   `json:"reboot_required"`
	Message        string `json:"message"`
}

func errorCodeFromErr(err error, fallback string) string {
	var rfErr *RFError
	if errors.As(err, &rfErr) {
		switch rfErr.Status {
		case StatusTimeout, StatusUnreachable, StatusAuthFail, StatusBMCError:
			return rfErr.Status
		}
		if rfErr.HTTP != 0 {
			return fmt.Sprintf("HTTP_%d", rfErr.HTTP)
		}
		if rfErr.Status != "" {
			return rfErr.Status
		}
	}
	return fallback
}

func sscRaidString(lvl string) string {
	return "Raid" + lvl
}

func redfishRaidString(lvl string) string {
	return "RAID" + lvl
}

func BuildSSCPayload(liveSettings map[string]interface{}, plan ServerPlan) map[string]interface{} {
	deleteUnique := make(map[string]bool)
	deleteNames := make(map[string]bool)
	for _, dv := range plan.DeleteVolumes {
		if dv.UniqueID != "" {
			deleteUnique[strings.ToLower(strings.TrimSpace(dv.UniqueID))] = true
		}
		if dv.Name != "" {
			deleteNames[strings.ToLower(strings.TrimSpace(dv.Name))] = true
		}
	}

	var kept []interface{}
	for _, item := range asSlice(liveSettings["LogicalDrives"]) {
		m := asMap(item)
		if m == nil {
			continue
		}
		uid := strings.ToLower(strVal(m, "VolumeUniqueIdentifier"))
		name := strings.ToLower(strVal(m, "LogicalDriveName", "Name"))
		if (uid != "" && deleteUnique[uid]) || (len(plan.DeleteVolumes) > 0 && name != "" && deleteNames[name]) {
			continue
		}
		kept = append(kept, m)
	}

	for _, cv := range plan.CreateVolumes {
		entry := map[string]interface{}{
			"Raid":       sscRaidString(cv.RAIDType),
			"DataDrives": cv.DriveRefs,
		}
		if cv.Name != "" {
			entry["LogicalDriveName"] = cv.Name
		}
		if cv.StripBytes > 0 {
			entry["StripSizeBytes"] = cv.StripBytes
		}
		kept = append(kept, entry)
	}

	// 삭제가 없을 때는 Permissive 로 기존 볼륨 보호, 삭제가 있을 때는 Disabled 로 교체 허용(미삭제 볼륨은 kept 에 그대로 유지)
	dataGuard := "Permissive"
	if len(plan.DeleteVolumes) > 0 {
		dataGuard = "Disabled"
	}

	return map[string]interface{}{
		"DataGuard":     dataGuard,
		"LogicalDrives": kept,
	}
}

func BuildRedfishCreateBody(cv PlanCreateVolume) map[string]interface{} {
	driveObjs := make([]map[string]string, 0, len(cv.DriveRefs))
	for _, ref := range cv.DriveRefs {
		driveObjs = append(driveObjs, map[string]string{"@odata.id": ref})
	}
	body := map[string]interface{}{
		"RAIDType": redfishRaidString(cv.RAIDType),
		"Links": map[string]interface{}{
			"Drives": driveObjs,
		},
	}
	if cv.Name != "" {
		body["DisplayName"] = cv.Name
	}
	if cv.StripBytes > 0 {
		body["StripSizeBytes"] = cv.StripBytes
	}
	return body
}

func ApplyHost(ctx context.Context, client *Client, plan ServerPlan) ApplyResult {
	res := ApplyResult{
		IP:         plan.IP,
		Model:      plan.Model,
		Generation: plan.Generation,
		PowerState: plan.PowerState,
		Backend:    plan.Backend,
	}
	if plan.Status == "CONFLICT" {
		res.Status = "SKIPPED"
		res.Stage = "PLAN"
		res.ErrorCode = "CONFLICT"
		res.Message = plan.Reason
		return res
	}
	if plan.Status != "READY" && plan.Status != "READY_WITH_DELETE" {
		res.Status = "FAILED"
		res.Stage = plan.Stage
		if res.Stage == "" {
			res.Stage = "PLAN"
		}
		res.ErrorCode = plan.ErrorCode
		if res.ErrorCode == "" {
			res.ErrorCode = "PLAN_ERROR"
		}
		res.Message = plan.Reason
		return res
	}

	if err := client.Login(ctx); err != nil {
		res.Status = "FAILED"
		res.Stage = "APPLY"
		res.ErrorCode = errorCodeFromErr(err, "LOGIN_FAIL")
		res.Message = fmt.Sprintf("로그인 실패: %s", client.redact(err.Error()))
		return res
	}

	if plan.Backend == "smartstorageconfig" {
		configURI := plan.ConfigURI
		if configURI == "" {
			configURI = "/redfish/v1/Systems/1/smartstorageconfig/"
		}
		settingsURI := plan.SettingsURI
		if settingsURI == "" {
			settingsURI = strings.TrimRight(configURI, "/") + "/settings/"
		}

		// 적용 직전 활성 구성을 다시 읽어 기존 OS 볼륨 등이 누락되지 않도록 보장
		liveBody, err := client.GetJSON(ctx, configURI)
		if err != nil {
			liveBody, err = client.GetJSON(ctx, settingsURI)
			if err != nil {
				res.Status = "FAILED"
				res.Stage = "APPLY"
				res.ErrorCode = errorCodeFromErr(err, "SSC_GET_FAIL")
				res.Message = fmt.Sprintf("SmartStorageConfig 조회 실패(%s): %s", configURI, client.redact(err.Error()))
				return res
			}
		}
		var liveMap map[string]interface{}
		if err := json.Unmarshal(liveBody, &liveMap); err != nil {
			res.Status = "FAILED"
			res.Stage = "APPLY"
			res.ErrorCode = "SSC_PARSE_FAIL"
			res.Message = fmt.Sprintf("SmartStorageConfig JSON 파싱 실패: %v", err)
			return res
		}

		payload := BuildSSCPayload(liveMap, plan)
		_, respBody, err := client.PutJSON(ctx, settingsURI, payload)
		if err != nil {
			res.Status = "FAILED"
			res.Stage = "APPLY"
			res.ErrorCode = errorCodeFromErr(err, "SSC_PUT_FAIL")
			res.Message = fmt.Sprintf("SmartStorageConfig 적용 실패(PUT %s): %s", settingsURI, client.redact(err.Error()))
			return res
		}
		_ = respBody
		res.Status = "REBOOT_REQUIRED"
		res.RebootRequired = true
		res.Message = fmt.Sprintf("Pending 반영 완료 (%d개 볼륨 예약, 서버 재부팅 필요)", len(plan.CreateVolumes))
		return res
	}

	// redfish_storage (Gen10 Plus MR/RDE, Gen11 iLO 6)
	for _, dv := range plan.DeleteVolumes {
		if dv.ODataID == "" || strings.EqualFold(strings.TrimSpace(dv.RAIDType), "None") {
			continue
		}
		if _, _, err := client.Delete(ctx, dv.ODataID); err != nil {
			res.Status = "FAILED"
			res.Stage = "APPLY"
			res.ErrorCode = errorCodeFromErr(err, "DELETE_FAIL")
			res.Message = fmt.Sprintf("기존 볼륨(%s, %s) 삭제 실패: %s", dv.Name, dv.ODataID, client.redact(err.Error()))
			return res
		}
	}

	needReboot := false
	for idx, cv := range plan.CreateVolumes {
		body := BuildRedfishCreateBody(cv)
		_, respBody, err := client.PostJSON(ctx, plan.VolumesURI, body)
		if err != nil {
			res.Status = "FAILED"
			res.Stage = "APPLY"
			res.ErrorCode = errorCodeFromErr(err, "CREATE_FAIL")
			res.Message = fmt.Sprintf("볼륨 %d/%d 생성 실패(RAID%s, POST %s): %s",
				idx+1, len(plan.CreateVolumes), cv.RAIDType, plan.VolumesURI, client.redact(err.Error()))
			return res
		}
		low := strings.ToLower(string(respBody))
		if strings.Contains(low, "systemresetrequired") || strings.Contains(low, "reboot") || strings.Contains(low, "reset required") {
			needReboot = true
		}
	}

	if needReboot {
		res.Status = "REBOOT_REQUIRED"
		res.RebootRequired = true
		res.Message = fmt.Sprintf("%d개 볼륨 생성 요청 완료 (서버 재부팅 필요)", len(plan.CreateVolumes))
	} else {
		res.Status = "APPLIED"
		res.RebootRequired = false
		res.Message = fmt.Sprintf("%d개 볼륨 생성 완료", len(plan.CreateVolumes))
	}
	return res
}

func RebootHost(ctx context.Context, client *Client, target ServerPlan) ApplyResult {
	res := ApplyResult{
		IP:         target.IP,
		Model:      target.Model,
		Generation: target.Generation,
		PowerState: target.PowerState,
		Backend:    target.Backend,
	}
	if err := client.Login(ctx); err != nil {
		res.Status = "FAILED"
		res.Stage = "REBOOT"
		res.ErrorCode = errorCodeFromErr(err, "LOGIN_FAIL")
		res.Message = client.redact(err.Error())
		return res
	}

	resetURI := "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset"
	resetType := "GracefulRestart"
	if strings.EqualFold(target.PowerState, "Off") {
		resetType = "On"
	}

	_, _, err := client.PostJSON(ctx, resetURI, map[string]string{"ResetType": resetType})
	if err != nil && resetType == "GracefulRestart" {
		// OS 미설치/POST 대기 상태 등에서 GracefulRestart 미지원 시 ForceRestart 폴백
		_, _, err2 := client.PostJSON(ctx, resetURI, map[string]string{"ResetType": "ForceRestart"})
		if err2 == nil {
			res.Status = "APPLIED"
			res.Message = "ForceRestart 요청 완료"
			return res
		}
		var rfErr *RFError
		if errors.As(err2, &rfErr) {
			res.Status = "FAILED"
			res.Stage = "REBOOT"
			res.ErrorCode = errorCodeFromErr(err2, "REBOOT_FAIL")
			res.Message = rfErr.Error()
			return res
		}
		res.Status = "FAILED"
		res.Stage = "REBOOT"
		res.ErrorCode = errorCodeFromErr(err2, "REBOOT_FAIL")
		res.Message = client.redact(err2.Error())
		return res
	}
	if err != nil {
		res.Status = "FAILED"
		res.Stage = "REBOOT"
		res.ErrorCode = errorCodeFromErr(err, "REBOOT_FAIL")
		res.Message = client.redact(err.Error())
		return res
	}
	res.Status = "APPLIED"
	res.Message = fmt.Sprintf("%s 요청 완료", resetType)
	return res
}
