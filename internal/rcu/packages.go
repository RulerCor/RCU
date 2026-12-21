package rcu

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Packages struct {
	Home     string
	Local    string
	Offline  bool
	Progress func(Progress)
}

func (p Packages) note(id, stage string, n, total int64) {
	if p.Progress != nil {
		p.Progress(Progress{id, stage, n, total})
	}
}

func (a Asset) check(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() != a.Size {
		return fmt.Errorf("%s has the wrong size", a.File)
	}
	digest, err := fileDigest(path)
	if err != nil {
		return err
	}
	if digest != a.SHA {
		return fmt.Errorf("%s failed SHA-256 verification", a.File)
	}
	return nil
}

// Only cached, verified bytes are unpacked. This also keeps rollback possible
// after disconnecting removable media or replacing a same-named release file.
func copyPackage(ctx context.Context, a Asset, src, dest string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() != a.Size {
		return fmt.Errorf("%s has the wrong size", a.File)
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = io.Copy(tmp, io.LimitReader(f, a.Size+1)); err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = a.check(tmp.Name()); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return replaceFile(tmp.Name(), dest)
}

func (p Packages) fetch(ctx context.Context, r Release) (string, error) {
	a := r.Asset
	if err := a.validate(); err != nil || !repoRE.MatchString(r.Repo) || !verRE.MatchString(r.Version) {
		return "", errors.New("invalid package descriptor")
	}
	cache := filepath.Join(p.Home, "cache", a.SHA)
	p.note(r.ID, "verify", 0, a.Size)
	if err := a.check(cache); err == nil {
		return cache, nil
	}
	for _, loc := range []string{p.Local, filepath.Join(p.Home, "packages")} {
		if loc == "" {
			continue
		}
		for _, path := range []string{filepath.Join(loc, r.Version, a.File), filepath.Join(loc, a.File)} {
			if e := copyPackage(ctx, a, path, cache); e == nil {
				return cache, nil
			} else if !os.IsNotExist(e) {
				return "", e
			}
		}
	}
	if p.Offline {
		return "", fmt.Errorf("offline: put the verified package %s in %s", a.File, filepath.Join(p.Home, "packages"))
	}
	u := "https://github.com/" + r.Repo + "/releases/download/" + r.Version + "/" + a.File
	part := cache + ".part"
	for round := 0; round < 3; round++ {
		err := p.download(ctx, r, u, part)
		if err == nil {
			p.note(r.ID, "verify", a.Size, a.Size)
			if err = a.check(part); err != nil {
				os.Remove(part)
				return "", err
			}
			if err = replaceFile(part, cache); err != nil {
				return "", err
			}
			return cache, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if round == 2 {
			return "", fmt.Errorf("download %s: %w", a.File, err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second * time.Duration(round+1)):
		}
	}
	return "", errors.New("download failed")
}

func githubRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" {
		return errors.New("untrusted redirect")
	}
	switch req.URL.Hostname() {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "api.github.com":
		return nil
	}
	return errors.New("unexpected release host")
}

var netClient = &http.Client{CheckRedirect: githubRedirect, Transport: func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	t.DisableCompression = true
	return t
}()}

