package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type mockILO struct {
	mu                 sync.Mutex
	gen                string // "gen10", "gen10plus", "gen11"
	powerState         string
	supportsExp        bool
	failPostOnConflict bool
	expectUser         string
	expectPass         string
	writes             []string
	putPayloads        []map[string]interface{}
	postPayloads       []map[string]interface{}
	deletes            []string
	reboots            []string
	calls              int64
}

func (m *mockILO) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&m.calls, 1)

		// Session login
		if r.URL.Path == "/redfish/v1/SessionService/Sessions" && r.Method == http.MethodPost {
			var cred struct {
				UserName string `json:"UserName"`
				Password string `json:"Password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&cred)
			if cred.UserName != m.expectUser || cred.Password != m.expectPass {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":{"message":"Invalid credentials"}}`))
				return
			}
			w.Header().Set("X-Auth-Token", "tok-test-123")
			w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/1")
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"@odata.id":"/redfish/v1/SessionService/Sessions/1"}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/redfish/v1/SessionService/Sessions/") && r.Method == http.MethodDelete {
			w.WriteHeader(200)
			return
		}

		// Auth check
		tok := r.Header.Get("X-Auth-Token")
		u, p, hasBasic := r.BasicAuth()
		if tok != "tok-test-123" && !(hasBasic && u == m.expectUser && p == m.expectPass) {
			w.WriteHeader(401)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/redfish/v1/Systems/1" && r.Method == http.MethodGet:
			model := "ProLiant DL380 Gen10"
			switch m.gen {
			case "gen10plus":
				model = "ProLiant DL380 Gen10 Plus"
			case "gen11":
				model = "ProLiant DL380 Gen11"
			}
			ps := m.powerState
			if ps == "" {
				ps = "On"
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"Model":      model,
				"PowerState": ps,
				"Oem": map[string]interface{}{
					"Hpe": map[string]interface{}{
						"PostState": "FinishedPost",
						"Links": map[string]interface{}{
							"SmartStorageConfig": map[string]string{"@odata.id": "/redfish/v1/Systems/1/smartstorageconfig/"},
						},
					},
				},
			})

		case r.URL.Path == "/redfish/v1/Managers/1" && r.Method == http.MethodGet:
			fw := "iLO 5 v2.95"
			if m.gen == "gen11" {
				fw = "iLO 6 v1.50"
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"FirmwareVersion": fw})

		case r.URL.Path == "/redfish/v1/Systems/1/SmartStorage/ArrayControllers":
			if m.gen != "gen10" {
				w.WriteHeader(404)
				return
			}
			ctrlObj := map[string]interface{}{
				"@odata.id":    "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0",
				"Id":           "0",
				"Name":         "HPE Smart Array P408i-a SR Gen10",
				"Model":        "HPE Smart Array P408i-a SR Gen10",
				"SerialNumber": "SN-P408I-001",
				"Location":     "Slot 0",
				"Links": map[string]interface{}{
					"PhysicalDrives": map[string]string{"@odata.id": "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0/DiskDrives"},
				},
			}
			if m.supportsExp && strings.Contains(r.URL.RawQuery, "$expand") {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": []interface{}{ctrlObj}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": []interface{}{map[string]string{"@odata.id": "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0"}}})
			}

		case r.URL.Path == "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"@odata.id":    "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0",
				"Id":           "0",
				"Name":         "HPE Smart Array P408i-a SR Gen10",
				"Model":        "HPE Smart Array P408i-a SR Gen10",
				"SerialNumber": "SN-P408I-001",
				"Location":     "Slot 0",
				"Links": map[string]interface{}{
					"PhysicalDrives": map[string]string{"@odata.id": "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0/DiskDrives"},
				},
			})

		case r.URL.Path == "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0/DiskDrives":
			var members []interface{}
			for i := 1; i <= 10; i++ {
				loc := fmt.Sprintf("1I:1:%d", i)
				drv := map[string]interface{}{
					"@odata.id":     fmt.Sprintf("/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0/DiskDrives/%d", i),
					"Id":            fmt.Sprintf("%d", i),
					"Location":      loc,
					"InterfaceType": "SAS",
					"MediaType":     "HDD",
					"CapacityGB":    1200,
					"Status":        map[string]string{"Health": "OK"},
				}
				if m.supportsExp && strings.Contains(r.URL.RawQuery, "$expand") {
					members = append(members, drv)
				} else {
					members = append(members, map[string]string{"@odata.id": drv["@odata.id"].(string)})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": members})

		case strings.HasPrefix(r.URL.Path, "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0/DiskDrives/"):
			idStr := strings.TrimPrefix(r.URL.Path, "/redfish/v1/Systems/1/SmartStorage/ArrayControllers/0/DiskDrives/")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"@odata.id":     r.URL.Path,
				"Id":            idStr,
				"Location":      "1I:1:" + idStr,
				"InterfaceType": "SAS",
				"MediaType":     "HDD",
				"CapacityGB":    1200,
				"Status":        map[string]string{"Health": "OK"},
			})

		case r.URL.Path == "/redfish/v1/Systems/1/smartstorageconfig/" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"Location":     "Slot 0",
				"SerialNumber": "SN-P408I-001",
				"@Redfish.Settings": map[string]interface{}{
					"SettingsObject": map[string]string{"@odata.id": "/redfish/v1/Systems/1/smartstorageconfig/settings/"},
				},
				"LogicalDrives": []interface{}{
					map[string]interface{}{
						"LogicalDriveName":       "OS_RAID1",
						"VolumeUniqueIdentifier": "UID-OS-001",
						"Raid":                   "Raid1",
						"DataDrives":             []string{"1I:1:9", "1I:1:10"},
					},
				},
			})

		case r.URL.Path == "/redfish/v1/Systems/1/smartstorageconfig/settings/" && r.Method == http.MethodPut:
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.writes = append(m.writes, "PUT:"+r.URL.Path)
			m.putPayloads = append(m.putPayloads, body)
			m.mu.Unlock()
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"error":{"@Message.ExtendedInfo":[{"MessageId":"iLO.2.10.SystemResetRequired"}]}}`))

		case r.URL.Path == "/redfish/v1/Systems/1/Storage":
			switch m.gen {
			case "gen10":
				// Read-only mirror that must be deduplicated
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"Members": []interface{}{
						map[string]interface{}{
							"@odata.id": "/redfish/v1/Systems/1/Storage/DA000000",
							"Id":        "DA000000",
							"Name":      "HPE Smart Array P408i-a SR Gen10",
							"StorageControllers": []interface{}{
								map[string]interface{}{"Model": "HPE Smart Array P408i-a SR Gen10", "SerialNumber": "SN-P408I-001"},
							},
						},
					},
				})
			case "gen10plus":
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"Members": []interface{}{
						map[string]interface{}{
							"@odata.id": "/redfish/v1/Systems/1/Storage/NS000000",
							"Id":        "NS000000",
							"Name":      "NS204i-p Gen10 Plus Boot Controller",
							"StorageControllers": []interface{}{
								map[string]interface{}{"Model": "NS204i-p Gen10 Plus Boot Controller"},
							},
							"Drives": []interface{}{
								map[string]interface{}{"@odata.id": "/redfish/v1/Systems/1/Storage/NS000000/Drives/1", "Protocol": "NVMe", "MediaType": "SSD", "CapacityBytes": 480000000000, "Location": "Bay 1"},
							},
							"Volumes": map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/NS000000/Volumes"},
						},
						map[string]interface{}{
							"@odata.id": "/redfish/v1/Systems/1/Storage/DE040000",
							"Id":        "DE040000",
							"Name":      "HPE MR416i-a Gen10 Plus",
							"StorageControllers": []interface{}{
								map[string]interface{}{"Model": "HPE MR416i-a Gen10 Plus"},
							},
							"Drives":  map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/DE040000/Drives"},
							"Volumes": map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/DE040000/Volumes"},
						},
					},
				})
			case "gen11":
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"Members": []interface{}{
						map[string]interface{}{
							"@odata.id": "/redfish/v1/Systems/1/Storage/DE041000",
							"Id":        "DE041000",
							"Name":      "HPE SR932i-p Gen11",
							"StorageControllers": []interface{}{
								map[string]interface{}{"Model": "HPE SR932i-p Gen11"},
							},
							"Drives":  map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/DE041000/Drives"},
							"Volumes": map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/DE041000/Volumes"},
						},
					},
				})
			}

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE040000/Drives":
			var members []interface{}
			for i := 1; i <= 8; i++ {
				members = append(members, map[string]interface{}{
					"@odata.id":     fmt.Sprintf("/redfish/v1/Systems/1/Storage/DE040000/Drives/%d", i),
					"Id":            fmt.Sprintf("%d", i),
					"Protocol":      "NVMe",
					"MediaType":     "SSD",
					"CapacityBytes": 1920000000000,
					"PhysicalLocation": map[string]interface{}{
						"PartLocation": map[string]string{"ServiceLabel": fmt.Sprintf("Bay %d", i)},
					},
					"Status": map[string]string{"Health": "OK"},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": members})

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE040000/Volumes" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"Members": []interface{}{
					map[string]interface{}{
						"@odata.id":   "/redfish/v1/Systems/1/Storage/DE040000/Volumes/1",
						"Id":          "1",
						"DisplayName": "OldData",
						"RAIDType":    "RAID1",
						"Links": map[string]interface{}{
							"Drives": []interface{}{
								map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/DE040000/Drives/1"},
								map[string]string{"@odata.id": "/redfish/v1/Systems/1/Storage/DE040000/Drives/2"},
							},
						},
					},
				},
			})

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE040000/Volumes/1" && r.Method == http.MethodDelete:
			m.mu.Lock()
			m.writes = append(m.writes, "DELETE:"+r.URL.Path)
			m.deletes = append(m.deletes, r.URL.Path)
			m.mu.Unlock()
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"status":"deleted"}`))

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE040000/Volumes" && r.Method == http.MethodPost:
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.writes = append(m.writes, "POST:"+r.URL.Path)
			failNow := m.failPostOnConflict && len(m.deletes) == 0
			if !failNow {
				m.postPayloads = append(m.postPayloads, body)
			}
			m.mu.Unlock()
			if failNow {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":{"message":"Selected drive is already used by existing volume OldData"}}`))
				return
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"@odata.id":"/redfish/v1/Systems/1/Storage/DE040000/Volumes/2"}`))

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE041000/Drives":
			var members []interface{}
			for i := 1; i <= 8; i++ {
				members = append(members, map[string]interface{}{
					"@odata.id":     fmt.Sprintf("/redfish/v1/Systems/1/Storage/DE041000/Drives/sas%d", i),
					"Id":            fmt.Sprintf("sas%d", i),
					"Protocol":      "SAS",
					"MediaType":     "HDD",
					"CapacityBytes": 2400000000000,
					"PhysicalLocation": map[string]interface{}{
						"PartLocation": map[string]string{"ServiceLabel": fmt.Sprintf("1I:1:%d", i)},
					},
				})
			}
			for i := 1; i <= 8; i++ {
				members = append(members, map[string]interface{}{
					"@odata.id":     fmt.Sprintf("/redfish/v1/Systems/1/Storage/DE041000/Drives/nvme%d", i),
					"Id":            fmt.Sprintf("nvme%d", i),
					"Protocol":      "NVMe",
					"MediaType":     "SSD",
					"CapacityBytes": 3840000000000,
					"PhysicalLocation": map[string]interface{}{
						"PartLocation": map[string]string{"ServiceLabel": fmt.Sprintf("Bay %d", i+8)},
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": members})

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE041000/Volumes" && r.Method == http.MethodGet:
			// Gen11 SR HBA/Raw drives expose RAIDType=None, VolumeType=RawDevice (must NOT trigger conflict or DELETE)
			var hbaVols []interface{}
			for i := 1; i <= 8; i++ {
				hbaVols = append(hbaVols, map[string]interface{}{
					"@odata.id":  fmt.Sprintf("/redfish/v1/Systems/1/Storage/DE041000/Volumes/raw%d", i),
					"Id":         fmt.Sprintf("raw%d", i),
					"Name":       fmt.Sprintf("HBA_Raw_%d", i),
					"RAIDType":   "None",
					"VolumeType": "RawDevice",
					"Links": map[string]interface{}{
						"Drives": []interface{}{
							map[string]string{"@odata.id": fmt.Sprintf("/redfish/v1/Systems/1/Storage/DE041000/Drives/sas%d", i)},
						},
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": hbaVols})

		case strings.HasPrefix(r.URL.Path, "/redfish/v1/Systems/1/Storage/DE041000/Volumes/raw") && r.Method == http.MethodDelete:
			// Simulate Gen11 SR rejecting DELETE on HBA/Raw volume with 405
			w.WriteHeader(405)
			_, _ = w.Write([]byte(`{"error":{"message":"Method Not Allowed for RawDevice"}}`))

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/DE041000/Volumes" && r.Method == http.MethodPost:
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.writes = append(m.writes, "POST:"+r.URL.Path)
			m.postPayloads = append(m.postPayloads, body)
			m.mu.Unlock()
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"@odata.id":"/redfish/v1/Systems/1/Storage/DE041000/Volumes/1"}`))

		case r.URL.Path == "/redfish/v1/Systems/1/Storage/NS000000/Volumes" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Members": []interface{}{}})

		case r.URL.Path == "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset" && r.Method == http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.writes = append(m.writes, "RESET:"+body["ResetType"])
			m.reboots = append(m.reboots, body["ResetType"])
			m.mu.Unlock()
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"status":"resetting"}`))

		default:
			w.WriteHeader(404)
		}
	})
}

func startMockServer(t *testing.T, m *mockILO) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewTLSServer(m.handler())
	t.Cleanup(srv.Close)
	hostPort := strings.TrimPrefix(srv.URL, "https://")
	return srv, hostPort
}

func TestGen10SmartStorageCombinedPerDiskAndReboot(t *testing.T) {
	m := &mockILO{gen: "gen10", powerState: "On", supportsExp: false, expectUser: "admin", expectPass: "SecretPass!123"}
	_, host := startMockServer(t, m)

	c := NewClient(host, "admin", "SecretPass!123", 2*time.Second, 5*time.Second, 5*time.Second)
	defer c.Close()
	inv := DiscoverHost(context.Background(), c)
	if inv.Status != StatusOK || inv.Generation != "Gen10" {
		t.Fatalf("unexpected inv: %+v", inv)
	}
	if len(inv.Controllers) != 1 || inv.Controllers[0].Backend != "smartstorageconfig" {
		t.Fatalf("expected deduplicated 1 smartstorageconfig controller, got: %+v", inv.Controllers)
	}
	if len(inv.Controllers[0].Drives) != 10 {
		t.Fatalf("expected 10 drives, got %d", len(inv.Controllers[0].Drives))
	}

	// Combined RAID 0 on sda-sdh (preserves OS_RAID1 on 1I:1:9,10)
	menu := buildControllerMenu([]ServerInventory{inv})
	sum := BuildExecutionPlans([]ServerInventory{inv}, menu, "auto", "sda-sdh", "0", "combined", "DATA0", 262144, false)
	if sum.ReadyCount != 1 || sum.ConflictCount != 0 {
		t.Fatalf("expected ready=1 conflict=0, got %+v", sum)
	}
	res := ApplyHost(context.Background(), c, sum.Plans[0])
	if res.Status != "REBOOT_REQUIRED" || !res.RebootRequired {
		t.Fatalf("expected REBOOT_REQUIRED, got %+v", res)
	}
	if len(m.putPayloads) != 1 {
		t.Fatalf("expected 1 PUT payload, got %d", len(m.putPayloads))
	}
	if m.putPayloads[0]["DataGuard"] != "Permissive" {
		t.Fatalf("expected Permissive DataGuard when no deletes, got %v", m.putPayloads[0]["DataGuard"])
	}
	lds := m.putPayloads[0]["LogicalDrives"].([]interface{})
	if len(lds) != 2 {
		t.Fatalf("expected existing OS_RAID1 + new DATA0 = 2 LogicalDrives, got %d", len(lds))
	}

	// Per-disk RAID 0 (8 separate volumes)
	sumPer := BuildExecutionPlans([]ServerInventory{inv}, menu, "auto", "sda-sdh", "0", "per-disk", "DISK", 0, false)
	if len(sumPer.Plans[0].CreateVolumes) != 8 {
		t.Fatalf("expected 8 per-disk volumes, got %d", len(sumPer.Plans[0].CreateVolumes))
	}

	// Reboot test
	rebRes := RebootHost(context.Background(), c, sum.Plans[0])
	if rebRes.Status != "APPLIED" || len(m.reboots) != 1 || m.reboots[0] != "GracefulRestart" {
		t.Fatalf("expected GracefulRestart, got %+v, reboots=%v", rebRes, m.reboots)
	}
}

func TestGen10PlusBootExclusionConflictAndForceDelete(t *testing.T) {
	m := &mockILO{gen: "gen10plus", powerState: "Off", supportsExp: true, expectUser: "admin", expectPass: "SecretPass!123"}
	_, host := startMockServer(t, m)

	c := NewClient(host, "admin", "SecretPass!123", 2*time.Second, 5*time.Second, 5*time.Second)
	defer c.Close()
	inv := DiscoverHost(context.Background(), c)
	if inv.Status != StatusOK || inv.Generation != "Gen10Plus" {
		t.Fatalf("unexpected inv: %+v", inv)
	}
	if len(inv.Controllers) != 2 || !inv.Controllers[0].IsBoot {
		t.Fatalf("expected NS204 boot + MR416, got %+v", inv.Controllers)
	}
	menu := buildControllerMenu([]ServerInventory{inv})
	// Conflict without --force-delete
	sumNoDel := BuildExecutionPlans([]ServerInventory{inv}, menu, "auto", "nvme0n1-nvme7n1", "0", "combined", "", 0, false)
	if sumNoDel.ConflictCount != 1 || sumNoDel.ReadyCount != 0 {
		t.Fatalf("expected conflict=1, got %+v", sumNoDel)
	}
	if !strings.Contains(sumNoDel.RemediationMsg, "--force-delete") {
		t.Fatalf("missing --force-delete remediation hint")
	}

	// With --force-delete
	sumDel := BuildExecutionPlans([]ServerInventory{inv}, menu, "auto", "nvme0n1-nvme7n1", "10", "combined", "", 0, true)
	if sumDel.ReadyCount != 1 || !sumDel.HasDeletes {
		t.Fatalf("expected ready_with_delete, got %+v", sumDel)
	}
	res := ApplyHost(context.Background(), c, sumDel.Plans[0])
	if res.Status != "APPLIED" {
		t.Fatalf("expected APPLIED, got %+v", res)
	}
	if len(m.deletes) != 1 || len(m.postPayloads) != 1 || m.postPayloads[0]["RAIDType"] != "RAID10" {
		t.Fatalf("unexpected delete/post state: deletes=%v posts=%v", m.deletes, m.postPayloads)
	}

	// Off server should send ResetType=On
	reb := RebootHost(context.Background(), c, sumDel.Plans[0])
	if reb.Status != "APPLIED" || len(m.reboots) != 1 || m.reboots[0] != "On" {
		t.Fatalf("expected On for Off server, got %v", m.reboots)
	}
}

func TestGen11MixedProtocolRanges(t *testing.T) {
	m := &mockILO{gen: "gen11", supportsExp: true, expectUser: "admin", expectPass: "pw"}
	_, host := startMockServer(t, m)

	c := NewClient(host, "admin", "pw", 2*time.Second, 5*time.Second, 5*time.Second)
	defer c.Close()
	inv := DiscoverHost(context.Background(), c)
	if inv.Generation != "Gen11" || len(inv.Controllers) != 1 {
		t.Fatalf("unexpected Gen11 inv: %+v", inv)
	}
	ctrl := inv.Controllers[0]

	sas, err := ParseDiskRange("sda-sdh", ctrl)
	if err != nil || len(sas) != 8 {
		t.Fatalf("sda-sdh failed: %v %d", err, len(sas))
	}
	for _, d := range sas {
		if d.Protocol != "SAS" {
			t.Fatalf("expected SAS only, got %s", d.Protocol)
		}
	}

	nvme, err := ParseDiskRange("nvme0n1-nvme7n1", ctrl)
	if err != nil || len(nvme) != 8 {
		t.Fatalf("nvme0n1-nvme7n1 failed: %v %d", err, len(nvme))
	}
	for _, d := range nvme {
		if d.Protocol != "NVMe" {
			t.Fatalf("expected NVMe only, got %s", d.Protocol)
		}
	}

	phys, err := ParseDiskRange("1I:1:1-1I:1:8", ctrl)
	if err != nil || len(phys) != 8 {
		t.Fatalf("physical range failed: %v %d", err, len(phys))
	}

	// Verify Gen11 HBA/Raw (RAIDType=None) does NOT trigger conflict or DELETE (405)
	menu := buildControllerMenu([]ServerInventory{inv})
	sumHBA := BuildExecutionPlans([]ServerInventory{inv}, menu, "auto", "sda-sdh", "0", "combined", "", 0, false)
	if sumHBA.ConflictCount != 0 || sumHBA.ReadyCount != 1 || sumHBA.HBARawHosts != 1 {
		t.Fatalf("expected HBA/Raw to be READY without conflict, got %+v", sumHBA)
	}
	resHBA := ApplyHost(context.Background(), c, sumHBA.Plans[0])
	if resHBA.Status != "APPLIED" {
		t.Fatalf("expected Gen11 HBA/Raw POST to succeed without DELETE 405, got %+v", resHBA)
	}
	if len(m.deletes) != 0 || len(m.postPayloads) != 1 {
		t.Fatalf("expected 0 deletes and 1 post, got deletes=%v posts=%d", m.deletes, len(m.postPayloads))
	}
}

func TestWarmupAuthFailStops500Fleet(t *testing.T) {
	m := &mockILO{gen: "gen11", supportsExp: true, expectUser: "admin", expectPass: "correct-pw"}
	_, host := startMockServer(t, m)

	hosts := make([]string, 50)
	for i := 0; i < len(hosts); i++ {
		hosts[i] = host
	}
	var prog bytes.Buffer
	_, err := DiscoverFleet(context.Background(), hosts, "admin", "wrong-pw", 16, 2*time.Second, 5*time.Second, 5*time.Second, &prog)
	if err == nil || !strings.Contains(err.Error(), "인증 실패") {
		t.Fatalf("expected warmup AUTH_FAIL abort, got err=%v", err)
	}
	if atomic.LoadInt64(&m.calls) > 3 {
		t.Fatalf("warmup should stop immediately on 401 without calling remaining hosts, calls=%d", m.calls)
	}
}

func TestScale500HostsDiscoveryApplyAndDryRun(t *testing.T) {
	m := &mockILO{gen: "gen11", supportsExp: true, expectUser: "admin", expectPass: "SuperSecret99!"}
	_, host := startMockServer(t, m)

	const nHosts = 500
	hosts := make([]string, 0, nHosts)
	for i := 0; i < 490; i++ {
		hosts = append(hosts, host)
	}
	for i := 0; i < 10; i++ {
		// Unreachable port
		hosts = append(hosts, "127.0.0.1:1")
	}

	start := time.Now()
	var prog bytes.Buffer
	invs, err := DiscoverFleet(context.Background(), hosts, "admin", "SuperSecret99!", 64, 1*time.Second, 5*time.Second, 5*time.Second, &prog)
	if err != nil {
		t.Fatalf("DiscoverFleet 500 failed: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 20*time.Second {
		t.Fatalf("500-host discovery took too long: %v", elapsed)
	}

	okCnt, errCnt := 0, 0
	for _, inv := range invs {
		if inv.Status == StatusOK {
			okCnt++
		} else {
			errCnt++
		}
	}
	if okCnt != 490 || errCnt != 10 {
		t.Fatalf("expected 490 ok / 10 err, got %d / %d", okCnt, errCnt)
	}

	menu := buildControllerMenu(invs)
	sum := BuildExecutionPlans(invs, menu, "auto", "nvme0n1-nvme7n1", "0", "combined", "", 0, false)
	if sum.ReadyCount != 490 || sum.ErrorCount != 10 {
		t.Fatalf("unexpected plan counts: %+v", sum)
	}

	// Test Dry-Run CLI flow end-to-end with >30 distinct hosts (triggers grouped fleet summary) in temp dir
	var distinctHosts []string
	for i := 0; i < 35; i++ {
		ms := &mockILO{gen: "gen11", supportsExp: true, expectUser: "admin", expectPass: "SuperSecret99!"}
		_, h := startMockServer(t, ms)
		distinctHosts = append(distinctHosts, h)
	}
	for i := 1; i <= 5; i++ {
		distinctHosts = append(distinctHosts, fmt.Sprintf("127.0.0.1:%d", i))
	}
	tmpDir := t.TempDir()
	wlPath := filepath.Join(tmpDir, "worklist.txt")
	if err := os.WriteFile(wlPath, []byte(strings.Join(distinctHosts, "\n")), 0644); err != nil {
		t.Fatal(err)
	}
	origWD, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origWD) }()

	cfg, err := parseArgs([]string{"-w", wlPath, "-f", "64", "--dial-timeout", "1", "--dry-run"})
	if err != nil {
		t.Fatal(err)
	}
	stdinData := "admin\nauto\nnvme0n1-nvme7n1\n0\n1\ny\n"
	var stdout, stderr bytes.Buffer
	passFn := func(p string, r *bufio.Reader) (string, error) {
		return "SuperSecret99!", nil
	}
	code := runInteractive(cfg, strings.NewReader(stdinData), &stdout, &stderr, passFn)
	if code != 0 {
		t.Fatalf("dry-run exit=%d, stdout=%s, stderr=%s", code, stdout.String(), stderr.String())
	}
	if len(m.writes) != 0 {
		t.Fatalf("dry-run must perform 0 writes, got %v", m.writes)
	}
	if strings.Contains(stdout.String(), "SuperSecret99!") || strings.Contains(stderr.String(), "SuperSecret99!") {
		t.Fatalf("password leaked to output")
	}
	if !strings.Contains(stdout.String(), "구성 그룹별 집계표") {
		t.Fatalf("expected grouped fleet summary for 500 hosts")
	}

	// Test interactive apply with 2 servers (Gen10 + Gen10Plus) and prompt confirmation
	m10 := &mockILO{gen: "gen10", powerState: "On", supportsExp: true, expectUser: "admin", expectPass: "Secret1"}
	_, h10 := startMockServer(t, m10)
	wl2 := filepath.Join(tmpDir, "wl2.txt")
	_ = os.WriteFile(wl2, []byte(h10+"\n"), 0644)
	cfg2, _ := parseArgs([]string{"-w", wl2, "-f", "10"})
	stdout.Reset()
	stderr.Reset()
	passFn2 := func(p string, r *bufio.Reader) (string, error) { return "Secret1", nil }
	// ID=admin, ctrl=auto, range=sda-sdh, raid=0, mode=1, apply=y, reboot=y
	code2 := runInteractive(cfg2, strings.NewReader("admin\nauto\nsda-sdh\n0\n1\ny\ny\n"), &stdout, &stderr, passFn2)
	if code2 != 0 {
		t.Fatalf("apply exit=%d stdout=%s stderr=%s", code2, stdout.String(), stderr.String())
	}
	outStr := stdout.String()
	idxList := strings.Index(outStr, "재부팅이 필요한 서버 목록")
	idxPrompt := strings.Index(outStr, "일괄 재부팅하시겠습니까")
	if idxList < 0 || idxPrompt < 0 || idxList > idxPrompt {
		t.Fatalf("reboot list must be printed BEFORE reboot prompt:\n%s", outStr)
	}
	if len(m10.reboots) != 1 || m10.reboots[0] != "GracefulRestart" {
		t.Fatalf("expected reboot triggered, got %v", m10.reboots)
	}
	_ = io.Discard
}

func TestStyler(t *testing.T) {
	on := Styler{enabled: true}
	if got := on.Red("ERR"); got != "\033[31mERR\033[0m" {
		t.Fatalf("unexpected enabled Red output: %q", got)
	}
	if got := on.BoldRed("FAIL"); got != "\033[1;31mFAIL\033[0m" {
		t.Fatalf("unexpected enabled BoldRed output: %q", got)
	}
	off := Styler{enabled: false}
	if got := off.Red("ERR"); got != "ERR" {
		t.Fatalf("unexpected disabled Red output: %q", got)
	}
	var buf bytes.Buffer
	if newStyler(&buf).enabled {
		t.Fatalf("bytes.Buffer should not enable ANSI color by default")
	}
}

func TestResultListsAndForceTrySkipped(t *testing.T) {
	// 1) Gen11 성공 서버
	mOK := &mockILO{gen: "gen11", supportsExp: true, expectUser: "admin", expectPass: "Secret1"}
	_, hostOK := startMockServer(t, mOK)

	// 2) Gen10Plus NVMe 기존 볼륨 충돌 서버 (삭제 없이 강제 POST 시 400 반환)
	mConf := &mockILO{gen: "gen10plus", powerState: "On", supportsExp: true, failPostOnConflict: true, expectUser: "admin", expectPass: "Secret1"}
	_, hostConf := startMockServer(t, mConf)

	// 3) 연결 불가 서버
	hostDead := "127.0.0.1:1"

	tmpDir := t.TempDir()
	wlPath := filepath.Join(tmpDir, "worklist.txt")
	if err := os.WriteFile(wlPath, []byte(strings.Join([]string{hostOK, hostConf, hostDead}, "\n")), 0644); err != nil {
		t.Fatal(err)
	}

	origWD, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origWD) }()

	// 첫 실행: 1-8번 디스크 선택 -> Gen11(1-8 SAS) 성공, Gen10Plus(1-8 NVMe Bay1/Bay2 충돌 -> CONFLICT), dead(UNREACHABLE -> ERROR)
	// 입력 순서:
	//   ID: admin
	//   ctrl: auto
	//   range: 1-8
	//   raid: 0
	//   mode: 1
	//   충돌 처리: 1 (스킵하고 정상만 진행)
	//   적용 확인: y
	//   스킵 강제 시도: 2 (삭제 없이 그대로 강제 시도 -> 400 실패 -> FAILED 기록)
	cfg, err := parseArgs([]string{"-w", wlPath, "-f", "4", "--dial-timeout", "1"})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	passFn := func(p string, r *bufio.Reader) (string, error) { return "Secret1", nil }
	stdinData := "admin\nauto\n1-8\n0\n1\n1\ny\n2\n"
	code := runInteractive(cfg, strings.NewReader(stdinData), &stdout, &stderr, passFn)
	if code != 1 {
		t.Fatalf("expected exit code 1 because of failures, got %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}

	// Find generated log dir
	matches, err := filepath.Glob(filepath.Join(tmpDir, "logs", "raid_*"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected 1 log dir, got %v (err=%v)", matches, err)
	}
	logDir := matches[0]

	readTrim := func(name string) string {
		b, rerr := os.ReadFile(filepath.Join(logDir, name))
		if rerr != nil {
			t.Fatalf("failed to read %s: %v", name, rerr)
		}
		s := string(b)
		if strings.Contains(s, "\x1b[") {
			t.Fatalf("%s must not contain ANSI escape codes: %q", name, s)
		}
		return s
	}

	succ := readTrim("success_ips.txt")
	if strings.TrimSpace(succ) != hostOK {
		t.Fatalf("expected success_ips.txt=%q, got %q", hostOK, succ)
	}

	deadList := readTrim("timeout_unreachable_ips.txt")
	if strings.TrimSpace(deadList) != hostDead {
		t.Fatalf("expected timeout_unreachable_ips.txt=%q, got %q", hostDead, deadList)
	}

	failList := readTrim("failed_ips.txt")
	if !strings.Contains(failList, hostDead) || !strings.Contains(failList, hostConf) {
		t.Fatalf("expected failed_ips.txt to contain both dead(%s) and force-tried conflict(%s), got:\n%s", hostDead, hostConf, failList)
	}

	failDetail := readTrim("failed_detail.txt")
	if (!strings.Contains(failDetail, "DISCOVERY/UNREACHABLE") && !strings.Contains(failDetail, "DISCOVERY/TIMEOUT")) || !strings.Contains(failDetail, "APPLY/HTTP_400") {
		t.Fatalf("expected detailed stage/code in failed_detail.txt, got:\n%s", failDetail)
	}
	if !strings.Contains(failDetail, "OldData") {
		t.Fatalf("expected full untruncated error detail in failed_detail.txt, got:\n%s", failDetail)
	}

	// 스킵 강제 시도 후 스킵은 0대가 되어야 하므로 skipped_ips.txt는 존재하지 않아야 함
	if _, statErr := os.Stat(filepath.Join(logDir, "skipped_ips.txt")); statErr == nil {
		t.Fatalf("skipped_ips.txt should be removed after all skipped hosts were retried")
	}

	outStr := stdout.String()
	if !strings.Contains(outStr, "스킵 장비 강제 시도 반영 후 최종 결과 요약") || !strings.Contains(outStr, "실패 / 실행 불가 상세 내역 (2대)") {
		t.Fatalf("unexpected stdout summary:\n%s", outStr)
	}
}
