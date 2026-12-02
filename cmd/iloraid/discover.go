package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type DriveInfo struct {
	Index           int      `json:"index"`
	ID              string   `json:"id"`
	ODataID         string   `json:"odata_id"`
	Location        string   `json:"location"`
	LocationShort   string   `json:"location_short"`
	Protocol        string   `json:"protocol"`
	MediaType       string   `json:"media_type"`
	CapacityBytes   int64    `json:"capacity_bytes"`
	CapacityHuman   string   `json:"capacity_human"`
	Status          string   `json:"status"`
	AssignedVolumes []string `json:"assigned_volumes"`
	HBARawVolumes   []string `json:"hba_raw_volumes"`
}

type VolumeInfo struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ODataID       string   `json:"odata_id"`
	UniqueID      string   `json:"unique_id"`
	RAIDType      string   `json:"raid_type"`
	IsHBARaw      bool     `json:"is_hba_raw"`
	CapacityBytes int64    `json:"capacity_bytes"`
	DriveRefs     []string `json:"drive_refs"`
}

type ControllerInfo struct {
	ID                     string                   `json:"id"`
	ODataID                string                   `json:"odata_id"`
	Name                   string                   `json:"name"`
	Model                  string                   `json:"model"`
	SerialNumber           string                   `json:"serial_number"`
	Location               string                   `json:"location"`
	Backend                string                   `json:"backend"` // "smartstorageconfig" | "redfish_storage"
	IsBoot                 bool                     `json:"is_boot"`
	ConfigURI              string                   `json:"config_uri,omitempty"`
	SettingsURI            string                   `json:"settings_uri,omitempty"`
	VolumesURI             string                   `json:"volumes_uri,omitempty"`
	Drives                 []DriveInfo              `json:"drives"`
	Volumes                []VolumeInfo             `json:"volumes"`
	RawActiveLogicalDrives []map[string]interface{} `json:"raw_active_logical_drives,omitempty"`
}

type ServerInventory struct {
	IP          string           `json:"ip"`
	Status      string           `json:"status"`
	Error       string           `json:"error,omitempty"`
	Model       string           `json:"model"`
	Generation  string           `json:"generation"`
	PowerState  string           `json:"power_state"`
	PostState   string           `json:"post_state"`
	Controllers []ControllerInfo `json:"controllers"`
}

func asMap(v interface{}) map[string]interface{} {
	if v == nil {
		return nil
	}
	m, _ := v.(map[string]interface{})
	return m
}

func asSlice(v interface{}) []interface{} {
	if v == nil {
		return nil
	}
	s, _ := v.([]interface{})
	return s
}

func strVal(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if m == nil {
			return ""
		}
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case float64:
				return strconv.FormatInt(int64(t), 10)
			}
		}
	}
	return ""
}

