package shell

import (
	"bufio"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// 명령 인자 완성: 하위 명령(systemctl status …), 옵션(-a --all), 옵션 값·서비스 이름.
// 모두 이 파일의 표·로컬 파일(유닛 폴더, man 페이지)만 읽는다. 명령을 실행하지 않으므로 폐쇄망·위험 명령에도 안전하다.
// 표에 없는 명령은 man 페이지에서 옵션만 뽑고, 옵션이 아닌 자리는 예전처럼 파일 이름 완성.
//
// 표 형식 (한 줄에 하나, etc/complete.conf 도 같은 형식으로 덧붙일 수 있음):
//   경로 : 후보…
//   경로  = 명령 [하위명령 …]   (각 칸은 a|b 로 여러 개, @ 는 "앞의 값 아무거나")
//   후보  = 하위명령, -옵션, --옵션= (값을 받는 옵션), @종류 (unit, service, iface, host, file, dir, user, group, signal, zone)
//   경로 끝이 옵션이면 그 옵션의 값 후보 (예: journalctl -u|--unit : @unit)

const builtinArgSpec = `
systemctl : status start stop restart reload try-restart reload-or-restart enable disable reenable is-active is-enabled is-failed mask unmask cat edit show kill list-units list-unit-files list-dependencies list-timers list-sockets list-jobs reset-failed daemon-reload daemon-reexec preset set-property set-default get-default isolate poweroff reboot rescue emergency help
systemctl : -a --all -t --type= --state= -l --full --no-pager --no-legend --now -q --quiet --user --system -H --host= --failed -r --recursive -p --property= --value -f --force --runtime --reverse --plain -o --output=
systemctl status|start|stop|restart|reload|try-restart|reload-or-restart|enable|disable|reenable|is-active|is-enabled|is-failed|mask|unmask|cat|edit|show|kill|list-dependencies|reset-failed|preset|set-property|help : @unit
systemctl isolate|set-default : @target
systemctl -t|--type : service socket target timer mount path slice scope swap automount device
systemctl --state : active inactive failed running exited dead enabled disabled masked static
systemctl -o|--output : short short-iso short-precise verbose json json-pretty cat
journalctl : -u --unit= -f --follow -b --boot -n --lines= -p --priority= -S --since= -U --until= -k --dmesg -e --pager-end -r --reverse -o --output= --no-pager -x --catalog -t --identifier= -g --grep= --list-boots --disk-usage --vacuum-size= --vacuum-time= --vacuum-files= -q --quiet --utc --no-hostname -a --all -D --directory= --file= --flush --rotate --verify
journalctl -u|--unit : @unit
journalctl -p|--priority : emerg alert crit err warning notice info debug
journalctl -o|--output : short short-iso short-precise short-monotonic verbose json json-pretty cat export
journalctl -S|--since|-U|--until : today yesterday now
service : @service
service @ : start stop restart status reload condrestart try-restart force-reload
chkconfig : --list --add --del --level @service
hostnamectl : status set-hostname set-icon-name set-chassis set-deployment set-location hostname --static --transient --pretty --no-ask-password
timedatectl : status show set-time set-timezone list-timezones set-local-rtc set-ntp timesync-status --no-pager --adjust-system-clock
timedatectl set-ntp|set-local-rtc : true false
localectl : status set-locale list-locales set-keymap list-keymaps set-x11-keymap --no-pager
loginctl : list-sessions session-status show-session activate lock-session unlock-session terminate-session kill-session list-users user-status show-user terminate-user kill-user enable-linger disable-linger list-seats
loginctl user-status|show-user|terminate-user|kill-user|enable-linger|disable-linger : @user
firewall-cmd : --state --reload --complete-reload --runtime-to-permanent --permanent --zone= --get-zones --get-active-zones --get-default-zone --set-default-zone= --get-services --list-all --list-all-zones --list-services --list-ports --list-rich-rules --add-service= --remove-service= --query-service= --add-port= --remove-port= --query-port= --add-rich-rule= --remove-rich-rule= --add-interface= --remove-interface= --change-interface= --add-source= --remove-source= --add-masquerade --remove-masquerade --query-masquerade --get-icmptypes --info-service= --info-zone= --new-zone= --delete-zone= --timeout= --panic-on --panic-off --query-panic --version -q --quiet
firewall-cmd --zone|--set-default-zone|--info-zone|--delete-zone : @zone
firewall-cmd --add-service|--remove-service|--query-service|--info-service : @fwservice
firewall-cmd --add-interface|--remove-interface|--change-interface : @iface
nmcli : general networking radio connection device agent monitor help -t --terse -p --pretty -m --mode= -f --fields= -g --get-values= -e --escape= -a --ask -w --wait= -h --help -v --version
nmcli general : status hostname permissions logging reload
nmcli networking : on off connectivity
nmcli radio : all wifi wwan
nmcli connection|con|c : show up down add modify clone edit delete monitor reload load import export migrate
nmcli device|dev|d : status show set connect reapply modify disconnect delete monitor wifi lldp
nmcli device|dev|d show|set|connect|reapply|modify|disconnect|delete|monitor : @iface
ip : address addr a link l route r neighbour neigh n rule ru maddress tunnel netns monitor tuntap xfrm mroute -s -stats -d -details -4 -6 -o -oneline -br -brief -c -color -j -json -p -pretty -n -netns
ip address|addr|a : show add del flush replace change
ip link|l : show set add delete
ip route|r : show list add del delete change replace get flush
ip neighbour|neigh|n : show add del change replace flush
ip rule|ru : show list add del flush
ip address|addr|a show|del|flush|add|replace|change : dev @iface
ip link|l show|set|delete : dev @iface
ip route|r show|list|flush : dev table proto scope
ip address|addr|a|link|l|route|r|neighbour|neigh|n @ @ : dev @iface
dnf|yum : install remove erase reinstall update upgrade downgrade check-update list info search provides whatprovides history repolist repoinfo makecache clean group groupinstall groupremove grouplist groupinfo module autoremove distro-sync deplist repoquery config-manager versionlock mark alias swap shell help
dnf|yum : -y --assumeyes --assumeno -q --quiet -v --verbose --enablerepo= --disablerepo= --repo= --repoid= --nogpgcheck --downloadonly --downloaddir= --installroot= --releasever= --exclude= -x --best --nobest --allowerasing --skip-broken --setopt= -C --cacheonly --refresh --security --bugfix --showduplicates --obsoletes --noplugins --disableplugin= --enableplugin= -h --help
dnf|yum list : all available installed updates upgrades extras obsoletes recent autoremove --installed --available --upgrades --showduplicates
dnf|yum clean : all metadata packages dbcache expire-cache
dnf|yum group : list info install remove upgrade mark summary
dnf|yum module : list info enable disable reset install remove update switch-to provides
dnf|yum history : list info undo redo rollback userinstalled
rpm : -q --query -a --all -i --info -l --list -c --configfiles -d --docfiles -f --file -p --package -R --requires --provides --whatprovides --whatrequires --changelog --scripts --last --qf --queryformat= -V --verify -i --install -U --upgrade -F --freshen -e --erase -v -h --hash --nodeps --force --test --import --checksig -K --root= --dbpath= --rebuilddb --nosignature --nodigest
tuned-adm : list active profile profile_info recommend verify off auto_profile profile_mode --help
chronyc : tracking sources sourcestats activity ntpdata makestep burst online offline clients serverstats waitsync reload refresh rtcdata -n -c -a -h
virsh : list start shutdown destroy reboot reset suspend resume console dominfo domstate dumpxml edit define undefine autostart vcpuinfo vcpupin domblklist domiflist net-list net-info pool-list vol-list nodeinfo capabilities snapshot-list snapshot-create-as snapshot-revert snapshot-delete setmem setvcpus attach-disk detach-disk migrate help --all --inactive --state-running --name
virsh list : --all --inactive --state-running --state-shutoff --name --uuid --title
ipmitool : chassis power lan sel sdr sensor fru mc user channel sol raw session event delloem -I -H -U -P -E -f -L -C -v
ipmitool chassis : status power identify bootdev policy restart_cause poh selftest
ipmitool power|chassis\ power : status on off cycle reset soft diag
ipmitool chassis power : status on off cycle reset soft diag
ipmitool lan : print set alert stats
ipmitool sel : info list elist clear get save delete time
ipmitool sdr : list elist type info get dump fill
ipmitool mc : info reset guid selftest getenables watchdog
ipmitool user : list set enable disable priv test summary
ipmitool -I : lan lanplus open imb bmc free
podman|docker : ps images run exec start stop restart rm rmi pull push build logs inspect cp kill pause unpause top stats tag save load login logout network volume system info version events port commit create attach diff export import history search update wait container image pod generate healthcheck
podman|docker ps : -a --all -q --quiet -n --latest -s --size --format= --filter= --no-trunc
podman|docker logs : -f --follow --tail= --since= --until= -t --timestamps
git : add am apply archive bisect blame branch checkout cherry-pick clean clone commit config describe diff fetch format-patch grep init log merge mv pull push rebase reflog remote reset restore revert rm shortlog show stash status submodule switch tag worktree help
git stash : list show drop pop apply branch clear push save
git remote : add remove rename set-url get-url show prune update -v
git config : --global --system --local --list -l --get --unset --edit -e
kill|pkill|killall : -l -s --signal= -9 -15 -1 -2 -HUP -INT -KILL -TERM -STOP -CONT -USR1 -USR2
kill -s|--signal : @signal
sysctl : -a --all -w --write -p --load= --system -n --values -N --names -q --quiet -e --ignore -r --pattern=
lvm : pvs vgs lvs pvcreate vgcreate lvcreate pvdisplay vgdisplay lvdisplay lvextend lvreduce lvremove vgextend vgreduce vgremove pvremove pvmove pvscan vgscan lvscan vgchange lvchange lvresize lvrename vgrename help
exportfs : -a -r -u -v -s -o -i -f
mount : -a -t -o -r -w -v -l -n -f -B --bind -R --rbind -M --move -L -U --source= --target=
umount : -a -l --lazy -f --force -r -v -t -R --recursive
mount -t|umount -t : xfs ext4 ext3 nfs nfs4 cifs tmpfs proc sysfs iso9660 vfat auto
ss : -t -u -l -a -n -p -e -m -o -i -s -4 -6 -x -w -H --tcp --udp --listening --all --numeric --processes --extended --summary --no-header state
ping : -c -i -I -s -t -W -w -q -n -4 -6 -f -D -O -M
tar : -c -x -t -v -f -z -j -J -C -p -r -u -k -h -P -O --create --extract --list --verbose --file= --gzip --bzip2 --xz --directory= --exclude= --strip-components= --numeric-owner --overwrite --preserve-permissions --totals --wildcards --same-owner --no-same-owner --checkpoint --remove-files
grep|egrep|fgrep : -i -v -r -R -n -l -L -c -w -x -E -F -P -o -q -s -h -H -A -B -C -e -f --color= --include= --exclude= --exclude-dir= --ignore-case --invert-match --recursive --line-number --files-with-matches --count --word-regexp --only-matching --max-count=
grep|egrep|fgrep --color : auto always never
ls : -a -A -l -h -t -r -R -S -d -i -n -1 -F -G -Z --all --almost-all --human-readable --color= --time-style= --sort= --full-time --group-directories-first
ls --color : auto always never
ls --sort : none size time version extension
chown|chgrp : -R -h -v -c -f --recursive --reference= --from= --dereference --no-dereference
chown|chgrp @ : @file
chown : @user
chgrp : @group
chmod : -R -v -c -f --recursive --reference=
crontab : -l -e -r -i -u
crontab -u : @user
useradd|usermod : -u -g -G -d -s -c -m -M -r -e -f -L -U -a -p -l --uid= --gid= --groups= --home= --shell= --comment= --create-home --system --append --lock --unlock
usermod|userdel|passwd|chage|id|groups|su : @user
usermod -g|-G|--gid|--groups|useradd -g|-G : @group
useradd|usermod -s|--shell : /bin/bash /bin/csh /bin/tcsh /bin/sh /sbin/nologin
ssh : -min -l -p -i -o -t -T -v -X -Y -A -L -R -D -N -f -C -q -J -F -4 -6
ssh -o : StrictHostKeyChecking=no UserKnownHostsFile=/dev/null ConnectTimeout= ServerAliveInterval= BatchMode=yes PasswordAuthentication=no
ssh -l : @user
scp : -r -p -P -i -o -v -q -C -3 -4 -6 -l
fastfind : daemon search status reindex index -i -E -F -r -a -n -l -c -A -B -C -color -max -sock -idx -h --help
fastfind daemon : -roots -at -idx -sock -interval -no-nfs -xdev -max-size-mb -local-workers -nfs-workers -nfs-timeout -nfs-delay -exclude-dirs -exclude-exts -v
fastfind search : -i -E -F -r -a -n -name -text -regex -A -B -C -l -c -color -max -sock -idx
fastfind status : -sock
fastfind reindex : -sock -wait
fastfind index : -roots -out -no-nfs -xdev -max-size-mb
fastfind daemon|index -roots : @dir
fastfind daemon|search|status|reindex -sock : @file
fastfind daemon|search -idx : @file
fastfind index -out : @file
fastfind -sock|-idx : @file
fastfind search -color : auto always never
fastfind -color : auto always never
kspart : -h -version
srv_handover : check cron --auto --reset -v -h
srv_handover cron : install remove
`

type argNode struct {
	kids   map[string]*argNode
	order  []string // 하위 명령 표시 순서
	opts   []string
	kinds  []string            // 이 자리에서 받을 값 종류 (@unit 등)
	words  []string            // 하위 명령은 아니지만 이 자리에 오는 고정 값 (옵션 값)
	optArg map[string]*argNode // 옵션 뒤 값
	any    *argNode            // @ : 앞의 값 다음 자리
}

func newArgNode() *argNode {
	return &argNode{kids: map[string]*argNode{}, optArg: map[string]*argNode{}}
}

func (n *argNode) child(w string) *argNode {
	if w == "@" {
		if n.any == nil {
			n.any = newArgNode()
		}
		return n.any
	}
	if strings.HasPrefix(w, "-") {
		w = strings.TrimSuffix(w, "=")
		if n.optArg[w] == nil {
			n.optArg[w] = newArgNode()
		}
		return n.optArg[w]
	}
	if n.kids[w] == nil {
		n.kids[w] = newArgNode()
		n.order = append(n.order, w)
	}
	return n.kids[w]
}

// parseArgSpec 은 표를 읽어 명령 이름 → 뿌리 노드 지도를 만든다.
func parseArgSpec(text string, into map[string]*argNode) {
	for _, line := range strings.Split(text, "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		i := strings.Index(line, " : ")
		if i < 0 {
			continue
		}
		path := strings.Fields(line[:i])
		words := strings.Fields(line[i+3:])
		if len(path) == 0 || len(words) == 0 {
			continue
		}
		// 경로의 각 칸은 a|b 여러 개 → 모든 조합의 노드에 붙인다
		nodes := []*argNode{}
		for _, cmd := range strings.Split(path[0], "|") {
			if into[cmd] == nil {
				into[cmd] = newArgNode()
			}
			nodes = append(nodes, into[cmd])
		}
		for _, p := range path[1:] {
			var next []*argNode
			for _, n := range nodes {
				for _, alt := range strings.Split(p, "|") {
					if alt == "" || strings.ContainsRune(alt, '\\') {
						continue
					}
					next = append(next, n.child(alt))
				}
			}
			nodes = next
		}
		lastIsOpt := len(path) > 1 && strings.HasPrefix(path[len(path)-1], "-")
		for _, n := range nodes {
			for _, w := range words {
				switch {
				case strings.HasPrefix(w, "@"):
					n.kinds = append(n.kinds, w[1:])
				case strings.HasPrefix(w, "-") && !lastIsOpt:
					n.opts = append(n.opts, w)
				case lastIsOpt:
					n.words = append(n.words, w)
				default:
					n.child(w)
				}
			}
		}
	}
}

type argSpecs struct {
	mu      sync.Mutex
	merged  map[string]*argNode
	descs   map[string]string // "명령\x00항목" → 짧은 설명
	descOn  bool              // 목록에 설명 보이기 (etc/complete.conf 의 desc off 로 끔)
	confMod int64
	confSz  int64
	man     map[string]manInfo
}

type manInfo struct {
	opts  []string
	descs map[string]string
}

var argSpecCache = &argSpecs{man: map[string]manInfo{}}

// specs 는 기본 표와 etc/complete.conf(있으면, 바뀌면 다시 읽음)를 합친 지도를 돌려준다.
func (a *argSpecs) specs(home string) map[string]*argNode {
	a.mu.Lock()
	defer a.mu.Unlock()
	var mod, sz int64 = -1, -1
	conf := ""
	if home != "" {
		conf = filepath.Join(home, "etc", "complete.conf")
		if fi, err := os.Stat(conf); err == nil {
			mod, sz = fi.ModTime().UnixNano(), fi.Size()
		}
	}
	if a.merged != nil && mod == a.confMod && sz == a.confSz {
		return a.merged
	}
	m := map[string]*argNode{}
	d := map[string]string{}
	on := true
	parseArgSpec(builtinArgSpec, m)
	parseDescs(builtinDescs, d, &on)
	if mod >= 0 {
		if b, err := os.ReadFile(conf); err == nil && len(b) < 1<<20 {
			t := strings.ReplaceAll(string(b), "\r", "")
			parseArgSpec(t, m)
			parseDescs(t, d, &on)
		}
	}
	a.merged, a.descs, a.descOn, a.confMod, a.confSz = m, d, on, mod, sz
	return m
}

// parseDescs 는 "desc 명령 항목 설명…" 줄과 "desc off|on" 줄을 읽는다.
func parseDescs(text string, into map[string]string, on *bool) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "desc" {
			continue
		}
		switch {
		case len(f) == 2 && (f[1] == "off" || f[1] == "no" || f[1] == "0"):
			*on = false
		case len(f) == 2 && (f[1] == "on" || f[1] == "yes" || f[1] == "1"):
			*on = true
		case len(f) >= 4:
			for _, cmd := range strings.Split(f[1], "|") {
				for _, it := range strings.Split(f[2], "|") {
					into[cmd+"\x00"+strings.TrimSuffix(it, "=")] = strings.Join(f[3:], " ")
				}
			}
		}
	}
}

