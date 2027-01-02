package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"photo-rotator/internal/lanshare"
)

// Only content IDs cross this boundary. The sender retains an instruction until
// it is cancelled, so a reconnecting computer can still review it. A received
// request has no authority to move a local file.
type cloudIntent20 struct {
	Digest, Token string
	Bin           bool
}
type cloudEnvelope20 struct {
	Kind     string `json:",omitempty"`
	Version  int
	Mask     uint64
	Review   bool
	Requests []cloudIntent20 `json:",omitempty"`
	Profile  []byte          `json:",omitempty"`
}
type cloudSeen20 struct {
	Name, Address, Kind string
	At                  time.Time
	Count               int
	Bytes               int64
}
type cloudConfig20 struct {
	Strict, Review, ManualSpeed bool
	Speed                       int
	Access                      map[string]int
	Seen                        map[string]cloudSeen20
	Out                         map[string]cloudIntent20
	Pending                     map[string]cloudIntent20
	Done                        map[string]bool
}
type cloudInbox20 struct {
	peer string
	data cloudEnvelope20
}
type cloudState20 struct {
	// UI thread only
	bytesLocal atomic.Int64
	group      string
	cfg        cloudConfig20
	note       string
	next       time.Time
	files      map[string]string
	// Shared with transport. Values are immutable after publication.
	mu          sync.RWMutex
	denyUnknown bool
	access      map[string]int
	blocked     map[lanshare.ID]bool
	wire        cloudEnvelope20
	masks       map[string]uint64
	reviews     map[string]bool
	kinds       map[string]string
	incoming    chan cloudInbox20
	scans       chan map[string]string
}

