package app

import (
	"fmt"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/tidy"
)

// RenderTidyPlanSummary formats a tidy_plan/v1 into a clear Chinese review summary.
func RenderTidyPlanSummary(plan tidy.TidyPlan) string {
	return RenderTidyPlanSummaryFor(plan, "")
}

// RenderTidyPlanSummaryFor formats a tidy_plan/v1 into a clear Chinese review
// summary and substitutes the real --out plan path into the next-step command
// when provided.
func RenderTidyPlanSummaryFor(plan tidy.TidyPlan, planPath string) string {
	var b strings.Builder
	ready, skipped, needs, blocked := 0, 0, 0, 0
	for _, a := range plan.Albums {
		switch a.Status {
		case tidy.AlbumStatusReady:
			ready++
		case tidy.AlbumStatusAlreadyProcessed:
			skipped++
		case tidy.AlbumStatusNeedsDecision:
			needs++
		case tidy.AlbumStatusBlocked:
			blocked++
		}
	}

	fmt.Fprintf(&b, "MusicLib 整理提案（只读预览，未改动任何文件）\n")
	fmt.Fprintf(&b, "状态: %s ｜ 专辑 %d 张（就绪 %d / 已处理跳过 %d / 待拍板 %d / 阻断 %d）\n",
		plan.Status, len(plan.Albums), ready, skipped, needs, blocked)
	fmt.Fprintf(&b, "归档根: %s (root_id=%s)\n", CleanText(plan.ArchiveRootDir), CleanText(plan.ArchiveRootID))
	if plan.StagingRootDir != "" {
		fmt.Fprintf(&b, "暂存根: %s\n", CleanText(plan.StagingRootDir))
	}

	switch {
	case plan.CollectionIntent.Claim:
		repNote := ""
		if plan.CollectionIntent.Repertoire == "classical" {
			repNote = "；repertoire=classical（gallery sync 将跳过流行建档）"
		}
		fmt.Fprintf(&b, "入账意图: 显式认领新收藏（kind=%s；新建发行版默认为 pending_confirmation%s）\n", plan.CollectionIntent.Kind, repNote)
	case plan.CollectionIntent.AttachItemID != "":
		repNote := ""
		if plan.CollectionIntent.Repertoire == "classical" {
			repNote = "；repertoire=classical"
		}
		fmt.Fprintf(&b, "入账意图: 挂接已有收藏件 %s（不新增收藏数量，严守 K2%s）\n", plan.CollectionIntent.AttachItemID, repNote)
	default:
		fmt.Fprintf(&b, "入账意图: 不创建收藏记录（默认遵守 K1；需入账请显式加 --claim 或 --attach-item）\n")
	}

	for _, ap := range plan.Albums {
		fmt.Fprintf(&b, "\n━━━ [%d] %s → %s\n", ap.Index, CleanText(ap.SourceRelPath), ap.Status)
		if ap.Status == tidy.AlbumStatusAlreadyProcessed {
			fmt.Fprintf(&b, "  · 已完成过相同内容指纹的整理，自动跳过（源目录未动）\n")
			continue
		}
		if ap.RegisterOnly {
			fmt.Fprintf(&b, "  · [仅补登记账本与资产] 目标目录已存在且归档已完成: %s（不改动文件）\n", CleanText(ap.TargetAlbumRelDir))
			continue
		}
		var flags []string
		if ap.IsMultiDisc {
			flags = append(flags, "多碟")
		}
		if ap.IsCompilation {
			flags = append(flags, "合辑")
		}
		if ap.YearUnknown {
			flags = append(flags, "缺年份留空")
		}
		flagStr := ""
		if len(flags) > 0 {
			flagStr = "（" + strings.Join(flags, " / ") + "）"
		}
		fmt.Fprintf(&b, "  目标目录: %s%s\n", CleanText(ap.TargetAlbumRelDir), flagStr)
		if ap.RawAlbumTitle != "" && ap.RawAlbumTitle != ap.AlbumTitle {
			fmt.Fprintf(&b, "  专辑名清洗: %q → %q\n", CleanText(ap.RawAlbumTitle), CleanText(ap.AlbumTitle))
		}
		if ap.CueSplit != nil {
			fmt.Fprintf(&b, "  整轨无损分轨: %s → %d 首独立 FLAC（Scheme A 保留 Track 1 前导间隙，总采样零误差 + PCM SHA-256 逐字节对齐校验）\n",
				CleanText(ap.CueSplit.CueRelPath), len(ap.Tracks))
		}

		for _, msg := range ap.Blockers {
			fmt.Fprintf(&b, "  ✖ 阻断: %s\n", CleanText(msg))
		}
		for _, msg := range ap.PendingDecisions {
			fmt.Fprintf(&b, "  ⚠ 待拍板: %s\n", CleanText(msg))
		}
		if len(ap.ApprovedWarnings) > 0 {
			fmt.Fprintf(&b, "  ◇ 已豁免黄灯: %s\n", strings.Join(ap.ApprovedWarnings, ", "))
		}
		for _, hint := range ap.PendingRipHints {
			fmtLabel := strings.TrimSpace(hint.Format)
			if fmtLabel == "" {
				fmtLabel = "实体"
			}
			fmt.Fprintf(&b, "  提示: 账本中存在待抓轨实体盘 [%s / %s] (item_id=%s)，如本次为该盘抓轨，请加 --attach-item %s 重新生成提案\n",
				CleanText(hint.Title), CleanText(fmtLabel), CleanText(hint.ItemID), CleanText(hint.ItemID))
		}

		fmt.Fprintf(&b, "  曲目（%d 首）:\n", len(ap.Tracks))
		for _, tr := range ap.Tracks {
			var ops []string
			if tr.StripFLACTrailing {
				ops = append(ops, "清理尾部非标准数据")
			}
			if tr.ResizeEmbedCover {
				ops = append(ops, fmt.Sprintf("内嵌封面瘦身≤%dpx", plan.MaxEmbedCoverPx))
			}
			if tr.EmbedExternalCover {
				ops = append(ops, fmt.Sprintf("嵌入外置封面≤%dpx", plan.MaxEmbedCoverPx))
			}
			ops = append(ops, tr.TagDiff...)
			opStr := "保持原标签"
			if len(ops) > 0 {
				opStr = strings.Join(ops, "；")
			}
			fmt.Fprintf(&b, "    - %s → %s [%s]\n", CleanText(tr.SourceRelPath), CleanText(tr.TargetRelPath), CleanText(opStr))
		}

		switch ap.Cover.Action {
		case "copy_best":
			fmt.Fprintf(&b, "  封面: 保留 %s → cover.jpg", CleanText(ap.Cover.SourceFileName))
			if len(ap.Cover.DroppedCovers) > 0 {
				fmt.Fprintf(&b, "（舍弃: %s）", CleanText(strings.Join(ap.Cover.DroppedCovers, ", ")))
			}
			fmt.Fprintln(&b)
		case "extract_embedded":
			fmt.Fprintf(&b, "  封面: 从 %s 内嵌封面提取 → cover.jpg\n", CleanText(ap.Cover.SourceTrackName))
		default:
			fmt.Fprintf(&b, "  封面: 无\n")
		}

		for _, sc := range ap.Sidecars {
			switch sc.Action {
			case "same_dir_lrc":
				fmt.Fprintf(&b, "  歌词: %s → %s（与曲目同目录同基名）\n", CleanText(sc.SourceRelPath), CleanText(sc.TargetRelPath))
			case "booklet":
				fmt.Fprintf(&b, "  附件: %s → %s\n", CleanText(sc.SourceRelPath), CleanText(sc.TargetRelPath))
			case "ignore":
				fmt.Fprintf(&b, "  忽略: %s（系统垃圾）\n", CleanText(sc.SourceRelPath))
			case "skip":
				fmt.Fprintf(&b, "  跳过: %s（%s）\n", CleanText(sc.SourceRelPath), CleanText(sc.Reason))
			}
		}
	}

	fmt.Fprintf(&b, "\nrequest_hash: %s\n", plan.RequestHash)
	if plan.Status == tidy.PlanStatusReady {
		pathArg := "<提案.json>"
		if strings.TrimSpace(planPath) != "" {
			pathArg = ShellQuote(planPath)
		}
		fmt.Fprintf(&b, "下一步: 保存提案后执行\n  musiclib tidy apply --plan %s --approve --confirm-hash %s\n", pathArg, plan.RequestHash)
	}
	return b.String()
}