// descOn 은 목록에 설명을 보일지 (기본 켬, etc/complete.conf 에 desc off 면 끔).
func (a *argSpecs) showDesc(home string) bool {
	a.specs(home)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.descOn
}

// descFor 는 명령의 하위 명령·옵션 설명 (표 → man 페이지 순).
func (a *argSpecs) descFor(cmd, item string) string {
	k := strings.TrimSuffix(item, "=")
	a.mu.Lock()
	d := a.descs[cmd+"\x00"+k]
	a.mu.Unlock()
	if d != "" || !strings.HasPrefix(k, "-") {
		return d
	}
	manOptions(cmd)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.man[cmd].descs[k]
}

var cmdPrefixes = map[string]bool{"sudo": true, "nohup": true, "time": true, "nice": true, "exec": true, "command": true}

// argCands 는 명령 인자 자리의 완성 후보를 돌려준다. ok=false 면 예전처럼 파일 이름 완성.
// words 는 현재 명령(구분자 뒤)에서 커서 단어 앞의 단어들, raw 는 커서 단어(따옴표·\ 푼 것).
func (s *Session) argCands(words []string, raw string) ([]cand, bool) {
	for len(words) > 0 && cmdPrefixes[words[0]] {
		words = words[1:]
		for len(words) > 0 && strings.HasPrefix(words[0], "-") { // sudo -E 등
			words = words[1:]
		}
	}
	if len(words) == 0 {
		// sudo 바로 뒤 → 명령 이름
		if strings.ContainsRune(raw, '/') {
			return nil, false
		}
		s.cmds.load(s.shellPATH)
		var out []cand
		for _, n := range s.cmds.list {
			if s.hasPre(n, raw) {
				out = append(out, cand{text: n, show: n})
			}
		}
		return out, true
	}
	cmd := filepath.Base(words[0])
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "./") || strings.HasPrefix(raw, "~") || strings.HasPrefix(raw, "$") {
		return nil, false
	}
	specs := argSpecCache.specs(s.cfg.Home)
	root := specs[cmd]

	// 표를 따라 내려간다 (옵션은 건너뜀, 값 받는 옵션은 그 값도 건너뜀)
	node := root
	var optNode *argNode // 바로 앞 단어가 값 받는 옵션이면 그 값 후보
	if node != nil {
		for i := 1; i < len(words); i++ {
			w := words[i]
			optNode = nil
			if strings.HasPrefix(w, "-") {
				if strings.Contains(w, "=") {
					continue
				}
				if on := findOptArg(root, node, w); on != nil {
					optNode = on
					if i+1 < len(words) {
						i++
						optNode = nil
					}
				}
				continue
			}
			if k := node.kids[w]; k != nil {
				node = k
			} else if node.any != nil {
				node = node.any
			}
		}
	}

	var out []cand
	add := func(text, show string, noSpace bool) {
		if s.hasPre(text, raw) {
			out = append(out, cand{text: text, show: show, noSpace: noSpace})
		}
	}

	// --opt=값
	if strings.HasPrefix(raw, "-") && strings.Contains(raw, "=") && node != nil {
		j := strings.Index(raw, "=")
		if on := findOptArg(root, node, raw[:j]); on != nil {
			pre := raw[:j+1]
			for _, c := range s.valueCands(on, raw[j+1:]) {
				out = append(out, cand{text: pre + c.text, show: c.show, isDir: c.isDir, noSpace: c.noSpace})
			}
			return out, true
		}
		return nil, false
	}
	if optNode != nil && !strings.HasPrefix(raw, "-") {
		return s.valueCands(optNode, raw), true
	}

	if strings.HasPrefix(raw, "-") {
		// C: 줄에 이미 친 옵션은 빼기
		typed := map[string]bool{}
		for _, w := range words[1:] {
			if strings.HasPrefix(w, "-") {
				if i := strings.Index(w, "="); i > 0 {
					w = w[:i]
				}
				typed[w] = true
			}
		}
		seen := map[string]bool{}
		var all []string
		addOpt := func(o string) {
			k := strings.TrimSuffix(o, "=")
			if seen[k] {
				return
			}
			seen[k] = true
			all = append(all, o)
			if !typed[k] {
				add(o, o, strings.HasSuffix(o, "="))
			}
		}
		if node != nil {
			for _, o := range node.opts {
				addOpt(o)
			}
			if node != root {
				for _, o := range root.opts {
					addOpt(o)
				}
			}
		}
		if len(seen) == 0 {
			for _, o := range manOptions(cmd) {
				addOpt(o)
			}
		}
		// B: ls -la 처럼 붙여 쓴 짧은 옵션이 모두 이 명령의 옵션이면 그대로 확정
		if len(out) == 0 && combinedShort(raw, all) {
			out = append(out, cand{text: raw, show: raw})
		}
		sortCands(out)
		s.addDescs(cmd, out)
		return out, len(seen) > 0
	}

	if node == nil {
		return nil, false
	}
	if len(node.order) == 0 && len(node.kinds) == 0 && len(node.words) == 0 {
		return nil, false
	}
	for _, k := range node.order {
		add(k, k, false)
	}
	for _, w := range node.words {
		add(w, w, strings.HasSuffix(w, "="))
	}
	s.addDescs(cmd, out)
	out = append(out, s.kindCands(node.kinds, raw)...)
	if len(node.order) == 0 && len(out) == 0 && hasFileKind(node.kinds) {
		return nil, false
	}
	return out, true
}

