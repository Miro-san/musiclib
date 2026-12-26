package app

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.com/musiclib/internal/adapters/localfs"
	"example.com/musiclib/internal/core"
)

// ApplyOptions are the CLI flags for `musiclib apply` (R-003a).
type ApplyOptions struct {
	PlanPath    string
	Approve     bool
	Reject      bool
	Cancel      bool
	ConfirmHash string
	// DBPath optionally overrides the proposal's embedded db_path for R-003b
	// claim writes. When both are present they must match.
	DBPath string
}

func parseApplyFlags(args []string, stderr io.Writer) (ApplyOptions, error) {
	var o ApplyOptions
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.PlanPath, "plan", "", "proposal JSON file produced by `musiclib plan --out`")
	fs.BoolVar(&o.Approve, "approve", false, "explicitly approve the proposal (requires --confirm-hash <request_hash>)")
	fs.BoolVar(&o.Reject, "reject", false, "explicitly reject the proposal (zero writes)")
	fs.BoolVar(&o.Cancel, "cancel", false, "cancel the review (zero writes)")
	fs.StringVar(&o.ConfirmHash, "confirm-hash", "", "request_hash you reviewed; must match the proposal before approval")
	fs.StringVar(&o.DBPath, "db", "", "R-003b claim: catalog database path (optional override; must match the proposal db_path)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if strings.TrimSpace(o.PlanPath) == "" {
		return o, errors.New("--plan is required")
	}
	actions := 0
	for _, b := range []bool{o.Approve, o.Reject, o.Cancel} {
		if b {
			actions++
		}
	}
	if actions > 1 {
		return o, errors.New("--approve, --reject and --cancel are mutually exclusive")
	}
	if o.ConfirmHash != "" && !o.Approve {
		return o, errors.New("--confirm-hash is only used together with --approve")
	}
	return o, nil
}

func verifySources(albumDir string, sources []core.SourceFile) []string {
	var errs []string
	for _, s := range sources {
		if s.FileName == "" || filepath.Base(s.FileName) != s.FileName || s.FileName == "." || s.FileName == ".." {
			errs = append(errs, fmt.Sprintf("源文件条目非法: %q", s.FileName))
			continue
		}
		p := filepath.Join(albumDir, s.FileName)
		info, err := os.Lstat(p)
		if err != nil {
			errs = append(errs, fmt.Sprintf("源文件 %s: 不可访问 (%v)", s.FileName, err))
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			errs = append(errs, fmt.Sprintf("源文件 %s: 不是普通文件（拒绝符号链接/特殊文件）", s.FileName))
			continue
		}
		h, err := localfs.HashFile(p)
		if err != nil {
			errs = append(errs, fmt.Sprintf("源文件 %s: 计算哈希失败 (%v)", s.FileName, err))
			continue
		}
		if !strings.EqualFold(h, s.SHA256) {
			errs = append(errs, fmt.Sprintf("源文件 %s: SHA-256 与提案不一致（提案 %s，实际 %s）", s.FileName, s.SHA256, h))
		}
	}
	return errs
}

func applicationBlockers(p core.Proposal) []string {
	var b []string
	if p.Status != core.ProposalReady {
		b = append(b, fmt.Sprintf("提案整体状态为 %s（需要 ready_for_approval）", p.Status))
	}
	if len(p.Tracks) == 0 {
		b = append(b, "提案没有任何曲目（空提案不可批准）")
	}
	if len(p.Sources) == 0 {
		b = append(b, "提案没有任何源文件（空提案不可批准）")
	}
	for _, c := range p.Conflicts {
		b = append(b, fmt.Sprintf("冲突: %s → %s（%s）", c.TrackFileName, c.TargetPath, c.Reason))
	}
	for _, q := range p.PendingQuestions {
		scope := "专辑"
		if q.TrackFileName != "" {
			scope = "曲目 " + q.TrackFileName
		}
		b = append(b, fmt.Sprintf("待确认[%s]: %s", scope, q.Question))
	}
	for _, tr := range p.Tracks {
		if tr.Status == core.StatusNeedsReview {
			b = append(b, fmt.Sprintf("曲目 %s 状态为 needs_review", tr.FileName))
		}
	}
	return b
}

