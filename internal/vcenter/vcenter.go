package vcenter

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/view"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"

	"esxi-vm-delete/internal/esxi"
	"esxi-vm-delete/internal/list"
)

// Options configures vCenter API execution.
type Options struct {
	VCenterIP   string
	User        string
	Password    string
	Datacenter  string
	Concurrency int
	DryRun      bool
}

// HostResult holds the outcome for a single ESXi host.
type HostResult struct {
	Host      string
	VMs       []esxi.VMResult
	HostError string // "", "HOST_NOT_FOUND", "HOST_AMBIGUOUS", or "VC_ERROR"
	ErrorText string
}

type dsInfo struct {
	ref  types.ManagedObjectReference
	name string
}

type vmJob struct {
	hostIdx     int
	vmIdx       int
	host        string
	vmName      string
	targetHost  mo.HostSystem
	dc          *object.Datacenter
	hostDS      []dsInfo
	matchedVM   *mo.VirtualMachine
	shouldClean bool
	dsDir       string
	dsName      string
}

// RunAll deletes or inspects target VMs directly via the vCenter API so that
// inventory, tags, datastore files, and FreeSpace cache are immediately ready
// for V2 vm_setup.sh / vm_create.
func RunAll(ctx context.Context, targets []list.HostTarget, opts Options) ([]HostResult, error) {
	if opts.VCenterIP == "" {
		return nil, fmt.Errorf("vCenter IP/host is required")
	}
	if opts.User == "" {
		opts.User = "lscsystems@vsphere.local"
	}
	if opts.Password == "" {
		return nil, fmt.Errorf("vCenter password is required (set VC_PASSWORD or -vc-pass)")
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 24
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	u := &url.URL{Scheme: "https", Host: opts.VCenterIP, Path: "/sdk"}
	u.User = url.UserPassword(opts.User, opts.Password)

	client, err := govmomi.NewClient(ctx, u, true)
	if err != nil {
		return nil, fmt.Errorf("vCenter connect failed (%s): %w", opts.VCenterIP, err)
	}
	defer client.Logout(ctx)

	dcs, err := listDatacenters(ctx, client, opts.Datacenter)
	if err != nil {
		return nil, err
	}

	allHosts, allVMs, hostDC, err := loadInventory(ctx, client, dcs)
	if err != nil {
		return nil, err
	}

	dsByRef, err := loadDatastores(ctx, client, allHosts)
	if err != nil {
		return nil, err
	}

	hostNameByRef := make(map[types.ManagedObjectReference]string, len(allHosts))
	for _, h := range allHosts {
		hostNameByRef[h.Self] = h.Name
	}

	vmsByName := make(map[string][]mo.VirtualMachine)
	for _, vm := range allVMs {
		vmsByName[vm.Name] = append(vmsByName[vm.Name], vm)
	}

	results := make([]HostResult, len(targets))
	var jobs []vmJob

	for hi, target := range targets {
		res := HostResult{Host: target.Host}
		host, matchCount := matchHost(allHosts, target.Host)
		if matchCount == 0 {
			res.HostError = "HOST_NOT_FOUND"
			res.ErrorText = "host_not_found_in_vcenter"
			results[hi] = res
			continue
		}
		if matchCount > 1 {
			res.HostError = "HOST_AMBIGUOUS"
			res.ErrorText = fmt.Sprintf("multiple_hosts_matched:%d", matchCount)
			results[hi] = res
			continue
		}

		res.VMs = make([]esxi.VMResult, len(target.VMs))
		var hostDS []dsInfo
		for _, dsRef := range host.Datastore {
			if d, ok := dsByRef[dsRef]; ok {
				hostDS = append(hostDS, dsInfo{ref: d.Self, name: d.Summary.Name})
			}
		}

		for vi, vmName := range target.VMs {
			res.VMs[vi] = esxi.VMResult{VM: vmName}
			cands := vmsByName[vmName]

			if len(cands) > 1 {
				res.VMs[vi].Status = "FAIL"
				res.VMs[vi].Detail = fmt.Sprintf("duplicate_vm_in_vcenter:%d", len(cands))
				continue
			}

			if len(cands) == 1 {
				vm := cands[0]
				if err := checkVMOwnership(vm, host.Self, hostNameByRef); err != nil {
					res.VMs[vi].Status = "FAIL"
					res.VMs[vi].Detail = err.Error()
					continue
				}
				vmCopy := vm
				jobs = append(jobs, vmJob{
					hostIdx:    hi,
					vmIdx:      vi,
					host:       target.Host,
					vmName:     vmName,
					targetHost: host,
					dc:         hostDC[host.Self],
					hostDS:     hostDS,
					matchedVM:  &vmCopy,
				})
				continue
			}

			jobs = append(jobs, vmJob{
				hostIdx:     hi,
				vmIdx:       vi,
				host:        target.Host,
				vmName:      vmName,
				targetHost:  host,
				dc:          hostDC[host.Self],
				hostDS:      hostDS,
				shouldClean: true,
			})
		}

		results[hi] = res
	}

	if len(jobs) == 0 {
		return results, nil
	}

	fm := object.NewFileManager(client.Client)
	refreshDS := make(map[types.ManagedObjectReference]struct{})
	var refreshMu sync.Mutex
	markRefresh := func(list []dsInfo) {
		refreshMu.Lock()
		defer refreshMu.Unlock()
		for _, d := range list {
			refreshDS[d.ref] = struct{}{}
		}
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, conc)

	for ji := range jobs {
		wg.Add(1)
		job := jobs[ji]
		go func(j vmJob) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[j.hostIdx].VMs[j.vmIdx] = esxi.VMResult{
					VM:     j.vmName,
					Status: "FAIL",
					Detail: ctx.Err().Error(),
				}
				return
			}

			if opts.DryRun {
				results[j.hostIdx].VMs[j.vmIdx] = inspectJob(ctx, client, j)
				return
			}

			vmRes, touched := executeJob(ctx, client, fm, j, allVMs)
			results[j.hostIdx].VMs[j.vmIdx] = vmRes
			if touched {
				markRefresh(j.hostDS)
			}
		}(job)
	}
	wg.Wait()

	if opts.DryRun {
		return results, nil
	}

	// Refresh modified datastores so V2 vm_create sees up-to-date FreeSpace immediately.
	if len(refreshDS) > 0 {
		var rwg sync.WaitGroup
		rsem := make(chan struct{}, conc)
		for ref := range refreshDS {
			rwg.Add(1)
			go func(dsRef types.ManagedObjectReference) {
				defer rwg.Done()
				select {
				case rsem <- struct{}{}:
					defer func() { <-rsem }()
				case <-ctx.Done():
					return
				}
				_, _ = methods.RefreshDatastore(ctx, client.Client, &types.RefreshDatastore{This: dsRef})
			}(ref)
		}
		rwg.Wait()
	}

	// Post-delete verification using the same ContainerView query V2 vm_create runs.
	remaining, err := loadVMNames(ctx, client, dcs)
	if err != nil {
		for hi := range results {
			for vi := range results[hi].VMs {
				st := results[hi].VMs[vi].Status
				if st == "DELETED" || st == "CLEANED_DIR" {
					results[hi].VMs[vi].Status = "FAIL"
					results[hi].VMs[vi].Detail = "verify_failed:" + oneLine(err.Error())
				}
			}
		}
		return results, nil
	}

	for hi := range results {
		for vi := range results[hi].VMs {
			st := results[hi].VMs[vi].Status
			if st != "DELETED" && st != "CLEANED_DIR" {
				continue
			}
			vmName := results[hi].VMs[vi].VM
			if remaining[vmName] {
				results[hi].VMs[vi].Status = "FAIL"
				results[hi].VMs[vi].Detail = "still_in_vcenter"
			} else {
				results[hi].VMs[vi].Detail = "verified_clean"
			}
		}
	}

	return results, nil
}

