// Package release finds and downloads the releases of pf.
package release

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// limit is more than any file of a release has.
const limit = 200 << 20

// site is where the releases are. A test sets the variable, for install.sh too.
func site() string {
	if set := os.Getenv("PF_RELEASES"); set != "" {
		return set
	}
	return "https://github.com/jzetterman/pathfinder/releases"
}

// Page is where people read about a version.
func Page(version string) string { return site() + "/tag/v" + version }

// Newer reports whether version a comes after b. Any release comes after a build from source.
func Newer(a, b string) bool { return semver.Compare("v"+a, "v"+b) > 0 }

// Latest gives the version of the newest release. GitHub sends this address on to its page. Its API
// would tell too, but it allows only 60 requests an hour for all who share an address.
func Latest(ctx context.Context) (string, error) {
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	answer, err := get(ctx, &client, site()+"/latest")
	if err != nil {
		return "", err
	}
	answer.Body.Close()
	_, version, found := strings.Cut(answer.Header.Get("Location"), "/releases/tag/v")
	switch {
	case answer.StatusCode == http.StatusNotFound || answer.StatusCode/100 == 3 && !found:
		return "", errors.New("there is no release yet")
	case answer.StatusCode/100 != 3:
		return "", fmt.Errorf("%s answered %s", site()+"/latest", answer.Status)
	case !semver.IsValid("v" + version):
		return "", fmt.Errorf("the newest release has the version %q, which this pf cannot read", version)
	}
	return version, nil
}

// Download puts the program of a version in a folder, after it checked the file. It gives its path.
func Download(ctx context.Context, version, folder string) (string, error) {
	name := fmt.Sprintf("pf-%s-%s.gz", runtime.GOOS, runtime.GOARCH)
	sums, err := read(ctx, version, "checksums.txt")
	if err != nil {
		return "", err
	}
	packed, err := read(ctx, version, name)
	if err != nil {
		return "", err
	}
	want := ""
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			want = f[0]
		}
	}
	if have := fmt.Sprintf("%x", sha256.Sum256(packed)); have != want {
		return "", errors.New("the download does not match its checksum. Try again")
	}
	var program []byte
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err == nil {
		program, err = io.ReadAll(io.LimitReader(r, limit))
	}
	if err != nil {
		return "", fmt.Errorf("could not unpack %s: %w", name, err)
	}
	path := filepath.Join(folder, "pf")
	if err := os.WriteFile(path, program, 0o700); err != nil {
		return "", err
	}
	if out, err := exec.CommandContext(ctx, path, "version").Output(); err != nil || string(out) != "pf "+version+"\n" {
		return "", errors.Join(fmt.Errorf("pf %s does not run on this computer", version), err)
	}
	return path, nil
}

// read gives a file of a release.
func read(ctx context.Context, version, name string) ([]byte, error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Minute) // a slow line can take a while
	defer stop()
	client := http.Client{CheckRedirect: func(to *http.Request, via []*http.Request) error {
		if via[0].URL.Scheme == "https" && to.URL.Scheme != "https" || len(via) > 9 {
			return errors.New("it leads to an address that pf does not trust")
		}
		return nil
	}}
	from := fmt.Sprintf("%s/download/v%s/%s", site(), version, name)
	answer, err := get(ctx, &client, from)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("could not download %s: %s", from, answer.Status)
	}
	data, err := io.ReadAll(io.LimitReader(answer.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("the download of %s broke off: %w", from, err)
	}
	return data, nil
}

func get(ctx context.Context, client *http.Client, from string) (*http.Response, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	client.Transport = transport
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return nil, err
	}
	ask.Header.Set("User-Agent", "pf")
	answer, err := client.Do(ask)
	if why := (*url.Error)(nil); errors.As(err, &why) {
		return nil, fmt.Errorf("could not reach %s: %w", ask.URL.Host, why.Err)
	}
	return answer, err
}
