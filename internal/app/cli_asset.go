package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/asset"
)

// RunAsset dispatches `musiclib asset <location|register|backup-register|verify|status>`.
func RunAsset(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing asset subcommand",
			"用法: musiclib asset <location|register|backup-register|verify|status> ...", ExitUsage)
	}
	switch args[0] {
	case "location":
		return runAssetLocation(args[1:], stdout, stderr)
	case "register":
		return runAssetRegister(args[1:], stdout, stderr)
	case "backup-register":
		return runAssetBackupRegister(args[1:], stdout, stderr)
	case "verify":
		return runAssetVerify(args[1:], stdout, stderr)
	case "status":
		return runAssetStatus(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown asset subcommand %q", args[0]),
			"可用子命令: location, register, backup-register, verify, status", ExitUsage)
	}
}

func runAssetLocation(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing location subcommand", "用法: musiclib asset location <add|list> ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		fs := newFlagSet("asset location add", stderr)
		var dataDir, dbPath, rootID, name, kind, mountHint, notes, idemKey string
		var asJSON bool
		fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
		fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
		fs.StringVar(&rootID, "root-id", "", "logical root identifier (e.g. nas-primary, cold-hdd-1)")
		fs.StringVar(&name, "name", "", "human-readable storage location name")
		fs.StringVar(&kind, "kind", string(asset.LocationPrimaryLibrary), "primary_library|backup|inbox|portable|other")
		fs.StringVar(&mountHint, "mount-hint", "", "optional mount path/label hint")
		fs.StringVar(&notes, "notes", "", "optional notes")
		fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
		fs.BoolVar(&asJSON, "json", false, "output JSON")
		if isHelp, err := parseFlags(fs, args[1:]); err != nil {
			if isHelp {
				return ExitOK
			}
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
		}
		dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
		if err != nil {
			return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
		}
		ctx := context.Background()
		db, err := openExistingLedgerDB(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		defer db.Close()
		svc := NewAssetService(db)
		res, err := svc.AddLocation(ctx, AddLocationRequest{
			IdempotencyKey: idemKey,
			RootID:         rootID,
			Name:           name,
			Kind:           asset.LocationKind(kind),
			MountHint:      mountHint,
			Notes:          notes,
		})
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		if asJSON {
			_ = writeJSON(stdout, map[string]any{"location": res.Value, "replayed": res.Replayed})
			return ExitOK
		}
		fmt.Fprintf(stdout, "已登记存储位置: %s（root_id=%s，类型=%s）\n", res.Value.Name, res.Value.RootID, res.Value.Kind)
		return ExitOK

	case "list":
		fs := newFlagSet("asset location list", stderr)
		var dataDir, dbPath string
		var asJSON bool
		fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
		fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
		fs.BoolVar(&asJSON, "json", false, "output JSON")
		if isHelp, err := parseFlags(fs, args[1:]); err != nil {
			if isHelp {
				return ExitOK
			}
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
		}
		dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
		if err != nil {
			return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
		}
		ctx := context.Background()
		db, err := openExistingLedgerDB(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		defer db.Close()
		locs, err := NewAssetService(db).ListLocations(ctx)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		if asJSON {
			_ = writeJSON(stdout, map[string]any{"locations": locs})
			return ExitOK
		}
		if len(locs) == 0 {
			fmt.Fprintln(stdout, "尚未登记任何存储位置。")
			return ExitOK
		}
		for _, l := range locs {
			fmt.Fprintf(stdout, "- %s ｜ %s ｜ 类型=%s", l.RootID, l.Name, l.Kind)
			if l.MountHint != "" {
				fmt.Fprintf(stdout, " ｜ 提示=%s", l.MountHint)
			}
			fmt.Fprintln(stdout)
		}
		return ExitOK
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown location subcommand %q", args[0]), "可用子命令: add, list", ExitUsage)
	}
}

func scanAssetDirectoryReadOnly(albumDir string) ([]asset.AssetFile, error) {
	info, err := os.Lstat(albumDir)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("target %q must be a real directory (not a symlink)", albumDir)
	}
	var out []asset.AssetFile
	err = filepath.WalkDir(albumDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejected inside asset directory: %s", p)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(albumDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		st, err := d.Info()
		if err != nil {
			return err
		}
		sha, err := localfs.HashFile(p)
		if err != nil {
			return err
		}
		out = append(out, asset.AssetFile{
			RelPath:   rel,
			FileRole:  classifyAssetFileRole(rel),
			SizeBytes: st.Size(),
			SHA256:    sha,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

func runAssetRegister(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("asset register", stderr)
	var dataDir, dbPath, itemID, rootID, dirPath, relDir, provenance, role, manifestPath, notes, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&itemID, "item", "", "existing collection_item ID to attach digital files to")
	fs.StringVar(&rootID, "root-id", "", "registered storage location root_id")
	fs.StringVar(&dirPath, "dir", "", "physical album directory to scan read-only")
	fs.StringVar(&relDir, "rel-dir", "", "logical relative directory path under the storage root")
	fs.StringVar(&provenance, "provenance", string(asset.ProvenanceTidyArchive), "cd_rip|vinyl_rip|digital_purchase|tidy_archive|legacy_import|other")
	fs.StringVar(&role, "role", string(asset.RolePrimary), "primary|backup|staging|other")
	fs.StringVar(&manifestPath, "manifest", "", "optional tidy-manifest.json path to import PCM/STREAMINFO metadata")
	fs.StringVar(&notes, "notes", "", "optional source notes")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	if strings.TrimSpace(dirPath) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--dir is required", "", ExitUsage)
	}
	files, err := scanAssetDirectoryReadOnly(dirPath)
	if err != nil {
		return writeCLIError(stderr, asJSON, "SCAN_FAILED", err.Error(), "确认目录存在且不含符号链接", ExitValidation)
	}
	physJSON, err := marshalDirPhysicalIdentity(dirPath)
	if err != nil {
		return writeCLIError(stderr, asJSON, "PHYSICAL_IDENTITY_FAILED", err.Error(), "确认目录可读取且不含符号链接", ExitValidation)
	}
	var manifestSHA, albumFP, coverRel string
	if strings.TrimSpace(manifestPath) != "" {
		b, merr := os.ReadFile(manifestPath)
		if merr != nil {
			return writeCLIError(stderr, asJSON, "MANIFEST_READ_FAILED", merr.Error(), "", ExitRuntime)
		}
		manifestSHA, _ = localfs.HashFile(manifestPath)
		var m struct {
			AlbumFingerprint string `json:"album_fingerprint"`
			CoverRelPath     string `json:"cover_rel_path"`
			Artifacts        []struct {
				RelPath       string `json:"rel_path"`
				PCMSHA256     string `json:"pcm_sha256"`
				StreamInfoMD5 string `json:"streaminfo_md5"`
				DiscNumber    *int   `json:"disc_number"`
				TrackNumber   *int   `json:"track_number"`
				TrackTitle    string `json:"track_title"`
			} `json:"artifacts"`
		}
		if err := json.Unmarshal(b, &m); err == nil {
			albumFP = m.AlbumFingerprint
			coverRel = m.CoverRelPath
			metaByRel := map[string]struct {
				PCMSHA256, StreamInfoMD5, TrackTitle string
				DiscNumber, TrackNumber              *int
			}{}
			for _, a := range m.Artifacts {
				metaByRel[a.RelPath] = struct {
					PCMSHA256, StreamInfoMD5, TrackTitle string
					DiscNumber, TrackNumber              *int
				}{a.PCMSHA256, a.StreamInfoMD5, a.TrackTitle, a.DiscNumber, a.TrackNumber}
			}
			for i := range files {
				if extra, ok := metaByRel[files[i].RelPath]; ok {
					files[i].PCMSHA256 = extra.PCMSHA256
					files[i].StreamInfoMD5 = extra.StreamInfoMD5
					files[i].DiscNumber = extra.DiscNumber
					files[i].TrackNumber = extra.TrackNumber
					files[i].TrackTitle = extra.TrackTitle
				}
			}
		}
	}
	if coverRel == "" {
		for _, f := range files {
			if f.FileRole == asset.FileRoleCover {
				coverRel = f.RelPath
				break
			}
		}
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	res, err := NewAssetService(db).RegisterCopy(ctx, RegisterCopyRequest{
		IdempotencyKey:   idemKey,
		CollectionItemID: itemID,
		Provenance:       asset.Provenance(provenance),
		AlbumFingerprint: albumFP,
		CoverRelPath:     coverRel,
		SourceNotes:      notes,
		RootID:           rootID,
		RelDir:           relDir,
		Role:             asset.FileSetRole(role),
		ManifestSHA256:   manifestSHA,
		VerifyStatus:     asset.VerifyUnverified,
		PhysicalIdentity: physJSON,
		Files:            files,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, map[string]any{"registered": res.Value, "replayed": res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已登记数字拷贝: copy_id=%s file_set_id=%s（%d 个文件，状态=待验证）\n",
		res.Value.Copy.ID, res.Value.FileSet.ID, res.Value.FileCount)
	return ExitOK
}

func runAssetBackupRegister(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("asset backup-register", stderr)
	var dataDir, dbPath, copyID, rootID, dirPath, relDir, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&copyID, "copy", "", "existing asset_digital_copies ID")
	fs.StringVar(&rootID, "root-id", "", "registered backup storage location root_id")
	fs.StringVar(&dirPath, "dir", "", "physical backup album directory to verify read-only")
	fs.StringVar(&relDir, "rel-dir", "", "logical relative directory path on the backup location")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	if strings.TrimSpace(dirPath) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--dir is required", "", ExitUsage)
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()
	svc := NewAssetService(db)

	primarySet, primaryFiles, err := svc.ListPrimaryFilesByCopy(ctx, copyID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	backupLoc, err := svc.GetLocationByRootID(ctx, rootID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if backupLoc.ID == primarySet.StorageLocationID {
		return writeCLIError(stderr, asJSON, "BACKUP_SAME_STORAGE_LOCATION",
			"备份位置与主拷贝属于同一逻辑存储位置，拒绝登记为独立备份",
			"请将备份存放到独立的存储位置并分别登记 root_id", ExitValidation)
	}
	backupPhys, err := localfs.InspectDirPhysicalIdentity(dirPath)
	if err != nil {
		return writeCLIError(stderr, asJSON, "PHYSICAL_IDENTITY_FAILED", err.Error(), "确认备份目录存在且不含符号链接", ExitValidation)
	}
	primaryPhys := asset.ParsePhysicalIdentity(primarySet.PhysicalIdentity)
	if isAlias, reason := asset.PhysicalAliasReason(primaryPhys, asset.PhysicalIdentity{
		RealPath: backupPhys.RealPath,
		DevID:    backupPhys.DevID,
		DirIno:   backupPhys.DirIno,
		FileIDs:  backupPhys.FileIDs,
	}); isAlias {
		return writeCLIError(stderr, asJSON, "BACKUP_SAME_PHYSICAL_LOCATION",
			fmt.Sprintf("备份目录与主拷贝指向同一物理对象（%s），不能算作独立备份", reason),
			"请勿对同一目录、符号链接别名或硬链接副本登记为备份", ExitValidation)
	}
	backupPhysBytes, err := json.Marshal(backupPhys)
	if err != nil {
		return writeCLIError(stderr, asJSON, "JSON_ENCODE_ERROR", err.Error(), "", ExitRuntime)
	}
	backupFiles, err := scanAssetDirectoryReadOnly(dirPath)
	if err != nil {
		return writeCLIError(stderr, asJSON, "SCAN_FAILED", err.Error(), "", ExitValidation)
	}
	backupByRel := map[string]asset.AssetFile{}
	for _, f := range backupFiles {
		backupByRel[f.RelPath] = f
	}
	var mismatches []string
	for _, pf := range primaryFiles {
		bf, ok := backupByRel[pf.RelPath]
		if !ok {
			mismatches = append(mismatches, fmt.Sprintf("missing: %s", pf.RelPath))
			continue
		}
		if bf.SizeBytes != pf.SizeBytes || !strings.EqualFold(bf.SHA256, pf.SHA256) {
			mismatches = append(mismatches, fmt.Sprintf("hash_mismatch: %s", pf.RelPath))
		}
	}
	if len(mismatches) > 0 {
		return writeCLIError(stderr, asJSON, "BACKUP_VERIFY_FAILED",
			"备份目录与主拷贝 SHA-256 不一致，拒绝登记为已验证备份: "+strings.Join(mismatches, "; "),
			"请重新同步备份文件后重试", ExitValidation)
	}

	res, err := svc.RegisterBackup(ctx, RegisterBackupRequest{
		IdempotencyKey:   idemKey,
		DigitalCopyID:    copyID,
		RootID:           rootID,
		RelDir:           relDir,
		VerifyStatus:     asset.VerifyVerified,
		VerifyDetail:     fmt.Sprintf("matched %d primary files by SHA-256", len(primaryFiles)),
		PhysicalIdentity: string(backupPhysBytes),
		Files:            backupFiles,
		VerifyLogDetail:  map[string]any{"source": "backup_register", "matched_primary_files": len(primaryFiles)},
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, map[string]any{"file_set": res.Value, "replayed": res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已登记并验证备份文件集: file_set_id=%s（%d 个文件与主拷贝 SHA-256 完全一致）\n",
		res.Value.ID, len(backupFiles))
	return ExitOK
}

func runAssetVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("asset verify", stderr)
	var dataDir, dbPath, fileSetID, rootDir, idemKey string
	var decode, asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&fileSetID, "file-set", "", "asset_file_sets ID to verify")
	fs.StringVar(&rootDir, "root-dir", "", "physical root directory corresponding to this file set's storage location")
	fs.BoolVar(&decode, "decode", false, "also run full ffmpeg decode / flac -t verification on audio files")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	if strings.TrimSpace(rootDir) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--root-dir is required", "", ExitUsage)
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()
	svc := NewAssetService(db)
	fsRow, err := svc.GetFileSet(ctx, fileSetID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	files, err := svc.ListFilesByFileSet(ctx, fsRow.ID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	var runner *ffmpeg.Runner
	if decode {
		runner, err = ffmpeg.NewDefault()
		if err != nil {
			return writeCLIError(stderr, asJSON, "FFMPEG_UNAVAILABLE", err.Error(), "", ExitRuntime)
		}
	}

	albumDir := filepath.Join(rootDir, filepath.FromSlash(fsRow.RelDir))
	var problems []string
	failed := 0
	for _, f := range files {
		full := filepath.Join(albumDir, filepath.FromSlash(f.RelPath))
		st, serr := os.Lstat(full)
		if serr != nil || !st.Mode().IsRegular() {
			failed++
			problems = append(problems, "missing_or_irregular: "+f.RelPath)
			continue
		}
		sha, herr := localfs.HashFile(full)
		if herr != nil || st.Size() != f.SizeBytes || !strings.EqualFold(sha, f.SHA256) {
			failed++
			problems = append(problems, "hash_mismatch: "+f.RelPath)
			continue
		}
		if decode && f.FileRole == string(asset.FileRoleAudio) {
			if derr := runner.DecodeCheck(ctx, full); derr != nil {
				failed++
				problems = append(problems, "decode_failed: "+f.RelPath)
				continue
			}
			if strings.EqualFold(filepath.Ext(full), ".flac") {
				if ferr := ffmpeg.CheckFLAC(ctx, full); ferr != nil && !errors.Is(ferr, ffmpeg.ErrFLACUnavailable) {
					failed++
					problems = append(problems, "flac_t_failed: "+f.RelPath)
				}
			}
		}
	}
	passed := failed == 0
	summary := fmt.Sprintf("checked=%d failed=%d", len(files), failed)
	res, err := svc.RecordVerifyResult(ctx, idemKey, fsRow.ID, passed, len(files), failed, map[string]any{
		"decode_checked": decode,
		"problems":       problems,
	}, summary)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, map[string]any{
			"file_set_id": fsRow.ID,
			"result":      res.Value.Result,
			"checked":     len(files),
			"failed":      failed,
			"problems":    problems,
			"log_id":      res.Value.ID,
		})
		if !passed {
			return ExitValidation
		}
		return ExitOK
	}
	if passed {
		fmt.Fprintf(stdout, "校验通过: file_set=%s（已核验 %d 个文件，零异常）\n", fsRow.ID, len(files))
		return ExitOK
	}
	fmt.Fprintf(stdout, "校验失败: file_set=%s（%d/%d 个文件异常: %s）\n", fsRow.ID, failed, len(files), strings.Join(problems, "; "))
	return ExitValidation
}

func runAssetStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("asset status", stderr)
	var dataDir, dbPath, itemID string
	var onlyUnbacked, asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&itemID, "item", "", "optional collection_item ID filter")
	fs.BoolVar(&onlyUnbacked, "only-unbacked", false, "show only items not yet verified backed up")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()
	statuses, sum, err := NewAssetService(db).ComputeStatuses(ctx, itemID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if onlyUnbacked {
		filtered := make([]asset.ItemAssetStatus, 0, len(statuses))
		for _, s := range statuses {
			if s.BackupStatus != asset.BackupVerified {
				filtered = append(filtered, s)
			}
		}
		statuses = filtered
	}
	if asJSON {
		_ = writeJSON(stdout, map[string]any{"summary": sum, "items": statuses})
		return ExitOK
	}
	fmt.Fprintf(stdout, "数字资产与备份总览: 收藏 %d 件 ｜ 已抓轨 %d ｜ 已归档 %d ｜ 未登记文件 %d ｜ 可播 %d\n",
		sum.TotalItems, sum.Digitized, sum.Archived, sum.NotRecorded, sum.Playable)
	fmt.Fprintf(stdout, "备份状态: 已双位置验证备份 %d ｜ 有备份待验证 %d ｜ 仅单份拷贝 %d ｜ 校验失败 %d ｜ 无文件 %d\n",
		sum.VerifiedBackedUp, sum.BackedUpUnverified, sum.SingleCopyOnly, sum.AttentionRequired, sum.NoFiles)
	for _, s := range statuses {
		verifiedAt := s.LastVerifiedAt
		if verifiedAt == "" {
			verifiedAt = "未验证"
		}
		fmt.Fprintf(stdout, "- [%s] %s — %s ｜ 数字化=%s ｜ 备份=%s ｜ 文件一致性=%s ｜ 存储独立性=%s ｜ 上次验证=%s ｜ 位置=%d（已验证 %d）\n",
			s.Kind, s.ArtistDisplay, s.ReleaseTitle,
			digitizationCN(s.DigitizationStatus), backupCN(s.BackupStatus),
			consistencyCN(s.ConsistencyVerified), independenceCN(s.StorageIndependence), verifiedAt,
			s.DistinctLocations, s.VerifiedLocations)
	}
	return ExitOK
}

func marshalDirPhysicalIdentity(dir string) (string, error) {
	id, err := localfs.InspectDirPhysicalIdentity(dir)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(id)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func consistencyCN(ok bool) string {
	if ok {
		return "已核验"
	}
	return "未完成"
}

func independenceCN(status string) string {
	switch status {
	case asset.StorageIndependenceSamePhysicalAlias:
		return "同一物理别名（不可信）"
	case asset.StorageIndependenceSameFilesystemDevice:
		return "同一文件系统设备（未物理隔离）"
	case asset.StorageIndependenceDistinctDeviceUnconfirms:
		return "不同设备号（存储池独立性待人工确认）"
	default:
		return "未知"
	}
}

func digitizationCN(s asset.DigitizationStatus) string {
	switch s {
	case asset.DigitizationDigitized:
		return "已抓轨"
	case asset.DigitizationArchived:
		return "已归档"
	default:
		return "未登记文件"
	}
}

func backupCN(s asset.BackupStatus) string {
	switch s {
	case asset.BackupVerified:
		return "已双位置验证备份"
	case asset.BackupUnverified:
		return "有备份待验证"
	case asset.BackupSingleCopyOnly:
		return "仅单份拷贝"
	case asset.BackupAttentionRequired:
		return "校验失败需处理"
	default:
		return "无文件"
	}
}
