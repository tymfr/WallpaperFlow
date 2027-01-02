package desktop

import (
	"bytes"
	"encoding/json"
	"errors"

	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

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
	lnRemove  = 28704
	lnHistory = 28705
)
