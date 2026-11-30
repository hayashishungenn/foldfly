// Package share implements the #flight= / #design= hash codecs with legacy
// read-only isolation. Old links stay readable and keep their own version
// fields; decoding never rewrites or re-labels a link.
package share

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"foldfly/internal/game"
)

// CreaseOffset is an optional fold-crease offset in share links.
type CreaseOffset struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

// TrimConfig mirrors the optional trim block of a share link.
type TrimConfig struct {
	DihedralLeft  float64 `json:"dihedralLeft"`
	DihedralRight float64 `json:"dihedralRight"`
	Winglet       float64 `json:"winglet"`
	TrailingEdge  float64 `json:"trailingEdge"`
}

// SharedFlight mirrors src/game/share.ts. Pointer fields distinguish an
// absent legacy field from a present zero value.
type SharedFlight struct {
	Version           int                     `json:"version"`
	Plane             string                  `json:"plane"`
	Paper             string                  `json:"paper"`
	Gsm               float64                 `json:"gsm"`
	Angle             float64                 `json:"angle"`
	Speed             float64                 `json:"speed"`
	Wind              float64                 `json:"wind"`
	Crosswind         *float64                `json:"crosswind,omitempty"`
	Step              int                     `json:"step"`
	Grade             *string                 `json:"grade,omitempty"`
	FoldQuality       *float64                `json:"foldQuality,omitempty"`
	Creases           map[string]CreaseOffset `json:"creases,omitempty"`
	Trim              *TrimConfig             `json:"trim,omitempty"`
	FoldSignature     string                  `json:"foldSignature,omitempty"`
	FoldEngineVersion *int                    `json:"foldEngineVersion,omitempty"`
	ModelVersion      *int                    `json:"modelVersion,omitempty"`
	Challenge         *string                 `json:"challenge,omitempty"`
	Result            *game.Result            `json:"result,omitempty"`
}

// DecodeInfo describes the generation of a decoded link. Invalid input is
// reported as data (with a reason meta), never by discarding a valid old
// record because its version is different.
type DecodeInfo struct {
	Archive game.ArchiveInfo
	Invalid bool
	Reason  *game.Meta
}

func invalid(reason string) *DecodeInfo {
	return &DecodeInfo{Invalid: true, Reason: &game.Meta{Key: reason}}
}

// EncodeFlight builds a current-generation #flight= link. A record carrying
// foreign version tags is refused: encoding would silently re-label it.
func EncodeFlight(input SharedFlight) (string, error) {
	if input.FoldEngineVersion != nil && *input.FoldEngineVersion != game.CurrentFoldEngineVersion {
		return "", fmt.Errorf("archive fold engine v%d cannot be re-labelled", *input.FoldEngineVersion)
	}
	if input.ModelVersion != nil && *input.ModelVersion != game.CurrentFlightModelVersion {
		return "", fmt.Errorf("archive flight model v%d cannot be re-labelled", *input.ModelVersion)
	}
	cat, err := game.LoadCatalog()
	if err != nil {
		return "", err
	}
	p, ok := cat.Plane(input.Plane)
	if !ok {
		return "", fmt.Errorf("unknown plane %s", input.Plane)
	}
	if input.FoldSignature == "" || input.FoldSignature != p.Signature {
		return "", fmt.Errorf("legacy fold signature cannot be re-labelled")
	}
	out := input
	out.FoldSignature = p.Signature
	fe, fm := game.CurrentFoldEngineVersion, game.CurrentFlightModelVersion
	out.FoldEngineVersion, out.ModelVersion = &fe, &fm
	b, err := game.CanonicalJSON(out)
	if err != nil {
		return "", err
	}
	return "#flight=" + game.EncodeURIComponent(string(b)), nil
}

// EncodeArchivedFlight serialises an already-decoded record byte-for-byte
// from its own fields, preserving legacy/next-generation version tags.
func EncodeArchivedFlight(input SharedFlight) (string, error) {
	b, err := game.CanonicalJSON(input)
	if err != nil {
		return "", err
	}
	return "#flight=" + game.EncodeURIComponent(string(b)), nil
}

