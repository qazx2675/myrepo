package vcenter

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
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

const bomPrefix = "\uFEFF"

// Options configures vCenter API execution across one or more vCenters.
type Options struct {
	VCenterIPs     []string
	User           string
	Password       string
	Datacenter     string
	Concurrency    int
	ConnectTimeout time.Duration
	DryRun         bool
}

// SkippedVCenter records a vCenter that could not be connected or queried.
type SkippedVCenter struct {
	IP     string
	Reason string
}

// HostResult holds the outcome for a single ESXi host.
type HostResult struct {
	VCenter   string
	Host      string
	VMs       []esxi.VMResult
	HostError string // "", "HOST_NOT_FOUND", "HOST_AMBIGUOUS", or "VC_ERROR"
	ErrorText string
}

// RunReport summarizes multi-vCenter connection outcomes and per-host VM results.
type RunReport struct {
	Results   []HostResult
	Connected []string
	Skipped   []SkippedVCenter
}

type dsInfo struct {
	ref  types.ManagedObjectReference
	name string
}

type vcHosts struct {
	IP    string
	Hosts []mo.HostSystem
}

type vcSession struct {
	ip            string
	client        *govmomi.Client
	dcs           []*object.Datacenter
	allHosts      []mo.HostSystem
	allVMs        []mo.VirtualMachine
	hostDC        map[types.ManagedObjectReference]*object.Datacenter
	dsByRef       map[types.ManagedObjectReference]mo.Datastore
	hostNameByRef map[types.ManagedObjectReference]string
	vmsByName     map[string][]mo.VirtualMachine
	fm            *object.FileManager
	refreshDS     map[types.ManagedObjectReference]struct{}
	refreshMu     sync.Mutex
	needVerify    bool
}

func (s *vcSession) markRefresh(list []dsInfo) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	for _, d := range list {
		s.refreshDS[d.ref] = struct{}{}
	}
}

type vmJob struct {
	hostIdx    int
	vmIdx      int
	vc         *vcSession
	host       string
	vmName     string
	targetHost mo.HostSystem
	dc         *object.Datacenter
	hostDS     []dsInfo
	matchedVM  *mo.VirtualMachine
}

// ParseVCenterFile reads and validates vCenter IP/host entries from path.
func ParseVCenterFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open vCenter list file %q: %w", path, err)
	}
	defer f.Close()

	ips, err := ParseVCenterList(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return ips, nil
}

// ParseVCenterList parses one vCenter IP/host per line, skipping blanks and '#' comments.
func ParseVCenterList(r io.Reader) ([]string, error) {
	scanner := bufio.NewScanner(r)
	var out []string
	seen := make(map[string]struct{})
	lineNo := 0

	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if lineNo == 1 {
			line = strings.TrimPrefix(line, bomPrefix)
		}
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 1 {
			return nil, fmt.Errorf("line %d: expected single vCenter IP/host, got %q", lineNo, line)
		}
		ip := fields[0]
		if err := list.ValidateHost(ip); err != nil {
			return nil, fmt.Errorf("line %d: invalid vCenter address %q: %w", lineNo, ip, err)
		}
		if _, dup := seen[ip]; dup {
			continue
		}
		seen[ip] = struct{}{}
		out = append(out, ip)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read vCenter list: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no valid vCenter addresses found")
	}
	return out, nil
}

