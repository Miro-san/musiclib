package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
)

var doctorAudioExts = map[string]bool{
	".m4a": true, ".flac": true, ".mp3": true, ".wav": true,
	".ogg": true, ".opus": true, ".aac": true, ".ape": true,
	".wma": true, ".alac": true,
}

// doctorCoverNames matches common external front-cover filenames (including
// large_cover.* and front.*) so H-004 can deduplicate them to cover.jpg instead
// of sending a duplicate cover into Booklet/.
var doctorCoverNames = map[string]bool{
	"cover.jpg": true, "cover.jpeg": true, "cover.png": true,
	"folder.jpg": true, "folder.jpeg": true, "folder.png": true,
	"large_cover.jpg": true, "large_cover.jpeg": true, "large_cover.png": true,
	"front.jpg": true, "front.jpeg": true, "front.png": true,
}

var discSubdirPattern = regexp.MustCompile(`^Disc [0-9]{2}$`)

// albumLookupClient is the read-only external lookup interface used by doctor.
type albumLookupClient interface {
	LookupAlbum(ctx context.Context, q lookup.Query) (lookup.Result, error)
}

var newLookupClient = func(cacheDir string) (albumLookupClient, error) {
	return lookup.NewChainedClient(lookup.Options{CacheDir: cacheDir})
}

// DoctorOptions are the CLI flags for `musiclib doctor`.
type DoctorOptions struct {
	DataDir        string
	Dir            string
	RootID         string
	JSON           bool
	Verbose        bool
	Strict         bool
	SkipDecode     bool
	SkipQuality    bool
	Lookup         bool
	LookupCacheDir string
}

func parseDoctorFlags(args []string, stderr io.Writer) (DoctorOptions, error) {
	var o DoctorOptions
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.DataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&o.Dir, "dir", "", "album or inbox directory to inspect (read-only)")
	fs.StringVar(&o.RootID, "root-id", "inbox", "logical storage root identifier recorded in report")
	fs.BoolVar(&o.JSON, "json", false, "emit doctor/v1 JSON only to stdout")
	fs.BoolVar(&o.Verbose, "verbose", false, "include rule IDs, technical details, tool versions and fingerprints")
	fs.BoolVar(&o.Strict, "strict", false, "exit 3 when warnings or needs_decision items remain")
	fs.BoolVar(&o.SkipDecode, "skip-decode", false, "skip full ffmpeg decode check (faster metadata-only inspection)")
	fs.BoolVar(&o.SkipQuality, "skip-quality", false, "skip lossless authenticity / spectral cutoff analysis")
	fs.BoolVar(&o.Lookup, "lookup", false, "query Apple Music/iTunes read-only for metadata suggestions (fails closed if offline)")
	fs.StringVar(&o.LookupCacheDir, "lookup-cache-dir", "", "standalone lookup cache directory (never inside SQLite)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 1 {
		return o, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if fs.NArg() == 1 {
		if strings.TrimSpace(o.Dir) != "" {
			return o, errors.New("specify either --dir or a positional directory, not both")
		}
		o.Dir = fs.Arg(0)
	}
	if strings.TrimSpace(o.Dir) == "" {
		return o, errors.New("directory path is required (--dir or positional argument)")
	}
	if strings.TrimSpace(o.RootID) == "" {
		o.RootID = "inbox"
	}
	return o, nil
}

