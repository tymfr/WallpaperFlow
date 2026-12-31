package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"photo-rotator/internal/lanshare"
)

// Immutable snapshots. The network only uses the local display name.
// Aliases and their stable device keys remain on this computer.
type lanNames struct {
	Local   string
	Aliases map[string]string
	host    string
}

func (j *lanJournal) namesPath() string {
	return filepath.Join(filepath.Dir(j.path), "lan-names.cache")
}

func (j *lanJournal) loadNames() {
	p := j.namesPath()
	var n lanNames
	e := privateInput(p)
	if e == nil {
		var raw []byte
		raw, e = os.ReadFile(p)
		if e == nil {
			if !bytes.HasPrefix(raw, []byte(privateHeader)) {
				e = errPrivateData
			} else {
				raw, e = unprotectLocal(raw[len(privateHeader):])
				if e == nil {
					e = json.Unmarshal(raw, &n)
				}
			}
		}
	}
	if e != nil && !os.IsNotExist(e) {
		// A damaged setting must not reveal the host name in place of a custom name.
		n = lanNames{Local: "电脑 " + j.device[:6]}
	}
	host, _ := os.Hostname()
	n.host = lanshare.CleanName(host)
	if n.host == "" {
		n.host = "电脑 " + j.device[:6]
	}
	if n.Aliases == nil {
		n.Aliases = map[string]string{}
	}
	j.names.Store(&n)
}
func (n *lanNames) broadcastName() string {
	if n.Local != "" {
		return n.Local
	}
	return n.host
}
func (d *lanDisk) DeviceName() string {
	if d.history == nil || d.history.names.Load() == nil {
		return ""
	}
	return d.history.names.Load().broadcastName()
}
func (j *lanJournal) saveName(key, value string) error {
	old := j.names.Load()
	if old == nil || !localProtection.Load() {
		return errPrivateData
	}
	value = strings.TrimSpace(value)
	if value != lanshare.CleanName(value) {
		return errors.New("请输入 32 个字符以内的单行名称")
	}
	n := *old
	if key == "" {
		n.Local = value
	} else {
		if !lanshare.ValidDeviceID(key) || key == j.device {
			return errors.New("无法识别这台电脑，请等待连接或升级对方的拾景")
		}
		n.Aliases = maps.Clone(old.Aliases)
		if value == "" {
			delete(n.Aliases, key)
		} else {
			n.Aliases[key] = value
		}
	}
	raw, e := json.Marshal(n)
	if e != nil {
		return e
	}
	if e = writePrivateBytes(j.namesPath(), raw, false); e != nil {
		return e
	}
	j.names.Store(&n)
	return nil
}

type lanComputer struct {
	id, addr, name, alias string
	online                bool
}

func (c lanComputer) key() string {
	if c.id != "" {
		return c.id
	}
	return c.addr
}
func (c lanComputer) title() string {
	if c.alias != "" {
		return c.alias
	}
	if c.name != "" {
		return c.name
	}
	if c.id != "" {
		return "电脑 " + c.id[:min(6, len(c.id))]
	}
	return c.addr
}
func (c lanComputer) label() string {
	label := c.title()
	if c.alias != "" && c.name != "" && c.alias != c.name {
		label += " (" + c.name + ")"
	}
	if c.addr != "" && c.addr != label {
		label += " · " + c.addr
	}
	return label
}
func (c lanComputer) listText() string {
	state := "离线"
	if c.online {
		state = "在线"
	}
	suffix := ""
	if c.id != "" {
		suffix = "   #" + c.id[:min(6, len(c.id))]
	}
	return state + "    " + c.label() + suffix
}
func lanLivePeers() []lanshare.Peer {
	if sharing != nil && sharing.session != nil {
		return sharing.session.PeerDetails()
	}
	return nil
}
func (n *lanNames) computer(id, addr, name string, online bool) lanComputer {
	return lanComputer{id: id, addr: addr, name: name, alias: n.Aliases[id], online: online}
}
func (n *lanNames) computers(rows []lanRecord, live []lanshare.Peer, withAliases bool) map[string]lanComputer {
	out := map[string]lanComputer{}
	if withAliases {
		for id := range n.Aliases {
			out[id] = n.computer(id, "", "", false)
		}
	}
	for _, r := range rows {
		if vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		c := n.computer(r.Device, r.Address, r.Name, false)
		out[c.key()] = c
	}
	for _, p := range live {
		c := n.computer(p.Device, p.Address, p.Name, true)
		out[c.key()] = c
	}
	return out
}
func lanComputerKeys(devices map[string]lanComputer) []string {
	keys := slices.Sorted(maps.Keys(devices))
	slices.SortStableFunc(keys, func(a, b string) int {
		if devices[a].online == devices[b].online {
			return 0
		}
		if devices[a].online {
			return -1
		}
		return 1
	})
	return keys
}

const (
	lnLocal = 28700 + iota
	lnSaveLocal
	lnAlias
	lnSaveAlias
	lnRemove
	lnHistory
	lnReset
)

type lanNameEditor struct {
	local, alias, save, remove, history uintptr
	key                                 string
	devices                             map[string]lanComputer
}