func inspectJob(ctx context.Context, client *govmomi.Client, j vmJob) esxi.VMResult {
	if j.matchedVM != nil {
		vm := j.matchedVM
		pathStr := ""
		if vm.Config != nil {
			pathStr = vm.Config.Files.VmPathName
		}
		detail := fmt.Sprintf("state=%s conn=%s", vm.Runtime.PowerState, vm.Runtime.ConnectionState)
		if pathStr != "" {
			detail += " path=" + pathStr
		}
		return esxi.VMResult{
			VM:     j.vmName,
			Status: "DRYRUN",
			Detail: detail,
		}
	}

	var leftover []string
	for _, d := range j.hostDS {
		dsObj := object.NewDatastore(client.Client, d.ref)
		_, err := dsObj.Stat(ctx, j.vmName)
		if err == nil {
			leftover = append(leftover, fmt.Sprintf("[%s] %s", d.name, j.vmName))
		}
	}
	if len(leftover) > 0 {
		return esxi.VMResult{
			VM:     j.vmName,
			Status: "DRYRUN",
			Detail: "unregistered leftover_dir=" + strings.Join(leftover, ","),
		}
	}
	return esxi.VMResult{
		VM:     j.vmName,
		Status: "NOT_FOUND",
		Detail: "ready_to_create",
	}
}