// combinedShort 는 -la 처럼 붙여 쓴 글자가 모두 한 글자 옵션(-l, -a)인지 본다.
func combinedShort(raw string, opts []string) bool {
	if len(raw) < 3 || strings.HasPrefix(raw, "--") || strings.ContainsAny(raw, "=/") {
		return false
	}
	short := map[byte]bool{}
	for _, o := range opts {
		if len(o) == 2 && o[0] == '-' && o[1] != '-' {
			short[o[1]] = true
		}
	}
	for i := 1; i < len(raw); i++ {
		if !short[raw[i]] {
			return false
		}
	}
	return true
}

// addDescs 는 설명 보이기가 켜져 있으면 후보에 설명을 붙인다 (A).
func (s *Session) addDescs(cmd string, cs []cand) {
	if len(cs) < 2 || !argSpecCache.showDesc(s.cfg.Home) {
		return
	}
	for i := range cs {
		cs[i].desc = argSpecCache.descFor(cmd, cs[i].text)
	}
}

func hasFileKind(kinds []string) bool {
	for _, k := range kinds {
		if k == "file" || k == "dir" {
			return true
		}
	}
	return false
}

func findOptArg(root, node *argNode, opt string) *argNode {
	for n := node; ; n = root {
		if on := n.optArg[opt]; on != nil {
			return on
		}
		if n == root || root == nil {
			return nil
		}
	}
}

