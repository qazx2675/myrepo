package main

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type ControllerMenuEntry struct {
	Key        string
	Label      string
	Backend    string
	IsBoot     bool
	DriveCount int
}

type PlanCreateVolume struct {
	Name        string   `json:"name,omitempty"`
	RAIDType    string   `json:"raid_type"`
	StripBytes  int      `json:"strip_bytes,omitempty"`
	DriveRefs   []string `json:"drive_refs"`   // SmartStorageConfig: Location, Redfish: @odata.id
	DriveLabels []string `json:"drive_labels"` // human readable location
}

type PlanDeleteVolume struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ODataID  string `json:"odata_id,omitempty"`
	UniqueID string `json:"unique_id,omitempty"`
	RAIDType string `json:"raid_type"`
}

type ServerPlan struct {
	IP                string             `json:"ip"`
	Model             string             `json:"model"`
	Generation        string             `json:"generation"`
	PowerState        string             `json:"power_state"`
	Status            string             `json:"status"` // "READY" | "READY_WITH_DELETE" | "CONFLICT" | "ERROR"
	Stage             string             `json:"stage,omitempty"`
	ErrorCode         string             `json:"error_code,omitempty"`
	Reason            string             `json:"reason,omitempty"`
	Backend           string             `json:"backend"`
	ControllerLabel   string             `json:"controller_label"`
	ConfigURI         string             `json:"config_uri,omitempty"`
	SettingsURI       string             `json:"settings_uri,omitempty"`
	VolumesURI        string             `json:"volumes_uri,omitempty"`
	SelectedLocations []string           `json:"selected_locations"`
	HBARawCount       int                `json:"hba_raw_count,omitempty"`
	DeleteVolumes     []PlanDeleteVolume `json:"delete_volumes"`
	CreateVolumes     []PlanCreateVolume `json:"create_volumes"`
}

type PlanSummary struct {
	Plans          []ServerPlan
	ReadyCount     int
	DeleteCount    int
	ConflictCount  int
	ErrorCount     int
	HBARawHosts    int
	HasDeletes     bool
	RemediationMsg string
}

const RemediationForceDeleteMsg = "기존 RAID 볼륨에 할당된 디스크가 감지되었습니다. 기존 볼륨을 삭제하고 재생성하려면 --force-delete 옵션을 사용하세요: bash raid0.sh --force-delete"

func buildControllerMenu(invs []ServerInventory) []ControllerMenuEntry {
	seen := make(map[string]int)
	var menu []ControllerMenuEntry
	for _, inv := range invs {
		if inv.Status != StatusOK {
			continue
		}
		for _, c := range inv.Controllers {
			lbl := c.Model
			if lbl == "" {
				lbl = c.Name
			}
			key := strings.ToLower(strings.TrimSpace(lbl)) + "|" + c.Backend
			if idx, ok := seen[key]; ok {
				if len(c.Drives) > menu[idx].DriveCount {
					menu[idx].DriveCount = len(c.Drives)
				}
				continue
			}
			seen[key] = len(menu)
			menu = append(menu, ControllerMenuEntry{
				Key:        strconv.Itoa(len(menu) + 1),
				Label:      lbl,
				Backend:    c.Backend,
				IsBoot:     c.IsBoot,
				DriveCount: len(c.Drives),
			})
		}
	}
	return menu
}

