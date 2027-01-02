package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/jlaffaye/ftp"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type syncEndpoint struct{ Protocol, Host, Port, User, Secret, Pin string }

func (e syncEndpoint) address() string { return syncAddress(e.Host, e.Port) }
func (e syncEndpoint) label() string {
	if e.Protocol == "" {
		return "本地"
	}
	return e.Protocol + " · " + e.Host
}
func (e syncEndpoint) clean(dir string) string {
	if e.Protocol == "" {
		return filepath.Clean(dir)
	}
	return path.Clean(dir)
}
func (e syncEndpoint) validate(dir string) error {
	if e.Protocol == "" {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("请选择本地普通文件夹")
		}
		return nil
	}
	n, err := strconv.Atoi(e.Port)
	if (e.Protocol != "FTP" && e.Protocol != "SFTP") || e.Host == "" || strings.ContainsAny(e.Host, " /\\@?#") || err != nil || n < 1 || n > 65535 || e.User == "" || strings.ContainsAny(e.Host+e.User+dir, "\r\n\x00") {
		return fmt.Errorf("请检查协议、主机、端口和用户名")
	}
	if !path.IsAbs(dir) || strings.Contains(dir, "\\") || strings.Contains("/"+dir+"/", "/../") {
		return fmt.Errorf("远程目录应以 / 开头，例如 /photos")
	}
	if e.Protocol == "SFTP" && e.Pin == "" {
		return fmt.Errorf("请在连接设置中测试并核对 SFTP 指纹")
	}
	return nil
}
func (t syncTask) remote() bool { return t.Ends[0].Protocol != "" || t.Ends[1].Protocol != "" }
func (t syncTask) validateEndpoints() error {
	for i, root := range []string{t.A, t.B} {
		if err := t.Ends[i].validate(root); err != nil {
			return err
		}
	}
	if t.Frequency == 3 {
		return fmt.Errorf("远程同步请选择手动、每 15 分钟或每小时")
	}
	a, b := t.Ends[0], t.Ends[1]
	if a.Protocol != "" && b.Protocol != "" && strings.EqualFold(a.Host, b.Host) {
		x, y := strings.TrimSuffix(path.Clean(t.A), "/")+"/", strings.TrimSuffix(path.Clean(t.B), "/")+"/"
		if a.Port == b.Port && (strings.HasPrefix(x, y) || strings.HasPrefix(y, x)) {
			return fmt.Errorf("同一服务器上的目录不能相同或嵌套")
		}
	}
	return nil
}

type syncHostKey struct{ pin string }

func (k *syncHostKey) Error() string { return "请核对服务器指纹：" + k.pin }

type syncStore struct {
	root string
	ftp  *ftp.ServerConn
	ssh  *ssh.Client
	sftp *sftp.Client
	dirs map[string]bool
}

func (s *syncStore) close() {
	if s.ftp != nil {
		s.ftp.Quit()
	}
	if s.sftp != nil {
		s.sftp.Close()
	}
	if s.ssh != nil {
		s.ssh.Close()
	}
}
func openStore(ctx context.Context, e syncEndpoint, root string) (*syncStore, error) {
	if err := e.validate(root); err != nil {
		return nil, err
	}
	s := &syncStore{root: e.clean(root), dirs: map[string]bool{"": true}}
	if e.Protocol == "" {
		if !privacyLocalPath(root) {
			return nil, errLocalOnly
		}
		if err := syncParents(root); err != nil {
			return nil, err
		}
		i, err := os.Stat(root)
		if err != nil || !i.IsDir() {
			return nil, fmt.Errorf("本地目录不可用：%s", root)
		}
		return s, nil
	}
	var pass string
	if e.Secret != "" {
		b, err := base64.StdEncoding.DecodeString(e.Secret)
		if err != nil {
			return nil, err
		}
		b, err = unprotectLocal(b)
		if err != nil {
			return nil, fmt.Errorf("请重新输入服务器密码")
		}
		pass = string(b)
		clear(b)
	}
	if strings.ContainsAny(pass, "\r\n\x00") {
		return nil, fmt.Errorf("密码含无效控制字符")
	}
	addr := e.address()
	if e.Protocol == "FTP" {
		c, err := syncFTP(ctx, addr)
		if err != nil {
			return nil, err
		}
		if err = c.Login(e.User, pass); err != nil {
			c.Quit()
			return nil, fmt.Errorf("FTP 登录失败，请检查账号和密码")
		}
		s.ftp = c
	} else {
		conn, err := syncDial(ctx, addr)
		if err != nil {
			return nil, err
		}
		config := &ssh.ClientConfig{User: e.User, Auth: []ssh.AuthMethod{ssh.Password(pass)}, HostKeyCallback: func(_ string, _ interfaceAddr, key ssh.PublicKey) error {
			pin := ssh.FingerprintSHA256(key)
			if e.Pin == "probe" {
				return &syncHostKey{pin}
			}
			if pin != e.Pin {
				return fmt.Errorf("SFTP 主机指纹不匹配，已拒绝连接")
			}
			return nil
		}}
		cc, channels, reqs, err := ssh.NewClientConn(conn, addr, config)
		if err != nil {
			conn.Close()
			return nil, err
		}
		s.ssh = ssh.NewClient(cc, channels, reqs)
		// Only temporary files are written. Publish after every write and
		// Close have succeeded and the final length has been checked.
		s.sftp, err = sftp.NewClient(s.ssh, sftp.UseConcurrentWrites(true), sftp.MaxConcurrentRequestsPerFile(8))
		if err != nil {
			s.close()
			return nil, err
		}
	}
	return s, nil
}
func (s *syncStore) full(rel string) string {
	if s.ftp != nil || s.sftp != nil {
		return path.Join(s.root, rel)
	}
	return filepath.Join(s.root, filepath.FromSlash(rel))
}

