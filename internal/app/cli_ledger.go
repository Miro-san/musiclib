package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func openExistingLedgerDB(ctx context.Context, dbPath string) (*sql.DB, error) {
	p := strings.TrimSpace(dbPath)
	if p == "" {
		return nil, fmt.Errorf("%w: --db is required", core.ErrInvalidInput)
	}
	info, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("database %q does not exist; run `musiclib init --db %s` first", p, p)
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: --db %q is a directory", core.ErrInvalidInput, p)
	}
	return storage.OpenNoMigrate(ctx, p)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) (bool, error) {
	if err := fs.Parse(args); err != nil {
		return errors.Is(err, flag.ErrHelp), err
	}
	if fs.NArg() > 0 {
		return false, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	return false, nil
}

// RunInit implements `musiclib init [--data-dir <dir>] [--db <path>] [--with-backup] [--json]`.
func RunInit(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("init", stderr)
	var dataDir, dbPath string
	var withBackup, asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR; creates 6 standard subdirectories)")
	fs.StringVar(&dbPath, "db", "", "path to the SQLite ledger database (defaults to <data-dir>/ledger.db; parent directory must exist when --data-dir is omitted)")
	fs.BoolVar(&withBackup, "with-backup", false, "create a verified pre-migration backup in <db dir>/backups/ (must exist)")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib init [--data-dir <dir>] [--db <路径>] [--with-backup] [--json]", ExitUsage)
	}
	explicitDB := strings.TrimSpace(dbPath)
	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "用法: musiclib init [--data-dir <dir>] [--db <路径>] [--with-backup] [--json]", ExitUsage)
	}
	dbPath = resolvedDB
	if dbPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db or --data-dir is required", "用法: musiclib init [--data-dir <dir>] [--db <路径>] [--with-backup] [--json]", ExitUsage)
	}
	if hasDataDir {
		if err := scaffoldDataDir(layout); err != nil {
			return writeCLIError(stderr, asJSON, "DATA_DIR_ERROR", err.Error(), "请确认 --data-dir 路径可写且未指向普通文件", ExitRuntime)
		}
	}
	if explicitDB != "" || !hasDataDir {
		parent := filepath.Dir(dbPath)
		if info, err := os.Stat(parent); err != nil || !info.IsDir() {
			return writeCLIError(stderr, asJSON, "PARENT_DIR_MISSING", fmt.Sprintf("父目录不存在或不是目录: %s", parent), "请先创建数据库所在目录", ExitRuntime)
		}
	}
	_, statErr := os.Stat(dbPath)
	created := errors.Is(statErr, os.ErrNotExist)

	ctx := context.Background()
	var (
		db *sql.DB
	)
	if withBackup {
		db, err = storage.OpenWithBackup(ctx, dbPath)
	} else {
		db, err = storage.OpenForInit(ctx, dbPath)
	}
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	ver, err := storage.SchemaVersion(ctx, db)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	res := struct {
		DBPath        string `json:"db_path"`
		Created       bool   `json:"created"`
		SchemaVersion int    `json:"schema_version"`
		WithBackup    bool   `json:"with_backup"`
	}{DBPath: dbPath, Created: created, SchemaVersion: ver, WithBackup: withBackup}
	if asJSON {
		_ = writeJSON(stdout, res)
		return ExitOK
	}
	action := "已打开/升级"
	if created {
		action = "已初始化"
	}
	fmt.Fprintf(stdout, "%s账本数据库: %s（schema_version=%d）\n", action, dbPath, ver)
	return ExitOK
}

// RunArtist implements `musiclib artist add|update|alias|display-name|list`.
func RunArtist(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing artist subcommand", "用法: musiclib artist add|update|alias|display-name|list ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		return runArtistAdd(args[1:], stdout, stderr)
	case "update":
		return runArtistUpdate(args[1:], stdout, stderr)
	case "alias":
		return runArtistAlias(args[1:], stdout, stderr)
	case "display-name":
		return runArtistDisplayName(args[1:], stdout, stderr)
	case "list":
		return runArtistList(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown artist subcommand %q", args[0]), "用法: musiclib artist add|update|alias|display-name|list ...", ExitUsage)
	}
}

func runArtistAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist add", stderr)
	var dataDir, dbPath, name, disamb, notes, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&name, "name", "", "artist canonical name")
	fs.StringVar(&disamb, "disambiguation", "", "optional disambiguation note")
	fs.StringVar(&notes, "notes", "", "optional notes")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib artist add --db <库> --name <规范名> [--disambiguation <备注>] [--idempotency-key <key>] [--json]", ExitUsage)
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

	res, err := NewLedgerService(db).CreateArtist(ctx, CreateArtistRequest{
		IdempotencyKey: idemKey,
		CanonicalName:  name,
		Disambiguation: disamb,
		Notes:          notes,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Artist   core.Artist `json:"artist"`
			Replayed bool        `json:"replayed"`
		}{Artist: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	replay := ""
	if res.Replayed {
		replay = "（重放）"
	}
	fmt.Fprintf(stdout, "已创建音乐人%s: %s  id=%s\n", replay, res.Value.CanonicalName, res.Value.ID)
	return ExitOK
}

func runArtistUpdate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist update", stderr)
	var dataDir, dbPath, artistID, name, disamb, notes, idemKey string
	var expectedVer int
	var asJSON bool
	setFlags := map[string]bool{}
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&artistID, "id", "", "artist ID")
	fs.StringVar(&name, "name", "", "updated canonical name")
	fs.StringVar(&disamb, "disambiguation", "", "updated disambiguation note")
	fs.StringVar(&notes, "notes", "", "updated notes")
	fs.IntVar(&expectedVer, "expected-version", 0, "optional optimistic lock version")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib artist update --db <库> --id <ID> [--name <规范名>] [--disambiguation <备注>] [--notes <备注>] [--expected-version N] [--json]", ExitUsage)
	}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}

	in := core.UpdateArtistInput{ArtistID: artistID}
	if setFlags["expected-version"] {
		in.ExpectedVersion = &expectedVer
	}
	if setFlags["name"] {
		in.CanonicalName = &name
	}
	if setFlags["disambiguation"] {
		in.Disambiguation = &disamb
	}
	if setFlags["notes"] {
		in.Notes = &notes
	}

	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	res, err := NewLedgerService(db).UpdateArtist(ctx, UpdateArtistRequest{IdempotencyKey: idemKey, Input: in})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Artist   core.Artist `json:"artist"`
			Replayed bool        `json:"replayed"`
		}{Artist: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已更新音乐人: %s  id=%s  version=%d（发行物原文署名与个人显示名保持不变）\n",
		res.Value.CanonicalName, res.Value.ID, res.Value.Version)
	return ExitOK
}

func runArtistAlias(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist alias", stderr)
	var dataDir, dbPath, artistID, alias, kind, locale, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&artistID, "artist", "", "artist ID")
	fs.StringVar(&alias, "alias", "", "alias text")
	fs.StringVar(&kind, "kind", "", "alias kind (alternate|transliteration|source_credit|personal|misspelling)")
	fs.StringVar(&locale, "locale", "", "optional locale")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib artist alias --db <库> --artist <ID> --alias <别名> [--kind <类型>] [--json]", ExitUsage)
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

	res, err := NewLedgerService(db).AddAlias(ctx, AddAliasRequest{
		IdempotencyKey: idemKey,
		ArtistID:       artistID,
		Alias:          alias,
		Kind:           core.AliasKind(kind),
		Locale:         locale,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Alias    core.ArtistAlias `json:"alias"`
			Replayed bool             `json:"replayed"`
		}{Alias: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已添加别名: %s (%s) → artist=%s\n", res.Value.Alias, res.Value.Kind, res.Value.ArtistID)
	return ExitOK
}

func runArtistDisplayName(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist display-name", stderr)
	var dataDir, dbPath, artistID, value, reason, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&artistID, "artist", "", "artist ID")
	fs.StringVar(&value, "value", "", "personal display name")
	fs.StringVar(&reason, "reason", "", "optional reason")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib artist display-name --db <库> --artist <ID> --value <显示名> [--reason <理由>] [--json]", ExitUsage)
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

	res, err := NewLedgerService(db).SetDisplayName(ctx, SetDisplayNameRequest{
		IdempotencyKey: idemKey,
		ArtistID:       artistID,
		DisplayName:    value,
		Reason:         reason,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Preference core.DisplayPreference `json:"preference"`
			Replayed   bool                   `json:"replayed"`
		}{Preference: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已设置显示名: artist=%s → %s（原规范名与发行署名保留不变）\n", res.Value.EntityID, res.Value.Value)
	return ExitOK
}

func runArtistList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist list", stderr)
	var dataDir, dbPath, query string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&query, "query", "", "exact canonical name or alias filter")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib artist list --db <库> [--query <名称>] [--json]", ExitUsage)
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

	artists, err := NewLedgerService(db).FindArtists(ctx, query)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Artists []core.Artist `json:"artists"`
		}{Artists: artists})
		return ExitOK
	}
	if len(artists) == 0 {
		fmt.Fprintln(stdout, "（无匹配音乐人）")
		return ExitOK
	}
	for _, a := range artists {
		dn := ""
		if a.DisplayName != "" {
			dn = " ｜ 显示名: " + a.DisplayName
		}
		fmt.Fprintf(stdout, "- %s  id=%s%s\n", a.CanonicalName, a.ID, dn)
	}
	return ExitOK
}

