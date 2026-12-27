package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"example.com/musiclib/internal/adapters/localfs"
	"example.com/musiclib/internal/core"
	"example.com/musiclib/internal/storage"
)

// applyCollectionClaim is a test seam over the ledger engine's single-writer
// task command (production uses storage directly). App passes the verified
// database location and the task command; storage opens/closes the writable
// handle and owns the transaction. App never holds a writable *sql.DB.
var applyCollectionClaim = storage.ApplyCollectionClaim

func claimLocalYear(year string) *int {
	y := strings.TrimSpace(year)
	if len(y) != 4 {
		return nil
	}
	n, err := strconv.Atoi(y)
	if err != nil || n < 1000 || n > 2100 {
		return nil
	}
	return &n
}

func stringPtrIfNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

// validateClaimProposal checks the proposal/v2 claim against the proposal's
// own release snapshot (the apply-stage evidence/snapshot conflict contract,
// exit 4). It returns user-facing problem strings.
func validateClaimProposal(p core.Proposal) []string {
	var problems []string
	c := p.CollectionClaim
	if c == nil {
		return []string{"提案缺少 collection_claim"}
	}
	if err := core.ValidateCollectionClaim(*c); err != nil {
		problems = append(problems, fmt.Sprintf("collection_claim 字段校验失败: %v", err))
	}
	rel := p.Identity.Release
	snapshot, hasSnapshot := claimReleaseSnapshot(p)
	switch c.ReleaseResolution {
	case core.ClaimResolutionExistingConfirmed:
		if rel.Selection == nil && (rel.Status != core.StatusConfirmed || rel.MatchedID == "") {
			problems = append(problems, "existing_confirmed 需要自动匹配或人工选择的已确认候选")
		}
		if !hasSnapshot {
			problems = append(problems, "提案缺少所选 Release 快照")
		} else if snapshot.Status != "confirmed" {
			problems = append(problems, fmt.Sprintf("所选 Release 状态为 %q，与 existing_confirmed 不一致", snapshot.Status))
		}
		if rel.Selection != nil && rel.Selection.ReleaseID == "" {
			problems = append(problems, "人工选择记录缺少 release_id")
		}
		if p.Identity.Artist.MatchedID == "" {
			problems = append(problems, "existing_confirmed 需要 Artist 已唯一匹配")
		}
		localYear := claimLocalYear(p.Identity.Year)
		mismatch := hasSnapshot && localYear != nil && snapshot.ReleaseYear > 0 && *localYear != snapshot.ReleaseYear
		if mismatch != c.YearMismatchOverridden {
			problems = append(problems, "年份覆盖标记与提案快照不一致")
		}
	case core.ClaimResolutionExistingPending:
		if rel.Selection == nil {
			problems = append(problems, "existing_pending 必须由人工 --choose-release 选择")
		}
		if !hasSnapshot {
			problems = append(problems, "提案缺少所选 Release 快照")
		} else if snapshot.Status != "pending_confirmation" {
			problems = append(problems, fmt.Sprintf("所选 Release 状态为 %q，与 existing_pending 不一致", snapshot.Status))
		}
		if p.Identity.Artist.MatchedID == "" {
			problems = append(problems, "existing_pending 需要 Artist 已唯一匹配")
		}
		localYear := claimLocalYear(p.Identity.Year)
		mismatch := hasSnapshot && localYear != nil && snapshot.ReleaseYear > 0 && *localYear != snapshot.ReleaseYear
		if mismatch != c.YearMismatchOverridden {
			problems = append(problems, "年份覆盖标记与提案快照不一致")
		}
	case core.ClaimResolutionNewPending:
		if rel.Selection != nil || rel.MatchedID != "" {
			problems = append(problems, "new_pending 不得携带既有 Release 选择")
		}
		if strings.TrimSpace(p.Identity.AlbumTag) == "" || strings.TrimSpace(p.Identity.ArtistTag) == "" {
			problems = append(problems, "new_pending 需要本地 Album/Artist 标签")
		}
		if c.YearMismatchOverridden || c.MismatchReason != "" {
			problems = append(problems, "new_pending 不得声明年份覆盖")
		}
	default:
		problems = append(problems, fmt.Sprintf("release_resolution %q 非法", c.ReleaseResolution))
	}
	if c != nil && c.Kind != "" && c.Kind != core.ClaimKindPhysical && c.Kind != core.ClaimKindDigital {
		problems = append(problems, fmt.Sprintf("claim kind %q 非法", c.Kind))
	}
	return problems
}