func executeJob(ctx context.Context, client *govmomi.Client, fm *object.FileManager, j vmJob, allVMs []mo.VirtualMachine) (esxi.VMResult, bool) {
	if j.matchedVM != nil {
		vm := j.matchedVM
		vmObj := object.NewVirtualMachine(client.Client, vm.Self)

		var vmPath string
		if vm.Config != nil {
			vmPath = vm.Config.Files.VmPathName
		}

		if vm.Runtime.ConnectionState == types.VirtualMachineConnectionStateConnected &&
			(vm.Runtime.PowerState == types.VirtualMachinePowerStatePoweredOn ||
				vm.Runtime.PowerState == types.VirtualMachinePowerStateSuspended) {
			task, err := vmObj.PowerOff(ctx)
			if err != nil {
				return esxi.VMResult{VM: j.vmName, Status: "FAIL", Detail: "poweroff_failed:" + oneLine(err.Error())}, false
			}
			if err := task.Wait(ctx); err != nil {
				return esxi.VMResult{VM: j.vmName, Status: "FAIL", Detail: "poweroff_wait_failed:" + oneLine(err.Error())}, false
			}
		}

		task, err := vmObj.Destroy(ctx)
		if err == nil {
			err = task.Wait(ctx)
		}
		if err != nil {
			// Fallback for orphaned/inaccessible objects where Destroy fails.
			if unregErr := vmObj.Unregister(ctx); unregErr != nil {
				return esxi.VMResult{
					VM:     j.vmName,
					Status: "FAIL",
					Detail: "destroy_failed:" + oneLine(err.Error()),
				}, false
			}
			if dsName, dirName, ok := extractVMPathDir(vmPath); ok && isSafeDirName(dirName) {
				if !isDirReferenced(dsName, dirName, allVMs, vm.Self) {
					dsPath := fmt.Sprintf("[%s] %s", dsName, dirName)
					if dt, derr := fm.DeleteDatastoreFile(ctx, dsPath, j.dc); derr == nil {
						_ = dt.Wait(ctx)
					}
				}
			}
		}

		return esxi.VMResult{
			VM:     j.vmName,
			Status: "DELETED",
			Detail: "pending_verify",
		}, true
	}

	// Not in vCenter inventory: check and clean leftover datastore directories matching <vmName>.
	cleanedAny := false
	for _, d := range j.hostDS {
		dsObj := object.NewDatastore(client.Client, d.ref)
		_, err := dsObj.Stat(ctx, j.vmName)
		if err != nil {
			if isNotFoundErr(err) {
				continue
			}
			return esxi.VMResult{
				VM:     j.vmName,
				Status: "FAIL",
				Detail: "datastore_stat_failed:" + oneLine(err.Error()),
			}, cleanedAny
		}

		if isDirReferenced(d.name, j.vmName, allVMs, types.ManagedObjectReference{}) {
			return esxi.VMResult{
				VM:     j.vmName,
				Status: "FAIL",
				Detail: fmt.Sprintf("dir_referenced_by_other_vm:[%s] %s", d.name, j.vmName),
			}, cleanedAny
		}

		dsPath := fmt.Sprintf("[%s] %s", d.name, j.vmName)
		dt, derr := fm.DeleteDatastoreFile(ctx, dsPath, j.dc)
		if derr != nil {
			return esxi.VMResult{
				VM:     j.vmName,
				Status: "FAIL",
				Detail: "dir_delete_failed:" + oneLine(derr.Error()),
			}, cleanedAny
		}
		if derr := dt.Wait(ctx); derr != nil {
			return esxi.VMResult{
				VM:     j.vmName,
				Status: "FAIL",
				Detail: "dir_delete_wait_failed:" + oneLine(derr.Error()),
			}, cleanedAny
		}
		cleanedAny = true
	}

	if !cleanedAny {
		return esxi.VMResult{
			VM:     j.vmName,
			Status: "NOT_FOUND",
			Detail: "already_clean",
		}, false
	}
	return esxi.VMResult{
		VM:     j.vmName,
		Status: "CLEANED_DIR",
		Detail: "pending_verify",
	}, true
}

