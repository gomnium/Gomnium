package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeReport(t *testing.T) {
	input := "z,Unknown,MIT\n\"a\",\"https://example.test/LICENSE,txt\",BSD-3-Clause\nz,Unknown,MIT\na,url,Apache-2.0\n"
	var out bytes.Buffer
	if err := normalizeReport(strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	want := [][]string{{"a", "https://example.test/LICENSE,txt", "BSD-3-Clause"}, {"a", "url", "Apache-2.0"}, {"z", "Unknown", "MIT"}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("%q %v", rows, err)
	}
}

func TestIncompleteReport(t *testing.T) {
	for _, input := range []string{"", "a,b", "a,b,c,d", "a,url,Unknown", "a,url,", ",url,MIT", "a,url,MIT\nb,url,Unknown", "a,\"broken,MIT"} {
		var output bytes.Buffer
		if err := normalizeReport(strings.NewReader(input), &output); err == nil || output.Len() != 0 {
			t.Fatalf("accepted incomplete input %q: %v", input, err)
		}
	}
}

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestWriteFailure(t *testing.T) {
	if err := normalizeReport(strings.NewReader("a,url,MIT"), failedWriter{}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestScopedLicenseException(t *testing.T) {
	allowed := "MIT,Apache-2.0,BSD-2-Clause,BSD-3-Clause,ISC"
	for _, tc := range []struct {
		name, lib, license, metadata string
		ok                           bool
	}{
		{"ordinary", "dep", "MIT", ``, true},
		{"approved", approvedHCL, "MPL-2.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v2.18.1"}`, true},
		{"approved child", approvedHCL + "/hclsyntax", "MPL-2.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v2.18.1"}`, true},
		{"unicode approved", approvedTextseg + "/textseg", "Unicode-DFS-2016", `{"Path":"github.com/apparentlymart/go-textseg/v15","Version":"v15.0.0"}`, true},
		{"unicode elsewhere", "another/unicode", "Unicode-DFS-2016", ``, false},
		{"unicode wrong version", approvedTextseg, "Unicode-DFS-2016", `{"Path":"github.com/apparentlymart/go-textseg/v15","Version":"v16.0.0"}`, false},
		{"wrong exception license", approvedTextseg, "MPL-2.0", `{"Path":"github.com/apparentlymart/go-textseg/v15","Version":"v15.0.0"}`, false},
		{"unapproved module", "other/module", "MPL-2.0", ``, false},
		{"prefix impersonation", approvedHCL + "evil", "MPL-2.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v2.18.1"}`, false},
		{"unreviewed upgrade", approvedHCL, "MPL-2.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v9.0.0"}`, false},
		{"replacement", approvedHCL, "MPL-2.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v2.18.1","Replace":{"Path":"local"}}`, false},
		{"unapproved nested module", approvedHCL + "/other", "MPL-2.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v2.18.1"} {"Path":"github.com/hashicorp/hcl/v2/other","Version":"v1.0.0"}`, false},
		{"unapproved license", approvedHCL, "GPL-3.0", `{"Path":"github.com/hashicorp/hcl/v2","Version":"v2.18.1"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkLicenses(strings.NewReader(tc.lib+",url,"+tc.license+"\n"), strings.NewReader(tc.metadata), allowed)
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
		})
	}
	if checkLicenses(strings.NewReader("dep,url,MIT"), strings.NewReader("bad"), allowed) == nil {
		t.Fatal("invalid metadata accepted")
	}
}
