package router

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

// AddPublicFile registers one file from an application-owned confined disk root.
// Root lifetime must cover all requests. Router never closes it. Symlinks are
// rejected when inspected, and os.Root confines opens to its designated tree.
// Inspection and open are separate: Root does not freeze contents or prevent
// replacement with an in-root hidden-target alias. Keep the asset tree under
// trusted application control; never expose an adversarially writable tree.
// Use a dedicated asset directory, never a repository root containing secrets.
func (g *Group) AddPublicFile(pattern string, root *os.Root, name string) error {
	if root == nil {
		return fmt.Errorf("%w: nil file root", ErrInvalidRoute)
	}
	return g.addFile(pattern, root.FS(), name)
}

// SetFavicon registers /favicon.ico relative to this group, from a confined root.
func (g *Group) SetFavicon(root *os.Root, name string) error {
	return g.AddPublicFile("/favicon.ico", root, name)
}

// AddPublicDir mounts a dedicated confined disk root at a literal URL prefix.
// Listings and automatic directory indexes are disabled. Requests for index.html
// explicitly are allowed. The application owns root and its Close lifecycle.
func (g *Group) AddPublicDir(prefix string, root *os.Root) error {
	if root == nil {
		return fmt.Errorf("%w: nil file root", ErrInvalidRoute)
	}
	return g.addDirectory(prefix, root.FS())
}

// AddPublicFS mounts an embedded asset tree (optionally fs.Sub via subdirectory).
// Only embed.FS is accepted to avoid presenting arbitrary os.DirFS as a sandbox.
// Empty subdirectory means the embedded root. No listings or indexes are served.
func (g *Group) AddPublicFS(prefix string, assets embed.FS, subdirectory string) error {
	var files fs.FS = assets
	if subdirectory != "" {
		if !safeFile(subdirectory) {
			return ErrInvalidRoute
		}
		var err error
		files, err = fs.Sub(assets, subdirectory)
		if err != nil {
			return fmt.Errorf("%w: embedded directory", ErrInvalidRoute)
		}
	}
	return g.addDirectory(prefix, files)
}

func (g *Group) addFile(pattern string, files fs.FS, name string) error {
	if !safeFile(name) || strings.ContainsAny(pattern, "{}") || strings.HasSuffix(pattern, "/") && pattern != "/" {
		return ErrInvalidRoute
	}
	if err := checkFile(files, name); err != nil {
		return err
	}
	if pattern == "/" {
		pattern = "/{$}"
	}
	return g.AddPublicRoute("GET", pattern, fileHandler(files, func(*http.Request) string { return name }), RouteOptions{})
}
func (g *Group) addDirectory(prefix string, files fs.FS) error {
	if validatePath(prefix, true) != nil || prefix == "" || prefix == "/" {
		return ErrInvalidRoute
	}
	info, err := fs.Stat(files, ".")
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: static directory unavailable", ErrInvalidRoute)
	}
	// Derive the remainder from the literal, fully resolved mount prefix. Avoid a
	// reserved PathValue wildcard name that might collide with parent parameters.
	full := g.prefix + prefix + "/"
	return g.AddPublicRoute("GET", prefix+"/", fileHandler(files, func(r *http.Request) string { return strings.TrimPrefix(r.URL.Path, full) }), RouteOptions{})
}
func safeFile(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}
func checkFile(files fs.FS, name string) error {
	file, err := openAsset(files, name)
	if err != nil {
		return fmt.Errorf("%w: static file unavailable", ErrInvalidRoute)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: static resource is not a regular file", ErrInvalidRoute)
	}
	if _, ok := file.(io.ReadSeeker); !ok {
		return fmt.Errorf("%w: static file must be seekable", ErrInvalidRoute)
	}
	return nil
}
func fileHandler(files fs.FS, filename func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filename(r)
		if !safeFile(name) {
			http.NotFound(w, r)
			return
		}
		f, err := openAsset(files, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		content, ok := f.(io.ReadSeeker)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, path.Base(name), info.ModTime(), content)
	})
}

// AddPublicFile registers a confined disk file at the root scope.
func (r *Router) AddPublicFile(p string, root *os.Root, name string) error {
	return r.root.AddPublicFile(p, root, name)
}

// AddPublicDir mounts a confined disk directory at the root scope.
func (r *Router) AddPublicDir(p string, root *os.Root) error { return r.root.AddPublicDir(p, root) }

// SetFavicon registers /favicon.ico from a confined disk root.
func (r *Router) SetFavicon(root *os.Root, name string) error { return r.root.SetFavicon(root, name) }

// AddPublicFS mounts embedded files at the root scope.
func (r *Router) AddPublicFS(p string, assets embed.FS, sub string) error {
	return r.root.AddPublicFS(p, assets, sub)
}

// Inspect symlinks for hidden-target aliases; confinement during the subsequent
// open remains os.Root's responsibility. It cannot prevent a concurrent change
// to another in-root target or contents. Embedded FS has no symlinks.
func openAsset(files fs.FS, name string) (fs.File, error) {
	if links, ok := files.(fs.ReadLinkFS); ok {
		parts := strings.Split(name, "/")
		for i := range parts {
			info, err := links.Lstat(strings.Join(parts[:i+1], "/"))
			if err != nil {
				return nil, err
			}
			if info.Mode()&fs.ModeSymlink != 0 {
				return nil, fs.ErrPermission
			}
		}
	}
	return files.Open(name)
}