func cloudKey20(code string) string {
	h := sha256.Sum256([]byte("WallpaperFlow LAN preferences v20\x00" + strings.ToUpper(code)))
	return hex.EncodeToString(h[:16])
}
func cloudID20(s string) (lanshare.ID, bool) {
	var id lanshare.ID
	if len(s) != 64 || strings.ToLower(s) != s {
		return id, false
	}
	_, e := hex.Decode(id[:], []byte(s))
	return id, e == nil
}
func loadCloudPrivate20(name string, v any) error {
	p := dataPath(name)
	if e := privateInput(p); e != nil {
		return e
	}
	raw, e := os.ReadFile(p)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) {
		return errPrivateData
	}
	raw, e = unprotectLocal(raw[len(privateHeader):])
	if e != nil {
		return e
	}
	return json.Unmarshal(raw, v)
}
func saveCloudPrivate20(name string, v any) error {
	if !localProtection.Load() {
		return errLocalOnly
	}
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return writePrivateBytes(dataPath(name), raw, false)
}
func (c *cloudState20) filename() string { return "lan-group-" + c.group + ".cache" }
func (d *lanDisk) initCloud20(code string) error {
	c := &cloudState20{group: cloudKey20(code), blocked: map[lanshare.ID]bool{}, masks: map[string]uint64{}, reviews: map[string]bool{}, kinds: map[string]string{}, incoming: make(chan cloudInbox20, 6), scans: make(chan map[string]string, 1)}
	c.cfg = cloudConfig20{Access: map[string]int{}, Seen: map[string]cloudSeen20{}, Out: map[string]cloudIntent20{}, Pending: map[string]cloudIntent20{}, Done: map[string]bool{}}
	if err := loadCloudPrivate20(c.filename(), &c.cfg); err != nil || c.cfg.Access == nil || c.cfg.Seen == nil || c.cfg.Out == nil || c.cfg.Pending == nil || c.cfg.Done == nil {
		return errors.New("无法读取设备授权，请检查本机数据保护。同享已暂停。")
	}
	b, e := readRecycle()
	if e != nil {
		return errors.New("无法核对回收记录，已暂停同享以防止误补回")
	}
	for _, r := range b.Records {
		if id, ok := cloudID20(r.Digest); ok && r.Restored == 0 {
			c.blocked[id] = true
		}
	}
	var purged map[string]bool
	if e := loadCloudPrivate20("lan-removed.cache", &purged); e != nil {
		return errPrivateData
	}
	for digest := range purged {
		if id, ok := cloudID20(digest); ok {
			c.blocked[id] = true
		}
	}
	// A restore may have happened while sharing was stopped. Do not
	// republish an obsolete recycle proposal on the next login.
	removed := false
	for digest, r := range c.cfg.Out {
		if id, ok := cloudID20(digest); r.Bin && ok && !c.blocked[id] {
			delete(c.cfg.Out, digest)
			removed = true
		}
	}
	if removed {
		if err := c.persist(); err != nil {
			return err
		}
	}
	d.cloud = c
	c.publishAccess()
	d.setLANSpeed(c.cfg.Speed, !c.cfg.ManualSpeed)
	return nil
}
func (c *cloudState20) publishAccess() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.denyUnknown = c.cfg.Strict
	c.access = maps.Clone(c.cfg.Access)
}
func (c *cloudState20) persist() error {
	if e := saveCloudPrivate20(c.filename(), c.cfg); e != nil {
		c.note = "未能保存设备设置，请检查数据目录"
		return e
	}
	c.publishAccess()
	return nil
}
func (d *lanDisk) AllowDevice(id string) bool {
	c := d.cloud
	if c == nil {
		return true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.allowed(id)
}
func (c *cloudState20) allowed(id string) bool {
	return c.access[id] >= 0 && (!c.denyUnknown || c.access[id] == 1)
}
func (d *lanDisk) cloudBlocked(id lanshare.ID) bool {
	c := d.cloud
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.blocked[id]
}

// The permanent deletion ledger only stores digests, independent of the group.
// Removing a file from the recycle bin must not make it eligible for download.
func rememberPurge20(digest string) error {
	if !localProtection.Load() {
		return nil
	}
	if _, ok := cloudID20(digest); !ok {
		return errPrivateData
	}
	gone := map[string]bool{}
	if e := loadCloudPrivate20("lan-removed.cache", &gone); e != nil || gone == nil {
		return errPrivateData
	}
	gone[digest] = true
	return saveCloudPrivate20("lan-removed.cache", gone)
}
func cloudRecycled20(digest string, bin bool) {
	id, ok := cloudID20(digest)
	if !ok {
		return
	}
	if sharing == nil || sharing.disk == nil || sharing.disk.cloud == nil {
		return
	}
	d := sharing.disk
	defer d.markChange20(id, bin)()
	c := d.cloud
	c.mu.Lock()
	if bin {
		c.blocked[id] = true
	} else {
		delete(c.blocked, id)
	}
	c.mu.Unlock()
	if !bin && c.cfg.Out[digest].Bin {
		delete(c.cfg.Out, digest)
		_ = c.persist()
		c.invalidate()
	}
	if bin {
		delete(c.files, digest)
		c.invalidate()
		d.mu.Lock()
		delete(d.byID, id)
		d.mu.Unlock()
	}
}
func (c *cloudState20) invalidate() {
	c.next = time.Time{}
	c.mu.Lock()
	c.wire = cloudEnvelope20{}
	c.mu.Unlock()
}
func (d *lanDisk) CloudData(id string) []byte {
	c := d.cloud
	if c == nil || !lanshare.ValidDeviceID(id) || id == d.DeviceID() {
		return nil
	}
	c.mu.RLock()
	ok := c.allowed(id)
	env := c.wire
	mask, review := c.masks[id], c.reviews[id]
	c.mu.RUnlock()
	if !ok || env.Version == 0 {
		return nil
	}
	if !env.Review || !review {
		env.Requests = nil
	}
	if mask&env.Mask == 0 {
		env.Profile = nil
	} else {
		env.Profile = personalFilter20(env.Profile, mask&env.Mask)
	}
	buf, err := json.Marshal(env)
	if err != nil || len(buf) > 16<<20 {
		return nil
	}
	return buf
}
func (d *lanDisk) cloudReceive20(peer string, data []byte) {
	c := d.cloud
	if c == nil || !lanshare.ValidDeviceID(peer) || peer == d.DeviceID() || !d.AllowDevice(peer) || len(data) == 0 || len(data) > 16<<20 {
		return
	}
	var msg cloudEnvelope20
	if json.Unmarshal(data, &msg) != nil || msg.Version != 1 || len(msg.Profile) > 10<<20 || len(msg.Requests) > 4096 {
		return
	}
	for _, r := range msg.Requests {
		if _, ok := cloudID20(r.Digest); !ok || !lanshare.ValidDeviceID(r.Token) {
			return
		}
	}
	c.mu.Lock()
	if len(c.masks) > 512 {
		clear(c.masks)
		clear(c.reviews)
		clear(c.kinds)
	}
	c.masks[peer], c.reviews[peer] = msg.Mask, msg.Review
	if msg.Kind == "desktop" || msg.Kind == "laptop" {
		c.kinds[peer] = msg.Kind
	}
	review := c.wire.Review
	mask := c.wire.Mask
	c.mu.Unlock()
	if !review || !msg.Review {
		msg.Requests = nil
	}
	if msg.Mask&mask == 0 {
		msg.Profile = nil
	}
	if len(msg.Profile) == 0 && !review {
		return
	}
	select {
	case c.incoming <- cloudInbox20{peer, msg}:
	default:
	} // next round retries full snapshot
}

func (j *lanJob) exchange20(ctx context.Context) {
	d := j.disk
	c := d.cloud
	if c == nil || ctx.Err() != nil {
		return
	}
	d.mu.RLock()
	var size int64
	files := make(map[string]string, len(d.byID))
	for id, f := range d.byID {
		if !lanSensitive(id) && !vaultHidden(f.path) {
			files[hex.EncodeToString(id[:])] = f.path
			size += f.size
		}
	}
	d.mu.RUnlock()
	c.bytesLocal.Store(size)
	select {
	case <-c.scans:
	default:
	}
	select {
	case c.scans <- files:
	default:
	}
	j.session.CloudPull(d.cloudReceive20)
}

func (c *cloudState20) mergeRequests(peer string, msg cloudEnvelope20) bool {
	if !c.cfg.Review {
		return false
	}
	changed := false
	latest := map[string]cloudIntent20{}
	if msg.Review {
		for _, r := range msg.Requests {
			key := peer + ":" + r.Digest
			if c.cfg.Done[key+":"+r.Token] || sensitivePending(r.Digest) {
				continue
			}
			latest[key] = r
		}
	}
	for k := range c.cfg.Pending {
		if strings.HasPrefix(k, peer+":") {
			if _, ok := latest[k]; !ok {
				delete(c.cfg.Pending, k)
				changed = true
			}
		}
	}
	for k, r := range latest {
		if c.cfg.Pending[k] != r && len(c.cfg.Pending) < 4096 {
			c.cfg.Pending[k] = r
			changed = true
		}
	}
	return changed
}
func (c *cloudState20) publish() {
	wire := cloudEnvelope20{Version: 1, Review: c.cfg.Review, Kind: localKind20()}
	if wire.Review {
		for _, r := range c.cfg.Out {
			if !sensitivePending(r.Digest) {
				wire.Requests = append(wire.Requests, r)
			}
		}
	}
	if personalEnabled20(c.group) && vaultGalleryAllowed() {
		wire.Mask = personalMask20(c.group)
		if c.files != nil {
			wire.Profile = personalExport20(c.group, c.files)
		}
		if len(wire.Profile) > 10<<20 {
			wire.Profile = nil
			c.note = "档案超过单次上限，请减少同步类别"
		}
	}
	c.mu.Lock()
	c.wire = wire
	c.mu.Unlock()
}
func (c *cloudState20) process(d *lanDisk, item cloudInbox20) {
	if !d.AllowDevice(item.peer) {
		return
	}
	if c.mergeRequests(item.peer, item.data) {
		_ = c.persist()
	}
	if len(item.data.Profile) > 0 && c.files != nil && vaultGalleryAllowed() && personalEnabled20(c.group) {
		if msg := personalImport20(c.group, item.peer, c.files, item.data.Profile); msg != "" {
			c.note = msg
		}
	}
}
func cloudTick20() {
	if privateMode() || vaultLocked() {
		closeHub20()
		personalClose20()
		return
	}
	if j := sharing; j != nil && j.disk != nil && j.disk.cloud != nil {
		c := j.disk.cloud
		select {
		case files := <-c.scans:
			c.files = files
			c.next = time.Time{}
		default:
		}
		if time.Now().After(c.next) {
			c.next = time.Now().Add(25 * time.Second)
			c.publish()
			rememberPeers20(j)
		}
		select {
		case item := <-c.incoming:
			c.process(j.disk, item)
		default:
		}
	}
	if hub20 != nil && (lanForm.page == chTransfers || lanForm.page == chReview) {
		hub20.refresh(false)
	}
}
func cloudSummary20() string {
	if sharing == nil || sharing.session == nil {
		return "我的设备 · 未共享"
	}
	if sharing.disk != nil && sharing.disk.cloud != nil {
		if n := len(sharing.disk.cloud.cfg.Pending); n > 0 {
			return fmt.Sprintf("同享 · %d 项待确认", n)
		}
	}
	return fmt.Sprintf("我的设备 · %d 台在线", len(sharing.session.Peers())+1)
}
func signalCloud20() {
	if sharing == nil {
		return
	}
	select {
	case sharing.refresh <- struct{}{}:
	default:
	}
}
func rememberPeers20(j *lanJob) {
	c := j.disk.cloud
	changed := false
	stats := j.session.Stats()
	for _, p := range j.session.PeerDetails() {
		if !lanshare.ValidDeviceID(p.Device) {
			continue
		}
		old := c.cfg.Seen[p.Device]
		last := old
		c.mu.RLock()
		if kind := c.kinds[p.Device]; kind != "" {
			last.Kind = kind
		}
		c.mu.RUnlock()
		if last.At.IsZero() && len(c.cfg.Seen) >= 512 {
			continue
		}
		now := time.Now()
		if i := slices.IndexFunc(stats, func(s lanshare.DeviceStats) bool { return s.Device == p.Device && s.Error == "" }); i >= 0 {
			last.Count, last.Bytes = stats[i].Count, stats[i].Bytes
		}
		if old != last || last.Name != p.Name || last.Address != p.Address || now.Sub(last.At) >= 5*time.Minute {
			last.Name, last.Address, last.At = p.Name, p.Address, now
			c.cfg.Seen[p.Device] = last
			changed = true
		}
	}
	if changed {
		_ = c.persist()
	}
}
