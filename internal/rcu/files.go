package rcu

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func DefaultHome() (string, error) {
	if v := os.Getenv("RCU_HOME"); v != "" {
		return filepath.Abs(v)
	}
	if v := os.Getenv("LOCALAPPDATA"); runtime.GOOS == "windows" && v != "" {
		return filepath.Join(v, "RCU"), nil
	}
	base, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(base, "rcu"), nil
}
func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s must be a real directory", path)
	}
	return nil
}
func InitHome(home string) error {
	if !filepath.IsAbs(home) || filepath.Dir(home) == home {
		return errors.New("use an absolute, dedicated home directory")
	}
	if err := os.MkdirAll(filepath.Dir(home), 0700); err != nil {
		return err
	}
	if err := privateDir(home); err != nil {
		return err
	}
	if err := checkPrivate(home); err != nil {
		return err
	}
	for _, name := range []string{"apps", "data", "cache", "catalog", "logs", "packages", "nodes"} {
		if err := privateDir(filepath.Join(home, name)); err != nil {
			return err
		}
	}
	return nil
}

func readSmall(p string) ([]byte, error) {
	st, e := os.Lstat(p)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > maxBody {
		return nil, fmt.Errorf("expected a regular file up to 1 MiB: %s", p)
	}
	return os.ReadFile(p)
}
func atomicFile(name string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".rcu-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	end := f.Close()
	if err != nil {
		return err
	}
	if end != nil {
		return end
	}
	return replaceFile(f.Name(), name)
}
func SaveJSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if len(b) >= maxBody {
		return errors.New("state exceeds 1 MiB")
	}
	return atomicFile(name, append(b, '\n'))
}

func TryFileLock(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
func RandomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
func safeFile(name string) error {
	info, e := os.Lstat(name)
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected regular file %s", name)
	}
	return nil
}
func ensureSecret(name string) error {
	if e := safeFile(name); e == nil || !os.IsNotExist(e) {
		return e
	}
	f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.WriteString(RandomHex(16) + "\n")
	return errors.Join(e, f.Close())
}
func fileDigest(path string) (string, error) {
	if err := safeFile(path); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func hashTree(dir string) (string, error) {
	h := sha256.New()
	e := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		digest, err := fileDigest(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%s\n", filepath.ToSlash(name), digest)
		return nil
	})
	if e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (i Installation) verify(home string) error {
	if !ValidID(i.ID) || i.Module != i.Release.ID || !digestRE.MatchString(i.Tree) || i.Release.Asset.validate() != nil {
		return errors.New("invalid installed module record")
	}
	if err := safeFile(i.binary(home)); err != nil {
		return err
	}
	got, e := hashTree(i.path(home))
	if e != nil {
		return e
	}
	if got != i.Tree {
		return errors.New("installed files changed, use repair before starting")
	}
	return nil
}
func reserveData(home string, i Installation) error {
	dir := i.data(home)
	if e := privateDir(dir); e != nil {
		return e
	}
	stamp := filepath.Join(dir, ".rcu-module")
	b, e := readSmall(stamp)
	if os.IsNotExist(e) {
		items, e := os.ReadDir(dir)
		if e != nil {
			return e
		}
		if len(items) > 0 {
			return errors.New("refusing to adopt a non-empty directory without a module marker")
		}
		return atomicFile(stamp, []byte(i.Module+"\n"))
	}
	if e != nil {
		return e
	}
	if strings.TrimSpace(string(b)) != i.Module {
		return fmt.Errorf("data directory belongs to a different module, choose another instance ID")
	}
	return nil
}
