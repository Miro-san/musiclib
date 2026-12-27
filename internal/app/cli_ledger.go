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

// RunInit implements `musiclib init --db <path> [--with-backup] [--json]`.
func RunInit(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("init", stderr)
	var dbPath string
	var withBackup, asJSON bool
	fs.StringVar(&dbPath, "db", "", "path to the SQLite ledger database (parent directory must exist)")
	fs.BoolVar(&withBackup, "with-backup", false, "create a verified pre-migration backup in <db dir>/backups/ (must exist)")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib init --db <路径> [--with-backup] [--json]", ExitUsage)
	}
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db is required", "用法: musiclib init --db <路径> [--with-backup] [--json]", ExitUsage)
	}
	parent := filepath.Dir(dbPath)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return writeCLIError(stderr, asJSON, "PARENT_DIR_MISSING", fmt.Sprintf("父目录不存在或不是目录: %s", parent), "请先创建数据库所在目录", ExitRuntime)
	}
	_, statErr := os.Stat(dbPath)
	created := errors.Is(statErr, os.ErrNotExist)

	ctx := context.Background()
	var (
		db  *sql.DB
		err error
	)
	if withBackup {
		db, err = storage.OpenWithBackup(ctx, dbPath)
	} else {
		db, err = storage.Open(ctx, dbPath)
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

// RunArtist implements `musiclib artist add|alias|display-name|list`.
func RunArtist(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing artist subcommand", "用法: musiclib artist add|alias|display-name|list ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		return runArtistAdd(args[1:], stdout, stderr)
	case "alias":
		return runArtistAlias(args[1:], stdout, stderr)
	case "display-name":
		return runArtistDisplayName(args[1:], stdout, stderr)
	case "list":
		return runArtistList(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown artist subcommand %q", args[0]), "用法: musiclib artist add|alias|display-name|list ...", ExitUsage)
	}
}

func runArtistAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist add", stderr)
	var dbPath, name, disamb, notes, idemKey string
	var asJSON bool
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

func runArtistAlias(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artist alias", stderr)
	var dbPath, artistID, alias, kind, locale, idemKey string
	var asJSON bool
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
	var dbPath, artistID, value, reason, idemKey string
	var asJSON bool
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
	var dbPath, query string
	var asJSON bool
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&query, "query", "", "exact canonical name or alias filter")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib artist list --db <库> [--query <名称>] [--json]", ExitUsage)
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

// RunRelease implements `musiclib release add|confirm|list|show`.
func RunRelease(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing release subcommand", "用法: musiclib release add|confirm|list|show ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		return runReleaseAdd(args[1:], stdout, stderr)
	case "confirm":
		return runReleaseConfirm(args[1:], stdout, stderr)
	case "list":
		return runReleaseList(args[1:], stdout, stderr)
	case "show":
		return runReleaseShow(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown release subcommand %q", args[0]), "用法: musiclib release add|confirm|list|show ...", ExitUsage)
	}
}

func runReleaseAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release add", stderr)
	var dbPath, title, label, catalogNo, barcode, yearStr, yearPrec, dateText, country, format, notes string
	var artistID, creditedName, role, idemKey string
	var asJSON bool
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

func runReleaseConfirm(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("release confirm", stderr)
	var dbPath, releaseID, reason, evidence, decidedBy, idemKey string
	var asJSON bool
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
	var dbPath, title, artistID, barcode, catNo, status string
	var asJSON bool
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
	var dbPath, id string
	var asJSON bool
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&id, "id", "", "release ID")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib release show --db <库> --id <ID> [--json]", ExitUsage)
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

// RunCollection implements `musiclib collection add|update|list|show`.
func RunCollection(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing collection subcommand", "用法: musiclib collection add|update|list|show ...", ExitUsage)
	}
	switch args[0] {
	case "add":
		return runCollectionAdd(args[1:], stdout, stderr)
	case "update":
		return runCollectionUpdate(args[1:], stdout, stderr)
	case "list":
		return runCollectionList(args[1:], stdout, stderr)
	case "show":
		return runCollectionShow(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown collection subcommand %q", args[0]), "用法: musiclib collection add|update|list|show ...", ExitUsage)
	}
}

func runCollectionAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection add", stderr)
	var dbPath, releaseID, kind, channel, acquiredOn, priceStr, currency, condition, shelf, notes string
	var reason, evidence, decidedBy, idemKey string
	var anotherCopy, asJSON bool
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
	var dbPath, itemID, channel, acquiredOn, priceStr, currency, condition, shelf, notes, idemKey string
	var expectedVer int
	var clearPrice, asJSON bool
	setFlags := map[string]bool{}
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

func runCollectionList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection list", stderr)
	var dbPath, kind, releaseID, releaseStatus, cursor string
	var limit int
	var asJSON bool
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&kind, "kind", "", "filter by kind (physical|digital)")
	fs.StringVar(&releaseID, "release", "", "filter by release ID")
	fs.StringVar(&releaseStatus, "release-status", "", "filter by release status (confirmed|pending_confirmation)")
	fs.IntVar(&limit, "limit", 50, "page size (1..500)")
	fs.StringVar(&cursor, "cursor", "", "pagination cursor from previous page")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection list --db <库> [--kind physical|digital] [--limit N] [--cursor C] [--json]", ExitUsage)
	}
	ctx := context.Background()
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	page, err := NewLedgerService(db).ListItems(ctx, storage.ItemFilter{
		Kind:          core.CollectionKind(strings.TrimSpace(kind)),
		ReleaseID:     releaseID,
		ReleaseStatus: core.ReleaseStatus(strings.TrimSpace(releaseStatus)),
		Limit:         limit,
		Cursor:        cursor,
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
		fmt.Fprintf(stdout, "- id=%s  kind=%s  release=%s%s\n", it.ID, it.Kind, it.ReleaseID, loc)
	}
	if page.NextCursor != "" {
		fmt.Fprintf(stdout, "下一页 cursor: %s\n", page.NextCursor)
	}
	return ExitOK
}

func runCollectionShow(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("collection show", stderr)
	var dbPath, id string
	var asJSON bool
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.StringVar(&id, "id", "", "collection item ID")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib collection show --db <库> --id <ID> [--json]", ExitUsage)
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
	fmt.Fprintf(stdout, "收藏项: %s\n类型: %s ｜ 发行版本: %s（%s, id=%s）\n",
		detail.Item.ID, detail.Item.Kind, detail.Release.Title, detail.Release.Status, detail.Release.ID)
	if detail.Item.ShelfLocation != "" {
		fmt.Fprintf(stdout, "物理位置: %s\n", detail.Item.ShelfLocation)
	}
	if detail.ClaimDecision != nil {
		fmt.Fprintf(stdout, "认领审计: decision=%s by=%s reason=%s\n",
			detail.ClaimDecision.ID, detail.ClaimDecision.DecidedBy, detail.ClaimDecision.Reason)
	}
	return ExitOK
}

// RunStats implements `musiclib stats --db <path> [--json]`.
func RunStats(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("stats", stderr)
	var dbPath string
	var asJSON bool
	fs.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib stats --db <库> [--json]", ExitUsage)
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
