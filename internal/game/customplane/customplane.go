// Package custom-plane implements versioned custom-plane data with read-only
// legacy import. There is deliberately no migratePlane: old fold/design
// versions keep their original tags and are marked incomparable.
package customplane

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"foldfly/internal/game"
)

const (
	FormatVersion  = 1
	MaxImportBytes = 200000
	MaxCreases     = 40
	MaxVersions    = 30
	DesignVersion  = 1
)

// Preview is the geometry/material snapshot shown in the hangar.
type Preview struct {
	SpanM        float64 `json:"spanM"`
	WingAreaM2   float64 `json:"wingAreaM2"`
	MassKg       float64 `json:"massKg"`
	StaticMargin float64 `json:"staticMargin"`
}

// Crease is one freestyle crease in a version snapshot.
type Crease struct {
	A     [2]float64 `json:"a"`
	B     [2]float64 `json:"b"`
	Kind  string     `json:"kind"`
	Layer string     `json:"layer"`
	Open  *bool      `json:"open,omitempty"`
}

// Adjustment is a crease offset (ax, ay, bx, by).
type Adjustment struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

// Trim is the trim snapshot; boundaries match the shared trim authority.
type Trim struct {
	DihedralLeft  float64 `json:"dihedralLeft"`
	DihedralRight float64 `json:"dihedralRight"`
	Winglet       float64 `json:"winglet"`
	TrailingEdge  float64 `json:"trailingEdge"`
}

// MigratedFrom records a historical source generation for UI notice only.
type MigratedFrom struct {
	FoldEngineVersion *int `json:"foldEngineVersion,omitempty"`
	DesignVersion     *int `json:"designVersion,omitempty"`
}

// Version is one immutable geometry snapshot.
type Version struct {
	ID                string                `json:"id"`
	Paper             string                `json:"paper"`
	Gsm               float64               `json:"gsm"`
	Grade             string                `json:"grade"`
	Creases           []Crease              `json:"creases"`
	FoldQuality       float64               `json:"foldQuality"`
	Adjustments       map[string]Adjustment `json:"adjustments"`
	Trim              Trim                  `json:"trim"`
	FoldEngineVersion int                   `json:"foldEngineVersion"`
	DesignVersion     int                   `json:"designVersion"`
	MigratedFrom      *MigratedFrom         `json:"migratedFrom,omitempty"`
	CreatedAt         string                `json:"createdAt"`
	Preview           *Preview              `json:"preview,omitempty"`
	FlightIDs         []string              `json:"flightIds"`
}

// Retired is a tombstone preserving score references of trimmed versions.
type Retired struct {
	ID        string   `json:"id"`
	FlightIDs []string `json:"flightIds"`
}

// Plane is one custom-plane record.
type Plane struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	Origin           string    `json:"origin"`
	DerivedFrom      *string   `json:"derivedFrom,omitempty"`
	CreatedAt        string    `json:"createdAt"`
	ModifiedAt       string    `json:"modifiedAt"`
	CurrentVersionID string    `json:"currentVersionId"`
	Versions         []Version `json:"versions"`
	RetiredVersions  []Retired `json:"retiredVersions,omitempty"`
	Favorite         bool      `json:"favorite"`
	LastUsedAt       *string   `json:"lastUsedAt,omitempty"`
	GeometryVersion  int       `json:"geometryVersion"`
	FormatVersion    int       `json:"formatVersion"`
}

// ImportInfo describes why a plane is archived; no rewriting is performed.
type ImportInfo struct {
	Archive game.ArchiveInfo
	Invalid bool
	Reason  *game.Meta
}

func invalid(meta *game.Meta) *ImportInfo {
	return &ImportInfo{Invalid: true, Reason: meta}
}

var adjustmentKey = regexp.MustCompile(`^\d+:\d+$`)