// RunDoctor executes the strictly read-only `musiclib doctor` command.
// It never writes, moves, renames or deletes any file in the target directory.
func RunDoctor(args []string, stdout, stderr io.Writer) int {
	stdout = nonNil(stdout)
	stderr = nonNil(stderr)
	opts, err := parseDoctorFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return writeCLIError(stderr, false, "USAGE_ERROR", err.Error(), "用法: musiclib doctor [--dir <目录>] [--json] [--verbose] [--strict] [--skip-decode] [--root-id <id>] [<目录>]", ExitUsage)
	}

	info, err := os.Lstat(opts.Dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return writeCLIError(stderr, opts.JSON, "DIR_NOT_FOUND", fmt.Sprintf("目录不存在: %s", opts.Dir), "请确认路径拼写是否正确", ExitRuntime)
	case err != nil:
		return writeCLIError(stderr, opts.JSON, "DIR_INSPECT_FAILED", err.Error(), "", ExitRuntime)
	case info.Mode()&os.ModeSymlink != 0:
		return writeCLIError(stderr, opts.JSON, "SYMLINK_REJECTED", fmt.Sprintf("拒绝跟随符号链接目录: %s", opts.Dir), "请传入真实目录路径", ExitValidation)
	case !info.IsDir():
		return writeCLIError(stderr, opts.JSON, "NOT_A_DIRECTORY", fmt.Sprintf("目标不是目录: %s", opts.Dir), "请传入专辑目录或待整理根目录", ExitUsage)
	}

	ctx := context.Background()
	prober, err := ffprobe.NewDefault()
	if err != nil {
		return writeCLIError(stderr, opts.JSON, "FFPROBE_UNAVAILABLE", err.Error(), "请安装 ffmpeg/ffprobe 或设置 MUSICLIB_FFPROBE", ExitRuntime)
	}
	var runner *ffmpeg.Runner
	ffmpegBin := ""
	if r, rerr := ffmpeg.NewDefault(); rerr == nil {
		runner = r
		ffmpegBin = r.Binary()
	} else if !opts.SkipDecode {
		return writeCLIError(stderr, opts.JSON, "FFMPEG_UNAVAILABLE", rerr.Error(), "请安装 ffmpeg 或设置 MUSICLIB_FFMPEG（仅查标签可加 --skip-decode）", ExitRuntime)
	}

	toolVersions := ffmpeg.Preflight(ctx, prober.Binary(), ffmpegBin)

	rootJunk, rootErrors, albumInputs, albumQueries, err := scanDoctorTarget(ctx, opts, prober, runner)
	if err != nil {
		return writeCLIError(stderr, opts.JSON, "SCAN_FAILED", err.Error(), "", ExitRuntime)
	}

	if opts.Lookup {
		resolvedCacheDir, cerr := resolveLookupCacheDir(opts.LookupCacheDir, opts.DataDir)
		if cerr != nil {
			return writeCLIError(stderr, opts.JSON, "INVALID_INPUT", cerr.Error(), "", ExitUsage)
		}
		lkClient, lerr := newLookupClient(resolvedCacheDir)
		if lerr != nil {
			return writeCLIError(stderr, opts.JSON, "LOOKUP_INIT_FAILED", lerr.Error(), "检查 --lookup-cache-dir 或系统缓存目录权限", ExitRuntime)
		}
		for i := range albumInputs {
			res, qerr := lkClient.LookupAlbum(ctx, albumQueries[i])
			if qerr != nil {
				if errors.Is(qerr, lookup.ErrOfflineOrUnavailable) {
					return writeCLIError(stderr, opts.JSON, "LOOKUP_OFFLINE",
						"外部查库不可用（网络离线或超时），已拦住不降级: "+qerr.Error(),
						"请检查网络连接后重试；仅做纯本地文件体检请去掉 --lookup", ExitRuntime)
				}
				return writeCLIError(stderr, opts.JSON, "LOOKUP_FAILED", qerr.Error(), "", ExitRuntime)
			}
			sug := &hygiene.LookupSuggestion{
				Provider:       res.Provider,
				Status:         res.Status,
				FromCache:      res.FromCache,
				CandidateCount: len(res.Candidates),
				EvidenceJSON:   res.EvidenceJSON,
			}
			if res.Best != nil {
				sug.ArtistName = res.Best.ArtistName
				sug.AlbumName = res.Best.CollectionName
				sug.ReleaseYear = res.Best.ReleaseYear
				sug.TrackCount = res.Best.TrackCount
				sug.CollectionID = res.Best.CollectionID
				sug.MBID = res.Best.MBID
				sug.Country = res.Best.Country
			}
			albumInputs[i].Lookup = sug
		}
	}

	cfg := hygiene.DefaultConfig()
	cfg.SanitizeFileName = archive.SanitizeFileName
	rep := hygiene.Evaluate(
		hygiene.LogicalRef{RootID: opts.RootID, RelPath: ""},
		rootJunk,
		rootErrors,
		albumInputs,
		cfg,
		toolVersions,
		time.Now().UTC().Format(time.RFC3339),
	)

	if opts.JSON {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return writeCLIError(stderr, true, "JSON_ENCODE_ERROR", err.Error(), "", ExitRuntime)
		}
		_, _ = stdout.Write(append(b, '\n'))
	} else {
		fmt.Fprint(stdout, RenderDoctorReport(rep, opts.Verbose))
	}

	if rep.Summary.Errors > 0 {
		return ExitValidation
	}
	if opts.Strict && (rep.Summary.NeedsDecision > 0 || rep.Summary.Warnings > 0) {
		return ExitNeedsReview
	}
	return ExitOK
}

