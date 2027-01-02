package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
)

type sourceTrackSnapshot struct {
	pcmHash string
	raw     rawmeta.Info
	tags    core.Tags
}

// verifyStagedAlbum enforces all 5 Verify hard gates (FILE-STANDARD.md §7) on
// the staged album directory before atomic placement into the archive root.
func verifyStagedAlbum(
	ctx context.Context,
	plan tidy.TidyPlan,
	ap tidy.AlbumPlan,
	stageAlbumDir string,
	srcSnaps map[string]sourceTrackSnapshot,
	prober *ffprobe.Prober,
	runner *ffmpeg.Runner,
) ([]tidy.ManifestArtifact, error) {
	var artifacts []tidy.ManifestArtifact

	if ap.CueSplit != nil {
		// Gate 1 (CUE split): verify every split track matches source sample
		// rate/channels/bits, sum(samples) == source totalSamples (0-sample
		// drift), and concatenated decoded PCM SHA-256 == source image PCM
		// SHA-256 (100% bit-perfect).
		tracksBySrc := make(map[string][]tidy.TrackPlan)
		for _, tr := range ap.Tracks {
			tracksBySrc[tr.SourceRelPath] = append(tracksBySrc[tr.SourceRelPath], tr)
		}
		for _, sf := range ap.CueSplit.SourceFiles {
			srcTracks := tracksBySrc[sf.RelPath]
			if len(srcTracks) == 0 {
				return nil, fmt.Errorf("verify gate 1 (CUE split): no output tracks for %q", sf.RelPath)
			}
			sort.SliceStable(srcTracks, func(i, j int) bool {
				return srcTracks[i].StartSample < srcTracks[j].StartSample
			})
			srcAbs := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(sf.RelPath))
			srcPCMHash, srcSamples, _, err := runner.RawPCMHashAndSamples(ctx, []string{srcAbs}, sf.BitsPerSample, sf.Channels)
			if err != nil {
				return nil, fmt.Errorf("verify gate 1 (CUE source PCM) failed for %q: %w", sf.RelPath, err)
			}
			if sf.TotalSamples > 0 && srcSamples != sf.TotalSamples {
				return nil, fmt.Errorf("verify gate 1 (CUE source sample drift) for %q: got=%d plan=%d", sf.RelPath, srcSamples, sf.TotalSamples)
			}
			stagedPaths := make([]string, 0, len(srcTracks))
			for _, tr := range srcTracks {
				stagedPath := filepath.Join(stageAlbumDir, filepath.FromSlash(tr.TargetRelPath))
				sInfo, serr := prober.ProbeAudioStream(ctx, stagedPath)
				if serr != nil {
					return nil, fmt.Errorf("verify gate 1 (split stream probe) for %q: %w", tr.TargetRelPath, serr)
				}
				if sInfo.SampleRate != sf.SampleRate || sInfo.Channels != sf.Channels || sInfo.BitsPerSample != sf.BitsPerSample {
					return nil, fmt.Errorf("verify gate 1 (stream spec changed) for %q: got %dHz/%dch/%dbit want %dHz/%dch/%dbit",
						tr.TargetRelPath, sInfo.SampleRate, sInfo.Channels, sInfo.BitsPerSample,
						sf.SampleRate, sf.Channels, sf.BitsPerSample)
				}
				stagedPaths = append(stagedPaths, stagedPath)
			}
			gotPCMHash, gotTotalSamples, perFileSamples, err := runner.RawPCMHashAndSamples(ctx, stagedPaths, sf.BitsPerSample, sf.Channels)
			if err != nil {
				return nil, fmt.Errorf("verify gate 1 (CUE split concat PCM) failed for %q: %w", sf.RelPath, err)
			}
			if gotTotalSamples != srcSamples {
				return nil, fmt.Errorf("verify gate 1 (CUE total sample mismatch) for %q: split=%d source=%d", sf.RelPath, gotTotalSamples, srcSamples)
			}
			if gotPCMHash != srcPCMHash {
				return nil, fmt.Errorf("verify gate 1 (CUE concat PCM SHA-256 mismatch) for %q: split=%s source=%s", sf.RelPath, gotPCMHash, srcPCMHash)
			}
			for i, tr := range srcTracks {
				wantLen := tr.EndSample - tr.StartSample
				if perFileSamples[i] != wantLen {
					return nil, fmt.Errorf("verify gate 1 (CUE track sample length mismatch) for %q: got=%d want=%d",
						tr.TargetRelPath, perFileSamples[i], wantLen)
				}
			}
		}

		// Gates 2, 3, 5 prep on each split FLAC track.
		for _, tr := range ap.Tracks {
			stagedPath := filepath.Join(stageAlbumDir, filepath.FromSlash(tr.TargetRelPath))
			afterRM, err := rawmeta.ReadFile(stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 2/3 (rawmeta) failed for %q: %w", tr.TargetRelPath, err)
			}
			if afterRM.StreamInfoMD5 == "" || afterRM.StreamInfoMD5 == "00000000000000000000000000000000" {
				return nil, fmt.Errorf("verify gate 2 (missing FLAC STREAMINFO MD5) for %q", tr.TargetRelPath)
			}
			if ferr := ffmpeg.CheckFLAC(ctx, stagedPath); ferr != nil && !errors.Is(ferr, ffmpeg.ErrFLACUnavailable) {
				return nil, fmt.Errorf("verify gate 2 (flac -t) failed for %q: %w", tr.TargetRelPath, ferr)
			}
			pr, err := prober.Probe(ctx, stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 3 (ffprobe readback) failed for %q: %w", tr.TargetRelPath, err)
			}
			afterTags := core.NormalizeTags(pr.RawTags)
			if err := verifyTagPatchApplied(tr.TagPatch, afterTags, afterRM); err != nil {
				return nil, fmt.Errorf("verify gate 3 (patch readback) for %q: %w", tr.TargetRelPath, err)
			}
			trackPCM, err := runner.PCMHash(ctx, stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 5 (track PCM hash) for %q: %w", tr.TargetRelPath, err)
			}
			st, err := os.Stat(stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 5 (stat) for %q: %w", tr.TargetRelPath, err)
			}
			sha, err := localfs.HashFile(stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 5 (sha256) for %q: %w", tr.TargetRelPath, err)
			}
			var discPtr, trkPtr *int
			if tr.DiscNumber > 0 {
				d := tr.DiscNumber
				discPtr = &d
			}
			if tr.TrackNumber > 0 {
				n := tr.TrackNumber
				trkPtr = &n
			}
			artifacts = append(artifacts, tidy.ManifestArtifact{
				RelPath:       tr.TargetRelPath,
				Role:          "audio",
				SizeBytes:     st.Size(),
				SHA256:        sha,
				PCMSHA256:     trackPCM,
				StreamInfoMD5: afterRM.StreamInfoMD5,
				DiscNumber:    discPtr,
				TrackNumber:   trkPtr,
				TrackTitle:    tr.TrackTitle,
			})
		}
	} else {
		for _, tr := range ap.Tracks {
			snap, ok := srcSnaps[tr.SourceRelPath]
			if !ok {
				return nil, fmt.Errorf("verify: missing source snapshot for %q", tr.SourceRelPath)
			}
			stagedPath := filepath.Join(stageAlbumDir, filepath.FromSlash(tr.TargetRelPath))

			// Gate 1: decoded PCM hash 100% identical.
			afterPCM, err := runner.PCMHash(ctx, stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 1 (PCM hash) failed for %q: %w", tr.TargetRelPath, err)
			}
			if afterPCM != snap.pcmHash {
				return nil, fmt.Errorf("verify gate 1 (PCM hash mismatch) for %q: before=%s after=%s", tr.TargetRelPath, snap.pcmHash, afterPCM)
			}

			// Gate 2: FLAC STREAMINFO MD5 unchanged + flac -t when installed.
			afterRM, err := rawmeta.ReadFile(stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 2/3 (rawmeta) failed for %q: %w", tr.TargetRelPath, err)
			}
			ext := strings.ToLower(filepath.Ext(stagedPath))
			if ext == ".flac" {
				if snap.raw.StreamInfoMD5 != "" && !strings.EqualFold(afterRM.StreamInfoMD5, snap.raw.StreamInfoMD5) {
					return nil, fmt.Errorf("verify gate 2 (FLAC STREAMINFO MD5 changed) for %q: before=%s after=%s",
						tr.TargetRelPath, snap.raw.StreamInfoMD5, afterRM.StreamInfoMD5)
				}
				if ferr := ffmpeg.CheckFLAC(ctx, stagedPath); ferr != nil && !errors.Is(ferr, ffmpeg.ErrFLACUnavailable) {
					return nil, fmt.Errorf("verify gate 2 (flac -t) failed for %q: %w", tr.TargetRelPath, ferr)
				}
			}

			// Gate 3: tag readback zero-loss (whitelisted patch applied + custom atoms/comments preserved).
			pr, err := prober.Probe(ctx, stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 3 (ffprobe readback) failed for %q: %w", tr.TargetRelPath, err)
			}
			afterTags := core.NormalizeTags(pr.RawTags)
			if err := verifyTagPatchApplied(tr.TagPatch, afterTags, afterRM); err != nil {
				return nil, fmt.Errorf("verify gate 3 (patch readback) for %q: %w", tr.TargetRelPath, err)
			}
			if err := verifyNonWhitelistedPreserved(snap.raw, afterRM, tr.TagPatch); err != nil {
				return nil, fmt.Errorf("verify gate 3 (zero-loss readback) for %q: %w", tr.TargetRelPath, err)
			}

			// Gate 5 prep: collect artifact SHA-256 + metadata.
			st, err := os.Stat(stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 5 (stat) for %q: %w", tr.TargetRelPath, err)
			}
			sha, err := localfs.HashFile(stagedPath)
			if err != nil {
				return nil, fmt.Errorf("verify gate 5 (sha256) for %q: %w", tr.TargetRelPath, err)
			}
			var discPtr, trkPtr *int
			if tr.DiscNumber > 0 {
				d := tr.DiscNumber
				discPtr = &d
			}
			if tr.TrackNumber > 0 {
				n := tr.TrackNumber
				trkPtr = &n
			}
			artifacts = append(artifacts, tidy.ManifestArtifact{
				RelPath:       tr.TargetRelPath,
				Role:          "audio",
				SizeBytes:     st.Size(),
				SHA256:        sha,
				PCMSHA256:     afterPCM,
				StreamInfoMD5: afterRM.StreamInfoMD5,
				DiscNumber:    discPtr,
				TrackNumber:   trkPtr,
				TrackTitle:    tr.TrackTitle,
			})
		}
	}

	// Collect cover & sidecar artifacts.
	if ap.Cover.TargetRelPath != "" && ap.Cover.Action != "none" {
		covPath := filepath.Join(stageAlbumDir, filepath.FromSlash(ap.Cover.TargetRelPath))
		st, err := os.Stat(covPath)
		if err != nil {
			return nil, fmt.Errorf("verify gate 5 (cover missing) %q: %w", ap.Cover.TargetRelPath, err)
		}
		sha, err := localfs.HashFile(covPath)
		if err != nil {
			return nil, fmt.Errorf("verify gate 5 (cover sha256) %q: %w", ap.Cover.TargetRelPath, err)
		}
		artifacts = append(artifacts, tidy.ManifestArtifact{
			RelPath:   ap.Cover.TargetRelPath,
			Role:      "cover",
			SizeBytes: st.Size(),
			SHA256:    sha,
		})
	}
	for _, sc := range ap.Sidecars {
		if sc.Action != "same_dir_lrc" && sc.Action != "booklet" {
			continue
		}
		p := filepath.Join(stageAlbumDir, filepath.FromSlash(sc.TargetRelPath))
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("verify gate 5 (sidecar missing) %q: %w", sc.TargetRelPath, err)
		}
		sha, err := localfs.HashFile(p)
		if err != nil {
			return nil, fmt.Errorf("verify gate 5 (sidecar sha256) %q: %w", sc.TargetRelPath, err)
		}
		role := "booklet"
		if sc.Action == "same_dir_lrc" {
			role = "lyrics"
		}
		artifacts = append(artifacts, tidy.ManifestArtifact{
			RelPath:   sc.TargetRelPath,
			Role:      role,
			SizeBytes: st.Size(),
			SHA256:    sha,
		})
	}

	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].RelPath < artifacts[j].RelPath })

	// Gate 4: re-run doctor on the staged album directory (zero errors, only approved warnings + info).
	albIn, _, err := scanDoctorAlbum(ctx, stageAlbumDir, plan.ArchiveRootID, ap.TargetAlbumRelDir, prober, runner, false, true)
	if err != nil {
		return nil, fmt.Errorf("verify gate 4 (doctor rescan) failed: %w", err)
	}
	cfg := hygiene.Config{
		Profile:            ap.Profile,
		MaxEmbeddedCoverPx: plan.MaxEmbedCoverPx,
		MaxSegmentBytes:    plan.MaxSegmentBytes,
		SanitizeFileName:   archive.SanitizeFileName,
	}
	rep := hygiene.Evaluate(albIn.AlbumRef, nil, nil, []hygiene.AlbumInput{albIn}, cfg, plan.ToolVersions, plan.GeneratedAt)
	approved := map[string]bool{}
	for _, r := range ap.ApprovedWarnings {
		approved[strings.ToUpper(r)] = true
	}
	for _, f := range rep.Albums[0].Findings {
		if f.Severity == hygiene.SeverityError {
			return nil, fmt.Errorf("verify gate 4 (doctor error %s): %s", f.RuleID, f.MessageUser)
		}
		if f.Severity == hygiene.SeverityWarn {
			if approved[strings.ToUpper(f.RuleID)] {
				continue
			}
			// If user explicitly approved --year-unknown, allow the missing-year H-103 warning.
			if ap.YearUnknown && f.RuleID == hygiene.RuleMissingMetadata && f.DetailTech == "missing_album_fields=年份" {
				continue
			}
			return nil, fmt.Errorf("verify gate 4 (unexpected doctor warning %s): %s", f.RuleID, f.MessageUser)
		}
	}

	return artifacts, nil
}