func (s *Session) valueCands(n *argNode, raw string) []cand {
	var out []cand
	for _, w := range n.words {
		if s.hasPre(w, raw) {
			out = append(out, cand{text: w, show: w, noSpace: strings.HasSuffix(w, "=")})
		}
	}
	for _, k := range n.order {
		if s.hasPre(k, raw) {
			out = append(out, cand{text: k, show: k})
		}
	}
	return append(out, s.kindCands(n.kinds, raw)...)
}

func sortCands(cs []cand) {
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].show < cs[j].show })
}

// kindCands 는 @종류 자리의 후보 (모두 로컬 파일에서 읽음).
func (s *Session) kindCands(kinds []string, raw string) []cand {
	var out []cand
	seen := map[string]bool{}
	add := func(t string) {
		if !seen[t] && s.hasPre(t, raw) {
			seen[t] = true
			out = append(out, cand{text: t, show: t})
		}
	}
	for _, k := range kinds {
		switch k {
		case "unit", "service", "target":
			for _, u := range unitNames() {
				short := strings.TrimSuffix(u, ".service")
				switch {
				case k == "target":
					if strings.HasSuffix(u, ".target") {
						add(u)
					}
				case k == "service" && short == u:
					// service 명령은 .service 만
				case strings.ContainsRune(raw, '.') || short == u:
					add(u)
				default:
					add(short)
				}
			}
		case "iface":
			if ents, err := os.ReadDir("/sys/class/net"); err == nil {
				for _, e := range ents {
					add(e.Name())
				}
			}
		case "host":
			for _, h := range knownHosts() {
				add(h)
			}
		case "user":
			for _, u := range passwdNames("/etc/passwd") {
				add(u)
			}
		case "group":
			for _, g := range passwdNames("/etc/group") {
				add(g)
			}
		case "signal":
			for _, sg := range strings.Fields("HUP INT QUIT KILL USR1 USR2 TERM CONT STOP TSTP") {
				add(sg)
			}
		case "zone":
			for _, z := range confNames([]string{"/usr/lib/firewalld/zones", "/etc/firewalld/zones"}, ".xml") {
				add(z)
			}
		case "fwservice":
			for _, z := range confNames([]string{"/usr/lib/firewalld/services", "/etc/firewalld/services"}, ".xml") {
				add(z)
			}
		case "file", "dir":
			for _, c := range s.fileCands(raw, k == "dir") {
				if !seen[c.text] {
					seen[c.text] = true
					out = append(out, c)
				}
			}
		}
	}
	return out
}

