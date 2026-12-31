package lanshare

import (
	"encoding/base64"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxName = 32

func ValidDeviceID(id string) bool { return validToken(id) != "" }

func CleanName(name string) string {
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxName {
		return ""
	}
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return ""
		}
	}
	return strings.TrimSpace(name)
}
func encodedName(o Observer) string {
	if named, ok := o.(interface{ DeviceName() string }); ok {
		return base64.RawURLEncoding.EncodeToString([]byte(CleanName(named.DeviceName())))
	}
	return ""
}
func decodedName(wire string) string {
	if len(wire) > base64.RawURLEncoding.EncodedLen(MaxName*4) {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(wire)
	if err != nil {
		return ""
	}
	return CleanName(string(raw))
}

type Peer struct {
	Address, Device, Name string
}

// A discovery beacon gives only an address. Bind a display name to the
// device ID returned on the authenticated connection, never to the IP alone.
func (s *Session) notePeer(a netip.AddrPort, id, name string) {
	p := Peer{Address: a.Addr().String(), Device: validToken(id)}
	if p.Device != "" {
		p.Name = decodedName(name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.peers[a]; !ok {
		return
	}
	if s.identities == nil {
		s.identities = map[netip.AddrPort]Peer{}
	}
	s.identities[a] = p
}
func (s *Session) PeerDetails() []Peer {
	addrs := s.Peers()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Peer, 0, len(addrs))
	for _, a := range addrs {
		p := s.identities[a]
		p.Address = a.Addr().String()
		out = append(out, p)
	}
	return out
}
func (s *Session) supportsNames(a netip.AddrPort) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.identities[a].Name != ""
}
