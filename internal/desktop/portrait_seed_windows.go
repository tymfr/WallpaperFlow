package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
)

const portraitSeedName = "portrait-seed.dat"

var portraitPrepared atomic.Int64

type portraitSeedEntry struct {
	Digest, Vision string
	Portrait       bool
}

// Local preparation is optional. Only encrypted image-level vectors keyed
// by path/size/timestamp hashes are retained. Eligibility is checked at use.
func readPortraitSeed() map[string]portraitSeedEntry {
	if appBase == "" {
		return nil
	}
	path := filepath.Join(appBase, portraitSeedName)
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 8<<20 || !privacyLocalPath(path) {
		return nil
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil
	}
	raw, e := unprotectLocal(b)
	if e != nil {
		return nil
	}
	defer clear(raw)
	var seed map[string]portraitSeedEntry
	if json.Unmarshal(raw, &seed) != nil {
		return nil
	}
	return seed
}
func portraitForgetSeed() error {
	portraitInvalidate()
	portraitPrepared.Store(0)
	if appBase == "" {
		return nil
	}
	return removePrivateFile(filepath.Join(appBase, portraitSeedName))
}
