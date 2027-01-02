package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestCLIGalleryCoverCalibrateDryRunAndApply(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cal.db")
	coverDir := filepath.Join(tmp, "covers")
	cacheDir := filepath.Join(tmp, "cache")

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	ledger := NewLedgerService(db)
	gs := storage.NewGalleryStore(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Die Toten Hosen"})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "In Aller Stille",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Die Toten Hosen"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldW, oldH := 500, 440
	oldCov, _, err := gs.UpsertCoverByTargetAndSHA256(ctx, storage.GalleryCoverRow{
		ReleaseID:   rel.Value.ID,
		RelPath:     "old/dth.jpg",
		MimeType:    "image/jpeg",
		Width:       &oldW,
		Height:      &oldH,
		DominantRGB: "230,194,41",
		SHA256:      "old-dth-sha",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	calPNG := makeDarkSleeveWithTinyYellowAccentPNG(t, 600, 600)
	mockHTTP := &http.Client{
		Transport: intakeRTFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Host {
			case "mock.apple.local":
				if r.URL.Query().Get("country") == "de" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(`{
							"resultCount": 1,
							"results": [{"wrapperType":"collection","collectionId":555,"collectionName":"In Aller Stille","artistName":"Die Toten Hosen","trackCount":13,"country":"DEU","artworkUrl100":"https://is1-ssl.mzstatic.com/image/thumb/DTH/100x100bb.png"}]
						}`)),
						Request: r,
					}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"resultCount":0,"results":[]}`)), Request: r}, nil
			case "is1-ssl.mzstatic.com":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/png"}},
					Body:       io.NopCloser(bytes.NewReader(calPNG)),
					Request:    r,
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
			}
		}),
	}
	deps := galleryCLIDeps{
		appleBaseURL: "https://mock.apple.local",
		httpClient:   mockHTTP,
		coverFetcher: lookup.NewCoverFetcher(lookup.CoverFetchOptions{HTTPClient: mockHTTP}),
		minInterval:  -1,
		retryBase:    -1,
	}

	// 1. --dry-run does zero writes and reports would_calibrate.
	var out, errOut bytes.Buffer
	code := runGalleryWithDeps([]string{
		"cover-calibrate", "--db", dbPath, "--cover-dir", coverDir, "--cache-dir", cacheDir,
		"--release-id", rel.Value.ID, "--country", "de", "--dry-run", "--json",
	}, &out, &errOut, deps)
	if code != ExitOK {
		t.Fatalf("dry-run exit=%d stderr=%s", code, errOut.String())
	}
	var dryRes CoverCalibrateResult
	if err := json.Unmarshal(out.Bytes(), &dryRes); err != nil {
		t.Fatalf("decode dry-run: %v", err)
	}
	if dryRes.Status != "would_calibrate" || dryRes.Storefront != "de" || !strings.Contains(dryRes.ArtworkURL, "1200x1200bb.png") {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}

	// 2. Apply replaces cover and recomputes dominant_rgb.
	out.Reset()
	errOut.Reset()
	code = runGalleryWithDeps([]string{
		"cover-calibrate", "--db", dbPath, "--cover-dir", coverDir, "--cache-dir", cacheDir,
		"--release-id", rel.Value.ID, "--country", "de", "--json",
	}, &out, &errOut, deps)
	if code != ExitOK {
		t.Fatalf("apply exit=%d stderr=%s", code, errOut.String())
	}
	var applyRes CoverCalibrateResult
	if err := json.Unmarshal(out.Bytes(), &applyRes); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	if applyRes.Status != "calibrated" || applyRes.NewCoverID == oldCov.ID || applyRes.NewDominantRGB == "230,194,41" || applyRes.NewDimensions != "600x600" {
		t.Fatalf("unexpected apply result: %+v", applyRes)
	}

	// 3. Re-running without --force skips because cover is already calibrated.
	out.Reset()
	errOut.Reset()
	code = runGalleryWithDeps([]string{
		"cover-calibrate", "--db", dbPath, "--cover-dir", coverDir, "--cache-dir", cacheDir,
		"--release-id", rel.Value.ID, "--country", "de", "--json",
	}, &out, &errOut, deps)
	if code != ExitOK {
		t.Fatalf("second run exit=%d stderr=%s", code, errOut.String())
	}
	var skipRes CoverCalibrateResult
	if err := json.Unmarshal(out.Bytes(), &skipRes); err != nil {
		t.Fatalf("decode skip: %v", err)
	}
	if skipRes.Status != "skipped" || skipRes.Reason != "already_calibrated" {
		t.Fatalf("expected skipped already_calibrated, got %+v", skipRes)
	}
}