// DecodeFlight validates a #flight= hash and returns its generation metadata.
func DecodeFlight(hash string) (*SharedFlight, *DecodeInfo) {
	if !strings.HasPrefix(hash, "#flight=") {
		return nil, invalid(game.NoticeShareInvalid)
	}
	raw, err := url.QueryUnescape(strings.ReplaceAll(hash[len("#flight="):], "+", "%2B"))
	if err != nil {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if len(raw) > 100000 {
		return nil, invalid(game.NoticeShareInvalid)
	}
	var flight SharedFlight
	if err := json.Unmarshal([]byte(raw), &flight); err != nil {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if flight.Version != 1 {
		return nil, invalid(game.NoticeShareInvalid)
	}
	cat, err := game.LoadCatalog()
	if err != nil {
		return nil, invalid(game.NoticeShareInvalid)
	}
	plane, ok := cat.Plane(flight.Plane)
	if !ok || !game.ValidPaper(flight.Paper) || !game.ValidGSM(flight.Gsm) || flight.Step != plane.Steps {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if flight.Grade != nil && !game.ValidGrade(*flight.Grade) {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if !validRange(flight.Angle, 0, 75) || !validRange(flight.Speed, 6, 28) || !validRange(flight.Wind, -4, 4) {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if flight.Crosswind != nil && !validRange(*flight.Crosswind, -4, 4) {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if flight.FoldQuality != nil && !validRange(*flight.FoldQuality, 0, 1) {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if flight.Challenge != nil && *flight.Challenge != "distance" && *flight.Challenge != "duration" {
		return nil, invalid(game.NoticeShareInvalid)
	}
	if !validCreases(flight.Creases) || !validTrim(flight.Trim) || !validResult(flight.Result) {
		return nil, invalid(game.NoticeShareInvalid)
	}

	info := &DecodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true}}
	if flight.FoldSignature == "" {
		info.Archive.AddNotice(game.NewMeta(game.NoticeLegacyShare, nil))
		info.Archive.Comparable = false
	} else if flight.FoldSignature != plane.Signature {
		// An old (f4) fold sequence cannot be proven identical to the current
		// program. Keep it readable but mark it incomparable.
		info.Archive.AddNotice(game.NewMeta(game.NoticeLegacyShare, nil))
		info.Archive.Comparable = false
	}
	if flight.FoldEngineVersion == nil {
		info.Archive.AddNotice(game.NewMeta(game.NoticeNoFoldEngine, nil))
		info.Archive.Comparable = false
	} else {
		info.Archive.Tags.FoldEngine = *flight.FoldEngineVersion
		info.Archive.HasTags = true
		if *flight.FoldEngineVersion != game.CurrentFoldEngineVersion {
			info.Archive.AddNotice(game.NewMeta(game.NoticeOtherFoldEngine, nil))
			info.Archive.Comparable = false
		}
	}
	if flight.ModelVersion == nil {
		info.Archive.AddNotice(game.NewMeta(game.NoticeNoFlightModel, nil))
		info.Archive.Comparable = false
	} else {
		info.Archive.Tags.FlightModel = *flight.ModelVersion
		info.Archive.HasTags = true
		if *flight.ModelVersion != game.CurrentFlightModelVersion {
			info.Archive.AddNotice(game.NewMeta(game.NoticeOtherFlightModel, nil))
			info.Archive.Comparable = false
		}
	}
	if info.Archive.HasTags {
		switch game.ClassifyTags(info.Archive.Tags) {
		case game.TagLegacy:
			info.Archive.Legacy = true
		case game.TagNext:
			info.Archive.Next = true
			info.Archive.Legacy = true
		case game.TagUnknown:
			info.Archive.Legacy = true
		}
	} else {
		info.Archive.Legacy = true
	}
	return &flight, info
}

// MatchesSharedResult compares two user-provided scores with the TS tolerance.
func MatchesSharedResult(a, b game.Result) bool {
	return abs(a.Distance-b.Distance) < 1e-4 && abs(a.Duration-b.Duration) < 1e-4 && abs(a.Height-b.Height) < 1e-4
}

// ResultForShare only replaces an incoming shared score with a settled local
// replay; an unsettled simulation never overwrites the shared value.
func ResultForShare(flight *game.Flight, finished bool, incoming *game.Result) *game.Result {
	if flight == nil {
		return incoming
	}
	if !finished || !flight.Landed {
		return nil
	}
	return &game.Result{Distance: flight.Distance, Duration: flight.Duration, Height: flight.Height}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func validRange(v, min, max float64) bool {
	return game.Finite(v) && v >= min && v <= max
}

var creaseKey = regexp.MustCompile(`^\d+:\d+$`)

func validCreases(creases map[string]CreaseOffset) bool {
	if len(creases) > 60 {
		return false
	}
	for key, c := range creases {
		if !creaseKey.MatchString(key) {
			return false
		}
		if !game.FiniteFields(c.AX, c.AY, c.BX, c.BY) {
			return false
		}
		if abs(c.AX) > 0.04 || abs(c.AY) > 0.04 || abs(c.BX) > 0.04 || abs(c.BY) > 0.04 {
			return false
		}
	}
	return true
}

func validTrim(t *TrimConfig) bool {
	if t == nil {
		return true
	}
	return game.FiniteFields(t.DihedralLeft, t.DihedralRight, t.Winglet, t.TrailingEdge) &&
		abs(t.DihedralLeft) <= 20 && abs(t.DihedralRight) <= 20 && abs(t.Winglet) <= 90 && abs(t.TrailingEdge) <= 10
}

func validResult(r *game.Result) bool {
	if r == nil {
		return true
	}
	return game.FiniteFields(r.Distance, r.Duration, r.Height) && abs(r.Distance) <= 1e6 &&
		r.Duration > 0 && r.Duration <= 60 && r.Height >= 0 && r.Height <= 1e6
}
