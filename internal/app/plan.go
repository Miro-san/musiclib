package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// newProber is a seam for tests; production uses the real ffprobe adapter.
var newProber = func() (core.TagProber, error) { return ffprobe.NewDefault() }

// PlanOptions are the CLI flags for `musiclib plan` (R-003a).
type PlanOptions struct {
	Dir               string
	DBPath            string
	ArchiveRoot       string
	Template          string
	ChooseReleaseID   string
	ChooseReason      string
	NewReleaseEdition bool
	PartialBatchNote  string
	OutPath           string
	JSON              bool

	// resolvedOut is the symlink-resolved absolute destination for OutPath
	// (real parent directory + base name), computed by validatePlanOutPath.
	resolvedOut string
}

// emptyCatalog is used when no catalog database is supplied: every lookup
// returns no existing matches (new_candidate behaviour), with no file access.
type emptyCatalog struct{}

func (emptyCatalog) LookupArtist(context.Context, string) (core.ArtistLookup, error) {
	return core.ArtistLookup{}, nil
}
func (emptyCatalog) LookupRelease(context.Context, string, string) (core.ReleaseLookup, error) {
	return core.ReleaseLookup{}, nil
}

func parsePlanFlags(args []string, stderr io.Writer) (PlanOptions, error) {
	var o PlanOptions
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.Dir, "dir", "", "album directory to scan (read-only)")
	fs.StringVar(&o.DBPath, "db", "", "existing cleanly-closed catalog SQLite database (read-only; omit for an empty catalog)")
	fs.StringVar(&o.ArchiveRoot, "archive-root", "", "archive root directory (used for conflict preview; never created)")
	fs.StringVar(&o.Template, "template", "", "naming template override (default: "+archive.DefaultNamingTemplate+")")
	fs.StringVar(&o.ChooseReleaseID, "choose-release", "", "explicitly choose a release candidate ID from the listed album-level candidates")
	fs.StringVar(&o.ChooseReason, "choose-reason", "", "reason for manual release choice (required when local year differs from chosen candidate)")
	fs.BoolVar(&o.NewReleaseEdition, "new-release", false, "explicitly create a new pending_confirmation edition even if catalog candidates exist")
	fs.StringVar(&o.PartialBatchNote, "partial-note", "", "explicit note for an intentional partial-disc or partial-track batch import")
	fs.StringVar(&o.OutPath, "out", "", "write the structured proposal JSON to this new file (never overwrites)")
	fs.BoolVar(&o.JSON, "json", false, "print proposal JSON (instead of the Chinese summary) to stdout")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if strings.TrimSpace(o.Dir) == "" {
		return o, errors.New("--dir is required")
	}
	if o.OutPath != "" {
		resolved, err := validatePlanOutPath(o.OutPath, o.Dir, o.DBPath)
		if err != nil {
			return o, err
		}
		o.resolvedOut = resolved
	}
	return o, nil
}

func pathWithin(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// resolveForContainment resolves path to its real filesystem location. If the
// final component does not exist yet, its parent directory is resolved via
// symlinks and the base name appended. Errors mean the location cannot be
// determined (callers treat that as fail-closed).
func resolveForContainment(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(real), nil
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(realParent, filepath.Base(abs)), nil
}

// resolveNewOutPath resolves --out to the real absolute path where a new file
// would actually be created: existing parent components (including symlinked
// directories) are resolved with EvalSymlinks. Existence/containment checks
// happen in validatePlanOutPath after symlink resolution.
func resolveNewOutPath(outPath string) (string, error) {
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return "", fmt.Errorf("--out 路径无效: %v", err)
	}
	absOut = filepath.Clean(absOut)
	parent := filepath.Dir(absOut)
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", fmt.Errorf("输出目录不存在或无法解析: %s（%v）", parent, err)
	}
	info, err := os.Stat(realParent)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("输出目录不存在或不是目录: %s", parent)
	}
	base := filepath.Base(absOut)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return "", fmt.Errorf("--out 路径无效: %s", outPath)
	}
	return filepath.Join(filepath.Clean(realParent), base), nil
}