// RunRelease implements `musiclib release add|update|confirm|list|show`.
func RunRelease(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing release subcommand", "用法: musiclib release add|update|confirm|list|show ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		return runReleaseAdd(args[1:], stdout, stderr)
	case "update":
		return runReleaseUpdate(args[1:], stdout, stderr)
	case "confirm":
		return runReleaseConfirm(args[1:], stdout, stderr)
	case "list":
		return runReleaseList(args[1:], stdout, stderr)
	case "show":
		return runReleaseShow(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown release subcommand %q", args[0]), "用法: musiclib release add|update|confirm|list|show ...", ExitUsage)
	}
}

func runReleaseAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release add", stderr)
	var dataDir, dbPath, title, label, catalogNo, barcode, yearStr, yearPrec, dateText, country, format, notes string
	var artistID, creditedName, role, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&title, "title", "", "release title")
	fs.StringVar(&artistID, "artist", "", "optional main artist ID")
	fs.StringVar(&creditedName, "credited-name", "", "original credited name on release (defaults to artist canonical name)")
	fs.StringVar(&role, "role", "main", "artist role (main|featured|producer|composer|conductor|ensemble|other)")
	fs.StringVar(&label, "label", "", "record label")
	fs.StringVar(&catalogNo, "catalog-number", "", "catalog number")
	fs.StringVar(&barcode, "barcode", "", "barcode evidence")
	fs.StringVar(&yearStr, "year", "", "release year (1000..2100)")
	fs.StringVar(&yearPrec, "year-precision", "", "year precision (exact|circa|decade|unknown)")
	fs.StringVar(&dateText, "date-text", "", "original release date text")
	fs.StringVar(&country, "country", "", "release country")
	fs.StringVar(&format, "format", "", "release format (e.g. CD, LP, Digital)")
	fs.StringVar(&notes, "notes", "", "optional notes")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib release add --db <库> --title <标题> [--artist <ID>] [--year <年份>] [--json]", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	var yearPtr *int
	if strings.TrimSpace(yearStr) != "" {
		y, err := strconv.Atoi(strings.TrimSpace(yearStr))
		if err != nil {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", fmt.Sprintf("invalid --year %q", yearStr), "年份必须为整数", ExitUsage)
		}
		yearPtr = &y
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	svc := NewLedgerService(db)
	var credits []core.CreateReleaseArtistInput
	if strings.TrimSpace(artistID) != "" {
		cn := strings.TrimSpace(creditedName)
		if cn == "" {
			a, err := svc.GetArtist(ctx, artistID)
			if err != nil {
				return mapLedgerError(stderr, asJSON, err)
			}
			cn = a.CanonicalName
		}
		credits = append(credits, core.CreateReleaseArtistInput{
			ArtistID:     strings.TrimSpace(artistID),
			Position:     1,
			Role:         core.ArtistRole(strings.TrimSpace(role)),
			CreditedName: cn,
		})
	}
	res, err := svc.CreateRelease(ctx, CreateReleaseRequest{
		IdempotencyKey: idemKey,
		Input: core.CreateReleaseInput{
			Title:           title,
			Label:           label,
			CatalogNumber:   catalogNo,
			Barcode:         barcode,
			ReleaseYear:     yearPtr,
			YearPrecision:   core.YearPrecision(strings.TrimSpace(yearPrec)),
			ReleaseDateText: dateText,
			Country:         country,
			Format:          format,
			Notes:           notes,
			Artists:         credits,
		},
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Release  core.Release `json:"release"`
			Replayed bool         `json:"replayed"`
		}{Release: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已创建发行版本（待确认 pending_confirmation）: %s  id=%s\n", res.Value.Title, res.Value.ID)
	return ExitOK
}

func runReleaseUpdate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release update", stderr)
	var dataDir, dbPath, releaseID, title, label, catalogNo, barcode, yearStr, yearPrec, dateText, country, format, notes string
	var reason, decidedBy, idemKey string
	var expectedVer int
	var clearYear, asJSON bool
	setFlags := map[string]bool{}
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&releaseID, "id", "", "release ID")
	fs.StringVar(&title, "title", "", "updated release title")
	fs.StringVar(&label, "label", "", "updated record label")
	fs.StringVar(&catalogNo, "catalog-number", "", "updated catalog number")
	fs.StringVar(&barcode, "barcode", "", "updated barcode evidence")
	fs.StringVar(&yearStr, "year", "", "updated release year (1000..2100)")
	fs.BoolVar(&clearYear, "clear-year", false, "clear release year")
	fs.StringVar(&yearPrec, "year-precision", "", "updated year precision (exact|circa|decade|unknown)")
	fs.StringVar(&dateText, "date-text", "", "updated release date text")
	fs.StringVar(&country, "country", "", "updated release country")
	fs.StringVar(&format, "format", "", "updated release format")
	fs.StringVar(&notes, "notes", "", "updated notes")
	fs.StringVar(&reason, "reason", "", "audit reason (required when editing identity fields of a confirmed release)")
	fs.StringVar(&decidedBy, "decided-by", "owner", "actor amending the release")
	fs.IntVar(&expectedVer, "expected-version", 0, "optional optimistic lock version")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib release update --db <库> --id <ID> [--title <标题>] [--year <年份>] [--reason <理由>] [--expected-version N] [--json]", ExitUsage)
	}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}

	in := core.UpdateReleaseInput{
		ReleaseID: releaseID,
		ClearYear: clearYear,
		Reason:    reason,
		DecidedBy: decidedBy,
	}
	if setFlags["expected-version"] {
		in.ExpectedVersion = &expectedVer
	}
	if setFlags["title"] {
		in.Title = &title
	}
	if setFlags["label"] {
		in.Label = &label
	}
	if setFlags["catalog-number"] {
		in.CatalogNumber = &catalogNo
	}
	if setFlags["barcode"] {
		in.Barcode = &barcode
	}
	if setFlags["year"] {
		y, err := strconv.Atoi(strings.TrimSpace(yearStr))
		if err != nil {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", fmt.Sprintf("invalid --year %q", yearStr), "年份必须为整数", ExitUsage)
		}
		in.ReleaseYear = &y
	}
	if setFlags["year-precision"] {
		p := core.YearPrecision(strings.TrimSpace(yearPrec))
		in.YearPrecision = &p
	}
	if setFlags["date-text"] {
		in.ReleaseDateText = &dateText
	}
	if setFlags["country"] {
		in.Country = &country
	}
	if setFlags["format"] {
		in.Format = &format
	}
	if setFlags["notes"] {
		in.Notes = &notes
	}

	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	res, err := NewLedgerService(db).UpdateRelease(ctx, UpdateReleaseRequest{IdempotencyKey: idemKey, Input: in})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Release  core.Release         `json:"release"`
			Decision *core.LedgerDecision `json:"decision,omitempty"`
			Replayed bool                 `json:"replayed"`
		}{Release: res.Value.Release, Decision: res.Value.Decision, Replayed: res.Replayed})
		return ExitOK
	}
	auditNote := ""
	if res.Value.Decision != nil {
		auditNote = fmt.Sprintf("（已记录审计 decision=%s）", res.Value.Decision.ID)
	}
	fmt.Fprintf(stdout, "已更新发行版本: %s  id=%s  version=%d%s\n",
		res.Value.Release.Title, res.Value.Release.ID, res.Value.Release.Version, auditNote)
	return ExitOK
}

