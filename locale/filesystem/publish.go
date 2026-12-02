// Package filesystem explicitly publishes immutable public Locale JSON catalogs.
// Applications own the directory capability, snapshot selection and scheduling.
package filesystem

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"

	"github.com/gomnium/gomnium/locale"
)

const (
	Format           = locale.CatalogFormat
	MaxManifestBytes = 64 << 10
	MaxCatalogBytes  = 128 << 20
	lockName         = ".gomnium-locale.lock"
	lockContent      = "gomnium.locale.lock.v1\n"
)

var (
	ErrUnsupported = errors.New("locale filesystem: advisory locking unsupported on this platform")
	// ErrUncertain means manifest replacement succeeded but directory durability
	// could not be confirmed. Readers may already observe the returned manifest.
	ErrUncertain = errors.New("locale filesystem: publication visible; durability uncertain")
)

type File struct {
	Name   string `json:"file"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}
type Manifest struct {
	Format string `json:"format"`
	// Decimal string avoids losing uint64 revision precision in JavaScript.
	Revision        uint64          `json:"revision,string"`
	DefaultLanguage string          `json:"default_language"`
	Catalogs        map[string]File `json:"catalogs"`
}

// Publisher borrows a Root. Close that Root only after draining publications.
// Its reserved lock file must never be removed while any publisher can run.
// Cooperating instances/processes serialize through the same directory lock.
type Publisher struct{ root directory }
type directory interface {
	OpenFile(string, int, os.FileMode) (*os.File, error)
	Lstat(string) (os.FileInfo, error)
	Link(string, string) error
	Rename(string, string) error
	Remove(string) error
}

// New performs no I/O. The supplied Root is the application's trusted output
// boundary; every operation stays below it. The directory must already exist.
// Linux, macOS and the BSD platforms support the required advisory file lock.
func New(root *os.Root) (*Publisher, error) {
	if root == nil {
		return nil, locale.ErrInvalid
	}
	if !lockingSupported {
		return nil, ErrUnsupported
	}
	return &Publisher{root: root}, nil
}

var tagName = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)
var digest = regexp.MustCompile(`^[a-f0-9]{64}$`)

func deterministic(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Publish exports ALL enabled languages from one committed snapshot. Snapshot
// provenance is application-owned; administrative callers should obtain it through
// Service.PublicationSnapshot. No database is queried here. Source defaults and
// current published fallbacks follow Snapshot.Export without format conversion.
// Hash files are installed without replacement, synced, then manifest.json is
// atomically replaced LAST. Failures never remove old catalogs or unrelated files.
func (p *Publisher) Publish(ctx context.Context, snapshot *locale.Snapshot) (Manifest, error) {
	var empty Manifest
	if p == nil || p.root == nil || snapshot == nil || len(snapshot.Languages()) == 0 {
		return empty, locale.ErrInvalid
	}
	lock, err := p.lock(ctx)
	if err != nil {
		return empty, err
	}
	defer lock.Close()
	previous, previousBytes, err := p.manifest()
	if err != nil {
		return empty, err
	}
	if previous != nil && previous.Revision > snapshot.Version() {
		return empty, locale.ErrStale
	}
	manifest := Manifest{Format: Format, Revision: snapshot.Version(), Catalogs: map[string]File{}}
	for _, language := range snapshot.Languages() {
		if err = ctx.Err(); err != nil {
			return empty, err
		}
		if !tagName.MatchString(language.Tag) {
			return empty, locale.ErrInvalid
		}
		if language.Default {
			manifest.DefaultLanguage = language.Tag
		}
		catalog, err := snapshot.Export(language.Tag)
		if err != nil {
			return empty, err
		}
		data, err := deterministic(catalog)
		if err != nil {
			return empty, err
		}
		if len(data) > MaxCatalogBytes {
			return empty, locale.ErrLimit
		}
		hash := sha256.Sum256(data)
		sum := hex.EncodeToString(hash[:])
		name := language.Tag + "." + sum + ".json"
		manifest.Catalogs[language.Tag] = File{Name: name, SHA256: sum, Bytes: len(data)}
		// A conflicting equal revision is rejected BEFORE installing any new file.
		if previous != nil && previous.Revision == manifest.Revision && previous.Catalogs[language.Tag] != manifest.Catalogs[language.Tag] {
			return empty, locale.ErrConflict
		}
		if err = p.install(name, data); err != nil {
			return empty, err
		}
	}
	data, err := deterministic(manifest)
	if err != nil {
		return empty, err
	}
	if previous != nil && previous.Revision == manifest.Revision {
		if !bytes.Equal(previousBytes, data) {
			return empty, locale.ErrConflict
		}
		return manifest, nil
	}
	if err = p.syncDirectory(); err != nil {
		return empty, err
	}
	stage, err := p.stage(data)
	if err != nil {
		return empty, err
	}
	defer p.root.Remove(stage)
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	if err = p.root.Rename(stage, "manifest.json"); err != nil {
		return empty, err
	}
	if err = p.syncDirectory(); err != nil {
		return manifest, errors.Join(ErrUncertain, err)
	}
	return manifest, nil
}

// regular opens a single basename without following symlinks and checks the
// descriptor too. No truncating writes ever follow a preexisting filesystem name.
func (p *Publisher) regular(name string, flags int) (*os.File, error) {
	f, err := p.root.OpenFile(name, flags|noFollow, 0644)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = locale.ErrConflict
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func (p *Publisher) manifest() (*Manifest, []byte, error) {
	f, err := p.regular("manifest.json", os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxManifestBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > MaxManifestBytes {
		return nil, nil, locale.ErrLimit
	}
	var m Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&m) != nil || decoder.Decode(new(any)) != io.EOF || m.Format != Format || len(m.Catalogs) == 0 || len(m.Catalogs) > locale.MaxLanguages {
		return nil, nil, locale.ErrConflict
	}
	if _, ok := m.Catalogs[m.DefaultLanguage]; !ok {
		return nil, nil, locale.ErrConflict
	}
	for tag, f := range m.Catalogs {
		if !tagName.MatchString(tag) || !digest.MatchString(f.SHA256) || f.Name != tag+"."+f.SHA256+".json" || f.Bytes < 1 || f.Bytes > MaxCatalogBytes {
			return nil, nil, locale.ErrConflict
		}
	}
	return &m, data, nil
}
func (p *Publisher) stage(data []byte) (string, error) {
	name := ".gomnium-locale-" + rand.Text() + ".tmp"
	file, err := p.regular(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		file.Close()
		if !keep {
			p.root.Remove(name)
		}
	}()
	n, err := file.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return "", err
	}
	if err = file.Sync(); err != nil {
		return "", err
	}
	if err = file.Close(); err != nil {
		return "", err
	}
	keep = true
	return name, nil
}
func (p *Publisher) install(name string, data []byte) error {
	if _, err := p.root.Lstat(name); err == nil {
		file, err := p.regular(name, os.O_RDONLY)
		if err != nil {
			return err
		}
		defer file.Close()
		got, err := io.ReadAll(io.LimitReader(file, int64(len(data)+1)))
		if err != nil {
			return err
		}
		if !bytes.Equal(got, data) {
			return locale.ErrConflict
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	stage, err := p.stage(data)
	if err != nil {
		return err
	}
	defer p.root.Remove(stage)
	return p.root.Link(stage, name)
}
func (p *Publisher) syncDirectory() error {
	f, err := p.root.OpenFile(".", os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
