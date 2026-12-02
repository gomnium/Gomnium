// Command verify normalizes scanner CSV without losing quoting or partial errors.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

func normalizeReport(input io.Reader, output io.Writer) error {
	r := csv.NewReader(input)
	r.FieldsPerRecord = 3
	rows := make(map[[3]string]struct{})
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid scanner CSV: %w", err)
		}
		if row[0] == "" || row[2] == "" || strings.EqualFold(row[2], "unknown") {
			return fmt.Errorf("incomplete license identification for %q", row[0])
		}
		rows[[3]string{row[0], row[1], row[2]}] = struct{}{}
	}
	if len(rows) == 0 {
		return errors.New("scanner returned no libraries")
	}
	ordered := make([][3]string, 0, len(rows))
	for row := range rows {
		ordered = append(ordered, row)
	}
	sort.Slice(ordered, func(i, j int) bool {
		for column := range ordered[i] {
			if ordered[i][column] != ordered[j][column] {
				return ordered[i][column] < ordered[j][column]
			}
		}
		return false
	})
	w := csv.NewWriter(output)
	for _, row := range ordered {
		if err := w.Write(row[:]); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// The exception is module-scoped, never a blanket MPL allowance. The version
// record makes dependency upgrades require an explicit review of this policy.
const approvedHCL = "github.com/hashicorp/hcl/v2"
const reviewedHCLVersion = "v2.18.1"
const approvedTextseg = "github.com/apparentlymart/go-textseg/v15"
const reviewedTextsegVersion = "v15.0.0"

type module struct {
	Path, Version string
	Replace       *module
}

func checkLicenses(input io.Reader, metadata io.Reader, allowed string) error {
	var normalized bytes.Buffer
	if err := normalizeReport(input, &normalized); err != nil {
		return err
	}
	modules := []module{}
	decoder := json.NewDecoder(metadata)
	for {
		var m module
		err := decoder.Decode(&m)
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid module metadata: %w", err)
		}
		modules = append(modules, m)
	}
	permits := map[string]bool{}
	for _, license := range strings.Split(allowed, ",") {
		if license != "" {
			permits[license] = true
		}
	}
	if len(permits) == 0 {
		return errors.New("missing license allowlist")
	}
	rows, _ := csv.NewReader(&normalized).ReadAll()
	for _, row := range rows {
		for _, license := range strings.Split(row[2], ",") {
			if permits[license] {
				continue
			}
			var owner *module
			for i := range modules {
				m := &modules[i]
				if (row[0] == m.Path || strings.HasPrefix(row[0], m.Path+"/")) && (owner == nil || len(m.Path) > len(owner.Path)) {
					owner = m
				}
			}
			approved := owner != nil && owner.Replace == nil && (license == "MPL-2.0" && owner.Path == approvedHCL && owner.Version == reviewedHCLVersion ||
				license == "Unicode-DFS-2016" && owner.Path == approvedTextseg && owner.Version == reviewedTextsegVersion)
			if approved {
				continue
			}
			return fmt.Errorf("Not allowed license %s for %s", license, row[0])
		}
	}
	return nil
}
func main() {
	check := flag.Bool("check", false, "enforce module-aware license policy")
	modules := flag.String("modules", "", "go list -m -json all metadata")
	allowed := flag.String("allowed", "", "comma separated default license allowlist")
	flag.Parse()
	var err error
	if *check {
		var f *os.File
		f, err = os.Open(*modules)
		if err == nil {
			defer f.Close()
			err = checkLicenses(os.Stdin, f, *allowed)
		}
	} else {
		err = normalizeReport(os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "License report:", err)
		os.Exit(1)
	}
}