func runReleaseConfirm(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release confirm", stderr)
	var dataDir, dbPath, releaseID, reason, evidence, decidedBy, idemKey string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&releaseID, "release", "", "release ID to confirm")
	fs.StringVar(&reason, "reason", "", "explicit confirmation reason")
	fs.StringVar(&evidence, "evidence", "", "JSON object describing confirmation evidence")
	fs.StringVar(&decidedBy, "decided-by", "owner", "actor confirming the release")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib release confirm --db <库> --release <ID> --reason <理由> --evidence <JSON对象> [--json]", ExitUsage)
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

	res, err := NewLedgerService(db).ConfirmRelease(ctx, ConfirmReleaseRequest{
		IdempotencyKey: idemKey,
		ReleaseID:      releaseID,
		Reason:         reason,
		EvidenceJSON:   evidence,
		DecidedBy:      decidedBy,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Release  core.Release        `json:"release"`
			Decision core.LedgerDecision `json:"decision"`
			Replayed bool                `json:"replayed"`
		}{Release: res.Value.Release, Decision: res.Value.Decision, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已确认发行版本: %s  id=%s（审计 decision=%s）\n", res.Value.Release.Title, res.Value.Release.ID, res.Value.Decision.ID)
	return ExitOK
}

func runReleaseList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release list", stderr)
	var dataDir, dbPath, title, artistID, barcode, catNo, status string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&title, "title", "", "exact title filter")
	fs.StringVar(&artistID, "artist", "", "artist ID filter")
	fs.StringVar(&barcode, "barcode", "", "barcode filter")
	fs.StringVar(&catNo, "catalog-number", "", "catalog number filter")
	fs.StringVar(&status, "status", "", "status filter (confirmed|pending_confirmation)")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib release list --db <库> [--title <标题>] [--status <状态>] [--json]", ExitUsage)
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

	rels, err := NewLedgerService(db).FindReleaseCandidates(ctx, storage.ReleaseFilter{
		Title:         title,
		ArtistID:      artistID,
		Barcode:       barcode,
		CatalogNumber: catNo,
		Status:        core.ReleaseStatus(strings.TrimSpace(status)),
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Releases []core.Release `json:"releases"`
		}{Releases: rels})
		return ExitOK
	}
	if len(rels) == 0 {
		fmt.Fprintln(stdout, "（无匹配发行版本）")
		return ExitOK
	}
	for _, r := range rels {
		yr := "未知"
		if r.ReleaseYear != nil {
			yr = strconv.Itoa(*r.ReleaseYear)
		}
		fmt.Fprintf(stdout, "- %s (%s) [%s]  id=%s\n", r.Title, yr, r.Status, r.ID)
	}
	return ExitOK
}

