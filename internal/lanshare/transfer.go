package lanshare

import (
	"encoding/hex"
	"net/netip"
	"time"
)

// Transfers are local observations. Filesystem paths and private aliases stay local.
type Transfer struct {
	Name                    string `json:",omitempty"`
	At                      time.Time
	Device, Address, Digest string
	Size                    int64
	Received, Confirmed     bool
	Failed                  bool   `json:",omitempty"`
	Ticket                  string `json:"-"`
}

type Observer interface {
	DeviceID() string
	RecordTransfer(Transfer)
}
type pendingTransfer struct {
	row       Transfer
	sent, ack bool
}

func validToken(s string) string {
	if len(s) != 26 {
		return ""
	}
	b, e := encoding.DecodeString(s)
	if e != nil || len(b) != 16 || encoding.EncodeToString(b) != s {
		return ""
	}
	return s
}
func transfer(peer string, ip netip.Addr, id ID, n int64) Transfer {
	return Transfer{At: time.Now(), Device: validToken(peer), Address: ip.String(), Digest: hex.EncodeToString(id[:]), Size: n}
}