func scanDoctorTarget(ctx context.Context, opts DoctorOptions, prober *ffprobe.Prober, runner *ffmpeg.Runner) (rootJunk []string, rootErrors []hygiene.Finding, albums []hygiene.AlbumInput, queries []lookup.Query, err error) {
	entries, err := os.ReadDir(opts.Dir)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read directory %q: %w", opts.Dir, err)
	}
	hasDirectAudio := false
	hasDiscSubdir := false
	for _, e := range entries {
		if e.Type().IsRegular() && doctorAudioExts[strings.ToLower(filepath.Ext(e.Name()))] {
			hasDirectAudio = true
			break
		}
		if e.IsDir() && e.Type()&os.ModeSymlink == 0 && discSubdirPattern.MatchString(e.Name()) {
			hasDiscSubdir = true
		}
	}
	if hasDirectAudio || hasDiscSubdir {
		alb, q, aerr := scanDoctorAlbum(ctx, opts.Dir, opts.RootID, filepath.Base(filepath.Clean(opts.Dir)), prober, runner, opts.SkipDecode, opts.SkipQuality)
		if aerr != nil {
			return nil, nil, nil, nil, aerr
		}
		return nil, nil, []hygiene.AlbumInput{alb}, []lookup.Query{q}, nil
	}

	var subDirs []string
	for _, e := range entries {
		name := e.Name()
		if hygiene.IsSystemJunk(name) {
			rootJunk = append(rootJunk, name)
			continue
		}
		if e.Type()&os.ModeSymlink != 0 {
			rootErrors = append(rootErrors, hygiene.Finding{
				RuleID:      hygiene.RuleUnsafeOrCollide,
				Severity:    hygiene.SeverityError,
				AutoFix:     false,
				FileRelPath: name,
				MessageUser: fmt.Sprintf("根目录检测到符号链接（安全阻断，不跟随）: %s", name),
				DetailTech:  "root symlink rejected",
			})
			continue
		}
		if e.IsDir() {
			subDirs = append(subDirs, name)
		}
	}
	sort.Strings(subDirs)
	for _, sub := range subDirs {
		alb, q, aerr := scanDoctorAlbum(ctx, filepath.Join(opts.Dir, sub), opts.RootID, sub, prober, runner, opts.SkipDecode, opts.SkipQuality)
		if aerr != nil {
			return nil, nil, nil, nil, aerr
		}
		albums = append(albums, alb)
		queries = append(queries, q)
	}
	return rootJunk, rootErrors, albums, queries, nil
}

