package game_test

import (
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/i18n"
)

func TestVersionTagsAreG11(t *testing.T) {
	if game.CurrentTags() != (game.VersionTags{FoldEngine: 6, FlightModel: 7}) {
		t.Fatalf("G11 authoritative tags mismatch: %+v", game.CurrentTags())
	}
	if game.NextTags().Suffix() != "-f6-a7" {
		t.Fatalf("next tags: %s", game.NextTags().Suffix())
	}
	for _, tc := range []struct {
		tag  game.VersionTags
		want game.TagClass
	}{
		{game.VersionTags{FoldEngine: 6, FlightModel: 7}, game.TagCurrent},
		{game.VersionTags{FoldEngine: 5, FlightModel: 6}, game.TagLegacy},
		{game.VersionTags{FoldEngine: 4, FlightModel: 5}, game.TagLegacy},
		{game.VersionTags{FoldEngine: 5, FlightModel: 5}, game.TagLegacy},
		{game.NextTags(), game.TagCurrent},
		{game.VersionTags{FoldEngine: 9, FlightModel: 9}, game.TagUnknown},
	} {
		if got := game.ClassifyTags(tc.tag); got != tc.want {
			t.Errorf("classify %+v = %d, want %d", tc.tag, got, tc.want)
		}
	}
	oldTags := game.VersionTags{FoldEngine: 5, FlightModel: 6}
	if oldTags.Comparable() {
		t.Fatal("archived generations must not be comparable")
	}
	// NextTags is an alias of the current generation since G11.
	if !game.NextTags().Comparable() {
		t.Fatal("next alias must stay comparable")
	}
}

func TestTaggedKeySplitAndEncoding(t *testing.T) {
	key := game.TaggedKey("foldfly-ghost-v4-dart-distance-ea86ebc6", game.NextTags())
	base, tags, ok := game.SplitTaggedKey(key)
	if !ok || tags != game.NextTags() || !strings.HasSuffix(key, "-f6-a7") {
		t.Fatalf("key parse failed: %q %+v %v", base, tags, ok)
	}
	if got := game.EncodeURIComponent("a b+c!/()*'"); got != "a%20b%2Bc!%2F()*'" {
		t.Fatalf("encodeURIComponent = %s", got)
	}
}

func TestNoticesConsumedViaI18nMeta(t *testing.T) {
	if problems := i18n.Validate(); len(problems) > 0 {
		t.Fatalf("dictionary parity: %v", problems)
	}
	for _, key := range []string{
		game.NoticeLegacyShare, game.NoticeOtherVersionResult, game.NoticeLegacyCareer,
		game.NoticeQuarantined, game.NoticeFormatVersion,
	} {
		if i18n.T(i18n.EN, key) == "" {
			t.Errorf("missing translation for %s", key)
		}
	}
	meta := game.NewMeta(game.NoticeQuarantined, map[string]string{"count": "3"})
	consumed := &i18n.Meta{Key: meta.Key, Vars: i18n.Vars(meta.Vars), VarsAreKeys: meta.VarsAreKeys}
	if got := i18n.TMeta(i18n.EN, consumed, ""); got != "3 quarantined saves not used for flight" {
		t.Errorf("TMeta = %q", got)
	}
	if got := i18n.TWith(i18n.ZH, "", "这是旧版分享链接，折序是否一致无法验证。", nil); got == "" {
		t.Error("TWith fallback empty")
	}
}
