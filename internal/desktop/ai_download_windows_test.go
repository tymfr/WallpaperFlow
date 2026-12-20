package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIDownloadHosts(t *testing.T) {
	client := githubHTTPClient()
	defer client.CloseIdleConnections()
	for _, s := range []string{"https://github.com/tymfr/WallpaperFlow", "https://release-assets.githubusercontent.com/file?sig=x", "https://api.github.com:443/repos/a/b"} {
		u, err := url.Parse(s)
		if err != nil || !githubAllowed(u) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"http://github.com/a", "https://github.com.example.com", "https://evil@github.com", "https://github.com:444", "file:///C:/x"} {
		req, e := http.NewRequest(http.MethodGet, s, nil)
		if e != nil {
			t.Fatal(e)
		}
		if client.CheckRedirect(req, nil) == nil || githubAllowed(req.URL) {
			t.Fatal(s)
		}
	}
	for proxy, want := range map[string]string{"localhost:9000": "localhost:9000", "http=localhost:10;https=localhost:20": "localhost:20", "https=https://test:81": "test:81"} {
		if got := githubProxy(proxy); got == nil || got.Host != want {
			t.Fatal(proxy, got)
		}
	}
	for _, p := range []string{"http=test:80", "file://test", ""} {
		if githubProxy(p) != nil {
			t.Fatal(p)
		}
	}
}

func TestAIDownloadRange(t *testing.T) {
	target := filepath.Join(t.TempDir(), "model.part")
	data := bytes.Repeat([]byte("12345678"), 51200)
	spec := aiPackage{name: "test", digest: fmt.Sprintf("%x", sha256.Sum256(data)), size: int64(len(data))}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wrong":
			w.Header().Set("Content-Range", "bytes 1-9/10")
			w.WriteHeader(http.StatusPartialContent)
		case "/fresh":
			w.Write(data)
		case "/bad":
			w.Write(make([]byte, len(data)))
		case "/ok":
			http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = fetchAIArchive(ctx, srv.Client(), srv.URL+"/ok", target, spec, func(string) { cancel() })
	partial, err := os.ReadFile(target)
	if err != nil || len(partial) < 1 || len(partial) >= len(data) || !bytes.Equal(partial, data[:len(partial)]) {
		t.Fatal("no resumable file", err, len(partial))
	}
	get := func(route string) error {
		return fetchAIArchive(context.Background(), srv.Client(), srv.URL+route, target, spec, nil)
	}
	if get("/wrong") == nil {
		t.Fatal("accepted wrong range")
	}
	if err = get("/ok"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, data) {
		t.Fatal("resume corrupted file")
	}
	if err = os.WriteFile(target, partial, 0600); err != nil {
		t.Fatal(err)
	}
	if err = get("/fresh"); err != nil {
		t.Fatal("range unsupported", err)
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if get("/bad") == nil {
		t.Fatal("accepted corrupted data")
	}
	if _, err = os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("bad digest retained")
	}
	if get("/missing") == nil {
		t.Fatal("accepted 404")
	}
}

type kitTestTransport func(*http.Request) (*http.Response, error)

func (f kitTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Optional release test against the complete ZIPs, routed through the same
// HTTPS request and fallback logic without depending on a release server.
func TestAIDownloadPackages(t *testing.T) {
	root := os.Getenv("WF_AI_ARCHIVES")
	if root == "" {
		return
	}
	isolatedSession(t)
	for _, kind := range []string{"standard", "chinese"} {
		spec, err := aiPackageFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		requests := 0
		client := &http.Client{Transport: kitTestTransport(func(r *http.Request) (*http.Response, error) {
			requests++
			if !githubAllowed(r.URL) || r.URL.Host != "github.com" || !strings.HasPrefix(r.URL.Path, "/tymfr/WallpaperFlow/releases/download/") {
				t.Fatal(r.URL)
			}
			if strings.HasSuffix(r.URL.Path, "/v1.1.0/"+spec.name) {
				return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
			}
			if !strings.HasSuffix(r.URL.Path, "/v1.0.0/"+spec.name) {
				t.Fatal(r.URL)
			}
			f, e := os.Open(filepath.Join(root, spec.name))
			if e != nil {
				return nil, e
			}
			return &http.Response{StatusCode: 200, Body: f, ContentLength: spec.size}, nil
		})}
		var last string
		if err = downloadAIWithClient(context.Background(), client, kind, func(msg string) { last = msg }); err != nil {
			t.Fatal(kind, err)
		}
		if requests != 2 || last == "" {
			t.Fatal(kind, requests, last)
		}
		check := kind
		if kind == "standard" {
			if err = verifyClip(clipPath()); err != nil {
				t.Fatal(err)
			}
			check = "nima"
		}
		if !aiKitReady(check) {
			t.Fatal("not installed", kind)
		}
		entries, err := os.ReadDir(dataPath(filepath.Join("models", "downloads")))
		if err != nil || len(entries) > 0 {
			t.Fatal("staging leak", err, entries)
		}
		t.Log(kind, "verified", spec.digest, "bytes", spec.size)
	}
}

// With WF_AI_GITHUB_TEST=1 download and install the two published releases
// into a temporary profile. This is opt-in to keep normal tests offline.
func TestAIDownloadGitHub(t *testing.T) {
	if os.Getenv("WF_AI_GITHUB_TEST") != "1" {
		return
	}
	isolatedSession(t)
	privacyStart(appBase)
	defer privacyStop()
	if err := privacySave(privacyPolicy{Mode: 2, Days: 1, Models: true}); err != nil {
		t.Fatal(err)
	}
	grant, e := issuePermit(networkModel, true, nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"standard", "chinese"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			var last string
			if err := downloadAIKit(grant.bind(ctx), kind, func(message string) { last = message }); err != nil {
				t.Fatalf("%s: %v", last, err)
			}
			spec, e := aiPackageFor(kind)
			if e != nil {
				t.Fatal(e)
			}
			for _, part := range spec.files {
				var path string
				switch part.name {
				case aiClipFile.name:
					path = clipPath()
				case kitNima.name:
					path = nimaPath()
				default:
					path = filepath.Join(aiKitDir("chinese"), part.name)
				}
				if err := verifyKitFile(path, part); err != nil {
					t.Fatal(err)
				}
				t.Log(part.name, part.size, part.digest)
			}
			entries, err := os.ReadDir(dataPath(filepath.Join("models", "downloads")))
			if err != nil || len(entries) != 0 {
				t.Fatal("download staging not cleaned", err, entries)
			}
			t.Log("HTTPS model archive verified", spec.name, spec.digest)
		})
	}
}