func verifyTagPatchApplied(patch tidy.TagChanges, tags core.Tags, rm rawmeta.Info) error {
	if patch.AlbumArtist != nil && strings.TrimSpace(tags.AlbumArtist) != strings.TrimSpace(*patch.AlbumArtist) {
		return fmt.Errorf("album_artist got %q want %q", tags.AlbumArtist, *patch.AlbumArtist)
	}
	if patch.Album != nil && strings.TrimSpace(tags.Album) != strings.TrimSpace(*patch.Album) {
		return fmt.Errorf("album got %q want %q", tags.Album, *patch.Album)
	}
	if patch.Title != nil && strings.TrimSpace(tags.Title) != strings.TrimSpace(*patch.Title) {
		return fmt.Errorf("title got %q want %q", tags.Title, *patch.Title)
	}
	if patch.Artist != nil && strings.TrimSpace(tags.Artist) != strings.TrimSpace(*patch.Artist) {
		return fmt.Errorf("artist got %q want %q", tags.Artist, *patch.Artist)
	}
	if patch.Date != nil && !strings.HasPrefix(strings.TrimSpace(tags.Date), strings.TrimSpace(*patch.Date)) {
		return fmt.Errorf("date got %q want prefix %q", tags.Date, *patch.Date)
	}
	if patch.TrackTotal != nil {
		gotTot := rm.TrackTotal
		if gotTot == 0 {
			gotTot, _ = strconv.Atoi(strings.TrimSpace(tags.TrackTotal))
		}
		if gotTot != *patch.TrackTotal {
			return fmt.Errorf("track_total got %d want %d", gotTot, *patch.TrackTotal)
		}
	}
	if patch.DiscTotal != nil {
		gotTot := rm.DiscTotal
		if gotTot == 0 {
			gotTot, _ = strconv.Atoi(strings.TrimSpace(tags.DiscTotal))
		}
		if gotTot != *patch.DiscTotal {
			return fmt.Errorf("disc_total got %d want %d", gotTot, *patch.DiscTotal)
		}
	}
	if patch.Compilation != nil && *patch.Compilation && !rm.Compilation {
		return fmt.Errorf("compilation got false want true")
	}
	return nil
}

