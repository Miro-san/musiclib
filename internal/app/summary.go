package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/archive"
)

// CleanText makes user/tag supplied text safe for the single-line review
// summary: control characters (newlines, tabs, ESC/ANSI, DEL) become spaces.
func CleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// ShellQuote renders one shell argument so a printed command can be copied and
// executed verbatim: safe bare tokens stay unchanged, anything else is
// POSIX single-quoted with embedded single quotes escaped ('\”). The quoting
// preserves the exact original bytes (spaces, quotes, $, backticks, newlines).
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_@%+=:,./-", r):
		default:
			safe = false
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// statusLabelCN maps proposal statuses to short Chinese labels for the
// human-readable review summary.
func statusLabelCN(status archive.ProposalStatus) string {
	switch status {
	case archive.StatusConfirmed:
		return "已匹配/已确认"
	case archive.StatusNewCandidate:
		return "待新建候选（不自动确认）"
	case archive.StatusNeedsReview:
		return "需人工确认"
	default:
		return string(status)
	}
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（未知）"
	}
	return CleanText(s)
}

// shortHash shows the first 12 hex characters of a SHA-256 for the summary
// (the full value stays in the proposal JSON).
func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12] + "…"
}

// originalTagValue returns the source (pre-change) value of one whitelist
// field as shown in the review summary.
func originalTagValue(field string, tr archive.TrackProposal) string {
	switch field {
	case "Title":
		return tr.Identity.Title
	case "Artist":
		return tr.Identity.Artist
	case "Album":
		return tr.Identity.Album
	case "Track":
		if tr.Identity.Track == "" {
			return ""
		}
		if tr.Identity.TrackTotal != "" {
			return tr.Identity.Track + "/" + tr.Identity.TrackTotal
		}
		return tr.Identity.Track
	case "Date":
		return tr.Identity.Date
	}
	return ""
}

// describeTagChange renders old → new for one whitelist field.
func describeTagChange(old, planned string, present bool) string {
	old = CleanText(old)
	planned = CleanText(planned)
	if !present {
		if old == "" {
			return "（无值，不写入）"
		}
		return fmt.Sprintf("%s → （不写入）", old)
	}
	if old == planned {
		return fmt.Sprintf("%s（无变化）", planned)
	}
	if old == "" {
		return fmt.Sprintf("（空）→ %s", planned)
	}
	return fmt.Sprintf("%s → %s", old, planned)
}

// RenderPlanSummary returns a deterministic, human-readable (Chinese) review
// summary of a proposal. See RenderPlanSummaryFor.
func RenderPlanSummary(p archive.Proposal) string {
	return RenderPlanSummaryFor(p, "")
}

