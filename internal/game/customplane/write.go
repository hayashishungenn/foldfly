package customplane

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"foldfly/internal/game"
)

// CreatePlane is the TS-named alias of Create.
func CreatePlane(input CreateInput, now string) (Plane, error) { return Create(input, now) }

// RevisePlane is the TS-named alias of Revise.
func RevisePlane(plane Plane, patch Patch, now string) (Plane, error) {
	return Revise(plane, patch, now)
}

// ErrInvalidPlane is returned by write paths that would produce data failing
// Validate. It carries no UI copy; the caller decides how to present it.
var ErrInvalidPlane = errors.New("invalid custom plane")

// NewID mirrors the TS cp/v prefix generator using stdlib randomness only.
func NewID(prefix string) string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		// A time-based suffix keeps the generator deterministic enough for an
		// ID while avoiding any platform dependency.
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixNano(), hex.EncodeToString(buf))
}

// CreateInput is the complete snapshot needed to create a custom plane.
type CreateInput struct {
	Name        string
	Description string
	Origin      string // original | derived
	DerivedFrom string
	Paper       string
	Gsm         float64
	Grade       string
	Creases     []Crease
	FoldQuality *float64
	Adjustments map[string]Adjustment
	Trim        Trim
	Preview     *Preview
}

// Create builds a plane with one immutable version. An empty now value uses
// the current UTC instant; all tags are written from current constants.
func Create(input CreateInput, now string) (Plane, error) {
	if now == "" {
		now = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	origin := input.Origin
	if origin == "" {
		origin = "original"
	}
	quality := 1.0
	if input.FoldQuality != nil {
		quality = *input.FoldQuality
	}
	adjustments := input.Adjustments
	if adjustments == nil {
		adjustments = map[string]Adjustment{}
	}
	version := Version{
		ID: NewID("v"), Paper: input.Paper, Gsm: input.Gsm, Grade: input.Grade,
		Creases: append([]Crease{}, input.Creases...), FoldQuality: quality,
		Adjustments: cloneAdjustments(adjustments), Trim: input.Trim,
		FoldEngineVersion: game.CurrentFoldEngineVersion, DesignVersion: DesignVersion,
		CreatedAt: now, Preview: input.Preview, FlightIDs: []string{},
	}
	plane := Plane{
		ID: NewID("cp"), Name: strings.TrimSpace(input.Name), Description: input.Description,
		Origin: origin, CreatedAt: now, ModifiedAt: now,
		CurrentVersionID: version.ID, Versions: []Version{version},
		Favorite: false, GeometryVersion: 1, FormatVersion: FormatVersion,
	}
	if input.DerivedFrom != "" {
		plane.DerivedFrom = &input.DerivedFrom
	}
	if !Validate(plane) {
		return Plane{}, ErrInvalidPlane
	}
	return plane, nil
}

// Patch is the geometry/material subset that may change in a revision. Nil
// fields keep the incumbent value; version tags are always inherited, never
// upgraded by a revision.
type Patch struct {
	Paper       *string
	Gsm         *float64
	Grade       *string
	Creases     *[]Crease
	FoldQuality *float64
	Adjustments *map[string]Adjustment
	Trim        *Trim
	Preview     *Preview
}

func cloneAdjustments(in map[string]Adjustment) map[string]Adjustment {
	out := make(map[string]Adjustment, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneVersion(v Version) Version {
	out := v
	out.Creases = append([]Crease{}, v.Creases...)
	out.Adjustments = cloneAdjustments(v.Adjustments)
	out.FlightIDs = append([]string{}, v.FlightIDs...)
	return out
}

// Revise always appends a new version; trimmed versions leave tombstones so
// historical flight references remain addressable by version ID.
func Revise(plane Plane, patch Patch, now string) (Plane, error) {
	if !Validate(plane) {
		return plane, ErrInvalidPlane
	}
	current, ok := CurrentVersion(plane)
	if !ok {
		return plane, ErrInvalidPlane
	}
	next := cloneVersion(current)
	if patch.Paper != nil {
		next.Paper = *patch.Paper
	}
	if patch.Gsm != nil {
		next.Gsm = *patch.Gsm
	}
	if patch.Grade != nil {
		next.Grade = *patch.Grade
	}
	if patch.Creases != nil {
		next.Creases = append([]Crease{}, (*patch.Creases)...)
	}
	if patch.FoldQuality != nil {
		next.FoldQuality = *patch.FoldQuality
	}
	if patch.Adjustments != nil {
		next.Adjustments = cloneAdjustments(*patch.Adjustments)
	}
	if patch.Trim != nil {
		next.Trim = *patch.Trim
	}
	if patch.Preview != nil {
		next.Preview = patch.Preview
	}
	next.ID = NewID("v")
	next.CreatedAt = now
	if !validVersion(next) {
		return plane, ErrInvalidPlane
	}
	all := append(append([]Version{}, plane.Versions...), next)
	overflow := len(all) - MaxVersions
	if overflow < 0 {
		overflow = 0
	}
	dropped := all[:overflow]
	plane.Versions = append([]Version{}, all[overflow:]...)
	if overflow > 0 {
		retired := append([]Retired{}, plane.RetiredVersions...)
		for _, v := range dropped {
			retired = append(retired, Retired{ID: v.ID, FlightIDs: append([]string{}, v.FlightIDs...)})
		}
		if len(retired) > MaxVersions {
			retired = retired[len(retired)-MaxVersions:]
		}
		plane.RetiredVersions = retired
	}
	plane.ModifiedAt = now
	plane.CurrentVersionID = next.ID
	plane.GeometryVersion++
	if !Validate(plane) {
		return plane, ErrInvalidPlane
	}
	return plane, nil
}

// AttachFlightReference registers a score ID against a retained or retired
// version. It never changes geometry, tags or the current version pointer.
func AttachFlightReference(plane Plane, versionID, flightID string) (Plane, error) {
	if !Validate(plane) || flightID == "" {
		return plane, ErrInvalidPlane
	}
	found := false
	plane.Versions = append([]Version{}, plane.Versions...)
	for i := range plane.Versions {
		if plane.Versions[i].ID == versionID {
			plane.Versions[i].FlightIDs = append(append([]string{}, plane.Versions[i].FlightIDs...), flightID)
			found = true
		}
	}
	if !found && len(plane.RetiredVersions) > 0 {
		plane.RetiredVersions = append([]Retired{}, plane.RetiredVersions...)
		for i := range plane.RetiredVersions {
			if plane.RetiredVersions[i].ID == versionID {
				plane.RetiredVersions[i].FlightIDs = append(append([]string{}, plane.RetiredVersions[i].FlightIDs...), flightID)
				found = true
			}
		}
	}
	if !found {
		return plane, errors.New("version not found")
	}
	return plane, nil
}

// ExportInfo describes the generation of an exported plane. Exporting is an
// explicit path: the recorded version tags are carried through unchanged.
type ExportInfo struct {
	Archive game.ArchiveInfo
	Err     error
}

// ExportPlaneDetailed serialises a plane and reports whether its snapshots
// belong to an archived generation. It never calls a migrate step.
func ExportPlaneDetailed(p Plane) (string, *ExportInfo) {
	raw, err := ExportPlane(p)
	if err != nil {
		return "", &ExportInfo{Err: err}
	}
	info := &ExportInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true}}
	for _, v := range p.Versions {
		if v.FoldEngineVersion == game.CurrentFoldEngineVersion && v.DesignVersion == DesignVersion {
			continue
		}
		info.Archive.Legacy = true
		info.Archive.Comparable = false
		info.Archive.HasTags = true
		info.Archive.Tags = game.VersionTags{FoldEngine: v.FoldEngineVersion, FlightModel: game.CurrentFlightModelVersion}
		info.Archive.AddNotice(game.NewMeta(game.NoticeOtherVersionResult, nil))
		break
	}
	return raw, info
}