func runReleaseShow(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release show", stderr)
	var dataDir, dbPath, id string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&id, "id", "", "release ID")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib release show --db <库> --id <ID> [--json]", ExitUsage)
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

	rel, err := NewLedgerService(db).GetRelease(ctx, id)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, rel)
		return ExitOK
	}
	yr := "未知"
	if rel.ReleaseYear != nil {
		yr = strconv.Itoa(*rel.ReleaseYear)
	}
	fmt.Fprintf(stdout, "发行版本: %s  id=%s\n状态: %s ｜ 年份: %s（%s）\n", rel.Title, rel.ID, rel.Status, yr, rel.YearPrecision)
	if rel.Barcode != "" {
		fmt.Fprintf(stdout, "条码: %s\n", rel.Barcode)
	}
	for _, a := range rel.Artists {
		fmt.Fprintf(stdout, "  [%d] %s (%s) artist_id=%s\n", a.Position, a.CreditedName, a.Role, a.ArtistID)
	}
	return ExitOK
}

// RunCollection implements `musiclib collection add|update|revoke|list|show|pending-rip`.
func RunCollection(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing collection subcommand", "用法: musiclib collection add|update|revoke|list|show|pending-rip ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		return runCollectionAdd(args[1:], stdout, stderr)
	case "update":
		return runCollectionUpdate(args[1:], stdout, stderr)
	case "revoke":
		return runCollectionRevoke(args[1:], stdout, stderr)
	case "list":
		return runCollectionList(args[1:], stdout, stderr)
	case "show":
		return runCollectionShow(args[1:], stdout, stderr)
	case "pending-rip":
		return runCollectionPendingRip(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown collection subcommand %q", args[0]), "用法: musiclib collection add|update|revoke|list|show|pending-rip ...", ExitUsage)
	}
}

func runCollectionAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection add", stderr)
	var dataDir, dbPath, releaseID, kind, channel, acquiredOn, priceStr, currency, condition, shelf, notes string
	var reason, evidence, decidedBy, idemKey string
	var anotherCopy, asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&releaseID, "release", "", "release ID")
	fs.StringVar(&kind, "kind", "", "collection kind (physical|digital)")
	fs.BoolVar(&anotherCopy, "another-copy", false, "explicitly claim another independent copy of the same release and kind")
	fs.StringVar(&channel, "channel", "", "acquisition channel")
	fs.StringVar(&acquiredOn, "acquired-on", "", "acquisition date text")
	fs.StringVar(&priceStr, "price-cents", "", "price in cents (>= 0)")
	fs.StringVar(&currency, "currency", "", "currency code")
	fs.StringVar(&condition, "condition", "", "physical condition")
	fs.StringVar(&shelf, "shelf-location", "", "physical shelf location")
	fs.StringVar(&notes, "notes", "", "optional notes")
	fs.StringVar(&reason, "reason", "cli: owner explicit add", "reason recorded in append-only audit")
	fs.StringVar(&evidence, "evidence", "", "optional JSON object evidence")
	fs.StringVar(&decidedBy, "decided-by", "owner", "actor claiming ownership")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection add --db <库> --release <ID> --kind physical|digital [--another-copy] [--json]", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	var pricePtr *int64
	if strings.TrimSpace(priceStr) != "" {
		p, err := strconv.ParseInt(strings.TrimSpace(priceStr), 10, 64)
		if err != nil {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", fmt.Sprintf("invalid --price-cents %q", priceStr), "价格必须为整数分", ExitUsage)
		}
		pricePtr = &p
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	res, err := NewLedgerService(db).AddItem(ctx, AddItemRequest{
		IdempotencyKey: idemKey,
		Input: core.AddItemInput{
			ReleaseID:          releaseID,
			Kind:               core.CollectionKind(strings.TrimSpace(kind)),
			AdditionalCopy:     anotherCopy,
			AcquisitionChannel: channel,
			AcquiredOn:         acquiredOn,
			PriceCents:         pricePtr,
			Currency:           currency,
			Condition:          condition,
			ShelfLocation:      shelf,
			Notes:              notes,
			Reason:             reason,
			EvidenceJSON:       evidence,
			DecidedBy:          decidedBy,
		},
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			storage.AddItemResult
			Replayed bool `json:"replayed"`
		}{AddItemResult: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	replay := ""
	if res.Replayed {
		replay = "（重放）"
	}
	fmt.Fprintf(stdout, "已登记收藏%s: id=%s  release=%s  kind=%s  第 %d 份（仅登记拥有事实，未复制文件/未改标签）\n",
		replay, res.Value.Item.ID, res.Value.Item.ReleaseID, res.Value.Item.Kind, res.Value.ClaimOrdinal)
	return ExitOK
}

func runCollectionUpdate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection update", stderr)
	var dataDir, dbPath, itemID, channel, acquiredOn, priceStr, currency, condition, shelf, notes, idemKey string
	var expectedVer int
	var clearPrice, asJSON bool
	setFlags := map[string]bool{}
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&itemID, "id", "", "collection item ID")
	fs.IntVar(&expectedVer, "expected-version", 0, "optional optimistic lock version")
	fs.StringVar(&channel, "channel", "", "acquisition channel")
	fs.StringVar(&acquiredOn, "acquired-on", "", "acquisition date text")
	fs.StringVar(&priceStr, "price-cents", "", "price in cents (>= 0)")
	fs.BoolVar(&clearPrice, "clear-price", false, "clear price")
	fs.StringVar(&currency, "currency", "", "currency code")
	fs.StringVar(&condition, "condition", "", "physical condition")
	fs.StringVar(&shelf, "shelf-location", "", "physical shelf location")
	fs.StringVar(&notes, "notes", "", "notes")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection update --db <库> --id <ID> [--shelf-location <位置>] [--notes <备注>] [--json]", ExitUsage)
	}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}

	in := core.UpdateItemInput{ItemID: itemID, ClearPrice: clearPrice}
	if setFlags["expected-version"] {
		in.ExpectedVersion = &expectedVer
	}
	if setFlags["channel"] {
		in.AcquisitionChannel = &channel
	}
	if setFlags["acquired-on"] {
		in.AcquiredOn = &acquiredOn
	}
	if setFlags["price-cents"] {
		p, err := strconv.ParseInt(strings.TrimSpace(priceStr), 10, 64)
		if err != nil {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", fmt.Sprintf("invalid --price-cents %q", priceStr), "价格必须为整数分", ExitUsage)
		}
		in.PriceCents = &p
	}
	if setFlags["currency"] {
		in.Currency = &currency
	}
	if setFlags["condition"] {
		in.Condition = &condition
	}
	if setFlags["shelf-location"] {
		in.ShelfLocation = &shelf
	}
	if setFlags["notes"] {
		in.Notes = &notes
	}

	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	res, err := NewLedgerService(db).UpdateItem(ctx, UpdateItemRequest{IdempotencyKey: idemKey, Input: in})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			Item     core.CollectionItem `json:"item"`
			Replayed bool                `json:"replayed"`
		}{Item: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已更新收藏项: id=%s  version=%d（kind 与 release_id 不可变）\n", res.Value.ID, res.Value.Version)
	return ExitOK
}

