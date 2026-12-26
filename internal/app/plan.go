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

	"example.com/musiclib/internal/adapters/ffprobe"
	"example.com/musiclib/internal/adapters/localfs"
	"example.com/musiclib/internal/core"
	"example.com/musiclib/internal/storage"
)

// newProber is a seam for tests; production uses the real ffprobe adapter.
var newProber = func() (core.TagProber, error) { return ffprobe.NewDefault() }

// PlanOptions are the CLI flags for `musiclib plan` (R-003a).
type PlanOptions struct {
	Dir             string
	DBPath          string
	ArchiveRoot     string
	Template        string
	ChooseReleaseID string
	OutPath         string
	JSON            bool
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
	fs.StringVar(&o.Template, "template", "", "naming template override (default: "+core.DefaultNamingTemplate+")")
	fs.StringVar(&o.ChooseReleaseID, "choose-release", "", "explicitly choose a release candidate ID from the listed album-level candidates")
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
		if err := validatePlanOutPath(o.OutPath, o.Dir, o.DBPath); err != nil {
			return o, err
		}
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

// validatePlanOutPath protects user data: --out must be a new file outside the
// source album directory and must not be the catalog database (or a WAL
// companion of it). Existing files are never overwritten.
func validatePlanOutPath(outPath, albumDir, dbPath string) error {
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return fmt.Errorf("--out 路径无效: %v", err)
	}
	absDir, err := filepath.Abs(albumDir)
	if err != nil {
		return fmt.Errorf("--dir 路径无效: %v", err)
	}
	if absOut == absDir || pathWithin(absOut, absDir) {
		return fmt.Errorf("--out 不得写入源专辑目录（%s）", albumDir)
	}
	if dbPath != "" {
		absDB, err := filepath.Abs(dbPath)
		if err != nil {
			return fmt.Errorf("--db 路径无效: %v", err)
		}
		if absOut == absDB || absOut == absDB+"-wal" || absOut == absDB+"-shm" {
			return errors.New("--out 不得指向目录数据库或其 WAL 文件")
		}
	}
	if _, err := os.Lstat(absOut); err == nil {
		return fmt.Errorf("输出文件已存在（拒绝覆盖）: %s；请换一个 --out 路径", outPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("检查 --out 失败: %v", err)
	}
	return nil
}

// writeNewFileAtomic writes data to a NEW file at outPath without overwriting
// an existing path: it writes a temp file in the same directory and hard-links
// it into place (link fails with EEXIST if outPath appeared meanwhile).
func writeNewFileAtomic(outPath string, data []byte) error {
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absOut)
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
	if err := os.Link(tmpName, absOut); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("输出文件已存在（拒绝覆盖）: %s", outPath)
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

	in := core.ProposalInput{
		Album:           album,
		FileHashes:      hashes,
		ArchiveRoot:     opts.ArchiveRoot,
		ChooseReleaseID: opts.ChooseReleaseID,
		Options:         core.DefaultNamingOptions(),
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

	p, err := core.BuildProposal(ctx, in, catalog)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrInvalidTemplate), errors.Is(err, core.ErrInvalidChooseRelease):
			fmt.Fprintf(stderr, "参数错误: %v\n", err)
			return ExitUsage
		case errors.Is(err, core.ErrMissingFileHash):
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
		if err := writeNewFileAtomic(opts.OutPath, data); err != nil {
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
		fmt.Fprint(stdout, core.RenderPlanSummaryFor(p, opts.OutPath))
		if rootMissing {
			fmt.Fprintf(stdout, "\n注意: 归档根目录不存在或不是目录：%s（不会自动创建；apply 前需先创建该目录）\n", opts.ArchiveRoot)
		}
		if opts.OutPath != "" {
			fmt.Fprintf(stdout, "\n结构化提案已写入: %s\n", opts.OutPath)
		}
	}
	return ExitOK
}
