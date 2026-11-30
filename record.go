package chartcontext

import (
	"encoding/json"
	"fmt"

	"github.com/susesamu/rancher-chart-context/internal/values"
)

// RecordSchemaVersion is the current Record format version.
const RecordSchemaVersion = 1

// Record lists the values Rancher injected into a release. It is persisted with the release
// (Chart.yaml annotation AnnotationRecord) so a later upgrade can tell injected values the user
// never touched (refresh them) from values the user changed (keep them).
// Only hashes are stored, never the values themselves.
type Record struct {
	SchemaVersion int                 `json:"v"`
	Injections    []RecordedInjection `json:"i,omitempty"`
}

// RecordedInjection is one injected path.
type RecordedInjection struct {
	Path      string `json:"p"`
	RuleID    string `json:"r"`
	ValueHash string `json:"h"`
}

func newRecord(injs []Injection) (Record, error) {
	rec := Record{SchemaVersion: RecordSchemaVersion}
	index := map[string]int{}
	for _, inj := range injs {
		h, err := values.Hash(inj.Value)
		if err != nil {
			return Record{}, fmt.Errorf("record %s: %w", inj.Path, err)
		}
		ri := RecordedInjection{Path: inj.Path, RuleID: inj.RuleID, ValueHash: h}
		if i, ok := index[inj.Path]; ok {
			rec.Injections[i] = ri // last write to a path wins
			continue
		}
		index[inj.Path] = len(rec.Injections)
		rec.Injections = append(rec.Injections, ri)
	}
	return rec, nil
}

// Encode returns the compact JSON form stored in AnnotationRecord.
func (r Record) Encode() (string, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeRecord parses an AnnotationRecord value. Unknown schema versions are rejected so an
// older library never misreads a newer record; callers should then proceed without Previous.
func DecodeRecord(s string) (*Record, error) {
	var r Record
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		return nil, fmt.Errorf("decode record: %w", err)
	}
	if r.SchemaVersion != RecordSchemaVersion {
		return nil, fmt.Errorf("decode record: unsupported schema version %d", r.SchemaVersion)
	}
	return &r, nil
}