// RunAll connects to all configured vCenters concurrently (skipping unreachable ones),
// locates each target ESXi host automatically, deletes or inspects the exact target VMs,
// refreshes modified datastores, and verifies removal via ContainerView.
func RunAll(ctx context.Context, targets []list.HostTarget, opts Options) (RunReport, error) {
	var report RunReport
	if len(opts.VCenterIPs) == 0 {
		return report, fmt.Errorf("at least one vCenter IP/host is required")
	}
	if opts.User == "" {
		opts.User = "lscsystems@vsphere.local"
	}
	if opts.Password == "" {
		return report, fmt.Errorf("vCenter password is required (set VC_PASSWORD or -vc-pass)")
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 24
	}
	connTimeout := opts.ConnectTimeout
	if connTimeout <= 0 {
		connTimeout = 10 * time.Second
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	// Connect and load inventory for all vCenters in parallel; skip unreachable ones.
	type connResult struct {
		sess *vcSession
		skip *SkippedVCenter
	}
	connResults := make([]connResult, len(opts.VCenterIPs))
	var cwg sync.WaitGroup
	for i, ip := range opts.VCenterIPs {
		cwg.Add(1)
		go func(idx int, vcIP string) {
			defer cwg.Done()
			sess, err := connectAndLoad(ctx, vcIP, opts, connTimeout)
			if err != nil {
				connResults[idx].skip = &SkippedVCenter{IP: vcIP, Reason: oneLine(err.Error())}
				return
			}
			connResults[idx].sess = sess
		}(i, ip)
	}
	cwg.Wait()

	var sessions []*vcSession
	for _, cr := range connResults {
		if cr.skip != nil {
			report.Skipped = append(report.Skipped, *cr.skip)
			continue
		}
		if cr.sess != nil {
			sessions = append(sessions, cr.sess)
			report.Connected = append(report.Connected, cr.sess.ip)
		}
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		for _, s := range sessions {
			_ = s.client.Logout(logoutCtx)
		}
	}()

	if len(sessions) == 0 {
		return report, fmt.Errorf("no reachable vCenter servers (skipped %d)", len(report.Skipped))
	}

	vcHostSlices := make([]vcHosts, len(sessions))
	for i, s := range sessions {
		vcHostSlices[i] = vcHosts{IP: s.ip, Hosts: s.allHosts}
	}

	results := make([]HostResult, len(targets))
	jobVC := make([]*vcSession, 0)
	var jobs []vmJob

	for hi, target := range targets {
		res := HostResult{Host: target.Host}
		vcIdx, host, matchCount := matchHostAcrossVCs(vcHostSlices, target.Host)
		if matchCount == 0 {
			res.HostError = "HOST_NOT_FOUND"
			if len(report.Skipped) > 0 {
				res.ErrorText = fmt.Sprintf("host_not_found_in_connected_vcenters (skipped_vc=%d)", len(report.Skipped))
			} else {
				res.ErrorText = "host_not_found_in_vcenter"
			}
			results[hi] = res
			continue
		}
		if matchCount > 1 {
			res.HostError = "HOST_AMBIGUOUS"
			res.ErrorText = fmt.Sprintf("multiple_hosts_matched:%d", matchCount)
			results[hi] = res
			continue
		}

		sess := sessions[vcIdx]
		res.VCenter = sess.ip
		res.VMs = make([]esxi.VMResult, len(target.VMs))

		var hostDS []dsInfo
		for _, dsRef := range host.Datastore {
			if d, ok := sess.dsByRef[dsRef]; ok {
				hostDS = append(hostDS, dsInfo{ref: d.Self, name: d.Summary.Name})
			}
		}

		for vi, vmName := range target.VMs {
			res.VMs[vi] = esxi.VMResult{VM: vmName}
			cands := sess.vmsByName[vmName]

			if len(cands) > 1 {
				res.VMs[vi].Status = "FAIL"
				res.VMs[vi].Detail = fmt.Sprintf("duplicate_vm_in_vcenter:%d", len(cands))
				continue
			}

			if len(cands) == 1 {
				vm := cands[0]
				if err := checkVMOwnership(vm, host.Self, sess.hostNameByRef); err != nil {
					res.VMs[vi].Status = "FAIL"
					res.VMs[vi].Detail = err.Error()
					continue
				}
				vmCopy := vm
				jobs = append(jobs, vmJob{
					hostIdx:    hi,
					vmIdx:      vi,
					vc:         sess,
					host:       target.Host,
					vmName:     vmName,
					targetHost: host,
					dc:         sess.hostDC[host.Self],
					hostDS:     hostDS,
					matchedVM:  &vmCopy,
				})
				jobVC = append(jobVC, sess)
				continue
			}

			jobs = append(jobs, vmJob{
				hostIdx:    hi,
				vmIdx:      vi,
				vc:         sess,
				host:       target.Host,
				vmName:     vmName,
				targetHost: host,
				dc:         sess.hostDC[host.Self],
				hostDS:     hostDS,
			})
			jobVC = append(jobVC, sess)
		}

		results[hi] = res
	}

	report.Results = results
	if len(jobs) == 0 {
		return report, nil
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
				results[j.hostIdx].VMs[j.vmIdx] = inspectJob(ctx, j.vc.client, j)
				return
			}

			vmRes, touched := executeJob(ctx, j.vc.client, j.vc.fm, j, j.vc.allVMs)
			results[j.hostIdx].VMs[j.vmIdx] = vmRes
			if touched {
				j.vc.markRefresh(j.hostDS)
			}
		}(job)
	}
	wg.Wait()

	if opts.DryRun {
		return report, nil
	}

	// Mark vCenter sessions that need post-delete verification.
	for ji, sess := range jobVC {
		j := jobs[ji]
		st := results[j.hostIdx].VMs[j.vmIdx].Status
		if st == "DELETED" || st == "CLEANED_DIR" {
			sess.needVerify = true
		}
	}

	// Refresh modified datastores so V2 vm_create sees up-to-date FreeSpace immediately.
	var rwg sync.WaitGroup
	rsem := make(chan struct{}, conc)
	for _, s := range sessions {
		for ref := range s.refreshDS {
			rwg.Add(1)
			go func(sess *vcSession, dsRef types.ManagedObjectReference) {
				defer rwg.Done()
				select {
				case rsem <- struct{}{}:
					defer func() { <-rsem }()
				case <-ctx.Done():
					return
				}
				_, _ = methods.RefreshDatastore(ctx, sess.client.Client, &types.RefreshDatastore{This: dsRef})
			}(s, ref)
		}
	}
	rwg.Wait()

	// Post-delete verification per vCenter using the same ContainerView query V2 vm_create runs.
	remainingByVC := make(map[string]map[string]bool)
	verifyErrByVC := make(map[string]error)
	var vmu sync.Mutex
	var vwg sync.WaitGroup
	for _, s := range sessions {
		if !s.needVerify {
			continue
		}
		vwg.Add(1)
		go func(sess *vcSession) {
			defer vwg.Done()
			names, err := loadVMNames(ctx, sess.client, sess.dcs)
			vmu.Lock()
			defer vmu.Unlock()
			if err != nil {
				verifyErrByVC[sess.ip] = err
				return
			}
			remainingByVC[sess.ip] = names
		}(s)
	}
	vwg.Wait()

	for hi := range results {
		vcIP := results[hi].VCenter
		if vcIP == "" {
			continue
		}
		verr := verifyErrByVC[vcIP]
		remaining := remainingByVC[vcIP]
		for vi := range results[hi].VMs {
			st := results[hi].VMs[vi].Status
			if st != "DELETED" && st != "CLEANED_DIR" {
				continue
			}
			if verr != nil {
				results[hi].VMs[vi].Status = "FAIL"
				results[hi].VMs[vi].Detail = "verify_failed:" + oneLine(verr.Error())
				continue
			}
			if remaining[results[hi].VMs[vi].VM] {
				results[hi].VMs[vi].Status = "FAIL"
				results[hi].VMs[vi].Detail = "still_in_vcenter"
			} else {
				results[hi].VMs[vi].Detail = "verified_clean"
			}
		}
	}

	return report, nil
}

