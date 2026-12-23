package server

import (
	"bytes"
	"io"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"time"
)

// withConnectOrigin lets the web app talk to one more origin, the bucket that takes uploads, by adding it to connect-src
// in the policy of every page at the root of the build. The build cannot know the bucket (it is chosen per deployment),
// and without this a browser would refuse the upload. Nothing else in the policy changes, and when no bucket is set the
// pages are served as built.
func withConnectOrigin(web fs.FS, endpoint string) fs.FS {
	if web == nil || endpoint == "" {
		return web
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return web
	}
	origin := u.Scheme + "://" + u.Host
	pages, _ := fs.Glob(web, "*.html")
	over := map[string][]byte{}
	for _, name := range pages {
		b, err := fs.ReadFile(web, name)
		if err != nil {
			continue
		}
		loc := cspMeta.FindSubmatchIndex(b)
		if loc == nil {
			continue
		}
		policy := string(b[loc[2]:loc[3]])
		if !strings.Contains(policy, "connect-src 'self'") {
			continue
		}
		policy = strings.Replace(policy, "connect-src 'self'", "connect-src 'self' "+origin, 1)
		out := append(append(append([]byte{}, b[:loc[2]]...), policy...), b[loc[3]:]...)
		over[name] = out
	}
	if len(over) == 0 {
		return web
	}
	return overlay{base: web, over: over}
}

// overlay serves some files from memory and the rest from the build.
type overlay struct {
	base fs.FS
	over map[string][]byte
}

func (o overlay) Open(name string) (fs.File, error) {
	if b, ok := o.over[name]; ok {
		info, err := fs.Stat(o.base, name)
		if err != nil {
			return nil, err
		}
		return &memFile{Reader: bytes.NewReader(b), info: memInfo{name: path.Base(name), size: int64(len(b)), mod: info.ModTime()}}, nil
	}
	return o.base.Open(name)
}

type memFile struct {
	*bytes.Reader
	info memInfo
}

func (f *memFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *memFile) Close() error               { return nil }

var _ io.ReadSeeker = (*memFile)(nil) // http.ServeFileFS needs to seek

type memInfo struct {
	name string
	size int64
	mod  time.Time
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0o444 }
func (i memInfo) ModTime() time.Time { return i.mod }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }
