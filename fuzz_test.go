package chartcontext_test

import (
	"reflect"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
)

// The record comes from an annotation anyone can edit on a release.
func FuzzDecodeRecord(f *testing.F) {
	for _, s := range []string{
		`{"v":1,"i":[{"p":"global.cattle.url","r":"global.url","h":"abc"}]}`,
		`{"v":1}`, `{"v":2}`, `{}`, `null`, `[]`, `{"v":1,"i":[{"p":"a..b"}]}`, ``, `{"v":1,"i":null}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r, err := cc.DecodeRecord(s)
		if err != nil {
			return
		}
		enc, err := r.Encode()
		if err != nil {
			t.Fatalf("decoded record does not encode: %v", err)
		}
		again, err := cc.DecodeRecord(enc)
		if err != nil || !reflect.DeepEqual(again, r) {
			t.Fatalf("round trip: %+v -> %s -> %+v, %v", r, enc, again, err)
		}
	})
}

// Whatever the deployed record annotation holds, an upgrade must resolve without error or panic.
func FuzzResolveWithDeployedRecord(f *testing.F) {
	installed, err := engine().Resolve(cc.Input{Operation: cc.Install, Facts: facts(), Chart: chart()})
	if err != nil {
		f.Fatal(err)
	}
	enc, _ := installed.Record.Encode()
	for _, s := range []string{enc, `{"v":1,"i":[{"p":"global","r":"x","h":"y"}]}`, `{"v":1,"i":[{"p":"\\x"}]}`, `garbage`, ``} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		in := cc.Input{
			Operation: cc.Upgrade, Facts: facts(), Chart: chart(), UserValues: installed.Values,
			DeployedChartAnnotations: map[string]string{cc.AnnotationRecord: s},
		}
		if _, err := engine().Resolve(in); err != nil {
			t.Fatalf("Resolve failed for record %q: %v", s, err)
		}
	})
}