func listDatacenters(ctx context.Context, client *govmomi.Client, name string) ([]*object.Datacenter, error) {
	finder := find.NewFinder(client.Client, true)
	if name != "" {
		dc, err := finder.Datacenter(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("datacenter %q not found: %w", name, err)
		}
		return []*object.Datacenter{dc}, nil
	}
	dcs, err := finder.DatacenterList(ctx, "*")
	if err != nil || len(dcs) == 0 {
		return nil, fmt.Errorf("failed to list datacenters: %w", err)
	}
	return dcs, nil
}

func loadInventory(ctx context.Context, client *govmomi.Client, dcs []*object.Datacenter) (
	[]mo.HostSystem,
	[]mo.VirtualMachine,
	map[types.ManagedObjectReference]*object.Datacenter,
	error,
) {
	mgr := view.NewManager(client.Client)

	type dcInv struct {
		dc    *object.Datacenter
		hosts []mo.HostSystem
		vms   []mo.VirtualMachine
		err   error
	}
	invs := make([]dcInv, len(dcs))
	var wg sync.WaitGroup
	for i, dc := range dcs {
		wg.Add(1)
		go func(idx int, dc *object.Datacenter) {
			defer wg.Done()
			inv := &invs[idx]
			inv.dc = dc

			hostView, err := mgr.CreateContainerView(ctx, dc.Reference(), []string{"HostSystem"}, true)
			if err != nil {
				inv.err = fmt.Errorf("[%s] host view failed: %w", dc.Name(), err)
				return
			}
			err = hostView.Retrieve(ctx, []string{"HostSystem"}, []string{"name", "datastore"}, &inv.hosts)
			_ = hostView.Destroy(ctx)
			if err != nil {
				inv.err = fmt.Errorf("[%s] host retrieve failed: %w", dc.Name(), err)
				return
			}

			vmView, err := mgr.CreateContainerView(ctx, dc.Reference(), []string{"VirtualMachine"}, true)
			if err != nil {
				inv.err = fmt.Errorf("[%s] vm view failed: %w", dc.Name(), err)
				return
			}
			err = vmView.Retrieve(ctx, []string{"VirtualMachine"}, []string{
				"name",
				"runtime.host",
				"runtime.powerState",
				"runtime.connectionState",
				"config.files.vmPathName",
			}, &inv.vms)
			_ = vmView.Destroy(ctx)
			if err != nil {
				inv.err = fmt.Errorf("[%s] vm retrieve failed: %w", dc.Name(), err)
			}
		}(i, dc)
	}
	wg.Wait()

	var allHosts []mo.HostSystem
	var allVMs []mo.VirtualMachine
	hostDC := make(map[types.ManagedObjectReference]*object.Datacenter)
	for _, inv := range invs {
		if inv.err != nil {
			return nil, nil, nil, inv.err
		}
		for _, h := range inv.hosts {
			hostDC[h.Self] = inv.dc
		}
		allHosts = append(allHosts, inv.hosts...)
		allVMs = append(allVMs, inv.vms...)
	}
	return allHosts, allVMs, hostDC, nil
}

func loadDatastores(ctx context.Context, client *govmomi.Client, hosts []mo.HostSystem) (map[types.ManagedObjectReference]mo.Datastore, error) {
	refSet := make(map[types.ManagedObjectReference]struct{})
	for _, h := range hosts {
		for _, r := range h.Datastore {
			refSet[r] = struct{}{}
		}
	}
	dsByRef := make(map[types.ManagedObjectReference]mo.Datastore, len(refSet))
	if len(refSet) == 0 {
		return dsByRef, nil
	}
	refs := make([]types.ManagedObjectReference, 0, len(refSet))
	for r := range refSet {
		refs = append(refs, r)
	}
	var dsList []mo.Datastore
	if err := property.DefaultCollector(client.Client).Retrieve(ctx, refs, []string{"summary"}, &dsList); err != nil {
		return nil, fmt.Errorf("datastore retrieve failed: %w", err)
	}
	for _, d := range dsList {
		dsByRef[d.Self] = d
	}
	return dsByRef, nil
}

