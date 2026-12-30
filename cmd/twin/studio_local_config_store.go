package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
)

const studioConfigLimit = 256 << 10
const studioKeyFile = "config.key"

var errStudioLocalConfig = errors.New("本地私有配置不可用、损坏或权限不安全；请保留文件并检查服务账号/密钥，必要时明确清除后重新配置")
var errStudioLocalConfigDisabled = errors.New("当前模式不支持本地私有配置持久化")

// A store belongs to one database, not to an engineering export or a browser.
// Keys and records are outside SQLite and never enter an HTTP response.
type studioLocalConfigStore struct {
	mu  sync.Mutex
	dir string
}

func newStudioLocalConfigStore(dbPath string) *studioLocalConfigStore {
	if strings.TrimSpace(dbPath) == "" {
		return &studioLocalConfigStore{}
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return &studioLocalConfigStore{}
	}
	return &studioLocalConfigStore{dir: abs + ".settings"}
}

func studioLocalRecord(name string) bool { return name == "ai" || name == "mqtt" }

func (s *studioLocalConfigStore) directory(create bool) (bool, error) {
	if s == nil {
		return false, errStudioLocalConfigDisabled
	}
	if s.dir == "" {
		return false, errStudioLocalConfig
	}
	// Do not create or read a private store through a symlink / reparse alias.
	parent := filepath.Dir(s.dir)
	canonical, err := filepath.EvalSymlinks(parent)
	if err != nil || !studioLocalSamePath(parent, canonical) {
		return false, errStudioLocalConfig
	}
	info, e := os.Lstat(s.dir)
	if os.IsNotExist(e) && create {
		e = os.Mkdir(s.dir, 0700)
		if e != nil && !os.IsExist(e) {
			return false, errStudioLocalConfig
		}
		info, e = os.Lstat(s.dir)
		if e == nil && studioLocalSafeDir(s.dir, info) && studioLocalSecureDir(s.dir) == nil && studioLocalSyncDirectory(filepath.Dir(s.dir)) == nil {
			return true, nil
		}
		return false, errStudioLocalConfig
	}
	if os.IsNotExist(e) {
		return false, nil
	}
	if e != nil || !studioLocalSafeDir(s.dir, info) {
		return false, errStudioLocalConfig
	}
	if studioLocalSecureDir(s.dir) != nil {
		return false, errStudioLocalConfig
	}
	return true, nil
}

// This checks type/permissions before opening. The parent of the private directory
// must itself be an administrator-controlled local directory (no untrusted writer).
func studioLocalRead(path string, limit int) ([]byte, bool, error) {
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil, false, nil
	}
	if e != nil || !studioLocalSafeFile(path, info) || info.Size() < 1 || info.Size() > int64(limit) {
		return nil, false, errStudioLocalConfig
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, false, errStudioLocalConfig
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(info, opened) || !studioLocalSafeFile(path, opened) {
		return nil, false, errStudioLocalConfig
	}
	b, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e != nil || len(b) < 1 || len(b) > limit {
		return nil, false, errStudioLocalConfig
	}
	return b, true, nil
}
func studioLocalAtomicWrite(dir, name string, b []byte, replace bool) error {
	f, e := os.CreateTemp(dir, ".pending-")
	if e != nil {
		return errStudioLocalConfig
	}
	temp := f.Name()
	defer os.Remove(temp)
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return errStudioLocalConfig
	}
	if e = studioLocalMove(temp, filepath.Join(dir, name), replace); e != nil {
		return errStudioLocalConfig
	}
	// Non-replacing Unix publication uses a hard link. Remove its temporary
	// name before syncing the directory to make the final single link durable.
	if e = os.Remove(temp); e != nil && !os.IsNotExist(e) {
		return errStudioLocalConfig
	}
	if e = studioLocalSyncDirectory(dir); e != nil {
		return errStudioLocalConfig
	}
	return nil
}
func (s *studioLocalConfigStore) key(create bool) ([]byte, error) {
	b, found, e := studioLocalRead(filepath.Join(s.dir, studioKeyFile), 16<<10)
	if e != nil {
		return nil, e
	}
	if found {
		k, e := studioLocalUnprotectKey(b)
		if e != nil || len(k) != 32 {
			return nil, errStudioLocalConfig
		}
		return k, nil
	}
	// An absent key must never be regenerated while either record survives.
	for _, n := range []string{"ai", "mqtt"} {
		if _, e := os.Lstat(filepath.Join(s.dir, n+".enc")); !os.IsNotExist(e) {
			return nil, errStudioLocalConfig
		}
	}
	if !create {
		return nil, errStudioLocalConfig
	}
	key := make([]byte, 32)
	if _, e = rand.Read(key); e != nil {
		return nil, errStudioLocalConfig
	}
	protected, e := studioLocalProtectKey(key)
	if e != nil {
		return nil, errStudioLocalConfig
	}
	if e = studioLocalAtomicWrite(s.dir, studioKeyFile, protected, false); e != nil {
		return nil, e
	}
	return key, nil
}
func studioLocalAEAD(key []byte) (cipher.AEAD, error) {
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, errStudioLocalConfig
	}
	return cipher.NewGCM(block)
}