func connectAndLoad(ctx context.Context, vcIP string, opts Options, connTimeout time.Duration) (*vcSession, error) {
	u := &url.URL{Scheme: "https", Host: vcIP, Path: "/sdk"}
	u.User = url.UserPassword(opts.User, opts.Password)

	connectCtx, connectCancel := context.WithTimeout(ctx, connTimeout)
	defer connectCancel()

	client, err := govmomi.NewClient(connectCtx, u, true)
	if err != nil {
		return nil, fmt.Errorf("connect failed: %w", err)
	}

	dcs, err := listDatacenters(ctx, client, opts.Datacenter)
	if err != nil {
		_ = client.Logout(context.Background())
		return nil, err
	}

	allHosts, allVMs, hostDC, err := loadInventory(ctx, client, dcs)
	if err != nil {
		_ = client.Logout(context.Background())
		return nil, err
	}

	dsByRef, err := loadDatastores(ctx, client, allHosts)
	if err != nil {
		_ = client.Logout(context.Background())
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

	return &vcSession{
		ip:            vcIP,
		client:        client,
		dcs:           dcs,
		allHosts:      allHosts,
		allVMs:        allVMs,
		hostDC:        hostDC,
		dsByRef:       dsByRef,
		hostNameByRef: hostNameByRef,
		vmsByName:     vmsByName,
		fm:            object.NewFileManager(client.Client),
		refreshDS:     make(map[types.ManagedObjectReference]struct{}),
	}, nil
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

// matchHostAcrossVCs searches all connected vCenters using exact-then-short rules.
func matchHostAcrossVCs(vcs []vcHosts, bm string) (int, mo.HostSystem, int) {
	type hit struct {
		vcIdx int
		host  mo.HostSystem
	}
	var exact []hit
	for i, vc := range vcs {
		for _, h := range vc.Hosts {
			if h.Name == bm {
				exact = append(exact, hit{vcIdx: i, host: h})
			}
		}
	}
	if len(exact) == 1 {
		return exact[0].vcIdx, exact[0].host, 1
	}
	if len(exact) > 1 {
		return -1, mo.HostSystem{}, len(exact)
	}

	targetShort := shortName(bm)
	var byShort []hit
	for i, vc := range vcs {
		for _, h := range vc.Hosts {
			if shortName(h.Name) == targetShort {
				byShort = append(byShort, hit{vcIdx: i, host: h})
			}
		}
	}
	if len(byShort) == 1 {
		return byShort[0].vcIdx, byShort[0].host, 1
	}
	return -1, mo.HostSystem{}, len(byShort)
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