func safeNetworkError(e error) error {
	var u *url.Error
	if errors.As(e, &u) {
		return u.Err
	}
	return e
}
func (p Packages) download(ctx context.Context, r Release, source, part string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	a := r.Asset
	req, err := http.NewRequestWithContext(ctx, "GET", source, nil)
	if err != nil {
		return err
	}
	n := int64(0)
	if st, e := os.Lstat(part); e == nil {
		if !st.Mode().IsRegular() {
			return errors.New("invalid partial download")
		}
		n = st.Size()
		if n == a.Size {
			return nil
		}
		if n > a.Size {
			n = 0
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if n > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", n))
	}
	req.Header.Set("User-Agent", "RCU/"+Version)
	p.note(r.ID, "download", n, a.Size)
	resp, e := netClient.Do(req)
	if e != nil {
		return safeNetworkError(e)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		n = 0
	case 206:
		want := fmt.Sprintf("bytes %d-%d/%d", n, a.Size-1, a.Size)
		if resp.Header.Get("Content-Range") != want {
			return errors.New("invalid response range")
		}
	default:
		return fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != a.Size-n {
		return errors.New("unexpected download size")
	}
	f, e := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = f.Truncate(n); e != nil {
		return e
	}
	if _, e = f.Seek(n, io.SeekStart); e != nil {
		return e
	}
	idle := time.AfterFunc(60*time.Second, cancel)
	defer idle.Stop()
	buf := make([]byte, 64*1024)
	for {
		k, readErr := resp.Body.Read(buf)
		if k > 0 {
			idle.Reset(60 * time.Second)
			if n+int64(k) > a.Size {
				return errors.New("oversized response")
			}
			if _, e = f.Write(buf[:k]); e != nil {
				return e
			}
			n += int64(k)
			p.note(r.ID, "download", n, a.Size)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return safeNetworkError(readErr)
		}
	}
	if n != a.Size {
		return io.ErrUnexpectedEOF
	}
	return f.Sync()
}

type unpacker struct {
	root      *os.Root
	entry     string
	seen      map[string]bool
	remaining int64
}

func (u *unpacker) add(name string, mode fs.FileMode, size int64, body io.Reader) error {
	name = strings.TrimPrefix(name, "./")
	if mode.IsDir() {
		name = strings.TrimSuffix(name, "/")
	}
	if !cleanRelative(name) || len(u.seen) >= 4096 || u.seen[strings.ToLower(name)] {
		return fmt.Errorf("unsafe or duplicate archive name %q", name)
	}
	u.seen[strings.ToLower(name)] = true
	if mode.IsDir() {
		return nil
	}
	if !mode.IsRegular() || size < 0 || size > u.remaining {
		return errors.New("invalid archive file type or size")
	}
	u.remaining -= size
	local := filepath.FromSlash(name)
	if err := u.root.MkdirAll(filepath.Dir(local), 0700); err != nil {
		return err
	}
	perm := fs.FileMode(0600)
	if name == u.entry {
		perm = 0700
	}
	f, err := u.root.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(body, size+1))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("wrong archive member size")
	}
	return nil
}

func unpack(file, dir string, a Asset) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	u := unpacker{root, a.Entry, map[string]bool{}, 1 << 30}
	switch {
	case strings.HasSuffix(a.File, ".zip"):
		z, err := zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, item := range z.File {
			r, e := item.Open()
			if e != nil {
				return e
			}
			e = u.add(item.Name, item.Mode(), int64(item.UncompressedSize64), r)
			r.Close()
			if e != nil {
				return e
			}
		}
	case strings.HasSuffix(a.File, ".tar.gz"):
		f, e := os.Open(file)
		if e != nil {
			return e
		}
		defer f.Close()
		g, e := gzip.NewReader(f)
		if e != nil {
			return e
		}
		defer g.Close()
		t := tar.NewReader(io.LimitReader(g, (1<<30)+(16<<20)))
		for {
			h, e := t.Next()
			if e == io.EOF {
				break
			}
			if e != nil {
				return e
			}
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
				return errors.New("unexpected tar entry type " + strconv.Itoa(int(h.Typeflag)))
			}
			if e = u.add(h.Name, h.FileInfo().Mode(), h.Size, t); e != nil {
				return e
			}
		}
	default:
		f, e := os.Open(file)
		if e != nil {
			return e
		}
		defer f.Close()
		if e = u.add(a.Entry, 0600, a.Size, f); e != nil {
			return e
		}
	}
	return safeFile(filepath.Join(dir, filepath.FromSlash(a.Entry)))
}

// Stage beside the final path. A running version remains untouched until the
// manager has a complete, verified replacement for every affected instance.
func (p Packages) stage(ctx context.Context, i Installation) (Installation, error) {
	if !ValidID(i.ID) {
		return i, errors.New("invalid instance ID")
	}
	file, e := p.fetch(ctx, i.Release)
	if e != nil {
		return i, e
	}
	p.note(i.ID, "unpack", 0, 0)
	dir := filepath.Join(p.Home, "apps", i.ID)
	if e = privateDir(dir); e != nil {
		return i, e
	}
	stage, e := os.MkdirTemp(dir, ".stage-")
	if e != nil {
		return i, e
	}
	defer os.RemoveAll(stage)
	if e = unpack(file, stage, i.Release.Asset); e != nil {
		return i, e
	}
	// Recheck the source, including an operator-provided offline file.
	if e = i.Release.Asset.check(file); e != nil {
		return i, e
	}
	i.Tree, e = hashTree(stage)
	if e != nil {
		return i, e
	}
	dest := i.path(p.Home)
	if i.verify(p.Home) == nil {
		return i, nil
	}
	if _, err := os.Lstat(dest); err == nil {
		if err = os.RemoveAll(dest); err != nil {
			return i, err
		}
	} else if !os.IsNotExist(err) {
		return i, err
	}
	if e = os.Rename(stage, dest); e != nil {
		return i, e
	}
	return i, i.verify(p.Home)
}