const studioLocalMagic = "STUDIO-CONFIG1\x00"

func studioLocalAAD(name string) []byte { return []byte(studioLocalMagic + name) }
func studioLocalDecode(name string, record, key []byte) ([]byte, error) {
	a, e := studioLocalAEAD(key)
	prefix := len(studioLocalMagic)
	if e != nil || len(record) < prefix+a.NonceSize()+a.Overhead() || string(record[:prefix]) != studioLocalMagic {
		return nil, errStudioLocalConfig
	}
	plaintext, e := a.Open(nil, record[prefix:prefix+a.NonceSize()], record[prefix+a.NonceSize():], studioLocalAAD(name))
	if e != nil || len(plaintext) > studioConfigLimit || !json.Valid(plaintext) || strings.TrimSpace(string(plaintext)) == "null" {
		return nil, errStudioLocalConfig
	}
	return plaintext, nil
}
func (s *studioLocalConfigStore) Load(name string, dst any) (bool, error) {
	if s == nil {
		return false, errStudioLocalConfigDisabled
	}
	if !studioLocalRecord(name) || dst == nil {
		return false, errStudioLocalConfig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	present, e := s.directory(false)
	if e != nil || !present {
		return false, e
	}
	b, found, e := studioLocalRead(filepath.Join(s.dir, name+".enc"), studioConfigLimit+128)
	if e != nil || !found {
		return false, e
	}
	k, e := s.key(false)
	if e != nil {
		return false, e
	}
	plaintext, e := studioLocalDecode(name, b, k)
	if e != nil {
		return false, e
	}
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return false, errStudioLocalConfig
	}
	clean := reflect.New(rv.Elem().Type())
	if json.Unmarshal(plaintext, clean.Interface()) != nil {
		return false, errStudioLocalConfig
	}
	rv.Elem().Set(clean.Elem())
	return true, nil
}
func (s *studioLocalConfigStore) Save(name string, v any) error {
	if s == nil {
		return errStudioLocalConfigDisabled
	}
	if !studioLocalRecord(name) || v == nil {
		return errStudioLocalConfig
	}
	plaintext, e := json.Marshal(v)
	if e != nil || len(plaintext) > studioConfigLimit || string(plaintext) == "null" {
		return errStudioLocalConfig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	present, e := s.directory(true)
	if e != nil {
		return e
	}
	if !present {
		return errStudioLocalConfig
	}
	existing, found, e := studioLocalRead(filepath.Join(s.dir, name+".enc"), studioConfigLimit+128)
	if e != nil {
		return e
	}
	k, e := s.key(!found)
	if e != nil {
		return e
	}
	if !found {
		// With no existing target, make sure a surviving other record authenticates this key.
		other := "ai"
		if name == other {
			other = "mqtt"
		}
		b, ok, e := studioLocalRead(filepath.Join(s.dir, other+".enc"), studioConfigLimit+128)
		if e != nil {
			return e
		}
		if ok {
			if _, e = studioLocalDecode(other, b, k); e != nil {
				return e
			}
		}
	}
	if found {
		old, e := studioLocalDecode(name, existing, k)
		if e != nil {
			return e
		}
		prior := reflect.New(reflect.TypeOf(v)).Interface()
		if json.Unmarshal(old, prior) != nil {
			return errStudioLocalConfig
		}
	}
	a, e := studioLocalAEAD(k)
	if e != nil {
		return errStudioLocalConfig
	}
	nonce := make([]byte, a.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return errStudioLocalConfig
	}
	record := append([]byte(studioLocalMagic), nonce...)
	record = a.Seal(record, nonce, plaintext, studioLocalAAD(name))
	return studioLocalAtomicWrite(s.dir, name+".enc", record, found)
}

// Delete is the explicitly authorised recovery operation; it never touches the
// other provider, a database, or an engineering package. Only after both records
// are explicitly absent may an obsolete safe regular key file also be retired.
func (s *studioLocalConfigStore) Delete(name string) error {
	if s == nil {
		return errStudioLocalConfigDisabled
	}
	if !studioLocalRecord(name) {
		return errStudioLocalConfig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	present, e := s.directory(false)
	if e != nil || !present {
		return e
	}
	p := filepath.Join(s.dir, name+".enc")
	info, e := os.Lstat(p)
	if !os.IsNotExist(e) {
		if e != nil || !studioLocalSafeFile(p, info) {
			return errStudioLocalConfig
		}
		if e = os.Remove(p); e != nil {
			return errStudioLocalConfig
		}
	}
	// Retire a valid or damaged regular key after clearing the final record. Never
	// discard it while an independent configuration remains, even if unreadable.
	other := "ai"
	if name == other {
		other = "mqtt"
	}
	if _, e = os.Lstat(filepath.Join(s.dir, other+".enc")); os.IsNotExist(e) {
		kp := filepath.Join(s.dir, studioKeyFile)
		if ki, ke := os.Lstat(kp); ke == nil && studioLocalSafeFile(kp, ki) {
			if ke = os.Remove(kp); ke != nil {
				return errStudioLocalConfig
			}
		}
	}
	if e = studioLocalSyncDirectory(s.dir); e != nil {
		return errStudioLocalConfig
	}
	return nil
}
