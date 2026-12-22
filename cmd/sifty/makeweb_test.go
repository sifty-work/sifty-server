package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	fakeClientPage = "<!doctype html><title>fixture client</title>"
)

func clientArchive(t *testing.T, page string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: "index.html", Mode: 0o644, Size: int64(len(page)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(page)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func newCheckoutPinnedTo(t *testing.T, serverURL, sum string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	release := "version=0.0.1-test\nurl=" + serverURL + "/sifty-web.tar.gz\nsha256=" + sum + "\n"
	if err := os.WriteFile(filepath.Join(dir, "web", "release.txt"), []byte(release), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeWeb(checkout, tmp string) (string, error) {
	makefile, err := filepath.Abs("../../Makefile")
	if err != nil {
		return "", err
	}
	cmd := exec.Command("make", "-s", "-f", makefile, "web")
	cmd.Dir = checkout
	cmd.Env = append(os.Environ(), "TMPDIR="+tmp)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func mustMakeWeb(t *testing.T, checkout, tmp string) {
	t.Helper()
	if out, err := makeWeb(checkout, tmp); err != nil {
		t.Fatalf("make web failed: %v\n%s", err, out)
	}
}

func assertClientUnpacked(t *testing.T, checkout, page, sum string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(checkout, "web", "dist", "index.html"))
	if err != nil {
		t.Fatalf("client not unpacked: %v", err)
	}
	if string(got) != page {
		t.Fatalf("web/dist/index.html = %q, want %q", got, page)
	}
	marker, err := os.ReadFile(filepath.Join(checkout, "web", "dist", ".version"))
	if err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	if strings.TrimSpace(string(marker)) != sum {
		t.Fatalf("web/dist/.version = %q, want %q", marker, sum)
	}
}

func assertNoFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 0 {
		t.Fatalf("temporary folder still holds %v", names)
	}
}

func TestMakeWebCleansArchiveAfterDownloadFailure(t *testing.T) {
	archive := clientArchive(t, fakeClientPage)
	sum := sha256Hex(archive)

	var mu sync.Mutex
	available := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ok := available
		mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(archive)
	}))
	t.Cleanup(srv.Close)
	checkout := newCheckoutPinnedTo(t, srv.URL, sum)
	tmp := t.TempDir()

	out, err := makeWeb(checkout, tmp)
	if err == nil {
		t.Fatalf("make web succeeded although the download failed\n%s", out)
	}
	assertNoFiles(t, tmp)
	if _, err := os.Stat(filepath.Join(checkout, "web", "dist", ".version")); !os.IsNotExist(err) {
		t.Fatalf("web/dist/.version exists after a failed download: %v", err)
	}

	mu.Lock()
	available = true
	mu.Unlock()

	mustMakeWeb(t, checkout, tmp)

	assertClientUnpacked(t, checkout, fakeClientPage, sum)
	assertNoFiles(t, tmp)
}