func scanDoctorAlbum(ctx context.Context, dir, rootID, relAlbum string, prober *ffprobe.Prober, runner *ffmpeg.Runner, skipDecode, skipQuality bool) (hygiene.AlbumInput, lookup.Query, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return hygiene.AlbumInput{}, lookup.Query{}, fmt.Errorf("read album %q: %w", dir, err)
	}
	alb := hygiene.AlbumInput{
		AlbumRef: hygiene.LogicalRef{RootID: rootID, RelPath: path.Clean(filepath.ToSlash(relAlbum))},
	}
	var itunesAlbumID string
	albumCounts := map[string]int{}
	albumArtistCounts := map[string]int{}
	artistCounts := map[string]int{}

	type scanItem struct {
		name string
		rel  string
		full string
	}
	var queue []scanItem
	for _, e := range entries {
		name := e.Name()
		full := filepath.Join(dir, name)
		li, lerr := os.Lstat(full)
		if lerr != nil {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: name})
			continue
		}
		if li.Mode()&os.ModeSymlink != 0 {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: name, IsSymlink: true})
			continue
		}
		if li.IsDir() {
			if discSubdirPattern.MatchString(name) {
				subEntries, serr := os.ReadDir(full)
				if serr == nil {
					for _, se := range subEntries {
						sName := se.Name()
						sRel := name + "/" + sName
						sFull := filepath.Join(full, sName)
						queue = append(queue, scanItem{name: sName, rel: sRel, full: sFull})
					}
					continue
				}
			}
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: name, IsDir: true})
			continue
		}
		queue = append(queue, scanItem{name: name, rel: name, full: full})
	}

	for _, it := range queue {
		name := it.name
		rel := it.rel
		full := it.full
		li, lerr := os.Lstat(full)
		if lerr != nil {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: rel})
			continue
		}
		if li.Mode()&os.ModeSymlink != 0 {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: rel, IsSymlink: true})
			continue
		}
		if li.IsDir() {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: rel, IsDir: true})
			continue
		}
		if !li.Mode().IsRegular() {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: rel})
			continue
		}
		if hygiene.IsSystemJunk(name) {
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: rel, IsRegular: true, SizeBytes: li.Size()})
			continue
		}
		if doctorCoverNames[strings.ToLower(name)] {
			cov, _ := rawmeta.InspectImageFile(full)
			covSHA, herr := localfs.HashFile(full)
			if herr != nil {
				return hygiene.AlbumInput{}, lookup.Query{}, fmt.Errorf("hash cover %q: %w", full, herr)
			}
			alb.Covers = append(alb.Covers, hygiene.CoverFileInput{
				FileName: name,
				RelPath:  rel,
				SHA256:   covSHA,
				Info: hygiene.CoverInfo{
					MIMEType:    cov.MIMEType,
					Width:       cov.Width,
					Height:      cov.Height,
					SizeBytes:   li.Size(),
					Progressive: cov.Progressive,
					PixelFormat: cov.PixelFormat,
				},
			})
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !doctorAudioExts[ext] {
			sha, herr := localfs.HashFile(full)
			if herr != nil {
				return hygiene.AlbumInput{}, lookup.Query{}, fmt.Errorf("hash sidecar %q: %w", full, herr)
			}
			alb.Entries = append(alb.Entries, hygiene.EntryInput{FileName: name, RelPath: rel, IsRegular: true, SizeBytes: li.Size(), SHA256: sha})
			continue
		}

		// Audio track: read-only hash + ffprobe + rawmeta + optional decode/flac check.
		sha, herr := localfs.HashFile(full)
		if herr != nil {
			return hygiene.AlbumInput{}, lookup.Query{}, fmt.Errorf("hash %q: %w", full, herr)
		}
		tr := hygiene.TrackInput{
			FileName:  name,
			RelPath:   rel,
			Ext:       ext,
			SizeBytes: li.Size(),
			SHA256:    sha,
		}

		res, perr := prober.Probe(ctx, full)
		if perr != nil {
			tr.ProbeError = perr.Error()
		} else {
			tr.RawTags = res.RawTags
			tr.Tags = core.NormalizeTags(res.RawTags)
			if v := strings.TrimSpace(tr.Tags.Album); v != "" {
				albumCounts[v]++
			}
			if v := strings.TrimSpace(tr.Tags.AlbumArtist); v != "" {
				albumArtistCounts[v]++
			}
			if v := strings.TrimSpace(tr.Tags.Artist); v != "" {
				artistCounts[v]++
			}
			if itunesAlbumID == "" {
				for k, v := range res.RawTags {
					if strings.EqualFold(strings.TrimSpace(k), "itunesalbumid") && strings.TrimSpace(v) != "" {
						itunesAlbumID = strings.TrimSpace(v)
						break
					}
				}
			}
		}

		rm, rerr := rawmeta.ReadFile(full)
		if rerr != nil {
			if errors.Is(rerr, rawmeta.ErrFormatMismatch) {
				tr.FormatMismatchError = rerr.Error()
			}
		} else {
			tr.HasRawTrack = rm.HasTrackAtom
			tr.RawTrackNum = rm.TrackNumber
			tr.RawTrackTotal = rm.TrackTotal
			tr.HasRawDisc = rm.HasDiscAtom
			tr.RawDiscNum = rm.DiscNumber
			tr.RawDiscTotal = rm.DiscTotal
			tr.Compilation = rm.Compilation
			tr.StreamInfoMD5 = rm.StreamInfoMD5
			tr.RawDetail = rm.RawDetail
			tr.PrivacyAtoms = rm.PrivacyAtoms
			// Project only the display cover into H-005/H-006. A large
			// back scan must not trigger a resize on every subsequent run.
			covers := rm.EmbeddedCovers
			if len(covers) > 1 {
				art, err := rawmeta.ReadArtwork(full)
				if err != nil {
					tr.FormatMismatchError = err.Error()
				} else if i, err := art.Primary(); err != nil {
					tr.FormatMismatchError = err.Error()
				} else if len(art.Pictures) != len(covers) {
					tr.FormatMismatchError = "incomplete picture inventory"
				} else {
					covers = covers[i : i+1]
				}
			}
			for _, c := range covers {
				tr.EmbeddedCovers = append(tr.EmbeddedCovers, hygiene.CoverInfo{
					MIMEType:    c.MIMEType,
					Width:       c.Width,
					Height:      c.Height,
					SizeBytes:   c.SizeBytes,
					Progressive: c.Progressive,
					PixelFormat: c.PixelFormat,
				})
			}
		}

		if !skipDecode && tr.FormatMismatchError == "" && runner != nil {
			if rm.LeadingTag != "" || rm.TrailingTag != "" {
				// A marker alone is not proof. Check the native endpoint even
				// when the decoders silently tolerate these wrappers.
				art, err := rawmeta.ReadArtwork(full)
				if err != nil {
					tr.FLACCheckError = err.Error()
				} else if end, err := art.FLACEnd(full); err != nil {
					tr.FLACCheckError = err.Error()
				} else if art.FLACStart != 0 || end < art.AudioEnd {
					if _, ok := verifyFLACBitPerfect(ctx, runner, ext, full, rm); !ok {
						tr.FLACCheckError = "cannot verify wrapped FLAC PCM against STREAMINFO"
					} else {
						tr.FLACLeadingTag = rm.LeadingTag
						if end < art.AudioEnd {
							tr.FLACTrailingData = rm.TrailingTag
						}
					}
				}
			}
			if derr := runner.DecodeCheck(ctx, full); derr != nil {
				if marker, ok := verifyFLACBitPerfect(ctx, runner, ext, full, rm); ok {
					tr.FLACTrailingData = marker
					tr.FLACTrailingDetail = derr.Error()
				} else {
					tr.DecodeError = derr.Error()
				}
			}
			if ext == ".flac" && tr.DecodeError == "" && tr.FLACTrailingData == "" {
				if ferr := ffmpeg.CheckFLAC(ctx, full); ferr != nil && !errors.Is(ferr, ffmpeg.ErrFLACUnavailable) {
					if marker, ok := verifyFLACBitPerfect(ctx, runner, ext, full, rm); ok {
						tr.FLACTrailingData = marker
						tr.FLACTrailingDetail = ferr.Error()
					} else {
						tr.FLACCheckError = ferr.Error()
					}
				}
			}
			if !skipQuality && tr.DecodeError == "" && tr.FLACCheckError == "" {
				if st, serr := prober.ProbeAudioStream(ctx, full); serr == nil {
					bps := st.BitsPerSample
					if bps == 0 {
						bps = rm.BitsPerSample
					}
					if q, qerr := runner.AnalyzeQuality(ctx, full, st.CodecName, st.SampleRate, st.Channels, bps, st.DurationSeconds); qerr == nil && q.SuspectFake {
						tr.QualitySuspectReason = q.SuspectReason
						tr.QualityCutoffHz = q.CutoffHz
						tr.QualityDropDB = q.DropDB
						tr.QualityDetailTech = q.DetailTech
					}
				}
			}
		}
		alb.Tracks = append(alb.Tracks, tr)
	}
	artistQ := topCountKey(albumArtistCounts)
	if artistQ == "" {
		artistQ = topCountKey(artistCounts)
	}
	q := lookup.Query{
		Album:         topCountKey(albumCounts),
		Artist:        artistQ,
		TrackCount:    len(alb.Tracks),
		ITunesAlbumID: itunesAlbumID,
	}
	if q.Album == "" {
		q.Album = filepath.Base(filepath.Clean(dir))
	}
	return alb, q, nil
}