func loadVMNames(ctx context.Context, client *govmomi.Client, dcs []*object.Datacenter) (map[string]bool, error) {
	mgr := view.NewManager(client.Client)
	type res struct {
		vms []mo.VirtualMachine
		err error
	}
	out := make([]res, len(dcs))
	var wg sync.WaitGroup
	for i, dc := range dcs {
		wg.Add(1)
		go func(idx int, dc *object.Datacenter) {
			defer wg.Done()
			v, err := mgr.CreateContainerView(ctx, dc.Reference(), []string{"VirtualMachine"}, true)
			if err != nil {
				out[idx].err = err
				return
			}
			err = v.Retrieve(ctx, []string{"VirtualMachine"}, []string{"name"}, &out[idx].vms)
			_ = v.Destroy(ctx)
			out[idx].err = err
		}(i, dc)
	}
	wg.Wait()

	names := make(map[string]bool)
	for _, r := range out {
		if r.err != nil {
			return nil, r.err
		}
		for _, vm := range r.vms {
			names[vm.Name] = true
		}
	}
	return names, nil
}

func shortName(name string) string {
	return strings.Split(name, ".")[0]
}

// matchHost matches bm against hosts using V2 vm_create rules:
// exact name first, then shortName (prefix before '.').
func matchHost(hosts []mo.HostSystem, bm string) (mo.HostSystem, int) {
	var exact []mo.HostSystem
	for _, h := range hosts {
		if h.Name == bm {
			exact = append(exact, h)
		}
	}
	if len(exact) == 1 {
		return exact[0], 1
	}
	if len(exact) > 1 {
		return mo.HostSystem{}, len(exact)
	}

	targetShort := shortName(bm)
	var byShort []mo.HostSystem
	for _, h := range hosts {
		if shortName(h.Name) == targetShort {
			byShort = append(byShort, h)
		}
	}
	if len(byShort) == 1 {
		return byShort[0], 1
	}
	return mo.HostSystem{}, len(byShort)
}

func checkVMOwnership(vm mo.VirtualMachine, targetHostRef types.ManagedObjectReference, hostNameByRef map[types.ManagedObjectReference]string) error {
	if vm.Runtime.Host != nil {
		if *vm.Runtime.Host != targetHostRef {
			actual := hostNameByRef[*vm.Runtime.Host]
			if actual == "" {
				actual = vm.Runtime.Host.Value
			}
			return fmt.Errorf("host_mismatch:actual=%s", actual)
		}
		return nil
	}

	if vm.Runtime.ConnectionState == types.VirtualMachineConnectionStateOrphaned ||
		vm.Runtime.ConnectionState == types.VirtualMachineConnectionStateInaccessible {
		return nil
	}
	return fmt.Errorf("unknown_host_owner:conn=%s", vm.Runtime.ConnectionState)
}

func extractVMPathDir(vmPath string) (dsName, dirName string, ok bool) {
	if !strings.HasPrefix(vmPath, "[") {
		return "", "", false
	}
	end := strings.IndexByte(vmPath, ']')
	if end <= 1 {
		return "", "", false
	}
	dsName = vmPath[1:end]
	rest := strings.TrimSpace(vmPath[end+1:])
	slash := strings.LastIndexByte(rest, '/')
	if slash <= 0 {
		return "", "", false
	}
	dirName = rest[:slash]
	return dsName, dirName, true
}

func isSafeDirName(dir string) bool {
	if dir == "" || dir == "." || dir == ".." {
		return false
	}
	if strings.HasPrefix(dir, "/") || strings.Contains(dir, "..") {
		return false
	}
	return true
}

func isDirReferenced(dsName, dirName string, vms []mo.VirtualMachine, ignoreSelf types.ManagedObjectReference) bool {
	for _, vm := range vms {
		if ignoreSelf.Value != "" && vm.Self == ignoreSelf {
			continue
		}
		if vm.Config == nil {
			continue
		}
		ds, dir, ok := extractVMPathDir(vm.Config.Files.VmPathName)
		if !ok {
			continue
		}
		if ds == dsName && (dir == dirName || strings.HasPrefix(dir, dirName+"/")) {
			return true
		}
	}
	return false
}

func isNotFoundErr(err error) bool {
	var noFile object.DatastoreNoSuchFileError
	var noDir object.DatastoreNoSuchDirectoryError
	return errors.As(err, &noFile) || errors.As(err, &noDir)
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
