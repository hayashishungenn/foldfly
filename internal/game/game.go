// Package game holds pure game rules. Version tags describe stored records
// and never authorize rewriting an archived record to a newer generation.
package game

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"foldfly/internal/fold"
	"foldfly/internal/paper"
)

// Meta is the language-neutral dynamic-text contract emitted by pure logic.
// The UI consumes it with i18n.TMeta; the value is identical to i18n.Meta on
// purpose, without creating an import from logic to the i18n runtime.
type Meta struct {
	Key         string            `json:"key"`
	Vars        map[string]string `json:"vars,omitempty"`
	VarsAreKeys bool              `json:"varsAreKeys,omitempty"`
}

// NewMeta builds a metadata record with stringified variables.
func NewMeta(key string, vars map[string]string) *Meta {
	if len(vars) == 0 {
		return &Meta{Key: key}
	}
	copied := make(map[string]string, len(vars))
	for k, v := range vars {
		copied[k] = v
	}
	return &Meta{Key: key, Vars: copied}
}

// Notice keys below are existing zh source keys of data/i18n/*.json. They are
// emitted as metadata; the UI translates them with i18n.TMeta/TWith.
const (
	NoticeLegacyDraft     = "这是旧版草稿，无法验证折序是否一致。"
	NoticeInvalidRecord   = "记录无效或使用旧版折序，请重新选择配置。"
	NoticeOtherFoldEngine = "草稿使用其他折叠引擎版本，几何可能不同。"

	NoticeOtherVersionResult = "当前模型结果不同，可能来自其他版本。"

	NoticeFormatVersion = "格式版本不兼容(需要 v{version})"
	NoticeQuarantined   = "{count} 条隔离存档未参与飞行"
	NoticeTimeLimit     = "模拟达到时限，未计入纪录。"
)

// Version tags describe which fold engine / flight model produced a record.
// They are never treated as a migration instruction.
type VersionTags struct {
	FoldEngine  int
	FlightModel int
}

const (
	// CurrentFoldEngineVersion is the G11 authoritative fold engine: the
	// storage generation flipped atomically with the runtime switch, so it
	// now matches fold.FOLD_ENGINE_VERSION (6). There is no "v7 label with
	// v6 physics" window by construction.
	CurrentFoldEngineVersion = 6
	// CurrentFlightModelVersion is the G11 authoritative flight model,
	// matching aero.FLIGHT_MODEL_VERSION (7).
	CurrentFlightModelVersion = 7
	// NextFoldEngineVersion / NextFlightModelVersion are the alias of the
	// current -f6-a7 generation. Pre-G11 they named the recognised-but-
	// archived generation; after the atomic switch they equal Current*.
	// Records carrying older tags stay readable and read-only.
	NextFoldEngineVersion  = 6
	NextFlightModelVersion = 7
)

// CurrentTags returns the currently authoritative storage generation.
func CurrentTags() VersionTags {
	return VersionTags{FoldEngine: CurrentFoldEngineVersion, FlightModel: CurrentFlightModelVersion}
}

// NextTags returns the -f6-a7 storage generation.
func NextTags() VersionTags {
	return VersionTags{FoldEngine: NextFoldEngineVersion, FlightModel: NextFlightModelVersion}
}

// Suffix returns the canonical storage-key suffix (for example "-f5-a6").
func (t VersionTags) Suffix() string {
	return fmt.Sprintf("-f%d-a%d", t.FoldEngine, t.FlightModel)
}

// ParseSuffix parses a key suffix such as "-f6-a7".
func ParseSuffix(s string) (VersionTags, bool) {
	if !strings.HasPrefix(s, "-f") {
		return VersionTags{}, false
	}
	mid := strings.Index(s[2:], "-a")
	if mid < 0 {
		return VersionTags{}, false
	}
	mid += 2
	fe, err := strconv.Atoi(s[2:mid])
	if err != nil || fe < 1 {
		return VersionTags{}, false
	}
	fa, err := strconv.Atoi(s[mid+2:])
	if err != nil || fa < 1 {
		return VersionTags{}, false
	}
	return VersionTags{FoldEngine: fe, FlightModel: fa}, true
}