func int64Val(m map[string]interface{}, keys ...string) int64 {
	for _, k := range keys {
		if m == nil {
			return 0
		}
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case float64:
				return int64(t)
			case int64:
				return t
			case string:
				n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
				if err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func nestedStr(m map[string]interface{}, path ...string) string {
	cur := m
	for i := 0; i < len(path)-1; i++ {
		if cur == nil {
			return ""
		}
		cur = asMap(cur[path[i]])
	}
	if cur == nil || len(path) == 0 {
		return ""
	}
	return strVal(cur, path[len(path)-1])
}

func detectGeneration(model, fwVer string) string {
	combined := strings.ToLower(model + " " + fwVer)
	if strings.Contains(combined, "gen11") || strings.Contains(combined, "gen 11") || strings.Contains(combined, "ilo 6") || strings.Contains(combined, "ilo6") {
		return "Gen11"
	}
	if strings.Contains(combined, "gen10 plus") || strings.Contains(combined, "gen 10 plus") || strings.Contains(combined, "gen10+") {
		return "Gen10Plus"
	}
	if strings.Contains(combined, "gen10") || strings.Contains(combined, "gen 10") {
		return "Gen10"
	}
	return "Unknown"
}

func isBootController(name, model string) bool {
	s := strings.ToLower(name + " " + model)
	return strings.Contains(s, "ns204") || strings.Contains(s, "boss") || strings.Contains(s, "boot")
}

func isRDELegacyExcluded(name, model string) bool {
	s := strings.ToLower(name + " " + model)
	if strings.Contains(s, "megaraid") || strings.Contains(s, "mr416") || strings.Contains(s, "mr216") || strings.Contains(s, "mr408") || strings.Contains(s, "sr932") || strings.Contains(s, "sr416") || strings.Contains(s, "ns204") || strings.Contains(s, "boss") {
		return true
	}
	return false
}

func normalizeProtocol(proto, iface, model, name, loc string) string {
	s := strings.ToUpper(strings.TrimSpace(proto + " " + iface))
	if strings.Contains(s, "NVME") || strings.Contains(s, "PCIE") {
		return "NVMe"
	}
	if strings.Contains(s, "SATA") {
		return "SATA"
	}
	if strings.Contains(s, "SAS") {
		return "SAS"
	}
	comb := strings.ToUpper(model + " " + name + " " + loc)
	if strings.Contains(comb, "NVME") {
		return "NVMe"
	}
	return "UNKNOWN"
}

func formatCapacity(b int64) string {
	if b <= 0 {
		return "-"
	}
	const tb = int64(1000 * 1000 * 1000 * 1000)
	const gb = int64(1000 * 1000 * 1000)
	if b >= tb {
		return fmt.Sprintf("%.1fTB", float64(b)/float64(tb))
	}
	return fmt.Sprintf("%.0fGB", float64(b)/float64(gb))
}

var reDigits = regexp.MustCompile(`\d+`)

func locationSortKey(loc string) []int {
	matches := reDigits.FindAllString(loc, -1)
	if len(matches) == 0 {
		return []int{999999}
	}
	out := make([]int, 0, len(matches))
	for _, m := range matches {
		n, err := strconv.Atoi(m)
		if err != nil {
			n = 999999
		}
		out = append(out, n)
	}
	return out
}

func compareIntSlices(a, b []int) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func sortAndIndexDrives(drives []DriveInfo) {
	sort.SliceStable(drives, func(i, j int) bool {
		ka := locationSortKey(drives[i].Location)
		kb := locationSortKey(drives[j].Location)
		c := compareIntSlices(ka, kb)
		if c != 0 {
			return c < 0
		}
		return strings.ToLower(drives[i].Location) < strings.ToLower(drives[j].Location)
	})
	for i := range drives {
		drives[i].Index = i + 1
	}
}

func normalizeDriveLocation(raw map[string]interface{}) (string, string) {
	loc := strVal(raw, "Location")
	if loc == "" {
		loc = nestedStr(raw, "PhysicalLocation", "PartLocation", "ServiceLabel")
	}
	if loc == "" {
		loc = nestedStr(raw, "Oem", "Hpe", "Location")
	}
	if loc == "" {
		loc = strVal(raw, "Name", "Id")
	}
	short := loc
	if short == "" {
		short = "UNKNOWN"
	}
	return loc, short
}

func extractHealthStatus(raw map[string]interface{}) string {
	st := nestedStr(raw, "Status", "Health")
	if st == "" {
		st = nestedStr(raw, "Status", "State")
	}
	if st == "" {
		return "OK"
	}
	return st
}

func parseRedfishDrive(raw map[string]interface{}) DriveInfo {
	loc, short := normalizeDriveLocation(raw)
	proto := normalizeProtocol(
		strVal(raw, "Protocol"),
		strVal(raw, "InterfaceType"),
		strVal(raw, "Model"),
		strVal(raw, "Name"),
		loc,
	)
	capBytes := int64Val(raw, "CapacityBytes")
	if capBytes <= 0 {
		if gb := int64Val(raw, "CapacityGB"); gb > 0 {
			capBytes = gb * 1000 * 1000 * 1000
		} else if mib := int64Val(raw, "CapacityMiB"); mib > 0 {
			capBytes = mib * 1024 * 1024
		}
	}
	id := strVal(raw, "Id")
	odataID := strVal(raw, "@odata.id")
	if id == "" && odataID != "" {
		parts := strings.Split(strings.TrimRight(odataID, "/"), "/")
		id = parts[len(parts)-1]
	}
	return DriveInfo{
		ID:            id,
		ODataID:       odataID,
		Location:      loc,
		LocationShort: short,
		Protocol:      proto,
		MediaType:     strVal(raw, "MediaType"),
		CapacityBytes: capBytes,
		CapacityHuman: formatCapacity(capBytes),
		Status:        extractHealthStatus(raw),
	}
}

func parseRedfishVolume(raw map[string]interface{}) VolumeInfo {
	id := strVal(raw, "Id")
	odataID := strVal(raw, "@odata.id")
	if id == "" && odataID != "" {
		parts := strings.Split(strings.TrimRight(odataID, "/"), "/")
		id = parts[len(parts)-1]
	}
	name := strVal(raw, "DisplayName", "LogicalDriveName", "Name")
	if name == "" {
		name = id
	}
	rawRaid := strVal(raw, "RAIDType", "Raid")
	rawVolType := strVal(raw, "VolumeType")
	raid := rawRaid
	if raid == "" {
		raid = rawVolType
	}
	rtLow := strings.ToLower(strings.TrimSpace(rawRaid))
	vtLow := strings.ToLower(strings.TrimSpace(rawVolType))
	isHBARaw := (rtLow == "none") || (rtLow == "" && vtLow == "rawdevice")
	capBytes := int64Val(raw, "CapacityBytes")
	if capBytes <= 0 {
		if gib := int64Val(raw, "CapacityGiB"); gib > 0 {
			capBytes = gib * 1024 * 1024 * 1024
		}
	}
	var refs []string
	if links := asMap(raw["Links"]); links != nil {
		for _, item := range asSlice(links["Drives"]) {
			if m := asMap(item); m != nil {
				if oid := strVal(m, "@odata.id"); oid != "" {
					refs = append(refs, oid)
				}
			}
		}
	}
	for _, item := range asSlice(raw["DataDrives"]) {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			refs = append(refs, strings.TrimSpace(s))
		}
	}
	return VolumeInfo{
		ID:            id,
		Name:          name,
		ODataID:       odataID,
		UniqueID:      strVal(raw, "VolumeUniqueIdentifier"),
		RAIDType:      raid,
		IsHBARaw:      isHBARaw,
		CapacityBytes: capBytes,
		DriveRefs:     refs,
	}
}

func linkDrivesAndVolumes(drives []DriveInfo, volumes []VolumeInfo) {
	type volTag struct {
		label    string
		isHBARaw bool
	}
	refToVols := make(map[string][]volTag)
	for _, v := range volumes {
		label := v.Name
		if label == "" {
			label = v.ID
		}
		if v.RAIDType != "" && !v.IsHBARaw {
			label = label + "(" + v.RAIDType + ")"
		}
		for _, r := range v.DriveRefs {
			key := strings.ToLower(strings.TrimSpace(r))
			if key != "" {
				refToVols[key] = append(refToVols[key], volTag{label: label, isHBARaw: v.IsHBARaw})
			}
		}
	}
	for i := range drives {
		seenAssigned := make(map[string]bool)
		seenHBA := make(map[string]bool)
		candidates := []string{
			strings.ToLower(strings.TrimSpace(drives[i].ODataID)),
			strings.ToLower(strings.TrimSpace(drives[i].Location)),
			strings.ToLower(strings.TrimSpace(drives[i].LocationShort)),
		}
		for _, c := range candidates {
			if c == "" {
				continue
			}
			for _, tag := range refToVols[c] {
				if tag.isHBARaw {
					if !seenHBA[tag.label] {
						seenHBA[tag.label] = true
						drives[i].HBARawVolumes = append(drives[i].HBARawVolumes, tag.label)
					}
				} else {
					if !seenAssigned[tag.label] {
						seenAssigned[tag.label] = true
						drives[i].AssignedVolumes = append(drives[i].AssignedVolumes, tag.label)
					}
				}
			}
		}
	}
}

type sscConfigItem struct {
	ConfigURI     string
	SettingsURI   string
	Location      string
	SerialNumber  string
	LogicalDrives []map[string]interface{}
}

func parseSSCConfigObj(uri string, raw map[string]interface{}) sscConfigItem {
	settingsURI := nestedStr(raw, "@Redfish.Settings", "SettingsObject", "@odata.id")
	if settingsURI == "" {
		base := strings.TrimRight(uri, "/")
		if base != "" {
			settingsURI = base + "/settings/"
		}
	}
	var lds []map[string]interface{}
	for _, item := range asSlice(raw["LogicalDrives"]) {
		if m := asMap(item); m != nil {
			lds = append(lds, m)
		}
	}
	return sscConfigItem{
		ConfigURI:     uri,
		SettingsURI:   settingsURI,
		Location:      strVal(raw, "Location"),
		SerialNumber:  strVal(raw, "SerialNumber"),
		LogicalDrives: lds,
	}
}

func fetchSSCConfigs(ctx context.Context, client *Client, sysMap map[string]interface{}) []sscConfigItem {
	sscURI := nestedStr(sysMap, "Oem", "Hpe", "Links", "SmartStorageConfig", "@odata.id")
	if sscURI == "" {
		sscURI = "/redfish/v1/Systems/1/smartstorageconfig/"
	}
	body, err := client.GetJSON(ctx, sscURI)
	if err != nil {
		return nil
	}
	var root map[string]interface{}
	if json.Unmarshal(body, &root) != nil {
		return nil
	}
	var items []sscConfigItem
	if members := asSlice(root["Members"]); len(members) > 0 {
		for _, m := range members {
			mm := asMap(m)
			if mm == nil {
				continue
			}
			mURI := strVal(mm, "@odata.id")
			if mURI == "" {
				continue
			}
			if _, hasLD := mm["LogicalDrives"]; hasLD {
				items = append(items, parseSSCConfigObj(mURI, mm))
				continue
			}
			mb, merr := client.GetJSON(ctx, mURI)
			if merr == nil {
				var obj map[string]interface{}
				if json.Unmarshal(mb, &obj) == nil {
					items = append(items, parseSSCConfigObj(mURI, obj))
				}
			}
		}
		return items
	}
	if _, hasLD := root["LogicalDrives"]; hasLD || nestedStr(root, "@Redfish.Settings", "SettingsObject", "@odata.id") != "" {
		items = append(items, parseSSCConfigObj(sscURI, root))
	}
	return items
}

func matchSSCConfig(ctrlName, ctrlModel, ctrlSerial, ctrlLoc string, configs []sscConfigItem) (sscConfigItem, bool) {
	if len(configs) == 0 {
		return sscConfigItem{}, false
	}
	if ctrlSerial != "" {
		for _, cfg := range configs {
			if cfg.SerialNumber != "" && strings.EqualFold(cfg.SerialNumber, ctrlSerial) {
				return cfg, true
			}
		}
	}
	if ctrlLoc != "" {
		nLoc := strings.ToLower(strings.ReplaceAll(ctrlLoc, " ", ""))
		for _, cfg := range configs {
			cLoc := strings.ToLower(strings.ReplaceAll(cfg.Location, " ", ""))
			if cLoc != "" && (cLoc == nLoc || strings.Contains(cLoc, nLoc) || strings.Contains(nLoc, cLoc)) {
				return cfg, true
			}
		}
	}
	if len(configs) == 1 && !isRDELegacyExcluded(ctrlName, ctrlModel) {
		return configs[0], true
	}
	return sscConfigItem{}, false
}

func DiscoverHost(ctx context.Context, client *Client) ServerInventory {
	inv := ServerInventory{
		IP:     client.host,
		Status: StatusOK,
	}

	if err := client.Login(ctx); err != nil {
		var rfErr *RFError
		if errors.As(err, &rfErr) {
			inv.Status = rfErr.Status
			inv.Error = rfErr.Error()
		} else {
			inv.Status = StatusUnreachable
			inv.Error = client.redact(err.Error())
		}
		return inv
	}

	sysBody, err := client.GetJSON(ctx, "/redfish/v1/Systems/1")
	if err != nil {
		var rfErr *RFError
		if errors.As(err, &rfErr) {
			inv.Status = rfErr.Status
			inv.Error = rfErr.Error()
		} else {
			inv.Status = StatusHTTPError
			inv.Error = client.redact(err.Error())
		}
		return inv
	}
	var sysMap map[string]interface{}
	if err := json.Unmarshal(sysBody, &sysMap); err != nil {
		inv.Status = StatusBMCError
		inv.Error = "Systems/1 JSON 파싱 실패"
		return inv
	}
	inv.Model = strVal(sysMap, "Model")
	inv.PowerState = strVal(sysMap, "PowerState")
	inv.PostState = nestedStr(sysMap, "Oem", "Hpe", "PostState")

	fwVer := ""
	if mgrBody, merr := client.GetJSON(ctx, "/redfish/v1/Managers/1"); merr == nil {
		var mgrMap map[string]interface{}
		if json.Unmarshal(mgrBody, &mgrMap) == nil {
			fwVer = strVal(mgrMap, "FirmwareVersion")
		}
	}
	inv.Generation = detectGeneration(inv.Model, fwVer)

	var controllers []ControllerInfo

	// 1) Gen10 / Gen10 Plus SmartStorage (Smart Array SR)
	if inv.Generation != "Gen11" {
		sscConfigs := fetchSSCConfigs(ctx, client, sysMap)
		if rawCtrls, cerr := client.GetExpandedMembers(ctx, "/redfish/v1/Systems/1/SmartStorage/ArrayControllers"); cerr == nil && len(rawCtrls) > 0 {
			for _, rc := range rawCtrls {
				var cm map[string]interface{}
				if json.Unmarshal(rc, &cm) != nil {
					continue
				}
				cName := strVal(cm, "Name")
				cModel := strVal(cm, "Model")
				if cModel == "" {
					cModel = cName
				}
				if isRDELegacyExcluded(cName, cModel) {
					continue
				}
				cSerial := strVal(cm, "SerialNumber")
				cLoc := strVal(cm, "Location")
				cfg, ok := matchSSCConfig(cName, cModel, cSerial, cLoc, sscConfigs)
				if !ok {
					continue
				}

				drvURI := nestedStr(cm, "Links", "PhysicalDrives", "@odata.id")
				if drvURI == "" {
					drvURI = strings.TrimRight(strVal(cm, "@odata.id"), "/") + "/DiskDrives"
				}
				var drives []DriveInfo
				if rawDrvs, derr := client.GetExpandedMembers(ctx, drvURI); derr == nil {
					for _, rd := range rawDrvs {
						var dm map[string]interface{}
						if json.Unmarshal(rd, &dm) == nil {
							drives = append(drives, parseRedfishDrive(dm))
						}
					}
				}
				sortAndIndexDrives(drives)

				// Active LogicalDrives from smartstorageconfig/ (contains VolumeUniqueIdentifier & DataDrives)
				var volumes []VolumeInfo
				for idx, ld := range cfg.LogicalDrives {
					v := parseRedfishVolume(ld)
					if v.ID == "" {
						v.ID = strconv.Itoa(idx + 1)
					}
					if v.Name == "" {
						v.Name = "LogicalDrive-" + v.ID
					}
					volumes = append(volumes, v)
				}
				// Fallback if LogicalDrives came empty in sscConfig but exists under ArrayControllers/.../LogicalDrives
				if len(volumes) == 0 {
					ldURI := nestedStr(cm, "Links", "LogicalDrives", "@odata.id")
					if ldURI != "" {
						if rawLDs, lerr := client.GetExpandedMembers(ctx, ldURI); lerr == nil {
							for _, rl := range rawLDs {
								var lm map[string]interface{}
								if json.Unmarshal(rl, &lm) == nil {
									volumes = append(volumes, parseRedfishVolume(lm))
								}
							}
						}
					}
				}
				linkDrivesAndVolumes(drives, volumes)

				ctrl := ControllerInfo{
					ID:                     strVal(cm, "Id"),
					ODataID:                strVal(cm, "@odata.id"),
					Name:                   cName,
					Model:                  cModel,
					SerialNumber:           cSerial,
					Location:               cLoc,
					Backend:                "smartstorageconfig",
					IsBoot:                 isBootController(cName, cModel),
					ConfigURI:              cfg.ConfigURI,
					SettingsURI:            cfg.SettingsURI,
					Drives:                 drives,
					Volumes:                volumes,
					RawActiveLogicalDrives: cfg.LogicalDrives,
				}
				controllers = append(controllers, ctrl)
			}
		}
	}

	// 2) Standard Redfish /Systems/1/Storage (Gen10 Plus MR/RDE, Gen11 iLO 6, NS204i)
	if rawStorages, serr := client.GetExpandedMembers(ctx, "/redfish/v1/Systems/1/Storage"); serr == nil {
		for _, rs := range rawStorages {
			var sm map[string]interface{}
			if json.Unmarshal(rs, &sm) != nil {
				continue
			}
			sID := strVal(sm, "Id")
			sOData := strVal(sm, "@odata.id")
			sName := strVal(sm, "Name")
			sModel := ""
			sSerial := ""
			sLoc := ""

			// StorageControllers can be array or single map
			for _, scItem := range asSlice(sm["StorageControllers"]) {
				if scm := asMap(scItem); scm != nil {
					if sModel == "" {
						sModel = strVal(scm, "Model", "Name")
					}
					if sSerial == "" {
						sSerial = strVal(scm, "SerialNumber")
					}
					if sLoc == "" {
						sLoc = nestedStr(scm, "Location", "PartLocation", "ServiceLabel")
						if sLoc == "" {
							sLoc = strVal(scm, "Location")
						}
					}
				}
			}
			if sModel == "" {
				sModel = sName
			}

			// Deduplicate Gen10 read-only /Storage mirror of an already-discovered smartstorageconfig controller
			dup := false
			for _, existing := range controllers {
				if existing.Backend != "smartstorageconfig" {
					continue
				}
				if sSerial != "" && existing.SerialNumber != "" && strings.EqualFold(sSerial, existing.SerialNumber) {
					dup = true
					break
				}
				if inv.Generation == "Gen10" && !isRDELegacyExcluded(sName, sModel) {
					dup = true
					break
				}
			}
			if dup {
				continue
			}

			var drives []DriveInfo
			if drvColl := asMap(sm["Drives"]); drvColl != nil {
				if drvCollURI := strVal(drvColl, "@odata.id"); drvCollURI != "" {
					if rawDrvs, derr := client.GetExpandedMembers(ctx, drvCollURI); derr == nil {
						for _, rd := range rawDrvs {
							var dm map[string]interface{}
							if json.Unmarshal(rd, &dm) == nil {
								drives = append(drives, parseRedfishDrive(dm))
							}
						}
					}
				}
			} else if drvList := asSlice(sm["Drives"]); len(drvList) > 0 {
				for _, item := range drvList {
					dm := asMap(item)
					if dm == nil {
						continue
					}
					if _, hasCap := dm["CapacityBytes"]; hasCap || strVal(dm, "Protocol") != "" || strVal(dm, "MediaType") != "" {
						drives = append(drives, parseRedfishDrive(dm))
					} else if oid := strVal(dm, "@odata.id"); oid != "" {
						if db, derr := client.GetJSON(ctx, oid); derr == nil {
							var full map[string]interface{}
							if json.Unmarshal(db, &full) == nil {
								drives = append(drives, parseRedfishDrive(full))
							}
						}
					}
				}
			}
			sortAndIndexDrives(drives)

			volURI := nestedStr(sm, "Volumes", "@odata.id")
			var volumes []VolumeInfo
			if volURI != "" {
				if rawVols, verr := client.GetExpandedMembers(ctx, volURI); verr == nil {
					for _, rv := range rawVols {
						var vm map[string]interface{}
						if json.Unmarshal(rv, &vm) == nil {
							volumes = append(volumes, parseRedfishVolume(vm))
						}
					}
				}
			}
			linkDrivesAndVolumes(drives, volumes)

			if len(drives) == 0 && volURI == "" {
				continue
			}

			controllers = append(controllers, ControllerInfo{
				ID:           sID,
				ODataID:      sOData,
				Name:         sName,
				Model:        sModel,
				SerialNumber: sSerial,
				Location:     sLoc,
				Backend:      "redfish_storage",
				IsBoot:       isBootController(sName, sModel),
				VolumesURI:   volURI,
				Drives:       drives,
				Volumes:      volumes,
			})
		}
	}

	inv.Controllers = controllers
	if len(controllers) == 0 {
		inv.Status = StatusBMCError
		inv.Error = "사용 가능한 스토리지 컨트롤러를 찾지 못했습니다 (POST 미완료 또는 미지원)"
	}
	return inv
}