func runCollectionRevoke(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection revoke", stderr)
	var dataDir, dbPath, itemID, reason, evidence, decidedBy, idemKey string
	var expectedVer int
	var asJSON bool
	setFlags := map[string]bool{}
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&itemID, "id", "", "collection item ID")
	fs.StringVar(&reason, "reason", "", "explicit reason for revoking this collection item")
	fs.StringVar(&evidence, "evidence", "", "optional JSON object evidence")
	fs.StringVar(&decidedBy, "decided-by", "owner", "actor revoking the item")
	fs.IntVar(&expectedVer, "expected-version", 0, "optional optimistic lock version")
	fs.StringVar(&idemKey, "idempotency-key", "", "optional idempotency key")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection revoke --db <库> --id <ID> --reason <理由> [--expected-version N] [--json]", ExitUsage)
	}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}

	in := core.RevokeItemInput{
		ItemID:       itemID,
		Reason:       reason,
		EvidenceJSON: evidence,
		DecidedBy:    decidedBy,
	}
	if setFlags["expected-version"] {
		in.ExpectedVersion = &expectedVer
	}

	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	res, err := NewLedgerService(db).RevokeItem(ctx, RevokeItemRequest{IdempotencyKey: idemKey, Input: in})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if !res.Replayed {
		if ver, verr := storage.SchemaVersion(ctx, db); verr == nil && ver >= 8 {
			if _, rerr := storage.NewGalleryStore(db).RebuildSearchIndex(ctx); rerr != nil {
				fmt.Fprintf(stderr, "警告: 收藏已撤销，但自动刷新 FTS5 搜索索引失败（可手动运行 `musiclib gallery search-reindex`）: %v\n", rerr)
			}
		}
	}
	if asJSON {
		_ = writeJSON(stdout, struct {
			storage.RevokeItemResult
			Replayed bool `json:"replayed"`
		}{RevokeItemResult: res.Value, Replayed: res.Replayed})
		return ExitOK
	}
	fmt.Fprintf(stdout, "已撤销收藏项: id=%s  status=%s（审计 decision=%s；记录保留不物理删除）\n",
		res.Value.Item.ID, res.Value.Item.Status, res.Value.Decision.ID)
	return ExitOK
}

func runCollectionList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection list", stderr)
	var dataDir, dbPath, kind, status, releaseID, releaseStatus, artistID, query, cursor string
	var limit int
	var includeRevoked, asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&kind, "kind", "", "filter by kind (physical|digital)")
	fs.StringVar(&status, "status", "", "filter by item status (active|revoked)")
	fs.BoolVar(&includeRevoked, "include-revoked", false, "include revoked collection items")
	fs.StringVar(&releaseID, "release", "", "filter by release ID")
	fs.StringVar(&releaseStatus, "release-status", "", "filter by release status (confirmed|pending_confirmation)")
	fs.StringVar(&artistID, "artist", "", "filter by artist ID")
	fs.StringVar(&query, "query", "", "search release title, artist name, alias, display name, or credited name")
	fs.IntVar(&limit, "limit", 50, "page size (1..500)")
	fs.StringVar(&cursor, "cursor", "", "pagination cursor from previous page")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection list --db <库> [--query <关键词>] [--artist <ID>] [--kind physical|digital] [--include-revoked] [--limit N] [--cursor C] [--json]", ExitUsage)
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

	page, err := NewLedgerService(db).ListItems(ctx, storage.ItemFilter{
		Kind:           core.CollectionKind(strings.TrimSpace(kind)),
		Status:         core.CollectionItemStatus(strings.TrimSpace(status)),
		IncludeRevoked: includeRevoked,
		ReleaseID:      releaseID,
		ReleaseStatus:  core.ReleaseStatus(strings.TrimSpace(releaseStatus)),
		ArtistID:       artistID,
		Query:          query,
		Limit:          limit,
		Cursor:         cursor,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, page)
		return ExitOK
	}
	if len(page.Items) == 0 {
		fmt.Fprintln(stdout, "（暂无收藏记录）")
		return ExitOK
	}
	for _, it := range page.Items {
		loc := ""
		if it.ShelfLocation != "" {
			loc = " ｜ 位置: " + it.ShelfLocation
		}
		stTag := ""
		if it.Status == core.ItemRevoked {
			stTag = " [revoked]"
		}
		fmt.Fprintf(stdout, "- id=%s  kind=%s  release=%s%s%s\n", it.ID, it.Kind, it.ReleaseID, stTag, loc)
	}
	if page.NextCursor != "" {
		fmt.Fprintf(stdout, "下一页 cursor: %s\n", page.NextCursor)
	}
	return ExitOK
}

