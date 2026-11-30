package chartcontext

import (
	"encoding/json"
	"fmt"

	"github.com/susesamu/rancher-chart-context/internal/values"
)

const RecordSchemaVersion = 1

// Record lists the paths Rancher injected into a release, with value hashes (never the values).
// On upgrade it separates injected values the user never touched (refreshed) from ones they
// changed (kept).
type Record struct {
	SchemaVersion int                 `json:"v"`
	Injections    []RecordedInjection `json:"i,omitempty"`
}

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
			rec.Injections[i] = ri
			continue
		}
		index[inj.Path] = len(rec.Injections)
		rec.Injections = append(rec.Injections, ri)
	}
	return rec, nil
}

// Encode returns the value to store in AnnotationRecord.
func (r Record) Encode() (string, error) {
	b, err := json.Marshal(r)
	return string(b), err
}

// DecodeRecord parses an AnnotationRecord value. Unknown schema versions are rejected.
func DecodeRecord(s string) (*Record, error) {
	var r Record
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		return nil, fmt.Errorf("decode record: %w", err)
	}
	if r.SchemaVersion != RecordSchemaVersion {
		return nil, fmt.Errorf("decode record: unsupported schema version %d", r.SchemaVersion)
	}
	if len(r.Injections) == 0 {
		r.Injections = nil // canonical form, same as newRecord
	}
	return &r, nil
}