func selectController(inv ServerInventory, sel string, menu []ControllerMenuEntry) (ControllerInfo, error) {
	if len(inv.Controllers) == 0 {
		return ControllerInfo{}, fmt.Errorf("컨트롤러 없음")
	}
	s := strings.TrimSpace(sel)
	if s == "" || strings.EqualFold(s, "auto") {
		bestIdx := -1
		bestScore := -1
		for i, c := range inv.Controllers {
			score := len(c.Drives) * 10
			if !c.IsBoot {
				score += 10000
			}
			if c.Backend == "smartstorageconfig" || c.Backend == "redfish_storage" {
				score += 10
			}
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			return inv.Controllers[bestIdx], nil
		}
		return inv.Controllers[0], nil
	}

	if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= len(menu) {
		target := menu[n-1]
		for _, c := range inv.Controllers {
			lbl := c.Model
			if lbl == "" {
				lbl = c.Name
			}
			if strings.EqualFold(lbl, target.Label) && c.Backend == target.Backend {
				return c, nil
			}
		}
		if n-1 < len(inv.Controllers) {
			return inv.Controllers[n-1], nil
		}
	}

	low := strings.ToLower(s)
	for _, c := range inv.Controllers {
		if strings.ToLower(c.ID) == low || strings.Contains(strings.ToLower(c.Model), low) || strings.Contains(strings.ToLower(c.Name), low) {
			return c, nil
		}
	}
	return ControllerInfo{}, fmt.Errorf("선택한 컨트롤러(%s)를 서버에서 찾을 수 없습니다", sel)
}

func inventorySignature(inv ServerInventory) string {
	if inv.Status != StatusOK {
		return "ERR|" + inv.Status + "|" + inv.Error
	}
	var parts []string
	for _, c := range inv.Controllers {
		sas, sata, nvme, unk := 0, 0, 0, 0
		for _, d := range c.Drives {
			switch d.Protocol {
			case "SAS":
				sas++
			case "SATA":
				sata++
			case "NVMe":
				nvme++
			default:
				unk++
			}
		}
		lbl := c.Model
		if lbl == "" {
			lbl = c.Name
		}
		parts = append(parts, fmt.Sprintf("%s(%s):D=%d[SAS=%d,SATA=%d,NVMe=%d,UNK=%d]", lbl, c.Backend, len(c.Drives), sas, sata, nvme, unk))
	}
	return fmt.Sprintf("%s|%s|%s", inv.Generation, inv.Model, strings.Join(parts, "+"))
}