var unitDirs = []string{"/etc/systemd/system", "/run/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"}

var unitSuffix = []string{".service", ".socket", ".timer", ".target", ".mount", ".path", ".slice", ".automount", ".swap"}

// unitNames 는 유닛 폴더의 유닛 파일 이름 (systemctl 을 실행하지 않음). 템플릿(이름@.service)은 뺀다.
func unitNames() []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range unitDirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || seen[n] || strings.Contains(n, "@.") {
				continue
			}
			for _, suf := range unitSuffix {
				if strings.HasSuffix(n, suf) {
					seen[n] = true
					out = append(out, n)
					break
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func confNames(dirs []string, suf string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			n := strings.TrimSuffix(e.Name(), suf)
			if n != e.Name() && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out
}

func passwdNames(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if i := strings.IndexByte(l, ':'); i > 0 && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "+") {
			out = append(out, l[:i])
		}
	}
	sort.Strings(out)
	return out
}

// ---------------- man 페이지에서 옵션 뽑기 ----------------

var manDirs = []string{"/usr/share/man", "/usr/local/share/man", "/usr/man"}

var (
	manFont  = regexp.MustCompile(`\\f\([A-Z]{2}|\\f[BIRPC1-4]|\\f\[[A-Z]*\]|\\&|\\%|\\\(em|\\\(en|\\e`)
	manOptRe = regexp.MustCompile(`(?:^|[\s,\[|(])(--?[A-Za-z0-9][A-Za-z0-9_.-]*=?)`)
	mdocFl   = regexp.MustCompile(`\bFl\s+([A-Za-z0-9-][A-Za-z0-9_-]*)`)
)

