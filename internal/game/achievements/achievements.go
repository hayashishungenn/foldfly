// Package achievements evaluates the 11 pure, idempotent achievements. It
// consumes only observable summaries; records from archived generations are
// collected separately and never counted as current achievements.
package achievements

import (
	"strings"

	"foldfly/internal/game"
	"foldfly/internal/game/career"
	"foldfly/internal/game/challenge"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/ghost"
)

// GhostSummary is the best per-plane pair of free-challenge results.
type GhostSummary struct {
	Distance *float64
	Duration *float64
}

// PBSummary is the comparable part of a personal best.
type PBSummary struct {
	Score      float64
	PlayerName string
}

// AchievementContext is an immutable observable-state snapshot.
type AchievementContext struct {
	Ghosts         map[string]GhostSummary
	CompetitionPbs map[competition.Event]PBSummary
	Career         *career.State
	HasDesign      bool
}

// Achievement is one pure predicate with localised metadata.
type Achievement struct {
	ID          string
	Title       *game.Meta
	Description *game.Meta
	Check       func(AchievementContext) bool
}

func anyDistance(ctx AchievementContext, min float64) bool {
	for _, g := range ctx.Ghosts {
		if g.Distance != nil && *g.Distance >= min {
			return true
		}
	}
	return false
}

func anyDuration(ctx AchievementContext, min float64) bool {
	for _, g := range ctx.Ghosts {
		if g.Duration != nil && *g.Duration >= min {
			return true
		}
	}
	return false
}

func hasPB(ctx AchievementContext, event competition.Event) bool {
	_, ok := ctx.CompetitionPbs[event]
	return ok
}

var (
	suzy = challenge.WorldRecords[challenge.DistanceSuzanneMilestone]
	mach = challenge.WorldRecords[challenge.DistanceMach5Milestone]
	zero = challenge.WorldRecords[challenge.DurationZeroFighter]
)

// Achievements is the locked list of 11 predicates.
var Achievements = []Achievement{
	{
		ID: "first-flight", Title: game.NewMeta("第一次试飞", nil),
		Description: game.NewMeta("完成一次落地并留下个人纪录。", nil),
		Check:       func(ctx AchievementContext) bool { return len(ctx.Ghosts) > 0 },
	},
	{
		ID: "distance-50", Title: game.NewMeta("五十大关", nil),
		Description: game.NewMeta("任一机型飞出 50 m 以上。", nil),
		Check:       func(ctx AchievementContext) bool { return anyDistance(ctx, 50) },
	},
	{
		ID: "distance-69", Title: game.NewMeta("Suzanne 之壁", nil),
		Description: game.NewMeta("任一机型飞越 {value} m——{year} 年距离纪录线。", map[string]string{
			"value": challenge.FormatRecord(suzy.Value), "year": suzy.Date[:4],
		}),
		Check: func(ctx AchievementContext) bool { return anyDistance(ctx, suzy.Value) },
	},
	{
		ID: "distance-88", Title: game.NewMeta("里程碑 {value} m", map[string]string{"value": challenge.FormatRecord(mach.Value)}),
		Description: game.NewMeta("任一机型飞越 {value} m——{year} 年 Boeing 团队历史里程碑。", map[string]string{
			"value": challenge.FormatRecord(mach.Value), "year": mach.Date[:4],
		}),
		Check: func(ctx AchievementContext) bool { return anyDistance(ctx, mach.Value) },
	},
	{
		ID: "duration-20", Title: game.NewMeta("廿秒滞空", nil),
		Description: game.NewMeta("任一机型滞空 20 s 以上。", nil),
		Check:       func(ctx AchievementContext) bool { return anyDuration(ctx, 20) },
	},
	{
		ID: "duration-29", Title: game.NewMeta("{value} 秒里程碑", map[string]string{"value": challenge.FormatRecord(zero.Value)}),
		Description: game.NewMeta("任一机型滞空 {value} s 以上——{year} 年历史里程碑线。", map[string]string{
			"value": challenge.FormatRecord(zero.Value), "year": zero.Date[:4],
		}),
		Check: func(ctx AchievementContext) bool { return anyDuration(ctx, zero.Value) },
	},
	{
		ID: "accuracy-heart", Title: game.NewMeta("靶心之友", nil),
		Description: game.NewMeta("正式赛精准赛留下个人最佳(距靶 3 m 内)。", nil),
		Check: func(ctx AchievementContext) bool {
			pb, ok := ctx.CompetitionPbs[competition.EventAccuracy]
			return ok && pb.Score <= 3
		},
	},
	{
		ID: "competition-all", Title: game.NewMeta("三项目全能", nil),
		Description: game.NewMeta("距离、滞空、精准三个正式赛项目都有个人最佳。", nil),
		Check: func(ctx AchievementContext) bool {
			return hasPB(ctx, competition.EventDistance) && hasPB(ctx, competition.EventDuration) && hasPB(ctx, competition.EventAccuracy)
		},
	},
	{
		ID: "career-three", Title: game.NewMeta("生涯三级跳", nil),
		Description: game.NewMeta("完成任意 3 个生涯关卡。", nil),
		Check: func(ctx AchievementContext) bool {
			if ctx.Career == nil {
				return false
			}
			done, _ := career.Progress(*ctx.Career)
			return done >= 3
		},
	},
	{
		ID: "career-all", Title: game.NewMeta("殿堂殿堂", nil),
		Description: game.NewMeta("完成全部生涯关卡。", nil),
		Check: func(ctx AchievementContext) bool {
			if ctx.Career == nil {
				return false
			}
			done, total := career.Progress(*ctx.Career)
			return done >= total && total > 0
		},
	},
	{
		ID: "freestyle-designer", Title: game.NewMeta("自由设计师", nil),
		Description: game.NewMeta("在自由设计台保存过一架自己的纸飞机。", nil),
		Check:       func(ctx AchievementContext) bool { return ctx.HasDesign },
	},
}