func buildClaimWriteRequest(p core.Proposal) (storage.ClaimWriteRequest, error) {
	c := *p.CollectionClaim
	req := storage.ClaimWriteRequest{
		ProposalID:  p.ProposalID,
		RequestHash: p.RequestHash,
		Claim:       c,
		LocalYear:   claimLocalYear(p.Identity.Year),
	}
	base := filepath.Base(filepath.Clean(p.AlbumDir))
	if base == "." || base == string(filepath.Separator) || base == "" {
		return storage.ClaimWriteRequest{}, errors.New("专辑目录 basename 无效")
	}
	req.AlbumBasename = base
	for _, s := range p.Sources {
		req.Sources = append(req.Sources, storage.ClaimSourceFile{FileName: s.FileName, SHA256: s.SHA256})
	}
	if len(p.Tracks) > 0 {
		id := p.Tracks[0].Identity
		req.LocalTags = storage.ClaimLocalTags{
			Title:  stringPtrIfNonEmpty(id.Title),
			Artist: stringPtrIfNonEmpty(id.Artist),
			Album:  stringPtrIfNonEmpty(id.Album),
			Date:   stringPtrIfNonEmpty(id.Date),
			Track:  stringPtrIfNonEmpty(id.Track),
		}
	}
	rel := p.Identity.Release
	switch c.ReleaseResolution {
	case core.ClaimResolutionExistingConfirmed, core.ClaimResolutionExistingPending:
		snapshot, ok := claimReleaseSnapshot(p)
		if !ok {
			return storage.ClaimWriteRequest{}, errors.New("提案缺少所选 Release 快照")
		}
		req.ExistingReleaseID = snapshot.ID
		req.ExpectedReleaseTitle = snapshot.Title
		req.ExpectedReleaseYear = snapshot.ReleaseYear
		req.ExpectedReleaseStatus = snapshot.Status
		req.ExistingArtistID = p.Identity.Artist.MatchedID
		req.HumanSelected = rel.Selection != nil
	case core.ClaimResolutionNewPending:
		req.AlbumTitle = p.Identity.AlbumTag
		req.ArtistTag = p.Identity.ArtistTag
		if p.Identity.Artist.Status == core.StatusConfirmed {
			req.ArtistMatchedID = p.Identity.Artist.MatchedID
		}
		for _, m := range rel.Matches {
			var yr *int
			if m.ReleaseYear > 0 {
				y := m.ReleaseYear
				yr = &y
			}
			req.IgnoredCandidates = append(req.IgnoredCandidates, storage.ClaimIgnoredCandidate{
				ID: m.ID, Title: m.Title, ReleaseYear: yr, Status: m.Status,
			})
		}
	default:
		return storage.ClaimWriteRequest{}, fmt.Errorf("release_resolution %q 非法", c.ReleaseResolution)
	}
	return req, nil
}

// canonicalClaimDBPath resolves a catalog database path to its canonical real
// path (absolute, cleaned, symlinks evaluated) and verifies it is an existing
// regular file. It fails closed for missing paths, broken symlinks and
// non-regular files; it never creates a file or implicitly migrates anything.
func canonicalClaimDBPath(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", errors.New("目录库路径为空")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("解析目录库路径 %q: %w", path, err)
	}
	abs = filepath.Clean(abs)
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("解析目录库真实路径 %q: %w", path, err)
	}
	real = filepath.Clean(real)
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("检查目录库 %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("目录库 %q 不是普通文件", path)
	}
	return real, nil
}