func verifyNonWhitelistedPreserved(before, after rawmeta.Info, patch tidy.TagChanges) error {
	// MP4/ALAC: every custom ---- atom must survive.
	if len(before.CustomAtoms) > 0 {
		have := map[string]bool{}
		for _, a := range after.CustomAtoms {
			have[a] = true
		}
		for _, a := range before.CustomAtoms {
			if !have[a] {
				return fmt.Errorf("custom MP4 atom %q was lost", a)
			}
		}
	}
	// FLAC: every non-patched Vorbis Comment must survive verbatim.
	if len(before.VorbisComments) > 0 {
		patched := map[string]bool{}
		if patch.Title != nil {
			patched["TITLE"] = true
		}
		if patch.Artist != nil {
			patched["ARTIST"] = true
		}
		if patch.AlbumArtist != nil {
			patched["ALBUMARTIST"] = true
		}
		if patch.Album != nil {
			patched["ALBUM"] = true
		}
		if patch.Date != nil {
			patched["DATE"] = true
		}
		if patch.TrackNumber != nil {
			patched["TRACKNUMBER"] = true
		}
		if patch.TrackTotal != nil {
			patched["TRACKTOTAL"] = true
		}
		if patch.DiscNumber != nil {
			patched["DISCNUMBER"] = true
		}
		if patch.DiscTotal != nil {
			patched["DISCTOTAL"] = true
		}
		if patch.Compilation != nil {
			patched["COMPILATION"] = true
		}
		for k, v := range before.VorbisComments {
			if patched[k] {
				continue
			}
			if isDeletedKey(patch.DeleteKeys, k) {
				if _, still := after.VorbisComments[k]; still {
					return fmt.Errorf("junk vorbis comment %q was not removed", k)
				}
				continue
			}
			if got, ok := after.VorbisComments[k]; !ok || got != v {
				return fmt.Errorf("vorbis comment %q changed/lost (before=%q after=%q)", k, v, got)
			}
		}
	}
	if len(patch.DeletePrivacyAtoms) > 0 && len(after.PrivacyAtoms) > 0 {
		del := map[string]bool{}
		for _, a := range patch.DeletePrivacyAtoms {
			del[a] = true
		}
		for _, a := range after.PrivacyAtoms {
			if del[a] {
				return fmt.Errorf("privacy atom %q was not removed", a)
			}
		}
	}
	return nil
}

func isDeletedKey(keys []string, upper string) bool {
	for _, k := range keys {
		if strings.EqualFold(strings.TrimSpace(k), upper) {
			return true
		}
	}
	return false
}