func validISO(s string) bool {
	if s == "" {
		return false
	}
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

func validPreview(p *Preview) bool {
	if p == nil {
		return true
	}
	return game.FiniteFields(p.SpanM, p.WingAreaM2, p.MassKg, p.StaticMargin) &&
		p.SpanM >= 0 && p.WingAreaM2 >= 0 && p.MassKg >= 0 && p.StaticMargin >= 0
}

func coord(v float64) bool { return game.Finite(v) && v >= 0 && v <= 1 }

func validCrease(c Crease) bool {
	if !coord(c.A[0]) || !coord(c.A[1]) || !coord(c.B[0]) || !coord(c.B[1]) || c.A == c.B {
		return false
	}
	if c.Kind != "valley" && c.Kind != "mountain" || c.Layer != "all" && c.Layer != "top" {
		return false
	}
	return c.Open == nil || *c.Open == true || *c.Open == false
}

func validTrim(t Trim) bool {
	return game.FiniteFields(t.DihedralLeft, t.DihedralRight, t.Winglet, t.TrailingEdge) &&
		abs(t.DihedralLeft) <= 20 && abs(t.DihedralRight) <= 20 && abs(t.Winglet) <= 90 && abs(t.TrailingEdge) <= 10
}

func validAdjustments(a map[string]Adjustment) bool {
	for key, v := range a {
		if !adjustmentKey.MatchString(key) || !game.FiniteFields(v.AX, v.AY, v.BX, v.BY) ||
			abs(v.AX) > 0.04 || abs(v.AY) > 0.04 || abs(v.BX) > 0.04 || abs(v.BY) > 0.04 {
			return false
		}
	}
	return true
}

func validVersion(v Version) bool {
	if v.ID == "" || !validISO(v.CreatedAt) || !game.ValidPaper(v.Paper) || !game.ValidGSM(v.Gsm) || !game.ValidGrade(v.Grade) {
		return false
	}
	if len(v.Creases) > MaxCreases || !validTrim(v.Trim) || !validAdjustments(v.Adjustments) || !validPreview(v.Preview) {
		return false
	}
	if !game.Finite(v.FoldQuality) || v.FoldQuality < 0 || v.FoldQuality > 1 {
		return false
	}
	// Known generations are readable; none is silently re-labelled by import.
	if v.FoldEngineVersion != 4 && v.FoldEngineVersion != game.CurrentFoldEngineVersion &&
		v.FoldEngineVersion != game.NextFoldEngineVersion {
		return false
	}
	if v.DesignVersion != DesignVersion {
		return false
	}
	for _, c := range v.Creases {
		if !validCrease(c) {
			return false
		}
	}
	for _, id := range v.FlightIDs {
		if id == "" {
			return false
		}
	}
	return true
}

// Validate checks the full plane structure without changing any field.
func Validate(p Plane) bool {
	if p.FormatVersion != FormatVersion || p.ID == "" || p.Name == "" || p.Description == "" {
		return false
	}
	if p.Origin != "original" && p.Origin != "derived" || !validISO(p.CreatedAt) || !validISO(p.ModifiedAt) {
		return false
	}
	if p.LastUsedAt != nil && !validISO(*p.LastUsedAt) || p.GeometryVersion < 1 {
		return false
	}
	if p.CurrentVersionID == "" || len(p.Versions) < 1 || len(p.Versions) > MaxVersions {
		return false
	}
	if len(p.RetiredVersions) > MaxVersions {
		return false
	}
	for _, r := range p.RetiredVersions {
		if r.ID == "" {
			return false
		}
		for _, id := range r.FlightIDs {
			if id == "" {
				return false
			}
		}
	}
	found := false
	for _, v := range p.Versions {
		if !validVersion(v) {
			return false
		}
		if v.ID == p.CurrentVersionID {
			found = true
		}
	}
	return found
}

// ImportPlane validates raw data and reports archived generations. It never
// rewrites foldEngineVersion/designVersion and never uses a migrate step.
func ImportPlane(raw string) (Plane, *ImportInfo) {
	if raw == "" || len(raw) > MaxImportBytes {
		return Plane{}, invalid(game.NewMeta("文件为空或超过 200 KB 上限", nil))
	}
	var p Plane
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return Plane{}, invalid(game.NewMeta("不是有效的 JSON 文件", nil))
	}
	if p.FormatVersion != FormatVersion {
		return Plane{}, invalid(game.FormatVersionMeta(p.FormatVersion))
	}
	if !Validate(p) {
		return Plane{}, invalid(game.NewMeta("机型数据字段缺失或非法(纸张/材质/折痕/调校/版本)", nil))
	}
	info := &ImportInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true}}
	for _, v := range p.Versions {
		if v.FoldEngineVersion != game.CurrentFoldEngineVersion || v.DesignVersion != DesignVersion {
			info.Archive.Legacy, info.Archive.Comparable = true, false
			info.Archive.Tags = game.VersionTags{FoldEngine: v.FoldEngineVersion, FlightModel: game.CurrentFlightModelVersion}
			info.Archive.HasTags = true
			info.Archive.Notices = append(info.Archive.Notices, game.NewMeta(game.NoticeOtherVersionResult, nil))
			break
		}
	}
	return p, info
}

// ExportPlane serialises a plane, preserving its recorded versions.
func ExportPlane(p Plane) (string, error) {
	if !Validate(p) {
		return "", fmt.Errorf("%s", "机型数据字段缺失或非法(纸张/材质/折痕/调校/版本)")
	}
	b, err := json.MarshalIndent(p, "", "  ")
	return string(b), err
}

// CurrentVersion returns the version selected by currentVersionId.
func CurrentVersion(p Plane) (Version, bool) {
	for _, v := range p.Versions {
		if v.ID == p.CurrentVersionID {
			return v, true
		}
	}
	return Version{}, false
}

// AllFlightIds returns score references from current and retired versions.
func AllFlightIds(p Plane) []string {
	out := []string{}
	for _, v := range p.Versions {
		out = append(out, v.FlightIDs...)
	}
	for _, r := range p.RetiredVersions {
		out = append(out, r.FlightIDs...)
	}
	return out
}

// HistoricalFlightIds returns a specific version's score references.
func HistoricalFlightIds(p Plane, versionID string) []string {
	for _, v := range p.Versions {
		if v.ID == versionID {
			return append([]string{}, v.FlightIDs...)
		}
	}
	for _, r := range p.RetiredVersions {
		if r.ID == versionID {
			return append([]string{}, r.FlightIDs...)
		}
	}
	return nil
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