// RunApply implements `musiclib apply`. R-003a only validates approvals: it
// never writes the business database, copies music files or edits tags.
// Exit codes: 0 success/dry-run/reject/cancel, 2 usage, 3 not applicable or
// re-confirmation required, 4 integrity/source/filesystem conflict, 5 IO.
func RunApply(args []string, stdout, stderr io.Writer) int {
	stdout = nonNil(stdout)
	stderr = nonNil(stderr)
	opts, err := parseApplyFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		fmt.Fprintf(stderr, "参数错误: %v\n用法: musiclib apply --plan <提案.json> [--approve --confirm-hash <request_hash> | --reject | --cancel]\n", err)
		return ExitUsage
	}

	raw, err := os.ReadFile(opts.PlanPath)
	if err != nil {
		fmt.Fprintf(stderr, "错误: 无法读取提案文件 %q: %v\n未写入任何内容。\n", opts.PlanPath, err)
		return ExitValidation
	}
	var p core.Proposal
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		fmt.Fprintf(stderr, "错误: 提案 JSON 解析失败（文件可能损坏或被修改）: %v\n未写入任何内容。\n", err)
		return ExitValidation
	}
	// Reject trailing content after the first JSON value.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		fmt.Fprintf(stderr, "错误: 提案 JSON 含多余内容（文件可能被修改）\n未写入任何内容。\n")
		return ExitValidation
	}

	// Explicit reject/cancel are always-safe zero-write exits: once the file
	// parses, they succeed even if the proposal hash/status is otherwise
	// invalid (unparseable files still fail with exit 4, as above).
	if opts.Reject {
		fmt.Fprintf(stdout, "已拒绝提案 %s（request_hash %s）：未写入任何内容（数据库/文件/标签均未改动）。\n", CleanText(p.ProposalID), CleanText(p.RequestHash))
		return ExitOK
	}
	if opts.Cancel {
		fmt.Fprintln(stdout, "已取消：未写入任何内容（数据库/文件/标签均未改动）。")
		return ExitOK
	}

	if err := core.VerifyProposalHash(p); err != nil {
		fmt.Fprintf(stderr, "错误: 提案完整性校验失败：%v\n未写入任何内容。\n", err)
		return ExitValidation
	}

	fmt.Fprint(stdout, RenderPlanSummaryFor(p, opts.PlanPath))

	if p.CollectionClaim != nil {
		return runClaimApply(opts, p, stdout, stderr)
	}

	// Eligibility: only ready_for_approval proposals without open items may be applied.
	if blockers := applicationBlockers(p); len(blockers) > 0 {
		fmt.Fprintln(stderr, "\n不可应用：提案存在待确认事项或冲突（退出码 3）：")
		for _, b := range blockers {
			fmt.Fprintf(stderr, "  - %s\n", b)
		}
		fmt.Fprintln(stderr, "未写入任何内容。")
		return ExitNeedsReview
	}

	// Actual filesystem validation: sources unchanged + archive root/targets clear.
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
	if strings.TrimSpace(p.ArchiveRoot) == "" {
		problems = append(problems, "提案未设置归档根目录（archive_root）")
	} else if len(targets) > 0 {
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

	// Approval is bound to the reviewed digest: the user must echo the exact
	// request_hash; any proposal change earlier would also have failed above.
	if opts.ConfirmHash == "" {
		fmt.Fprintf(stderr, "\n需要重新确认（退出码 3）：缺少 --confirm-hash。\n请核对上方摘要后运行: musiclib apply --plan %s --approve --confirm-hash %s\n未写入任何内容。\n", ShellQuote(opts.PlanPath), ShellQuote(p.RequestHash))
		return ExitNeedsReview
	}
	if opts.ConfirmHash != p.RequestHash {
		fmt.Fprintf(stderr, "\n需要重新确认（退出码 3）：--confirm-hash 与提案当前请求哈希不一致。\n  提供: %s\n  提案: %s\n提案可能已变化；请重新阅读摘要并重新确认。未写入任何内容。\n", opts.ConfirmHash, p.RequestHash)
		return ExitNeedsReview
	}

	fmt.Fprintf(stdout, "\n审批验证通过（R-003a）：\n")
	fmt.Fprintf(stdout, "  提案: %s\n", p.ProposalID)
	fmt.Fprintf(stdout, "  确认哈希: %s\n", p.RequestHash)
	if sel := p.Identity.Release.Selection; sel != nil {
		fmt.Fprintf(stdout, "  发行版本选择: 人工选定 release_id=%s（来自 %d 个候选）\n", sel.ReleaseID, sel.CandidateCount)
		for _, line := range sel.Basis {
			fmt.Fprintf(stdout, "    依据: %s\n", line)
		}
	} else if p.Identity.Release.MatchedID != "" {
		fmt.Fprintf(stdout, "  发行版本: 匹配/确认 release_id=%s\n", p.Identity.Release.MatchedID)
	}
	fmt.Fprintf(stdout, "  复核: 提案完整性 OK ｜ 源文件 SHA-256 一致 ｜ 实际文件系统目标无冲突 ｜ 归档根存在\n")
	fmt.Fprintf(stdout, "  本阶段（R-003a）不执行数据库写入、文件复制或标签修改（零写入）。\n")
	return ExitOK
}