func runCollectionShow(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection show", stderr)
	var dataDir, dbPath, id string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&id, "id", "", "collection item ID")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection show --db <库> --id <ID> [--json]", ExitUsage)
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

	detail, err := NewLedgerService(db).GetItem(ctx, id)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, detail)
		return ExitOK
	}
	fmt.Fprintf(stdout, "收藏项: %s\n状态: %s ｜ 类型: %s ｜ 发行版本: %s（%s, id=%s）\n",
		detail.Item.ID, detail.Item.Status, detail.Item.Kind, detail.Release.Title, detail.Release.Status, detail.Release.ID)
	if detail.Item.ShelfLocation != "" {
		fmt.Fprintf(stdout, "物理位置: %s\n", detail.Item.ShelfLocation)
	}
	if detail.ClaimDecision != nil {
		fmt.Fprintf(stdout, "认领审计: decision=%s by=%s reason=%s\n",
			detail.ClaimDecision.ID, detail.ClaimDecision.DecidedBy, detail.ClaimDecision.Reason)
	}
	if detail.RevokeDecision != nil {
		fmt.Fprintf(stdout, "撤销审计: decision=%s by=%s reason=%s\n",
			detail.RevokeDecision.ID, detail.RevokeDecision.DecidedBy, detail.RevokeDecision.Reason)
	}
	return ExitOK
}

func runCollectionPendingRip(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection pending-rip", stderr)
	var dataDir, dbPath, query string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&query, "query", "", "filter by artist, title, label, catalog number, barcode, shelf location, or item ID")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection pending-rip [--data-dir <dir>] [--db <库>] [--query <关键词>] [--json]", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	ctx := context.Background()
	db, err := openExistingReadOnlyLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	candidates, err := loadPendingRipItems(ctx, NewLedgerService(db), NewAssetService(db), query)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	items := make([]PendingRipItem, 0, len(candidates))
	for _, c := range candidates {
		items = append(items, c.item)
	}
	if asJSON {
		_ = writeJSON(stdout, PendingRipResponse{
			Items: items,
			Total: len(items),
		})
		return ExitOK
	}
	if len(items) == 0 {
		if strings.TrimSpace(query) != "" {
			fmt.Fprintln(stdout, "（无匹配的待抓轨实体唱片）")
		} else {
			fmt.Fprintln(stdout, "（暂无待抓轨实体唱片）")
		}
		return ExitOK
	}
	fmt.Fprintf(stdout, "待抓轨实体唱片（共 %d 件）：\n", len(items))
	for _, it := range items {
		artist := strings.TrimSpace(it.ArtistDisplay)
		if artist == "" {
			artist = "未知艺人"
		}
		meta := formatPendingRipMeta(it)
		if meta != "" {
			fmt.Fprintf(stdout, "- %s — %s (%s)\n", artist, it.Title, meta)
		} else {
			fmt.Fprintf(stdout, "- %s — %s\n", artist, it.Title)
		}
		statusLine := fmt.Sprintf("  item_id=%s ｜ 状态: %s", it.ItemID, it.DigitizationStatus)
		if strings.TrimSpace(it.Format) != "" {
			statusLine += " ｜ 介质: " + strings.TrimSpace(it.Format)
		}
		if strings.TrimSpace(it.ShelfLocation) != "" {
			statusLine += " ｜ 柜位: " + strings.TrimSpace(it.ShelfLocation)
		}
		fmt.Fprintln(stdout, statusLine)
		fmt.Fprintf(stdout, "  挂接命令: %s\n", it.AttachCommand)
	}
	return ExitOK
}

// RunStats implements `musiclib stats [--data-dir <dir>] [--db <path>] [--json]`.
func RunStats(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("stats", stderr)
	var dataDir, dbPath string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib stats [--data-dir <dir>] [--db <库>] [--json]", ExitUsage)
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

	st, err := NewLedgerService(db).Stats(ctx)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, st)
		return ExitOK
	}
	fmt.Fprintf(stdout, "收藏统计（按 R-01/R-02 口径）:\n")
	fmt.Fprintf(stdout, "  收藏总件数: %d（实体 %d ／ 数字 %d）\n", st.TotalItems, st.PhysicalItems, st.DigitalItems)
	fmt.Fprintf(stdout, "  已关联发行版本数: %d（已确认 %d ／ 待确认版次 %d）\n",
		st.TotalDistinctReleases, st.ConfirmedReleases, st.PendingConfirmationReleases)
	return ExitOK
}