// Evaluate returns one entry per achievement, deterministic for a given ctx.
func Evaluate(ctx AchievementContext) map[string]bool {
	out := make(map[string]bool, len(Achievements))
	for _, a := range Achievements {
		out[a.ID] = a.Check(ctx)
	}
	return out
}

// IDs returns the locked achievement order.
func IDs() []string {
	out := make([]string, 0, len(Achievements))
	for _, a := range Achievements {
		out = append(out, a.ID)
	}
	return out
}

// CollectInfo reports archived keys that were deliberately not counted.
type CollectInfo struct {
	Archived []string
	Notices  []*game.Meta
}

// DesignStorageKey is the freestyle design save key (plus optional new suffix).
const DesignStorageKey = "foldfly-design-v1"

// Collect aggregates observable state from storage keys without mutating any
// of them. Unknown, foreign-generation and corrupt entries are skipped with a
// notice rather than treated as current achievements.
func Collect(read func(string) string, keys []string) (AchievementContext, CollectInfo) {
	ctx := AchievementContext{
		Ghosts: map[string]GhostSummary{}, CompetitionPbs: map[competition.Event]PBSummary{},
	}
	info := CollectInfo{Archived: []string{}, Notices: []*game.Meta{}}
	cat, err := game.LoadCatalog()
	if err != nil {
		return ctx, info
	}
	for _, key := range keys {
		raw := ""
		if read != nil {
			raw = read(key)
		}
		if raw == "" {
			continue
		}
		if gi, ok := ghost.ParseKey(key); ok {
			if gi.Class != game.TagCurrent || !gi.Verify(cat) {
				info.Archived = append(info.Archived, key)
				info.Notices = append(info.Notices, game.NewMeta(game.NoticeOtherVersionResult, nil))
				continue
			}
			f, _ := ghost.DecodeGhost(raw, gi.Mode)
			if f == nil {
				continue
			}
			summary := ctx.Ghosts[gi.Plane]
			if gi.Mode == ghost.ModeDistance {
				if summary.Distance == nil || f.Distance > *summary.Distance {
					v := f.Distance
					summary.Distance = &v
				}
			} else if summary.Duration == nil || f.Duration > *summary.Duration {
				v := f.Duration
				summary.Duration = &v
			}
			ctx.Ghosts[gi.Plane] = summary
			continue
		}
		if pi, ok := competition.ParsePbKey(key); ok {
			if pi.Class != game.TagCurrent {
				info.Archived = append(info.Archived, key)
				info.Notices = append(info.Notices, game.NewMeta(game.NoticeOtherVersionResult, nil))
				continue
			}
			pb, decoded := competition.DecodePb(raw, pi.Event)
			if pb == nil || decoded.Invalid || !decoded.Archive.Comparable {
				continue
			}
			ctx.CompetitionPbs[pi.Event] = PBSummary{Score: pb.Score, PlayerName: pb.PlayerName}
			continue
		}
		if key == career.StorageKey || strings.HasPrefix(key, career.StorageKey+"-f") {
			state, decoded := career.Decode(raw)
			if state == nil || !decoded.Archive.Comparable {
				info.Archived = append(info.Archived, key)
				info.Notices = append(info.Notices, game.NewMeta(game.NoticeLegacyCareer, nil))
				continue
			}
			ctx.Career = state
			continue
		}
		base, _, _ := game.SplitTaggedKey(key)
		if base == DesignStorageKey {
			ctx.HasDesign = true
		}
	}
	return ctx, info
}