func PrintDiscoverySummary(w io.Writer, invs []ServerInventory, menu []ControllerMenuEntry) (okCount int, heterogeneous bool) {
	st := newStyler(w)
	errCount := 0
	errByCode := make(map[string]int)
	type sigGroup struct {
		sig    string
		sample ServerInventory
		ips    []string
	}
	var groups []sigGroup
	sigIdx := make(map[string]int)

	for _, inv := range invs {
		if inv.Status == StatusOK {
			okCount++
		} else {
			errCount++
			code := inv.Status
			if code == "" {
				code = "ERROR"
			}
			errByCode[code]++
		}
		sig := inventorySignature(inv)
		if idx, ok := sigIdx[sig]; ok {
			groups[idx].ips = append(groups[idx].ips, inv.IP)
		} else {
			sigIdx[sig] = len(groups)
			groups = append(groups, sigGroup{sig: sig, sample: inv, ips: []string{inv.IP}})
		}
	}

	okGroupCount := 0
	for _, g := range groups {
		if g.sample.Status == StatusOK {
			okGroupCount++
		}
	}
	heterogeneous = okGroupCount > 1

	okPart := st.Green(fmt.Sprintf("정상 %d대", okCount))
	errPart := fmt.Sprintf("오류 %d대", errCount)
	if errCount > 0 {
		errPart = st.BoldRed(errPart)
	}
	fmt.Fprintf(w, "\n=== 사전 조회 요약 (전체 %d대 | %s | %s) ===\n", len(invs), okPart, errPart)

	if len(invs) <= 30 {
		fmt.Fprintf(w, "%-16s | %-24s | %-9s | %-18s | %-6s | %s\n", "IP", "모델", "세대", "백엔드", "디스크", "상태 / 컨트롤러")
		fmt.Fprintln(w, strings.Repeat("-", 110))
		for _, inv := range invs {
			if inv.Status != StatusOK {
				line := fmt.Sprintf("%-16s | %-24s | %-9s | %-18s | %-6s | [%s] %s", inv.IP, "-", "-", "-", "-", inv.Status, inv.Error)
				fmt.Fprintln(w, st.Red(line))
				continue
			}
			var ctrls []string
			totalDrv := 0
			backend := "-"
			for _, c := range inv.Controllers {
				lbl := c.Model
				if lbl == "" {
					lbl = c.Name
				}
				if c.IsBoot {
					lbl += "[BOOT]"
				}
				ctrls = append(ctrls, fmt.Sprintf("%s(%d)", lbl, len(c.Drives)))
				if !c.IsBoot {
					totalDrv += len(c.Drives)
					backend = c.Backend
				} else if backend == "-" {
					backend = c.Backend
				}
			}
			if totalDrv == 0 && len(inv.Controllers) > 0 {
				totalDrv = len(inv.Controllers[0].Drives)
			}
			fmt.Fprintf(w, "%-16s | %-24s | %-9s | %-18s | %-6d | %s\n",
				inv.IP, truncStr(inv.Model, 24), inv.Generation, backend, totalDrv, strings.Join(ctrls, ", "))
		}
	} else {
		fmt.Fprintf(w, "※ 대상이 %d대이므로 구성 그룹별 집계표를 출력합니다 (개별 IP 상세는 logs/discovery_summary.txt 참조).\n", len(invs))
		fmt.Fprintf(w, "%-6s | %-9s | %-24s | %-18s | %s\n", "대수", "세대/상태", "모델", "백엔드/오류", "컨트롤러 구성 (예시 IP)")
		fmt.Fprintln(w, strings.Repeat("-", 110))
		for _, g := range groups {
			inv := g.sample
			if inv.Status != StatusOK {
				line := fmt.Sprintf("%-6d | %-9s | %-24s | %-18s | %s (예: %s)",
					len(g.ips), inv.Status, "-", truncStr(inv.Status, 18), truncStr(inv.Error, 60), g.ips[0])
				fmt.Fprintln(w, st.Red(line))
				continue
			}
			var ctrls []string
			backend := "-"
			for _, c := range inv.Controllers {
				lbl := c.Model
				if lbl == "" {
					lbl = c.Name
				}
				if c.IsBoot {
					lbl += "[BOOT]"
				} else {
					backend = c.Backend
				}
				ctrls = append(ctrls, fmt.Sprintf("%s:%d디스크", lbl, len(c.Drives)))
			}
			fmt.Fprintf(w, "%-6d | %-9s | %-24s | %-18s | %s (예: %s)\n",
				len(g.ips), inv.Generation, truncStr(inv.Model, 24), backend, strings.Join(ctrls, ", "), g.ips[0])
		}
		if errCount > 0 {
			var codes []string
			for k := range errByCode {
				codes = append(codes, k)
			}
			sort.Strings(codes)
			var parts []string
			for _, c := range codes {
				parts = append(parts, fmt.Sprintf("%s: %d대", c, errByCode[c]))
			}
			fmt.Fprintln(w, st.Red(fmt.Sprintf(" - 조회 오류 유형별 집계: %s", strings.Join(parts, ", "))))
		}
	}

	if heterogeneous {
		fmt.Fprintln(w, st.Yellow("\n[경고] 서버 간 세대/컨트롤러/디스크 구성이 서로 다른 장비가 섞여 있습니다!"))
		fmt.Fprintln(w, "       'auto' 컨트롤러 선택 시 각 서버 세대·컨트롤러에 맞춰 자동 매핑됩니다.")
	}

	if len(menu) > 0 {
		fmt.Fprintln(w, "\n--- 컨트롤러 선택 메뉴 ---")
		fmt.Fprintln(w, "  auto) 각 서버의 주 RAID 컨트롤러 자동 선택 (부트 컨트롤러 제외, 혼합 세대 권장)")
		for _, m := range menu {
			tag := ""
			if m.IsBoot {
				tag = " [BOOT - 제외 권장]"
			}
			fmt.Fprintf(w, "  %s) %s (방식: %s, 디스크: %d개)%s\n", m.Key, m.Label, m.Backend, m.DriveCount, tag)
		}
	}
	return okCount, heterogeneous
}