// manOptions 는 명령의 man 페이지(로컬 파일)에서 옵션을 뽑는다. 결과는 기억해 둔다.
func manOptions(cmd string) []string {
	if cmd == "" || strings.ContainsAny(cmd, "/ ") {
		return nil
	}
	argSpecCache.mu.Lock()
	if o, ok := argSpecCache.man[cmd]; ok {
		argSpecCache.mu.Unlock()
		return o.opts
	}
	argSpecCache.mu.Unlock()
	var mi manInfo
	if p := findMan(cmd); p != "" {
		mi.opts, mi.descs = parseManPage(readMan(p))
	}
	argSpecCache.mu.Lock()
	argSpecCache.man[cmd] = mi
	argSpecCache.mu.Unlock()
	return mi.opts
}

func findMan(cmd string) string {
	for _, d := range manDirs {
		for _, sec := range []string{"1", "8", "1p", "1m"} {
			for _, ext := range []string{".gz", "", ".bz2", ".xz"} {
				p := filepath.Join(d, "man"+sec[:1], cmd+"."+sec+ext)
				if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
					if ext == ".bz2" || ext == ".xz" {
						continue // 표준 라이브러리로 못 푸는 형식은 건너뜀
					}
					return p
				}
			}
		}
	}
	return ""
}