func (v *lanDetailsWindow) buildNames() {
	editor := &lanNameEditor{}
	v.editor = editor
	label := func(s string, x, y, width int32) uintptr {
		return formControl(v.h, "STATIC", s, 0x4080, x, y, width, 26, 0)
	}
	button := func(id uintptr, s string, x, y, width int32) uintptr {
		return formControl(v.h, "BUTTON", s, 0x1000b, x, y, width, 35, id)
	}
	field := func(id uintptr, x, y, width int32) uintptr {
		h := formControl(v.h, "EDIT", "", 0x810080, x, y, width, 30, id)
		send(h, 0xc5, lanshare.MaxName*2, 0)
		return h
	}
	prefs := lanHistory().names.Load()
	label("本机显示名", 22, 66, 116)
	editor.local = field(lnLocal, 140, 60, 303)
	setText(editor.local, prefs.Local)
	button(lnReset, "使用电脑名", 453, 58, 126)
	button(lnSaveLocal, "保存本机名", 588, 58, 128)
	label("同组可见，留空使用 Windows 电脑名。不会更改 Windows 中的名称。", 22, 102, 694)
	label("同组电脑     ·     选择一台设置本机备注，IP 变化后仍可识别", 22, 147, 697)
	v.list = formControl(v.h, "LISTBOX", "", 0x810101|0x300000, 22, 177, 694, 137, ldList)
	send(v.list, 0x194, 1900, 0)
	v.details = label("", 22, 322, 695)
	label("备注名", 22, 366, 97)
	editor.alias = field(lnAlias, 118, 360, 316)
	editor.remove = button(lnRemove, "清除备注", 444, 357, 128)
	editor.save = button(lnSaveAlias, "保存备注", 582, 357, 134)
	v.summary = label("备注仅本机可见，例如家里台式机、公司电脑。", 22, 406, 696)
	editor.history = button(lnHistory, "查看收发记录", 388, 453, 165)
	button(2, "关闭", 567, 453, 149)
	v.refreshNames()
}

func (v *lanDetailsWindow) refreshNames() {
	v.refresh = time.Now().Add(3 * time.Second)
	j := lanHistory()
	e := v.editor
	e.devices = j.names.Load().computers(j.snapshot(time.Now()), lanLivePeers(), true)
	keys := lanComputerKeys(e.devices)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, e.devices[key].listText())
	}
	if len(lines) == 0 {
		lines = append(lines, "暂无电脑 · 请确认另一台电脑已启动共享并加入同组")
	}
	if slices.Equal(v.lastLines, lines) && slices.Equal(keys, v.peers) {
		return
	}
	idx := max(0, slices.Index(keys, e.key))
	v.peers = keys
	v.lastLines = lines
	jobListSet(v.list, lines, idx)
	v.chooseComputer()
}
func (v *lanDetailsWindow) chooseComputer() {
	editor := v.editor
	i := int(int32(send(v.list, 0x188, 0, 0)))
	key := ""
	if i >= 0 && i < len(v.peers) {
		key = v.peers[i]
	}
	c := editor.devices[key]
	if key != editor.key {
		setText(editor.alias, c.alias)
		editor.key = key
	}
	valid := lanshare.ValidDeviceID(c.id)
	for h, on := range map[uintptr]bool{editor.alias: valid, editor.save: valid, editor.remove: valid && c.alias != "", editor.history: key != ""} {
		var enabled uintptr
		if on {
			enabled = 1
		}
		user.NewProc("EnableWindow").Call(h, enabled)
	}
	note := "同组电脑连接后会自动显示名称。"
	if valid {
		name := c.name
		if name == "" {
			name = "尚未提供名称"
		}
		note = fmt.Sprintf("对方名称  %s    ·    设备 %s    %s", name, c.id[:6], c.addr)
	} else if key != "" {
		note = "正在识别电脑。如长时间只显示 IP，请更新对方的拾景。"
	}
	setText(v.details, note)
}
func (v *lanDetailsWindow) nameCommand(id uintptr) {
	e := v.editor
	key, value := e.key, editText(e.alias)
	msg := "已保存备注，仅在本机显示。"
	switch id {
	case lnReset, lnSaveLocal:
		key, value = "", editText(e.local)
		if id == lnReset {
			value = ""
		}
		msg = "已保存本机显示名。同组电脑下次连接时会更新。"
	case lnSaveAlias, lnRemove:
		if key == "" {
			return
		}
		if id == lnRemove {
			value = ""
		}
		if value == "" {
			msg = "备注已清除。"
		}
	case lnHistory:
		if key != "" {
			closeLANDetails()
			if err := openLANDetails(lanRecords); err == nil && ld != nil {
				if idx := slices.Index(ld.peers, key); idx >= 0 {
					setSelection(ld.combo, idx)
					ld.showRecords()
				}
			}
		}
		return
	case 2:
		closeLANDetails()
		return
	default:
		return
	}
	if err := lanHistory().saveName(key, value); err != nil {
		setText(v.summary, err.Error())
		return
	}
	if key == "" {
		setText(e.local, value)
	} else {
		setText(e.alias, value)
	}
	setText(v.summary, msg)
	v.refreshNames()
	lanRefresh()
}
