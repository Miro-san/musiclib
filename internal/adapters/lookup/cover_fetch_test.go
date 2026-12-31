package lookup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

type coverRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn coverRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestIsAllowedCoverHostAndValidateCoverURL(t *testing.T) {
	allowed := []string{
		"https://is1-ssl.mzstatic.com/image/thumb/1200x1200bb.jpg",
		"https://coverartarchive.org/release/11111111-2222-3333-4444-555555555555/front-1200",
		"https://archive.org/download/item/front.jpg",
		"https://ia800100.us.archive.org/12/items/mbid/cover.jpg",
		"https://i.discogs.com/abc/cover.jpeg",
	}
	for _, u := range allowed {
		if _, err := ValidateCoverURL(u); err != nil {
			t.Errorf("ValidateCoverURL(%q) unexpectedly failed: %v", u, err)
		}
	}

	rejected := []string{
		"",
		"http://is1-ssl.mzstatic.com/image/thumb/1200x1200bb.jpg",
		"https://mzstatic.com/bare.jpg",
		"https://evil.example.com/cover.jpg",
		"https://127.0.0.1/cover.jpg",
		"https://169.254.169.254/latest/meta-data/",
		"https://user:pass@i.discogs.com/cover.jpg",
		"https://i.discogs.com:8443/cover.jpg",
	}
	for _, u := range rejected {
		if _, err := ValidateCoverURL(u); !errors.Is(err, ErrCoverURLRejected) {
			t.Errorf("ValidateCoverURL(%q) err=%v, want ErrCoverURLRejected", u, err)
		}
	}
}

func TestIsForbiddenIP(t *testing.T) {
	forbidden := []string{"127.0.0.1", "10.0.0.1", "172.16.0.5", "192.168.1.10", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fc00::1"}
	for _, s := range forbidden {
		if !isForbiddenIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be forbidden", s)
		}
	}
	public := []string{"8.8.8.8", "1.1.1.1", "17.253.144.10"}
	for _, s := range public {
		if isForbiddenIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be allowed", s)
		}
	}
}

func TestCoverFetcherRedirectsSizeAndOffline(t *testing.T) {
	t.Run("follows allowlisted redirect", func(t *testing.T) {
		hc := &http.Client{
			Transport: coverRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "coverartarchive.org" {
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     http.Header{"Location": []string{"https://ia800100.us.archive.org/item/front.jpg"}},
						Body:       io.NopCloser(strings.NewReader("")),
						Request:    req,
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
					Body:       io.NopCloser(bytes.NewReader([]byte("img-bytes"))),
					Request:    req,
				}, nil
			}),
		}
		f := NewCoverFetcher(CoverFetchOptions{HTTPClient: hc})
		res, err := f.Fetch(context.Background(), "https://coverartarchive.org/release/abc/front-1200")
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if string(res.Data) != "img-bytes" || !strings.Contains(res.FinalURL, "ia800100.us.archive.org") {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("blocks redirect to non-allowlisted or private host", func(t *testing.T) {
		hc := &http.Client{
			Transport: coverRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"https://127.0.0.1/secret"}},
					Body:       io.NopCloser(strings.NewReader("")),
					Request:    req,
				}, nil
			}),
		}
		f := NewCoverFetcher(CoverFetchOptions{HTTPClient: hc})
		_, err := f.Fetch(context.Background(), "https://coverartarchive.org/release/abc/front-1200")
		if !errors.Is(err, ErrCoverURLRejected) {
			t.Fatalf("err=%v, want ErrCoverURLRejected", err)
		}
	})

	t.Run("enforces byte size limit", func(t *testing.T) {
		hc := &http.Client{
			Transport: coverRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("a"), 128))),
					Request:    req,
				}, nil
			}),
		}
		f := NewCoverFetcher(CoverFetchOptions{HTTPClient: hc, MaxBytes: 64})
		if _, err := f.Fetch(context.Background(), "https://i.discogs.com/huge.jpg"); !errors.Is(err, ErrCoverTooLarge) {
			t.Fatalf("err=%v, want ErrCoverTooLarge", err)
		}
	})

	t.Run("offline returns ErrOfflineOrUnavailable", func(t *testing.T) {
		f := NewCoverFetcher(CoverFetchOptions{Offline: true})
		if _, err := f.Fetch(context.Background(), "https://i.discogs.com/a.jpg"); !errors.Is(err, ErrOfflineOrUnavailable) {
			t.Fatalf("err=%v, want ErrOfflineOrUnavailable", err)
		}
	})
}