type syncEntry struct {
	syncFile
	dir, blocked bool
}

func syncNameOK(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\:\r\n\x00*?\"<>|") && strings.TrimRight(name, ". ") == name
}
func (s *syncStore) list(dir string) (map[string]syncEntry, error) {
	return s.listEntries(dir, false)
}

// Folder navigation can ignore unrelated files which cannot be mapped to
// Windows. A real sync still validates every name and detects collisions.
func (s *syncStore) listEntries(dir string, browsing bool) (map[string]syncEntry, error) {
	entries := map[string]syncEntry{}
	add := func(name string, size int64, mod time.Time, folder, blocked bool) error {
		if name == "." || name == ".." {
			return nil
		}
		if browsing && (!folder || blocked || !remoteFolderName(name)) {
			return nil
		}
		if !syncNameOK(name) {
			return fmt.Errorf("文件名不能安全映射到 Windows：%q", name)
		}
		k := strings.ToLower(name)
		if browsing {
			k = name
		}
		if _, ok := entries[k]; ok {
			return fmt.Errorf("文件名仅大小写不同：%s", name)
		}
		rel := path.Join(dir, name)
		entries[k] = syncEntry{syncFile{Path: rel, Size: size, Time: mod, Pending: true}, folder, blocked}
		if folder && !blocked && !browsing {
			s.dirs[rel] = true
		}
		return nil
	}
	full := s.full(dir)
	if s.ftp != nil {
		rows, err := s.ftp.List(full)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if err = add(r.Name, int64(r.Size), r.Time, r.Type == ftp.EntryTypeFolder, r.Type != ftp.EntryTypeFile && r.Type != ftp.EntryTypeFolder); err != nil {
				return nil, err
			}
		}
	} else {
		var rows []os.FileInfo
		if s.sftp != nil {
			i, err := s.sftp.Lstat(full)
			if err != nil {
				return nil, err
			}
			if !i.IsDir() {
				return nil, fmt.Errorf("SFTP 目录无效或为链接：%s", dir)
			}
			rows, err = s.sftp.ReadDir(full)
			if err != nil {
				return nil, err
			}
		} else {
			if !privacyLocalPath(full) {
				return nil, errLocalOnly
			}
			if e := syncParents(full); e != nil {
				return nil, e
			}
			ds, e := os.ReadDir(full)
			if e != nil {
				return nil, e
			}
			for _, d := range ds {
				i, err := d.Info()
				if err != nil {
					return nil, err
				}
				rows = append(rows, i)
			}
		}
		for _, i := range rows {
			if err := add(i.Name(), i.Size(), i.ModTime(), i.IsDir(), syncLink(i) || !i.Mode().IsRegular() && !i.IsDir()); err != nil {
				return nil, err
			}
		}
	}
	return entries, nil
}
func parentSync(rel string) string {
	d := path.Dir(rel)
	if d == "." {
		return ""
	}
	return d
}
func (s *syncStore) lookup(rel string) (syncEntry, error) {
	full := s.full(rel)
	if s.ftp == nil {
		var i os.FileInfo
		var err error
		if s.sftp != nil {
			i, err = s.sftp.Lstat(full)
		} else {
			if err = syncParents(filepath.Dir(full)); err != nil {
				return syncEntry{}, err
			}
			i, err = os.Lstat(full)
		}
		if os.IsNotExist(err) {
			return syncEntry{}, nil
		}
		if err != nil {
			return syncEntry{}, err
		}
		if syncLink(i) || !i.IsDir() && !i.Mode().IsRegular() {
			return syncEntry{}, fmt.Errorf("跳过链接或特殊文件：%s", rel)
		}
		return syncEntry{syncFile: syncFile{Path: rel, Size: i.Size(), Time: i.ModTime(), Pending: true}, dir: i.IsDir()}, nil
	}
	if s.ftp.IsTimePreciseInList() {
		if i, err := s.ftp.GetEntry(full); err == nil {
			if i.Type != ftp.EntryTypeFile && i.Type != ftp.EntryTypeFolder {
				return syncEntry{}, fmt.Errorf("不支持链接：%s", rel)
			}
			return syncEntry{syncFile: syncFile{Path: rel, Size: int64(i.Size), Time: i.Time, Pending: true}, dir: i.Type == ftp.EntryTypeFolder}, nil
		}
	}
	rows, err := s.list(parentSync(rel))
	if err != nil {
		return syncEntry{}, err
	}
	i := rows[strings.ToLower(path.Base(rel))]
	if i.blocked || i.exists() && i.Path != rel {
		return syncEntry{}, fmt.Errorf("路径为链接或大小写冲突：%s", rel)
	}
	return i, nil
}
func (s *syncStore) mkdir(dir string) error {
	if dir == "" || s.dirs[dir] {
		return nil
	}
	if err := s.mkdir(parentSync(dir)); err != nil {
		return err
	}
	i, err := s.lookup(dir)
	if err != nil {
		return err
	}
	if i.dir {
		s.dirs[dir] = true
		return nil
	}
	if i.exists() {
		return fmt.Errorf("目标不是目录：%s", dir)
	}
	v := s.full(dir)
	switch {
	case s.ftp != nil:
		err = s.ftp.MakeDir(v)
	case s.sftp != nil:
		err = s.sftp.Mkdir(v)
	default:
		err = os.Mkdir(v, 0755)
	}
	if err != nil {
		// Another transfer may have created this parent after our lookup.
		if now, check := s.lookup(dir); check != nil || !now.dir {
			return err
		}
	}
	s.dirs[dir] = true
	return nil
}
func (s *syncStore) read(rel string) (io.ReadCloser, error) {
	v := s.full(rel)
	if s.ftp != nil {
		return s.ftp.Retr(v)
	}
	if s.sftp != nil {
		return s.sftp.Open(v)
	}
	if e := syncParents(filepath.Dir(v)); e != nil {
		return nil, e
	}
	i, e := os.Lstat(v)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || syncLink(i) {
		return nil, errLocalOnly
	}
	return os.Open(v)
}
func (s *syncStore) write(rel string, r io.Reader) error {
	v := s.full(rel)
	if s.ftp != nil {
		return s.ftp.Stor(v, r)
	}
	var w io.WriteCloser
	var e error
	if s.sftp != nil {
		w, e = s.sftp.OpenFile(v, os.O_CREATE|os.O_WRONLY|os.O_EXCL)
	} else {
		if e = syncParents(filepath.Dir(v)); e != nil {
			return e
		}
		w, e = os.OpenFile(v, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	}
	if e != nil {
		return e
	}
	_, e = io.Copy(w, r)
	return errors.Join(e, w.Close())
}
func (s *syncStore) touch(rel string, t time.Time) {
	if t.IsZero() {
		return
	}
	v := s.full(rel)
	switch {
	case s.ftp != nil:
		if s.ftp.IsSetTimeSupported() {
			s.ftp.SetTime(v, t)
		}
	case s.sftp != nil:
		s.sftp.Chtimes(v, t, t)
	default:
		os.Chtimes(v, t, t)
	}
}
func (s *syncStore) removeTemp(rel string) {
	v := s.full(rel)
	switch {
	case s.ftp != nil:
		s.ftp.Delete(v)
	case s.sftp != nil:
		s.sftp.Remove(v)
	default:
		os.Remove(v)
	}
}
func (s *syncStore) move(from, to string) error {
	a, b := s.full(from), s.full(to)
	switch {
	case s.ftp != nil:
		if i, e := s.lookup(to); e != nil {
			return e
		} else if i.exists() {
			return fmt.Errorf("目标已存在：%s", to)
		}
		return s.ftp.Rename(a, b)
	case s.sftp != nil:
		return s.sftp.Rename(a, b)
	default:
		if e := syncParents(filepath.Dir(b)); e != nil {
			return e
		}
		return syncMove(a, b)
	}
}