// resolveClaimDBPath determines the catalog database for an R-003b claim
// apply and enforces the path-binding rules:
//
//   - proposal/v2 embeds db_path, written by `plan --collect` as the canonical
//     real path (absolute, symlinks resolved) and bound into request_hash;
//   - the embedded db_path must still be that canonical real path: if the
//     approved path is now a symlink or was replaced/moved, apply fails closed
//     instead of following it to another database;
//   - an optional `apply --db` override must resolve to the same canonical
//     real path as the embedded db_path (symlink aliases to the same file are
//     accepted; a different file is rejected with a mismatch error).
//
// No implicit migration happens here; callers open the returned path with
// storage.OpenVerifiedCurrent, which fails closed on pending migrations.
func resolveClaimDBPath(opts ApplyOptions, p core.Proposal) (string, error) {
	embedded := strings.TrimSpace(p.DBPath)
	provided := strings.TrimSpace(opts.DBPath)
	if embedded == "" && provided == "" {
		return "", errors.New("提案缺少目录库路径（db_path）且未提供 --db")
	}
	var embeddedReal string
	if embedded != "" {
		abs, err := filepath.Abs(embedded)
		if err != nil {
			return "", fmt.Errorf("提案 db_path %q 无效: %w", embedded, err)
		}
		real, err := canonicalClaimDBPath(embedded)
		if err != nil {
			return "", fmt.Errorf("提案 db_path %q 无法解析: %w", embedded, err)
		}
		if filepath.Clean(abs) != real {
			return "", fmt.Errorf("提案 db_path %q 不是规范真实路径（可能被符号链接/路径替换）；拒绝写入以防写错库", embedded)
		}
		embeddedReal = real
	}
	if provided != "" {
		providedReal, err := canonicalClaimDBPath(provided)
		if err != nil {
			return "", fmt.Errorf("--db %q 无法解析: %w", provided, err)
		}
		if embeddedReal != "" && providedReal != embeddedReal {
			return "", fmt.Errorf("--db %q 与提案 db_path %q 指向不同的目录库（真实路径不一致）", provided, embedded)
		}
		return providedReal, nil
	}
	return embeddedReal, nil
}

