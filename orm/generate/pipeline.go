package generate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"entgo.io/ent/entc"
	"entgo.io/ent/entc/gen"
)

// Ent's schema loader uses working-directory scratch files. Serialize invocations
// in this process; separate processes must use independent working directories.
var generationMu sync.Mutex

type artifactSet map[string][]byte

// Generate stages and compiles the entire resulting graph before publishing any
// owned artifacts. Publication errors roll back earlier replacements; rollback
// failures are returned explicitly with retained recovery copies. No DB is used.
func Generate(o Options) error {
	generationMu.Lock()
	defer generationMu.Unlock()
	o, err := normalize(o)
	if err != nil {
		return err
	}
	old, err := ownedArtifacts(o)
	if err != nil {
		return err
	}
	want, err := prepare(o, old)
	if err != nil {
		return err
	}
	if err = checkTargets(o); err != nil {
		return err
	}
	return publish(want, old, os.Rename)
}

// Check builds the same complete staged graph as Generate, then compares all
// owned artifacts, including obsolete schema/client files. It never publishes.
func Check(o Options) error {
	generationMu.Lock()
	defer generationMu.Unlock()
	o, err := normalize(o)
	if err != nil {
		return err
	}
	old, err := ownedArtifacts(o)
	if err != nil {
		return err
	}
	want, err := prepare(o, old)
	if err != nil {
		return err
	}
	if len(old) != len(want) {
		return fmt.Errorf("orm generate: stale generated file set")
	}
	for _, path := range artifactNames(want) {
		if prior, ok := old[path]; !ok || !bytes.Equal(prior.Data, want[path]) {
			return fmt.Errorf("orm generate: stale generated file %s", path)
		}
	}
	return nil
}
func normalize(o Options) (Options, error) {
	if o.Source == "" || o.SchemaTarget == "" || o.EntTarget == "" || o.EntPackage == "" || o.Output == "" {
		return o, fmt.Errorf("orm generate: all paths and EntPackage are required")
	}
	for _, p := range []*string{&o.Source, &o.SchemaTarget, &o.EntTarget, &o.Output} {
		abs, err := filepath.Abs(*p)
		if err != nil {
			return o, err
		}
		*p = abs
	}
	if o.SchemaTarget == o.EntTarget || o.Output == o.Source || within(o.SchemaTarget, o.Output) || within(o.EntTarget, o.Output) {
		return o, fmt.Errorf("orm generate: overlapping output paths")
	}
	if filepath.Ext(o.Output) != ".go" {
		return o, fmt.Errorf("orm generate: Output must be a Go file")
	}
	return o, checkTargets(o)
}
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func sourceDir(source string) string {
	if info, err := os.Stat(source); err == nil && info.IsDir() {
		return source
	}
	return filepath.Dir(source)
}

func prepare(o Options, old map[string]fileState) (artifactSet, error) {
	g, err := parse(o.Source)
	if err != nil {
		return nil, err
	}
	if err = g.applyMetadata(o.Metadata); err != nil {
		return nil, err
	}
	g.EntPackage = o.EntPackage
	schema, err := g.schema()
	if err != nil {
		return nil, err
	}
	facade, err := g.facade()
	if err != nil {
		return nil, err
	}
	dir := sourceDir(o.Source)
	module, root, err := moduleAt(dir)
	if err != nil {
		return nil, err
	}
	for _, p := range []string{o.SchemaTarget, o.EntTarget, o.Output} {
		if !within(root, p) {
			return nil, fmt.Errorf("orm generate: output outside source module: %s", p)
		}
	}
	entRel, _ := filepath.Rel(root, o.EntTarget)
	if o.EntPackage != module+"/"+filepath.ToSlash(entRel) {
		return nil, fmt.Errorf("orm generate: EntPackage does not match EntTarget")
	}
	stage, err := os.MkdirTemp(dir, ".orm-stage-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	schemaDir := filepath.Join(stage, "schema")
	if err = os.Mkdir(schemaDir, 0700); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(schemaDir, "models.go"), schema, 0600); err != nil {
		return nil, err
	}
	storage, err := gen.NewStorage("sql")
	if err != nil {
		return nil, err
	}
	cfg := &gen.Config{Target: filepath.Join(stage, "ent"), Package: o.EntPackage, Storage: storage, BuildFlags: []string{"-mod=readonly", "-buildvcs=false"}, Features: []gen.Feature{gen.FeatureExecQuery, gen.FeatureModifier, gen.FeatureLock}}
	// Ent's client template leaves its ent.Hook and ent.Interceptor import to
	// goimports. With the generated package also named ent, inference can
	// select the existing client package and create an import cycle.
	cfg.Templates = append(cfg.Templates, gen.MustParse(gen.NewTemplate("gomnium-ent-import").Parse(
		`{{ define "import/additional/gomnium-ent" }}{{ if hasField . "Nodes" }}
	"entgo.io/ent"{{ end }}{{ end }}`,
	)))
	if o.Upsert {
		cfg.Features = append(cfg.Features, gen.FeatureUpsert)
	}
	cfg.Hooks = append(cfg.Hooks, sharedKeys(g))
	for _, model := range g.Models {
		if model.Schema != "" {
			cfg.Features = append(cfg.Features, gen.FeatureSchemaConfig)
			break
		}
	}
	graph, err := entc.LoadGraph(schemaDir, cfg)
	if err != nil {
		return nil, err
	}
	// The schema loader compiles staged Go; generated imports must name the final
	// canonical schema package, never a temporary/random staging directory.
	schemaRel, _ := filepath.Rel(root, o.SchemaTarget)
	graph.Schema = module + "/" + filepath.ToSlash(schemaRel)
	if err = graph.Gen(); err != nil {
		return nil, err
	}
	want := artifactSet{filepath.Join(o.SchemaTarget, "models.go"): schema, o.Output: facade}
	files, err := goFiles(cfg.Target)
	if err != nil {
		return nil, err
	}
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(cfg.Target, rel))
		if err != nil {
			return nil, err
		}
		want[filepath.Join(o.EntTarget, rel)] = data
	}
	if err = validateOverlay(dir, stage, want, old); err != nil {
		return nil, err
	}
	return want, nil
}
func moduleAt(dir string) (string, string, error) {
	cmd := exec.Command("go", "list", "-m", "-json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("orm generate: source module: %w", err)
	}
	var m struct{ Path, Dir string }
	if err = json.Unmarshal(out, &m); err != nil {
		return "", "", err
	}
	if m.Path == "" || m.Dir == "" {
		return "", "", fmt.Errorf("orm generate: source must belong to a Go module")
	}
	return m.Path, m.Dir, nil
}
func validateOverlay(dir, stage string, want artifactSet, old map[string]fileState) error {
	replacements := map[string]string{}
	for i, path := range artifactNames(want) {
		file := filepath.Join(stage, fmt.Sprintf("overlay-%d.go", i))
		if err := os.WriteFile(file, want[path], 0600); err != nil {
			return err
		}
		replacements[path] = file
	}
	for path := range old {
		if _, ok := want[path]; !ok {
			replacements[path] = ""
		}
	}
	data, err := json.Marshal(struct{ Replace map[string]string }{replacements})
	if err != nil {
		return err
	}
	overlay := filepath.Join(stage, "overlay.json")
	if err = os.WriteFile(overlay, data, 0600); err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-mod=readonly", "-buildvcs=false", "-overlay", overlay, "-o", os.DevNull, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("orm generate: staged facade/Ent validation: %w\n%s", err, out)
	}
	return nil
}