// TagClass classifies a storage generation relative to the authoritative
// runtime. Since the G11 atomic switch the authoritative generation is f6-a7.
type TagClass uint8

const (
	TagLegacy  TagClass = iota // f4/f5 with a5/a6, or f5-a6 after G11
	TagCurrent                 // the authoritative generation (f6-a7 at G11)
	TagNext                    // alias of the current generation since G11
	TagUnknown                 // readable and archived, but never comparable
)

// ClassifyTags reports how a generation relates to the current runtime.
func ClassifyTags(t VersionTags) TagClass {
	if t == CurrentTags() {
		return TagCurrent
	}
	if t == NextTags() {
		return TagNext
	}
	if (t.FoldEngine == 4 || t.FoldEngine == 5) && (t.FlightModel == 5 || t.FlightModel == 6) {
		return TagLegacy
	}
	return TagUnknown
}

// Comparable reports whether a record may enter current-version rankings.
// Only the authoritative generation is comparable; old-generation records
// are archived and must keep their original tags.
func (t VersionTags) Comparable() bool { return t == CurrentTags() }

// ArchiveInfo is attached to a legacy/foreign record instead of throwing it
// away. Nothing here instructs the caller to rewrite the source record.
type ArchiveInfo struct {
	Readable   bool
	Legacy     bool
	Next       bool
	Comparable bool
	Tags       VersionTags
	HasTags    bool
	Notices    []*Meta
}

func (a *ArchiveInfo) notice(meta *Meta) {
	if a != nil && meta != nil {
		a.Notices = append(a.Notices, meta)
	}
}

// AddNotice attaches a notice to archive metadata (used by subpackages).
func (a *ArchiveInfo) AddNotice(meta *Meta) {
	if a == nil {
		return
	}
	a.notice(meta)
}

// TaggedKey appends a generation suffix to an unversioned storage key.
func TaggedKey(base string, tags VersionTags) string { return base + tags.Suffix() }

// SplitTaggedKey splits a key into its base and generation suffix.
func SplitTaggedKey(key string) (base string, tags VersionTags, ok bool) {
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] != '-' {
			continue
		}
		if t, parsed := ParseSuffix(key[i:]); parsed {
			return key[:i], t, true
		}
	}
	return key, VersionTags{}, false
}

// PlaneMeta is the authoritative plane catalog entry.
type PlaneMeta struct {
	ID        string
	Steps     int
	Signature string
}

// Catalog is an immutable snapshot of plane metadata used for validation.
type Catalog struct {
	planes map[string]PlaneMeta
}

// LoadCatalog reads the embedded plane index (already signature-verified by
// internal/fold).
func LoadCatalog() (Catalog, error) {
	index, err := fold.LoadPlaneIndex()
	if err != nil {
		return Catalog{}, err
	}
	c := Catalog{planes: make(map[string]PlaneMeta, len(index.Planes))}
	for _, p := range index.Planes {
		c.planes[p.ID] = PlaneMeta{ID: p.ID, Steps: p.StepCount, Signature: p.ProgramSignature}
	}
	return c, nil
}

// Plane returns one catalog entry.
func (c Catalog) Plane(id string) (PlaneMeta, bool) {
	p, ok := c.planes[id]
	return p, ok
}

// ValidPaper reports whether id is a built-in paper sheet.
func ValidPaper(id string) bool {
	_, err := paper.BuiltinSize(paper.PaperSizeID(id))
	return err == nil
}

// ValidGSM reports whether gsm is one of the three supported basis weights.
func ValidGSM(gsm float64) bool {
	return gsm == 70 || gsm == 80 || gsm == 100
}

// ValidGrade reports whether id is a known material grade.
func ValidGrade(id string) bool {
	for _, g := range paper.Grades {
		if string(g.ID) == id {
			return true
		}
	}
	return false
}

// Finite reports whether v is a finite float (JS Number.isFinite equivalent).
func Finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// FiniteFields reports whether every supplied value is finite.
func FiniteFields(values ...float64) bool {
	for _, v := range values {
		if !Finite(v) {
			return false
		}
	}
	return true
}