// validatePlanOutPath protects user data even through symlinks: --out must be
// a new file outside the REAL source album directory and must not resolve to
// the catalog database (or a WAL companion of it) lexically or via symlinks.
// Existing files are never overwritten. It returns the symlink-resolved
// absolute destination that writeNewFileAtomic must use.
func validatePlanOutPath(outPath, albumDir, dbPath string) (string, error) {
	realOut, err := resolveNewOutPath(outPath)
	if err != nil {
		return "", err
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return "", fmt.Errorf("--out 路径无效: %v", err)
	}
	absOut = filepath.Clean(absOut)
	absDir, err := filepath.Abs(albumDir)
	if err != nil {
		return "", fmt.Errorf("--dir 路径无效: %v", err)
	}
	absDir = filepath.Clean(absDir)
	realDir := absDir
	if rd, rerr := resolveForContainment(absDir); rerr == nil {
		realDir = rd
	}
	if pathWithin(absOut, absDir) || absOut == absDir || pathWithin(realOut, realDir) || realOut == realDir {
		return "", fmt.Errorf("--out 不得写入源专辑目录（%s）", albumDir)
	}
	if dbPath != "" {
		absDB, err := filepath.Abs(dbPath)
		if err != nil {
			return "", fmt.Errorf("--db 路径无效: %v", err)
		}
		absDB = filepath.Clean(absDB)
		realDB := absDB
		if rdb, rerr := resolveForContainment(absDB); rerr == nil {
			realDB = rdb
		}
		forbidden := map[string]bool{
			absDB: true, absDB + "-wal": true, absDB + "-shm": true,
			realDB: true, realDB + "-wal": true, realDB + "-shm": true,
		}
		if forbidden[absOut] || forbidden[realOut] {
			return "", errors.New("--out 不得指向目录数据库或其 WAL 文件")
		}
	}
	for _, candidate := range []string{absOut, realOut} {
		if _, err := os.Lstat(candidate); err == nil {
			return "", fmt.Errorf("输出文件已存在（拒绝覆盖）: %s；请换一个 --out 路径", outPath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("检查 --out 失败: %v", err)
		}
	}
	return realOut, nil
}

// writeNewFileAtomic writes data to a NEW file at resolvedOut (an absolute,
// symlink-resolved destination returned by validatePlanOutPath) without
// overwriting anything: it writes a temp file in the resolved parent directory
// and hard-links it into place (link fails with EEXIST if the target appeared
// meanwhile).
func writeNewFileAtomic(resolvedOut string, data []byte) error {
	if !filepath.IsAbs(resolvedOut) {
		return errors.New("内部错误: 输出路径未解析为绝对路径")
	}
	if _, err := os.Lstat(resolvedOut); err == nil {
		return fmt.Errorf("输出文件已存在（拒绝覆盖）: %s", resolvedOut)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(resolvedOut)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("输出目录不存在: %s", dir)
	}
	tmp, err := os.CreateTemp(dir, ".musiclib-proposal-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	keepTemp := true
	defer func() {
		if keepTemp {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmpName, resolvedOut); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("输出文件已存在（拒绝覆盖）: %s", resolvedOut)
		}
		return err
	}
	keepTemp = false
	_ = os.Remove(tmpName)
	return nil
}

// RunPlan implements `musiclib plan`. Exit codes: 0 proposal generated (even
// with pending items), 2 usage/config error, 5 runtime/IO error.
func RunPlan(args []string, stdout, stderr io.Writer) int {
	stdout = nonNil(stdout)
	stderr = nonNil(stderr)
	opts, err := parsePlanFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		fmt.Fprintf(stderr, "参数错误: %v\n用法: musiclib plan --dir <专辑目录> [--db <已有目录库>] [--archive-root <目录>] [--template <模板>] [--choose-release <候选ID>] [--out <提案.json>] [--json]\n", err)
		return ExitUsage
	}
	ctx := context.Background()

	prober, err := newProber()
	if err != nil {
		fmt.Fprintf(stderr, "环境错误: %v（plan 需要只读探测工具 ffprobe；可设置 MUSICLIB_FFPROBE）\n", err)
		return ExitRuntime
	}

	var catalog core.CatalogReader = emptyCatalog{}
	if opts.DBPath != "" {
		db, err := storage.OpenReadOnly(ctx, opts.DBPath)
		if err != nil {
			fmt.Fprintf(stderr, "环境错误: %v\n", err)
			return ExitRuntime
		}
		defer db.Close()
		catalog = storage.NewCatalog(db)
	}

	album, err := localfs.ScanAlbum(ctx, opts.Dir, prober)
	if err != nil {
		fmt.Fprintf(stderr, "扫描失败: %v\n", err)
		return ExitRuntime
	}
	hashes, err := localfs.HashAlbumFiles(album)
	if err != nil {
		fmt.Fprintf(stderr, "哈希计算失败: %v\n", err)
		return ExitRuntime
	}

	in := archive.ProposalInput{
		Album:             album,
		FileHashes:        hashes,
		ArchiveRoot:       opts.ArchiveRoot,
		ChooseReleaseID:   opts.ChooseReleaseID,
		ChooseReason:      opts.ChooseReason,
		NewReleaseEdition: opts.NewReleaseEdition,
		PartialBatchNote:  opts.PartialBatchNote,
		Options:           archive.DefaultNamingOptions(),
	}
	if opts.Template != "" {
		in.Options.Template = opts.Template
	}
	rootMissing := false
	if opts.ArchiveRoot != "" {
		entries, err := localfs.ListArchiveEntries(opts.ArchiveRoot)
		switch {
		case err == nil:
			in.ExistingTargets = entries
		case errors.Is(err, localfs.ErrArchiveRootMissing) || errors.Is(err, localfs.ErrArchiveRootNotDir):
			rootMissing = true
		default:
			fmt.Fprintf(stderr, "归档根目录检查失败: %v\n", err)
			return ExitRuntime
		}
	}

	p, err := archive.BuildProposal(ctx, in, catalog)
	if err != nil {
		switch {
		case errors.Is(err, archive.ErrInvalidTemplate), errors.Is(err, archive.ErrInvalidChooseRelease):
			fmt.Fprintf(stderr, "参数错误: %v\n", err)
			return ExitUsage
		case errors.Is(err, archive.ErrMissingFileHash):
			fmt.Fprintf(stderr, "环境错误: %v\n", err)
			return ExitRuntime
		default:
			fmt.Fprintf(stderr, "生成提案失败: %v\n", err)
			return ExitRuntime
		}
	}

	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "序列化提案失败: %v\n", err)
		return ExitRuntime
	}
	data = append(data, '\n')
	if opts.OutPath != "" {
		if err := writeNewFileAtomic(opts.resolvedOut, data); err != nil {
			fmt.Fprintf(stderr, "写入提案文件失败: %v\n", err)
			return ExitRuntime
		}
	}
	if rootMissing {
		fmt.Fprintf(stderr, "注意: 归档根目录不存在或不是目录：%s（不会自动创建；apply 前需先创建该目录）\n", opts.ArchiveRoot)
	}
	if opts.JSON {
		_, _ = stdout.Write(data)
	} else {
		fmt.Fprint(stdout, RenderPlanSummaryFor(p, opts.OutPath))
		if rootMissing {
			fmt.Fprintf(stdout, "\n注意: 归档根目录不存在或不是目录：%s（不会自动创建；apply 前需先创建该目录）\n", opts.ArchiveRoot)
		}
		if opts.OutPath != "" {
			fmt.Fprintf(stdout, "\n结构化提案已写入: %s\n", opts.OutPath)
		}
	}
	return ExitOK
}