func topCountKey(m map[string]int) string {
	bestKey := ""
	bestN := 0
	for k, n := range m {
		if n > bestN || (n == bestN && (bestKey == "" || k < bestKey)) {
			bestKey = k
			bestN = n
		}
	}
	return bestKey
}

// verifyFLACBitPerfect checks whether a FLAC file with a decode or flac -t
// warning still matches its non-zero STREAMINFO raw PCM MD5 bit-for-bit.
// Shared by both ffmpeg DecodeCheck and flac -t branches for consistent H-010
// vs H-101 classification regardless of whether flac CLI is installed.
func verifyFLACBitPerfect(ctx context.Context, runner *ffmpeg.Runner, ext, full string, rm rawmeta.Info) (string, bool) {
	if ext != ".flac" || rm.BitsPerSample <= 0 || rm.StreamInfoMD5 == "" || rm.StreamInfoMD5 == "00000000000000000000000000000000" {
		return "", false
	}
	decMD5, err := runner.FLACRawMD5(ctx, full, rm.BitsPerSample)
	if err != nil || !strings.EqualFold(decMD5, rm.StreamInfoMD5) {
		return "", false
	}
	if rm.TrailingTag != "" {
		return rm.TrailingTag, true
	}
	if rm.LeadingTag != "" {
		return rm.LeadingTag, true
	}
	return "trailing_bytes", true
}

