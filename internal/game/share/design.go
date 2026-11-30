package share

import (
	"encoding/json"
	"net/url"
	"strings"

	"foldfly/internal/game"
)

// Crease is one freestyle-design crease (src/fold/freestyle.ts).
type Crease struct {
	A     [2]float64 `json:"a"`
	B     [2]float64 `json:"b"`
	Kind  string     `json:"kind"`
	Layer string     `json:"layer"`
	Open  bool       `json:"open,omitempty"`
}

// Design is the portable #design= payload.
type Design struct {
	Version   int      `json:"version"`
	Sheet     string   `json:"sheet"`
	Name      string   `json:"name"`
	Creases   []Crease `json:"creases"`
	Signature string   `json:"signature,omitempty"`
}

type designSignatureInput struct {
	Sheet   string   `json:"sheet"`
	Creases []Crease `json:"creases"`
}

// DesignSignature reproduces hashCreases({sheet, creases}) from freestyle.ts.
func DesignSignature(d Design) (string, error) {
	return game.SignatureOf(designSignatureInput{Sheet: d.Sheet, Creases: d.Creases})
}

// EncodeDesign builds a #design= link with a signature for its own content.
func EncodeDesign(d Design) (string, error) {
	sig, err := DesignSignature(d)
	if err != nil {
		return "", err
	}
	out := d
	out.Signature = sig
	b, err := game.CanonicalJSON(out)
	if err != nil {
		return "", err
	}
	return "#design=" + game.EncodeURIComponent(string(b)), nil
}

// DecodeDesign validates a design link. Old links without a signature and
// links from another version stay readable with an incomparable notice.
func DecodeDesign(hash string) (*Design, *DecodeInfo) {
	if !strings.HasPrefix(hash, "#design=") {
		return nil, invalid(game.NoticeDesignInvalid)
	}
	raw, err := urlUnescape(hash[len("#design="):])
	if err != nil || len(raw) > 100000 {
		return nil, invalid(game.NoticeDesignInvalid)
	}
	var d Design
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return nil, invalid(game.NoticeDesignInvalid)
	}
	// Unknown versions are archived, not silently upgraded.
	if d.Version != 1 || len(d.Creases) > 40 {
		info := &DecodeInfo{
			Archive: game.ArchiveInfo{Readable: true, Legacy: true, Comparable: false},
			Reason:  game.NewMeta(game.NoticeDesignInvalid, nil),
		}
		info.Archive.AddNotice(game.NewMeta(game.NoticeDesignInvalid, nil))
		return &d, info
	}
	if !validDesign(d) {
		return nil, invalid(game.NoticeDesignInvalid)
	}
	sig, err := DesignSignature(d)
	if err != nil {
		return nil, invalid(game.NoticeDesignInvalid)
	}
	info := &DecodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true}}
	if d.Signature == "" {
		info.Archive.AddNotice(game.NewMeta(game.NoticeLegacyShare, nil))
		info.Archive.Legacy, info.Archive.Comparable = true, false
	} else if d.Signature != sig {
		info.Archive.AddNotice(game.NewMeta(game.NoticeDesignInvalid, nil))
		info.Archive.Legacy, info.Archive.Comparable = true, false
	}
	return &d, info
}

func validDesign(d Design) bool {
	if !game.ValidPaper(d.Sheet) || len(strings.TrimSpace(d.Name)) == 0 || len([]rune(d.Name)) > 24 {
		return false
	}
	for _, c := range d.Creases {
		if !coord(c.A[0]) || !coord(c.A[1]) || !coord(c.B[0]) || !coord(c.B[1]) {
			return false
		}
		if c.A == c.B || (c.Kind != "valley" && c.Kind != "mountain") || (c.Layer != "all" && c.Layer != "top") {
			return false
		}
	}
	return true
}

func coord(v float64) bool { return game.Finite(v) && v >= 0 && v <= 1 }

// urlUnescape decodes encodeURIComponent bytes without treating '+' as space.
func urlUnescape(s string) (string, error) {
	return url.QueryUnescape(strings.ReplaceAll(s, "+", "%2B"))
}