// RenderPlanSummaryFor is RenderPlanSummary with the proposal file path used
// in the next-step command (empty falls back to a placeholder). The output
// covers identity basis, release candidates and manual selection, per-file
// source → target paths, planned tag changes, conflicts, pending questions,
// skipped files and the next step. It never touches filesystem or database.
func RenderPlanSummaryFor(p archive.Proposal, planPath string) string {
	var b strings.Builder

	statusText := "可批准（ready_for_approval）"
	if p.Status != archive.ProposalReady {
		statusText = "需人工确认（needs_review，暂不可 apply）"
	}
	fmt.Fprintf(&b, "MusicLib 提案 %s  [%s]\n", cleanOrEmpty(p.ProposalID), statusText)
	fmt.Fprintf(&b, "提案摘要哈希 request_hash: %s\n", cleanOrEmpty(p.RequestHash))
	fmt.Fprintf(&b, "专辑: %s ｜ 歌手: %s ｜ 发行年: %s ｜ 日期: %s\n",
		orUnknown(p.Identity.AlbumTag), orUnknown(p.Identity.ArtistTag),
		orUnknown(p.Identity.Year), orUnknown(p.Identity.DateTag))
	if p.Identity.CatalogNumber != "" {
		fmt.Fprintf(&b, "目录号: %s\n", CleanText(p.Identity.CatalogNumber))
	}
	if p.Identity.CompletenessNote != "" {
		fmt.Fprintf(&b, "完整性: %s\n", CleanText(p.Identity.CompletenessNote))
	}
	fmt.Fprintf(&b, "来源目录: %s\n", orUnknown(p.AlbumDir))
	if p.ArchiveRoot != "" {
		fmt.Fprintf(&b, "归档根目录: %s\n", CleanText(p.ArchiveRoot))
	} else {
		fmt.Fprintf(&b, "归档根目录: （未设置）\n")
	}
	fmt.Fprintf(&b, "命名模板: %s\n", CleanText(p.NamingTemplate))

	// Identity.
	fmt.Fprintf(&b, "\n身份识别:\n")
	ar := p.Identity.Artist
	fmt.Fprintf(&b, "- 歌手「%s」: %s", orUnknown(ar.TagValue), statusLabelCN(ar.Status))
	if ar.MatchedID != "" {
		fmt.Fprintf(&b, "，匹配已有 ID=%s", CleanText(ar.MatchedID))
	}
	if ar.DisplayNameUsed {
		fmt.Fprintf(&b, "，目标路径使用显示名「%s」（标签写入仍保留本地标签值）", CleanText(ar.EffectiveName))
	}
	fmt.Fprintf(&b, "\n")
	for _, line := range ar.Basis {
		fmt.Fprintf(&b, "    依据: %s\n", CleanText(line))
	}
	rel := p.Identity.Release
	relLabel := statusLabelCN(rel.Status)
	if rel.Status == archive.StatusNewCandidate && ar.Status != archive.StatusConfirmed {
		relLabel = "未查库（Artist 未唯一匹配，发行物身份待定）"
	}
	fmt.Fprintf(&b, "- 发行物「%s」: %s", orUnknown(rel.Title), relLabel)
	if rel.MatchedID != "" {
		fmt.Fprintf(&b, "，匹配/选定 ID=%s", CleanText(rel.MatchedID))
	}
	fmt.Fprintf(&b, "\n")
	if len(rel.Matches) > 0 {
		fmt.Fprintf(&b, "    候选发行版本（%d 个，均为专辑层级标题+Artist 匹配；本地证据不等于已确认版次）:\n", len(rel.Matches))
		for _, m := range rel.Matches {
			year := "未知"
			if m.ReleaseYear > 0 {
				year = strconv.Itoa(m.ReleaseYear)
			}
			mark := ""
			if rel.Selection != nil && rel.MatchedID == m.ID {
				mark = "  ← 人工选择"
			} else if rel.Selection == nil && rel.MatchedID == m.ID {
				mark = "  ← 已匹配"
			}
			fmt.Fprintf(&b, "      - id=%s ｜ 标题=%s ｜ 年份=%s ｜ 目录号=%s ｜ 厂牌=%s ｜ 地区=%s ｜ 介质=%s ｜ 状态=%s%s\n",
				CleanText(m.ID), CleanText(m.Title), year,
				orDashSummary(m.CatalogNumber), orDashSummary(m.Label), orDashSummary(m.Country), orDashSummary(m.Format),
				releaseStatusCN(m.Status), mark)
		}
	}
	if rel.Selection != nil {
		if rel.Selection.Mode == "new_edition" {
			fmt.Fprintf(&b, "    人工选择: 另建待确认新版次（保留 %d 个已有候选供对照）\n", rel.Selection.CandidateCount)
		} else {
			fmt.Fprintf(&b, "    人工选择: release_id=%s（来自 %d 个候选）\n", CleanText(rel.Selection.ReleaseID), rel.Selection.CandidateCount)
		}
		if rel.Selection.Reason != "" {
			fmt.Fprintf(&b, "      选择原因: %s\n", CleanText(rel.Selection.Reason))
		}
		for _, line := range rel.Selection.Basis {
			fmt.Fprintf(&b, "      选择依据: %s\n", CleanText(line))
		}
	}
	for _, line := range rel.Basis {
		if rel.Selection != nil && strings.HasPrefix(line, "人工选定发行版本") {
			continue // already shown in the 人工选择 block
		}
		fmt.Fprintf(&b, "    依据: %s\n", CleanText(line))
	}

	// Counts.
	audioCount, coverCount := 0, 0
	for _, s := range p.Sources {
		if s.Kind == "cover" {
			coverCount++
		} else {
			audioCount++
		}
	}
	newArtist := 0
	if ar.Status == archive.StatusNewCandidate {
		newArtist = 1
	}
	newReleaseText := "0"
	if rel.Status == archive.StatusNewCandidate {
		if ar.Status == archive.StatusConfirmed {
			newReleaseText = "1"
		} else {
			newReleaseText = "未查库（Artist 未唯一匹配）"
		}
	}
	fmt.Fprintf(&b, "\n汇总: 源文件 %d（音频 %d ／ 封面 %d）｜ 曲目 %d ｜ 待新建歌手 %d ｜ 待新建发行物 %s ｜ 冲突 %d ｜ 待确认问题 %d\n",
		len(p.Sources), audioCount, coverCount, len(p.Tracks), newArtist, newReleaseText, len(p.Conflicts), len(p.PendingQuestions))

	// Tracks.
	fmt.Fprintf(&b, "\n逐文件审阅（%d）:\n", len(p.Tracks))
	for i, tr := range p.Tracks {
		fmt.Fprintf(&b, "[%02d] %s → %s\n", i+1, CleanText(tr.FileName), orUnknown(tr.TargetPath))
		fmt.Fprintf(&b, "     状态: %s\n", statusLabelCN(tr.Status))
		fmt.Fprintf(&b, "     源文件: %d 字节 ｜ SHA-256: %s（完整值见提案 JSON）\n", tr.SizeBytes, shortHash(tr.SourceSHA256))
		if tr.ProbeError != "" {
			fmt.Fprintf(&b, "     探测失败: %s\n", CleanText(tr.ProbeError))
		}
		if len(tr.MissingFields) > 0 {
			fields := make([]string, len(tr.MissingFields))
			for j, f := range tr.MissingFields {
				fields[j] = string(f)
			}
			fmt.Fprintf(&b, "     缺失标签: %s\n", strings.Join(fields, ", "))
		}
		for _, line := range tr.Identity.Basis {
			fmt.Fprintf(&b, "     识别依据: %s\n", CleanText(line))
		}
		if tr.Identity.Disc != "" {
			discText := tr.Identity.Disc
			if tr.Identity.DiscTotal != "" {
				discText += "/" + tr.Identity.DiscTotal
			}
			fmt.Fprintf(&b, "     碟号: %s\n", CleanText(discText))
		}
		fmt.Fprintf(&b, "     拟写标签（仅归档副本；白名单 5 项；原值 → 拟写值）:\n")
		for _, tw := range tr.TagWrites {
			old := originalTagValue(tw.Field, tr)
			fmt.Fprintf(&b, "       %s: %s\n", tw.Field, describeTagChange(old, tw.PlannedValue, tw.Present))
		}
		if len(tr.PreservedTagKeys) > 0 {
			keys := make([]string, len(tr.PreservedTagKeys))
			for j, k := range tr.PreservedTagKeys {
				keys[j] = CleanText(k)
			}
			fmt.Fprintf(&b, "     其他标签原样保留（%d 项）: %s\n", len(tr.PreservedTagKeys), strings.Join(keys, ", "))
		} else {
			fmt.Fprintf(&b, "     其他标签原样保留（0 项）\n")
		}
		for _, q := range tr.PendingQuestions {
			fmt.Fprintf(&b, "     待确认: %s\n", CleanText(q))
		}
	}

	// Conflicts.
	fmt.Fprintf(&b, "\n冲突（%d）:\n", len(p.Conflicts))
	if len(p.Conflicts) == 0 {
		fmt.Fprintf(&b, "  （无）\n")
	} else {
		for _, c := range p.Conflicts {
			fmt.Fprintf(&b, "  - 文件 %s → 目标 %s：%s\n", CleanText(c.TrackFileName), CleanText(c.TargetPath), CleanText(c.Reason))
		}
	}

	// Pending questions.
	fmt.Fprintf(&b, "\n待确认事项（%d）:\n", len(p.PendingQuestions))
	if len(p.PendingQuestions) == 0 {
		fmt.Fprintf(&b, "  （无）\n")
	} else {
		for i, q := range p.PendingQuestions {
			scope := "专辑"
			if q.TrackFileName != "" {
				scope = "曲目 " + CleanText(q.TrackFileName)
			}
			fmt.Fprintf(&b, "  %d. [%s] %s\n", i+1, scope, CleanText(q.Question))
		}
	}

	// Skipped files.
	if len(p.SkippedFiles) > 0 {
		fmt.Fprintf(&b, "\n跳过文件（%d）:\n", len(p.SkippedFiles))
		for _, s := range p.SkippedFiles {
			fmt.Fprintf(&b, "  - %s：%s\n", CleanText(s.FileName), skippedReasonCN(s.Reason))
		}
	}

	// Next step.
	pathArg := "<提案文件>"
	if strings.TrimSpace(planPath) != "" {
		pathArg = ShellQuote(planPath)
	}
	fmt.Fprintf(&b, "\n下一步:\n")
	if p.Status == archive.ProposalReady {
		fmt.Fprintf(&b, "  核对无误后运行: musiclib apply --plan %s --approve --confirm-hash %s\n", pathArg, ShellQuote(p.RequestHash))
		fmt.Fprintf(&b, "  （本阶段 apply 仅做审批与验证，不写数据库、不复制文件、不修改标签）\n")
	} else {
		fmt.Fprintf(&b, "  请先处理上方待确认事项（补标签/改名后重新 plan，或对发行版本候选使用 --choose-release <候选ID> 重新 plan）；\n")
		fmt.Fprintf(&b, "  当前提案不可 apply。\n")
	}
	return b.String()
}

func orDashSummary(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（未知）"
	}
	return CleanText(s)
}

func cleanOrEmpty(s string) string {
	if s == "" {
		return ""
	}
	return CleanText(s)
}

// skippedReasonCN localizes known scan skip reasons for the summary.
func skippedReasonCN(reason string) string {
	switch reason {
	case "not an audio or cover file":
		return "不是音频或封面文件（歌词压缩包等待 D10 决策）"
	case "unsupported file":
		return "不支持的文件类型"
	default:
		return CleanText(reason)
	}
}

// releaseStatusCN localizes catalog release statuses for the review summary.
// Kept local to app so presentation text does not live in Core.
func releaseStatusCN(status string) string {
	switch status {
	case "confirmed":
		return "已确认"
	case "pending_confirmation":
		return "待确认（pending_confirmation）"
	case "":
		return "未标注"
	default:
		return status
	}
}