// RenderDoctorReport formats a doctor/v1 report into human-readable Chinese.
// Default mode hides SHA-256 hashes, UUIDs, rule IDs and raw byte details;
// verbose mode reveals them for diagnostics.
func RenderDoctorReport(rep hygiene.Report, verbose bool) string {
	var b strings.Builder
	s := rep.Summary
	fmt.Fprintf(&b, "MusicLib 体检报告（只读，未改动任何文件）\n")
	fmt.Fprintf(&b, "盘点: %d 张专辑，%d 首音频 ｜ 阻断 %d ｜ 需人工判断 %d ｜ 自动可修复 %d ｜ 提示 %d\n",
		s.Albums, s.Tracks, s.Errors, s.NeedsDecision, s.AutoFixable, s.Info)

	if verbose {
		fmt.Fprintf(&b, "schema_version: %s\n", rep.SchemaVersion)
		fmt.Fprintf(&b, "config_hash: %s\n", rep.ConfigHash)
		var keys []string
		for k := range rep.ToolVersions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var tv []string
		for _, k := range keys {
			tv = append(tv, k+"="+rep.ToolVersions[k])
		}
		fmt.Fprintf(&b, "tools: %s\n", strings.Join(tv, " "))
	}

	if len(rep.RootFindings) > 0 {
		fmt.Fprintf(&b, "\n根目录:\n")
		for _, f := range rep.RootFindings {
			writeDoctorFinding(&b, f, verbose)
		}
	}

	for _, alb := range rep.Albums {
		label := alb.AlbumRef.RelPath
		if label == "" {
			label = alb.AlbumRef.RootID
		}
		fmt.Fprintf(&b, "\n━━━ %s（%d 首）\n", CleanText(label), alb.TrackCount)
		if verbose {
			fmt.Fprintf(&b, "  fingerprint: %s\n", alb.AlbumFingerprint)
		}
		if alb.Lookup != nil {
			switch alb.Lookup.Status {
			case lookup.StatusUnique:
				yr := "未知"
				if alb.Lookup.ReleaseYear > 0 {
					yr = fmt.Sprintf("%d", alb.Lookup.ReleaseYear)
				}
				fmt.Fprintf(&b, "  ◇ Apple 参考: %s — %s（%s，%d 首）\n",
					CleanText(alb.Lookup.ArtistName), CleanText(alb.Lookup.AlbumName), yr, alb.Lookup.TrackCount)
				if verbose {
					fmt.Fprintf(&b, "      lookup: id=%d country=%s from_cache=%v\n",
						alb.Lookup.CollectionID, alb.Lookup.Country, alb.Lookup.FromCache)
				}
			case lookup.StatusAmbiguous:
				fmt.Fprintf(&b, "  ◇ Apple 参考: 命中 %d 个候选版本，需人工确认\n", alb.Lookup.CandidateCount)
			case lookup.StatusNotFound:
				fmt.Fprintf(&b, "  ◇ Apple 参考: 未找到匹配专辑\n")
			}
		}
		if len(alb.Findings) == 0 {
			fmt.Fprintf(&b, "  · 全绿，无需处理\n")
			continue
		}
		for _, f := range alb.Findings {
			writeDoctorFinding(&b, f, verbose)
		}
	}

	fmt.Fprintf(&b, "\n结论: ")
	switch {
	case s.Errors > 0:
		fmt.Fprintf(&b, "发现 %d 项红灯问题，请先处理后再整理。\n", s.Errors)
	case s.NeedsDecision > 0:
		fmt.Fprintf(&b, "零红灯；%d 项需要你拍板，%d 项可由 tidy 自动处理。\n", s.NeedsDecision, s.AutoFixable)
	case s.AutoFixable > 0:
		fmt.Fprintf(&b, "零红灯、无需人工拍板；%d 项可由 tidy 自动处理。\n", s.AutoFixable)
	default:
		fmt.Fprintf(&b, "全部健康，无需修复。\n")
	}
	return b.String()
}

func writeDoctorFinding(b *strings.Builder, f hygiene.Finding, verbose bool) {
	icon := "·"
	switch f.Severity {
	case hygiene.SeverityError:
		icon = "✖"
	case hygiene.SeverityWarn:
		if f.AutoFix {
			icon = "↻"
		} else {
			icon = "⚠"
		}
	}
	if verbose {
		fmt.Fprintf(b, "  %s [%s] %s\n", icon, f.RuleID, CleanText(f.MessageUser))
		if f.DetailTech != "" {
			fmt.Fprintf(b, "      tech: %s\n", CleanText(f.DetailTech))
		}
		return
	}
	fmt.Fprintf(b, "  %s %s\n", icon, CleanText(f.MessageUser))
}