func PrintControllerDrives(w io.Writer, invs []ServerInventory, sel string, menu []ControllerMenuEntry) {
	printed := make(map[string]bool)
	for _, inv := range invs {
		if inv.Status != StatusOK {
			continue
		}
		ctrl, err := selectController(inv, sel, menu)
		if err != nil {
			continue
		}
		sig := inv.Generation + "|" + ctrl.Model + "|" + strconv.Itoa(len(ctrl.Drives))
		if printed[sig] {
			continue
		}
		printed[sig] = true
		lbl := ctrl.Model
		if lbl == "" {
			lbl = ctrl.Name
		}
		fmt.Fprintf(w, "\n--- 물리 디스크 목록 [기준 서버: %s | %s | %s (%s)] ---\n", inv.IP, inv.Generation, lbl, ctrl.Backend)
		fmt.Fprintf(w, "%-4s | %-14s | %-7s | %-6s | %-8s | %-8s | %s\n", "#", "Location/Bay", "Proto", "Media", "Size", "Status", "Assigned Volume")
		fmt.Fprintln(w, strings.Repeat("-", 85))
		for _, d := range ctrl.Drives {
			vols := "-"
			if len(d.AssignedVolumes) > 0 {
				vols = strings.Join(d.AssignedVolumes, ", ")
			} else if len(d.HBARawVolumes) > 0 {
				vols = "[HBA/Raw]"
			}
			media := d.MediaType
			if media == "" {
				media = "-"
			}
			fmt.Fprintf(w, "%-4d | %-14s | %-7s | %-6s | %-8s | %-8s | %s\n",
				d.Index, truncStr(d.LocationShort, 14), d.Protocol, media, d.CapacityHuman, d.Status, vols)
		}
	}
}

var (
	reSDRange   = regexp.MustCompile(`^sd([a-z]+)(?:-sd([a-z]+))?$`)
	reNVMeRange = regexp.MustCompile(`^nvme(\d+)(?:n\d+)?(?:-nvme(\d+)(?:n\d+)?)?$`)
	reNumRange  = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)
	reTrailing  = regexp.MustCompile(`^(.*?)(\d+)$`)
)

func sdLettersToIndex(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*26 + int(s[i]-'a'+1)
	}
	return n // 1-based: a=1, b=2, ..., z=26, aa=27
}