func runClaimApply(opts ApplyOptions, p core.Proposal, stdout, stderr io.Writer) int {
	// Eligibility: only ready_for_approval proposals without open items.
	if blockers := applicationBlockers(p); len(blockers) > 0 {
		fmt.Fprintln(stderr, "\n不可应用：提案存在待确认事项或冲突（退出码 3）：")
		for _, b := range blockers {
			fmt.Fprintf(stderr, "  - %s\n", b)
		}
		fmt.Fprintln(stderr, "未写入任何内容。")
		return ExitNeedsReview
	}

	// Apply-stage claim/snapshot/evidence consistency (exit 4, zero writes).
	if problems := validateClaimProposal(p); len(problems) > 0 {
		fmt.Fprintln(stderr, "\n执行前校验失败（退出码 4）：")
		for _, pr := range problems {
			fmt.Fprintf(stderr, "  - %s\n", pr)
		}
		fmt.Fprintln(stderr, "未写入任何内容。")
		return ExitValidation
	}

	// Filesystem validation: sources are ALWAYS verified; archive root/target
	// conflicts are checked only when archive_root is non-empty (R-003b).
	var problems []string
	problems = append(problems, verifySources(p.AlbumDir, p.Sources)...)
	var targets []string
	for _, tr := range p.Tracks {
		if err := core.ValidateRelativeTarget(tr.TargetPath); err != nil {
			problems = append(problems, fmt.Sprintf("曲目 %s 的目标路径不安全（%s）: %q", CleanText(tr.FileName), err.Error(), CleanText(tr.TargetPath)))
			continue
		}
		targets = append(targets, tr.TargetPath)
	}
	if strings.TrimSpace(p.ArchiveRoot) != "" && len(targets) > 0 {
		conflicts, err := localfs.CheckArchiveTargets(p.ArchiveRoot, targets)
		if err != nil {
			if errors.Is(err, localfs.ErrArchiveRootMissing) || errors.Is(err, localfs.ErrArchiveRootNotDir) {
				problems = append(problems, err.Error())
			} else {
				fmt.Fprintf(stderr, "环境错误: 检查归档目标失败: %v\n未写入任何内容。\n", err)
				return ExitRuntime
			}
		} else if len(conflicts) > 0 {
			problems = append(problems, fmt.Sprintf("归档目标已存在或路径前缀冲突（不会覆盖，冲突 %d 个）: %s", len(conflicts), strings.Join(conflicts, ", ")))
		}
	}
	if len(problems) > 0 {
		fmt.Fprintln(stderr, "\n执行前校验失败（退出码 4）：")
		for _, pr := range problems {
			fmt.Fprintf(stderr, "  - %s\n", pr)
		}
		fmt.Fprintln(stderr, "未写入任何内容。")
		return ExitValidation
	}

	if !opts.Approve {
		fmt.Fprintf(stdout, "\n[dry-run] 校验通过，但尚未批准：未写入任何内容（数据库/文件/标签均未改动）。\n")
		fmt.Fprintf(stdout, "确认请运行: musiclib apply --plan %s --approve --confirm-hash %s\n", ShellQuote(opts.PlanPath), ShellQuote(p.RequestHash))
		return ExitOK
	}

	if opts.ConfirmHash == "" {
		fmt.Fprintf(stderr, "\n需要重新确认（退出码 3）：缺少 --confirm-hash。\n请核对上方摘要后运行: musiclib apply --plan %s --approve --confirm-hash %s\n未写入任何内容。\n", ShellQuote(opts.PlanPath), ShellQuote(p.RequestHash))
		return ExitNeedsReview
	}
	if opts.ConfirmHash != p.RequestHash {
		fmt.Fprintf(stderr, "\n需要重新确认（退出码 3）：--confirm-hash 与提案当前请求哈希不一致。\n  提供: %s\n  提案: %s\n提案可能已变化；请重新阅读摘要并重新确认。未写入任何内容。\n", opts.ConfirmHash, p.RequestHash)
		return ExitNeedsReview
	}

	dbPath, err := resolveClaimDBPath(opts, p)
	if err != nil {
		fmt.Fprintf(stderr, "\n执行前校验失败（退出码 4）：%v\n未写入任何内容。\n", err)
		return ExitValidation
	}
	ctx := context.Background()

	req, err := buildClaimWriteRequest(p)
	if err != nil {
		fmt.Fprintf(stderr, "\n执行前校验失败（退出码 4）：%v\n未写入任何内容。\n", err)
		return ExitValidation
	}
	res, err := applyCollectionClaim(ctx, dbPath, req)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrEngineOpen):
			fmt.Fprintf(stderr, "\n环境错误: %v\n未写入任何内容。\n", err)
			return ExitRuntime
		case errors.Is(err, storage.ErrIdempotencyOutcomeUnknown):
			fmt.Fprintf(stderr, "\n提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份\n详情: %v\n（未自动重试，未生成新 claim_id）\n", err)
			return ExitRuntime
		case errors.Is(err, storage.ErrIdempotencyConflict):
			fmt.Fprintf(stderr, "\n执行前校验失败（退出码 4）：幂等键冲突（同 claim_id 但 request_hash 不同）: %v\n未写入任何内容。\n", err)
			return ExitValidation
		case errors.Is(err, storage.ErrClaimInvalid), errors.Is(err, storage.ErrClaimCatalogConflict),
			errors.Is(err, storage.ErrClaimCountStale), errors.Is(err, storage.ErrClaimAuditConsistency):
			fmt.Fprintf(stderr, "\n执行前校验失败（退出码 4）：%v\n未写入任何内容。\n", err)
			return ExitValidation
		default:
			fmt.Fprintf(stderr, "\n写入失败/环境错误（退出码 5）：%v\n未写入任何内容。\n", err)
			return ExitRuntime
		}
	}

	if res.Replayed {
		fmt.Fprintf(stdout, "\nReplayed：已返回既有结果（CollectionItem %s，audit %s，Release %s，状态 %s），未新增记录。\n未复制文件、未改标签。\n",
			CleanText(res.CollectionItemID), CleanText(res.AuditID), CleanText(res.ReleaseID), CleanText(res.ReleaseStatus))
	} else {
		fmt.Fprintf(stdout, "\n审批通过（R-003b）：已写入 CollectionItem %s（kind=%s，Release %s，状态=%s）；审计记录 %s；未复制文件、未改标签\n",
			CleanText(res.CollectionItemID), CleanText(p.CollectionClaim.Kind), CleanText(res.ReleaseID),
			CleanText(res.ReleaseStatus), CleanText(res.AuditID))
		fmt.Fprintf(stdout, "  claim_id=%s ｜ proposal_id=%s ｜ 确认哈希=%s\n", CleanText(res.ClaimID), CleanText(p.ProposalID), p.RequestHash)
	}
	return ExitOK
}