func readMan(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(p, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return ""
		}
		defer gz.Close()
		r = gz
	}
	b, _ := io.ReadAll(io.LimitReader(r, 2<<20))
	s := string(b)
	// .so man1/다른.1 (다른 페이지를 가리키는 man)
	if t := strings.TrimSpace(s); strings.HasPrefix(t, ".so ") && !strings.Contains(t, "\n") {
		target := strings.TrimSpace(strings.TrimPrefix(t, ".so "))
		base := filepath.Dir(filepath.Dir(p))
		for _, ext := range []string{".gz", ""} {
			q := filepath.Join(base, target+ext)
			if q != p {
				if _, err := os.Stat(q); err == nil {
					return readMan(q)
				}
			}
		}
	}
	return s
}

// parseManOptions 는 man 원문에서 옵션만 돌려준다.
func parseManOptions(src string) []string {
	o, _ := parseManPage(src)
	return o
}

// parseManPage 는 man 원문에서 옵션 설명 줄(.TP/.IP/.B 등으로 시작하거나 -로 시작하는 줄)의 옵션과,
// 그 다음 본문 줄의 첫 문장(설명)을 모은다.
func parseManPage(src string) ([]string, map[string]string) {
	seen := map[string]bool{}
	descs := map[string]string{}
	var out []string
	var pending []string // 설명을 기다리는 옵션
	add := func(o string) {
		k := strings.TrimSuffix(o, "=")
		if len(k) < 2 || k == "--" || strings.HasSuffix(k, "-") || strings.HasSuffix(k, ".") {
			return
		}
		// -1 같은 숫자 옵션은 두되 -123 처럼 긴 숫자는 본문 숫자일 수 있어 뺀다
		if len(k) > 3 && strings.Trim(k, "-0123456789") == "" {
			return
		}
		pending = append(pending, k)
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, o)
	}
	var buf strings.Builder
	flush := func() {
		t := strings.Join(strings.Fields(buf.String()), " ")
		buf.Reset()
		if len(pending) == 0 || t == "" {
			return
		}
		if i := strings.Index(t, ". "); i > 0 {
			t = t[:i]
		}
		t = strings.TrimSpace(strings.TrimSuffix(t, "."))
		if rs := []rune(t); len(rs) > 90 {
			t = string(rs[:90])
		}
		if len([]rune(t)) >= 8 && strings.Contains(t, " ") {
			for _, k := range pending {
				if descs[k] == "" {
					descs[k] = t
				}
			}
		}
		pending = nil
	}
	feed := func(t string) {
		if len(pending) == 0 {
			return
		}
		buf.WriteString(t + " ")
		if b := strings.TrimSpace(buf.String()); strings.Contains(b, ". ") || strings.HasSuffix(b, ".") || len(b) > 200 {
			flush()
		}
	}
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, ".It") || strings.HasPrefix(line, ".Op") || strings.HasPrefix(line, ".Fl") {
			flush()
			pending = nil
			for _, m := range mdocFl.FindAllStringSubmatch(line, -1) {
				add("-" + m[1])
			}
			if strings.HasPrefix(line, ".Fl ") {
				add("-" + strings.Fields(line)[1])
			}
			continue
		}
		l := strings.ReplaceAll(line, `\-`, "-")
		l = manFont.ReplaceAllString(l, "")
		l = strings.ReplaceAll(l, `\ `, " ")
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, ".") {
			f := strings.Fields(t)
			switch {
			case len(f) == 1 && f[0] == ".TP":
				if buf.Len() > 0 {
					flush()
				}
				continue
			case len(f) >= 1 && (f[0] == ".PP" || f[0] == ".SH" || f[0] == ".SS" || f[0] == ".LP" || f[0] == ".P" || f[0] == ".RE"):
				flush()
				pending = nil
				continue
			case len(f) < 2:
				continue
			}
			switch f[0] {
			case ".B", ".BR", ".BI", ".IP", ".TP", ".I", ".IR", ".IB", ".RB", ".RI", ".OP":
				t = strings.Join(f[1:], " ")
			default:
				continue
			}
		}
		t = strings.Trim(t, `"`)
		if !strings.HasPrefix(t, "-") {
			feed(t)
			continue
		}
		// 새 옵션 줄: 앞 옵션의 설명이 "or" 처럼 이어주는 말뿐이면 같은 설명을 함께 받는다
		if b := strings.TrimSpace(buf.String()); b == "" || b == "or" || b == "," || len(b) < 3 {
			buf.Reset()
		} else {
			flush()
			pending = nil
		}
		opts := manOptRe.FindAllStringSubmatch(t, -1)
		for _, m := range opts {
			add(m[1])
		}
		// "-a, --all  do not ignore entries" 처럼 같은 줄에 설명이 붙은 경우
		if len(opts) > 0 {
			last := strings.TrimSpace(opts[len(opts)-1][0])
			if i := strings.LastIndex(t, last); i >= 0 {
				rest := strings.TrimSpace(t[i+len(last):])
				rest = strings.TrimLeft(rest, "=[]<>ABCDEFGHIJKLMNOPQRSTUVWXYZ_ ")
				if len(rest) > 8 && strings.Count(rest, " ") >= 1 {
					feed(rest)
				}
			}
		}
	}
	flush()
	sort.Strings(out)
	return out, descs
}