func normalizeLocCmp(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

func ParseDiskRange(spec string, ctrl ControllerInfo) ([]DriveInfo, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, fmt.Errorf("디스크 범위가 비어 있습니다")
	}

	var sasDrives []DriveInfo
	var nvmeDrives []DriveInfo
	for _, d := range ctrl.Drives {
		if d.Protocol == "NVMe" {
			nvmeDrives = append(nvmeDrives, d)
		} else {
			sasDrives = append(sasDrives, d)
		}
	}

	seen := make(map[int]bool)
	var selected []DriveInfo
	addDrive := func(d DriveInfo) {
		if !seen[d.Index] {
			seen[d.Index] = true
			selected = append(selected, d)
		}
	}

	tokens := strings.Split(spec, ",")
	for _, rawTok := range tokens {
		tok := strings.TrimSpace(rawTok)
		if tok == "" {
			continue
		}
		low := strings.ToLower(tok)

		if m := reSDRange.FindStringSubmatch(low); m != nil {
			start := sdLettersToIndex(m[1])
			end := start
			if m[2] != "" {
				end = sdLettersToIndex(m[2])
			}
			if end < start {
				return nil, fmt.Errorf("잘못된 sd 범위(%s): 시작이 끝보다 큽니다", tok)
			}
			if len(sasDrives) == 0 {
				return nil, fmt.Errorf("SAS/SATA 디스크가 없습니다 (%s)", tok)
			}
			if end > len(sasDrives) {
				return nil, fmt.Errorf("범위 초과(%s): SAS/SATA 디스크가 %d개뿐입니다", tok, len(sasDrives))
			}
			for i := start; i <= end; i++ {
				addDrive(sasDrives[i-1])
			}
			continue
		}

		if m := reNVMeRange.FindStringSubmatch(low); m != nil {
			start, _ := strconv.Atoi(m[1])
			end := start
			if m[2] != "" {
				end, _ = strconv.Atoi(m[2])
			}
			if end < start {
				return nil, fmt.Errorf("잘못된 nvme 범위(%s): 시작이 끝보다 큽니다", tok)
			}
			if len(nvmeDrives) == 0 {
				return nil, fmt.Errorf("NVMe 디스크가 없습니다 (%s)", tok)
			}
			if end >= len(nvmeDrives) {
				return nil, fmt.Errorf("범위 초과(%s): NVMe 디스크는 0~%d (%d개)만 존재합니다", tok, len(nvmeDrives)-1, len(nvmeDrives))
			}
			for i := start; i <= end; i++ {
				addDrive(nvmeDrives[i])
			}
			continue
		}

		if m := reNumRange.FindStringSubmatch(low); m != nil {
			start, _ := strconv.Atoi(m[1])
			end := start
			if m[2] != "" {
				end, _ = strconv.Atoi(m[2])
			}
			if start < 1 || end < start || end > len(ctrl.Drives) {
				return nil, fmt.Errorf("디스크 번호 범위 초과(%s): 1~%d 범위만 가능합니다", tok, len(ctrl.Drives))
			}
			for i := start; i <= end; i++ {
				addDrive(ctrl.Drives[i-1])
			}
			continue
		}

		// Physical location range e.g. 1I:1:1-1I:1:8 or Bay1-Bay8 or single 1I:1:1
		if strings.Contains(tok, "-") {
			parts := strings.SplitN(tok, "-", 2)
			left := strings.TrimSpace(parts[0])
			right := strings.TrimSpace(parts[1])
			lm := reTrailing.FindStringSubmatch(left)
			rm := reTrailing.FindStringSubmatch(right)
			if lm != nil && rm != nil && normalizeLocCmp(lm[1]) == normalizeLocCmp(rm[1]) {
				sIdx, _ := strconv.Atoi(lm[2])
				eIdx, _ := strconv.Atoi(rm[2])
				if eIdx < sIdx {
					return nil, fmt.Errorf("물리 위치 범위 오류(%s)", tok)
				}
				prefix := lm[1]
				for num := sIdx; num <= eIdx; num++ {
					cand := normalizeLocCmp(prefix + strconv.Itoa(num))
					found := false
					for _, d := range ctrl.Drives {
						if normalizeLocCmp(d.Location) == cand || normalizeLocCmp(d.LocationShort) == cand {
							addDrive(d)
							found = true
							break
						}
					}
					if !found {
						return nil, fmt.Errorf("물리 위치(%s%d)를 찾을 수 없습니다", prefix, num)
					}
				}
				continue
			}
		}

		cand := normalizeLocCmp(tok)
		found := false
		for _, d := range ctrl.Drives {
			if normalizeLocCmp(d.Location) == cand || normalizeLocCmp(d.LocationShort) == cand {
				addDrive(d)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("인식할 수 없는 디스크 지정입니다: %s", tok)
		}
	}

	if len(selected) == 0 {
		return nil, fmt.Errorf("선택된 디스크가 없습니다")
	}
	return selected, nil
}

func ValidateRAIDLevel(raid string, count int) error {
	switch raid {
	case "0":
		if count < 1 {
			return fmt.Errorf("RAID 0 은 최소 1개 이상의 디스크가 필요합니다")
		}
	case "1":
		if count < 2 || count%2 != 0 {
			return fmt.Errorf("RAID 1 은 2개 이상의 짝수 개 디스크가 필요합니다 (선택: %d개)", count)
		}
	case "5":
		if count < 3 {
			return fmt.Errorf("RAID 5 는 최소 3개 이상의 디스크가 필요합니다 (선택: %d개)", count)
		}
	case "6":
		if count < 4 {
			return fmt.Errorf("RAID 6 은 최소 4개 이상의 디스크가 필요합니다 (선택: %d개)", count)
		}
	case "10":
		if count < 4 || count%2 != 0 {
			return fmt.Errorf("RAID 10 은 4개 이상의 짝수 개 디스크가 필요합니다 (선택: %d개)", count)
		}
	case "50":
		if count < 6 {
			return fmt.Errorf("RAID 50 은 최소 6개 이상의 디스크가 필요합니다 (선택: %d개)", count)
		}
	case "60":
		if count < 8 {
			return fmt.Errorf("RAID 60 은 최소 8개 이상의 디스크가 필요합니다 (선택: %d개)", count)
		}
	default:
		return fmt.Errorf("지원하지 않는 RAID 레벨입니다: %s (지원: 0, 1, 5, 6, 10, 50, 60)", raid)
	}
	return nil
}

func findConflictingVolumes(selected []DriveInfo, ctrl ControllerInfo) []PlanDeleteVolume {
	selectedOData := make(map[string]bool)
	selectedLoc := make(map[string]bool)
	for _, d := range selected {
		if d.ODataID != "" {
			selectedOData[strings.ToLower(strings.TrimSpace(d.ODataID))] = true
		}
		selectedLoc[normalizeLocCmp(d.Location)] = true
		selectedLoc[normalizeLocCmp(d.LocationShort)] = true
	}

	var conflicts []PlanDeleteVolume
	for _, v := range ctrl.Volumes {
		if v.IsHBARaw || strings.EqualFold(strings.TrimSpace(v.RAIDType), "None") {
			continue
		}
		hit := false
		for _, r := range v.DriveRefs {
			lr := strings.ToLower(strings.TrimSpace(r))
			nr := normalizeLocCmp(r)
			if selectedOData[lr] || selectedLoc[nr] {
				hit = true
				break
			}
		}
		if hit {
			conflicts = append(conflicts, PlanDeleteVolume{
				ID:       v.ID,
				Name:     v.Name,
				ODataID:  v.ODataID,
				UniqueID: v.UniqueID,
				RAIDType: v.RAIDType,
			})
		}
	}
	// Reverse order for Redfish DELETE safety
	for i, j := 0, len(conflicts)-1; i < j; i, j = i+1, j-1 {
		conflicts[i], conflicts[j] = conflicts[j], conflicts[i]
	}
	return conflicts
}

func buildCreateVolumes(drives []DriveInfo, backend, raidLevel, raid0Mode, namePrefix string, stripeBytes int) []PlanCreateVolume {
	driveRef := func(d DriveInfo) string {
		if backend == "smartstorageconfig" {
			return d.Location
		}
		return d.ODataID
	}

	var vols []PlanCreateVolume
	if raidLevel == "0" && raid0Mode == "per-disk" {
		for idx, d := range drives {
			vName := ""
			if namePrefix != "" {
				vName = fmt.Sprintf("%s_%d", namePrefix, idx+1)
			}
			vols = append(vols, PlanCreateVolume{
				Name:        vName,
				RAIDType:    "0",
				StripBytes:  stripeBytes,
				DriveRefs:   []string{driveRef(d)},
				DriveLabels: []string{d.LocationShort},
			})
		}
		return vols
	}

	var refs []string
	var labels []string
	for _, d := range drives {
		refs = append(refs, driveRef(d))
		labels = append(labels, d.LocationShort)
	}
	vols = append(vols, PlanCreateVolume{
		Name:        namePrefix,
		RAIDType:    raidLevel,
		StripBytes:  stripeBytes,
		DriveRefs:   refs,
		DriveLabels: labels,
	})
	return vols
}

func BuildExecutionPlans(
	invs []ServerInventory,
	menu []ControllerMenuEntry,
	ctrlSel, rangeSpec, raidLevel, raid0Mode, namePrefix string,
	stripeBytes int,
	forceDelete bool,
) PlanSummary {
	summary := PlanSummary{
		RemediationMsg: RemediationForceDeleteMsg,
	}

	for _, inv := range invs {
		p := ServerPlan{
			IP:         inv.IP,
			Model:      inv.Model,
			Generation: inv.Generation,
			PowerState: inv.PowerState,
		}
		if inv.Status != StatusOK {
			p.Status = "ERROR"
			p.Stage = "DISCOVERY"
			p.ErrorCode = inv.Status
			if p.ErrorCode == "" {
				p.ErrorCode = "DISCOVERY_ERROR"
			}
			p.Reason = inv.Error
			summary.ErrorCount++
			summary.Plans = append(summary.Plans, p)
			continue
		}

		ctrl, err := selectController(inv, ctrlSel, menu)
		if err != nil {
			p.Status = "ERROR"
			p.Stage = "PLAN"
			p.ErrorCode = "NO_CONTROLLER"
			p.Reason = err.Error()
			summary.ErrorCount++
			summary.Plans = append(summary.Plans, p)
			continue
		}
		p.Backend = ctrl.Backend
		p.ControllerLabel = ctrl.Model
		if p.ControllerLabel == "" {
			p.ControllerLabel = ctrl.Name
		}
		p.ConfigURI = ctrl.ConfigURI
		p.SettingsURI = ctrl.SettingsURI
		p.VolumesURI = ctrl.VolumesURI

		drives, err := ParseDiskRange(rangeSpec, ctrl)
		if err != nil {
			p.Status = "ERROR"
			p.Stage = "PLAN"
			p.ErrorCode = "DISK_RANGE"
			p.Reason = err.Error()
			summary.ErrorCount++
			summary.Plans = append(summary.Plans, p)
			continue
		}
		if err := ValidateRAIDLevel(raidLevel, len(drives)); err != nil {
			p.Status = "ERROR"
			p.Stage = "PLAN"
			p.ErrorCode = "RAID_INVALID"
			p.Reason = err.Error()
			summary.ErrorCount++
			summary.Plans = append(summary.Plans, p)
			continue
		}

		for _, d := range drives {
			p.SelectedLocations = append(p.SelectedLocations, d.LocationShort)
			if len(d.HBARawVolumes) > 0 {
				p.HBARawCount++
			}
		}
		if p.HBARawCount > 0 {
			summary.HBARawHosts++
		}

		p.CreateVolumes = buildCreateVolumes(drives, ctrl.Backend, raidLevel, raid0Mode, namePrefix, stripeBytes)

		conflicts := findConflictingVolumes(drives, ctrl)
		if len(conflicts) > 0 && !forceDelete {
			var names []string
			for _, c := range conflicts {
				names = append(names, fmt.Sprintf("%s(%s)", c.Name, c.RAIDType))
			}
			p.Status = "CONFLICT"
			p.Stage = "PLAN"
			p.ErrorCode = "CONFLICT"
			p.Reason = fmt.Sprintf("기존 볼륨 점유 중: %s", strings.Join(names, ", "))
			p.DeleteVolumes = conflicts
			summary.ConflictCount++
			summary.Plans = append(summary.Plans, p)
			continue
		}

		if len(conflicts) > 0 {
			p.Status = "READY_WITH_DELETE"
			p.DeleteVolumes = conflicts
			summary.DeleteCount++
			summary.HasDeletes = true
		} else {
			p.Status = "READY"
		}
		summary.ReadyCount++

		summary.Plans = append(summary.Plans, p)
	}

	return summary
}

func colorizePlanLine(st Styler, status, line string) string {
	switch status {
	case "ERROR":
		return st.Red(line)
	case "CONFLICT":
		return st.Yellow(line)
	case "READY", "READY_WITH_DELETE":
		return st.Green(line)
	default:
		return line
	}
}

func PrintPlanPreview(w io.Writer, sum PlanSummary) {
	st := newStyler(w)
	readyPart := st.Green(fmt.Sprintf("적용 가능: %d대", sum.ReadyCount))
	delPart := fmt.Sprintf("삭제 포함: %d대", sum.DeleteCount)
	if sum.DeleteCount > 0 {
		delPart = st.Yellow(delPart)
	}
	confPart := fmt.Sprintf("충돌 차단: %d대", sum.ConflictCount)
	if sum.ConflictCount > 0 {
		confPart = st.Yellow(confPart)
	}
	errPart := fmt.Sprintf("오류: %d대", sum.ErrorCount)
	if sum.ErrorCount > 0 {
		errPart = st.BoldRed(errPart)
	}
	fmt.Fprintf(w, "\n=== 실행 계획 요약 (%s | %s | %s | %s) ===\n",
		readyPart, delPart, confPart, errPart)

	if len(sum.Plans) <= 30 {
		fmt.Fprintf(w, "%-16s | %-9s | %-18s | %-17s | %-6s | %s\n", "IP", "세대", "백엔드", "상태", "생성수", "대상 디스크 / 비고")
		fmt.Fprintln(w, strings.Repeat("-", 105))
		for _, p := range sum.Plans {
			note := strings.Join(p.SelectedLocations, ",")
			if len(p.DeleteVolumes) > 0 && (p.Status == "READY_WITH_DELETE") {
				note = fmt.Sprintf("[삭제 %d건 후 생성] %s", len(p.DeleteVolumes), note)
			}
			if p.Reason != "" {
				if p.Stage != "" || p.ErrorCode != "" {
					note = fmt.Sprintf("[%s/%s] %s", p.Stage, p.ErrorCode, p.Reason)
				} else {
					note = p.Reason
				}
			}
			createCnt := len(p.CreateVolumes)
			if p.Status == "CONFLICT" || p.Status == "ERROR" {
				createCnt = 0
			}
			noteStr := note
			if p.Status != "ERROR" {
				noteStr = truncStr(note, 55)
			}
			line := fmt.Sprintf("%-16s | %-9s | %-18s | %-17s | %-6d | %s",
				p.IP, p.Generation, p.Backend, p.Status, createCnt, noteStr)
			fmt.Fprintln(w, colorizePlanLine(st, p.Status, line))
		}
	} else {
		// Group summary for large fleets (500+)
		counts := make(map[string]int)
		samples := make(map[string]ServerPlan)
		for _, p := range sum.Plans {
			createCnt := len(p.CreateVolumes)
			if p.Status == "CONFLICT" || p.Status == "ERROR" {
				createCnt = 0
			}
			key := fmt.Sprintf("%s|%s|%s|%d|%s|%s", p.Status, p.Generation, p.Backend, createCnt, p.Stage, p.ErrorCode)
			counts[key]++
			if _, ok := samples[key]; !ok {
				samples[key] = p
			}
		}
		var keys []string
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(w, "%-6s | %-17s | %-9s | %-18s | %-6s | %s\n", "대수", "상태", "세대", "백엔드", "생성수", "비고 (예시 IP)")
		fmt.Fprintln(w, strings.Repeat("-", 105))
		for _, k := range keys {
			p := samples[k]
			createCnt := len(p.CreateVolumes)
			if p.Status == "CONFLICT" || p.Status == "ERROR" {
				createCnt = 0
			}
			note := strings.Join(p.SelectedLocations, ",")
			if p.Reason != "" {
				if p.Stage != "" || p.ErrorCode != "" {
					note = fmt.Sprintf("[%s/%s] %s", p.Stage, p.ErrorCode, p.Reason)
				} else {
					note = p.Reason
				}
			}
			noteStr := truncStr(note, 55)
			line := fmt.Sprintf("%-6d | %-17s | %-9s | %-18s | %-6d | %s (예: %s)",
				counts[k], p.Status, p.Generation, p.Backend, createCnt, noteStr, p.IP)
			fmt.Fprintln(w, colorizePlanLine(st, p.Status, line))
		}
	}
	if sum.HBARawHosts > 0 {
		fmt.Fprintf(w, "\n[안내] %d대 서버에 HBA/Raw(RAIDType=None) 디스크가 포함되어 있습니다 — DELETE 없이 RAID 생성(POST) 시 컨트롤러가 자동 전환합니다. (OS 디스크 포함 여부 주의)\n", sum.HBARawHosts)
	}
}

func truncStr(s string, maxLen int) string {
	if maxLen <= 3 || len(s) <= maxLen {
		return s
	}
	// Runes safe truncation
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-3]) + "..."
}
