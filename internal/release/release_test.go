package release

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	order := []string{"(built from source at 0123456789ab)", "2.0.0-alpha.1", "2.0.0-beta.1", "2.0.0-beta.2", "2.0.0-beta.10", "2.0.0-rc.1", "2.0.0", "2.0.1", "2.1.0", "2.10.0", "3.0.0"}
	for i, a := range order {
		for k, b := range order {
			if Newer(a, b) != (i > k) {
				t.Errorf("Newer(%q, %q) is %v", a, b, i <= k)
			}
		}
	}
}

func TestLatest(t *testing.T) {
	for _, c := range []struct {
		status     int
		to         string
		want, fail string
	}{
		{302, "/o/r/releases/tag/v2.0.0-beta.1", "2.0.0-beta.1", ""},
		{302, "/o/r/releases", "", "no release yet"},
		{404, "", "", "no release yet"},
		{302, "/o/r/releases/tag/vnext", "", "cannot read"},
		{200, "", "", "answered 200"},
		{503, "", "", "answered 503"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.to != "" {
				w.Header().Set("Location", c.to)
			}
			w.WriteHeader(c.status)
		}))
		t.Setenv("PF_RELEASES", server.URL+"/o/r/releases")
		got, err := Latest(context.Background())
		if got != c.want || (c.fail == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.fail) {
			t.Errorf("%d to %q gave %q, %v", c.status, c.to, got, err)
		}
		server.Close()
		if _, err := Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "could not reach 127.0.0.1") {
			t.Errorf("without a server: %v", err)
		}
	}
}

func TestDownload(t *testing.T) {
	pack := func(text string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(text))
		w.Close()
		return b.Bytes()
	}
	name := fmt.Sprintf("pf-%s-%s.gz", runtime.GOOS, runtime.GOARCH)
	good := pack("#!/bin/sh\necho pf 2.0.0\n")
	sum := func(data []byte) string { return fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name) }
	for _, c := range []struct {
		name, sums string
		file       []byte
		fail       string
	}{
		{"good", "0  other.gz\n" + sum(good), good, ""},
		{"damaged", sum(good), good[1:], "does not match its checksum"},
		{"no checksum for it", "0  other.gz\n", good, "does not match its checksum"},
		{"no file", sum(good), nil, "404"},
		{"not packed", sum([]byte("text")), []byte("text"), "could not unpack"},
		{"another version", sum(pack("#!/bin/sh\necho pf 1.0.0\n")), pack("#!/bin/sh\necho pf 1.0.0\n"), "does not run"},
		{"an empty program", sum(pack("")), pack(""), "does not run"},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/download/v2.0.0/checksums.txt":
					w.Write([]byte(c.sums))
				case r.URL.Path == "/download/v2.0.0/"+name && c.file != nil:
					http.Redirect(w, r, "/elsewhere", http.StatusFound) // as GitHub does
				case r.URL.Path == "/elsewhere":
					w.Write(c.file)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			t.Setenv("PF_RELEASES", server.URL)
			path, err := Download(context.Background(), "2.0.0", t.TempDir())
			if c.fail != "" {
				if err == nil || !strings.Contains(err.Error(), c.fail) || path != "" {
					t.Errorf("got %q, %v", path, err)
				}
				return
			}
			if info, stat := os.Stat(path); err != nil || stat != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("got %q, %v, %v", path, err, info)
			}
		})
	}
}
