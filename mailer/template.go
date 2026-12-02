package mailer

import (
	"context"
	html "html/template"
	"io"
	"io/fs"
	text "text/template"
)

// Template defines trusted application-owned template source. Names are exact
// identifiers chosen by applications (for example invoice.de), never FS paths.
type Template struct{ Subject, Text, HTML string }
type compiled struct {
	subject, text *text.Template
	html          *html.Template
}
type Templates struct{ items map[string]compiled }

// NewTemplates compiles a private immutable copy. Missing map keys fail at render.
// Application templates and variables/functions must be trusted Go values: do not
// pass template.HTML or other safe types derived from untrusted data.
func NewTemplates(defs map[string]Template) (*Templates, error) {
	if len(defs) > 256 {
		return nil, ErrLimit
	}
	t := &Templates{items: map[string]compiled{}}
	for name, d := range defs {
		if name == "" || len(name) > 128 || !header(name) || len(d.Subject)+len(d.Text)+len(d.HTML) > 1<<20 {
			return nil, ErrTemplate
		}
		s, e := text.New("subject").Option("missingkey=error").Parse(d.Subject)
		if e != nil {
			return nil, ErrTemplate
		}
		b, e := text.New("text").Option("missingkey=error").Parse(d.Text)
		if e != nil {
			return nil, ErrTemplate
		}
		h, e := html.New("html").Option("missingkey=error").Parse(d.HTML)
		if e != nil {
			return nil, ErrTemplate
		}
		t.items[name] = compiled{s, b, h}
	}
	return t, nil
}

// TemplateFiles names explicit files, allowing embed.FS, os.Root.FS or other FS.
// Empty file names mean empty source. Identifiers are never used as paths.
type TemplateFiles struct{ Subject, Text, HTML string }

func LoadTemplates(source fs.FS, files map[string]TemplateFiles) (*Templates, error) {
	if nilValue(source) || len(files) > 256 {
		return nil, ErrTemplate
	}
	defs := map[string]Template{}
	for name, f := range files {
		values := []string{"", "", ""}
		for i, p := range []string{f.Subject, f.Text, f.HTML} {
			if p == "" {
				continue
			}
			if !fs.ValidPath(p) {
				return nil, ErrTemplate
			}
			a, e := AttachmentFile(context.Background(), source, p, 1<<20)
			if e != nil {
				return nil, ErrTemplate
			}
			values[i] = string(a.Data)
		}
		defs[name] = Template{values[0], values[1], values[2]}
	}
	return NewTemplates(defs)
}

// Render replaces only Subject/Text/HTML on base, preserving envelope/attachments.
func (t *Templates) Render(ctx context.Context, name string, base Message, data any, max int) (Message, error) {
	if t == nil || ctx == nil || max < 1 || max > 64<<20 {
		return Message{}, ErrTemplate
	}
	if e := ctx.Err(); e != nil {
		return Message{}, e
	}
	c, ok := t.items[name]
	if !ok {
		return Message{}, ErrTemplate
	}
	out := make([]string, 3)
	remaining := max
	for i, exec := range []func(io.Writer, any) error{c.subject.Execute, c.text.Execute, c.html.Execute} {
		if e := ctx.Err(); e != nil {
			return Message{}, e
		}
		w := &boundedWriter{ctx: ctx, limit: remaining}
		if e := exec(w, data); e != nil {
			if ctx.Err() != nil {
				return Message{}, ctx.Err()
			}
			return Message{}, ErrTemplate
		}
		out[i] = w.String()
		remaining -= w.Len()
	}
	if e := ctx.Err(); e != nil {
		return Message{}, e
	}
	base.Subject, base.Text, base.HTML = out[0], out[1], out[2]
	return base, nil
}

func (m *Mailer) RenderTemplate(ctx context.Context, name string, base Message, data any) (Message, error) {
	if m == nil {
		return Message{}, ErrInvalid
	}
	return m.o.Templates.Render(ctx, name, base, data, m.o.MaxMessageBytes)
}
func (m *Mailer) SendTemplate(ctx context.Context, name string, base Message, data any) error {
	if m == nil || ctx == nil || nilValue(m.o.Transport) {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, m.o.Timeout)
	defer cancel()
	msg, e := m.RenderTemplate(ctx, name, base, data)
	if e != nil {
		return e
	}
	return m.send(ctx, msg)
}
