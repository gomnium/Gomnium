// Package libretranslate provides machine translations through a LibreTranslate server.
package libretranslate

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/gomnium/gomnium/locale"
)

type Options struct{ Endpoint, APIKey, Username, Password string }
type provider struct {
	options Options
	client  *http.Client
}

func init() {
	locale.MustRegister("libretranslate", New, func(values map[string]any) (Options, error) {
		endpoint, _ := values["endpoint"].(string)
		key, _ := values["api_key"].(string)
		user, _ := values["username"].(string)
		password, _ := values["password"].(string)
		return Options{Endpoint: endpoint, APIKey: key, Username: user, Password: password}, nil
	})
}

func New(o Options) (locale.MachineProvider, error) {
	u, err := url.Parse(o.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return nil, locale.ErrInvalid
	}
	return &provider{o, &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func fields(f *locale.Forms) []*string {
	return []*string{&f.Zero, &f.One, &f.Two, &f.Few, &f.Many, &f.Other}
}

func (p *provider) Translate(ctx context.Context, b locale.Batch) ([]locale.MachineResult, error) {
	if b.MaxResponseBytes < 1 || b.MaxResponseBytes > 65536 || len(b.Messages) > 50 {
		return nil, locale.ErrLimit
	}
	result := make([]locale.MachineResult, len(b.Messages))
	var texts []string
	var destinations []*string
	size := 0
	for i, m := range b.Messages {
		if err := locale.ValidateForms(m.Source); err != nil {
			return nil, err
		}
		result[i].Key = m.Key
		dest := fields(&result[i].Content)
		for j, src := range fields(&m.Source) {
			if *src == "" {
				continue
			}
			size += len(*src)
			if size > 65536 {
				return nil, locale.ErrLimit
			}
			texts = append(texts, *src)
			destinations = append(destinations, dest[j])
		}
	}
	if len(texts) == 0 {
		return result, nil
	}
	body, err := json.Marshal(struct {
		Q      []string `json:"q"`
		Source string   `json:"source"`
		Target string   `json:"target"`
		Format string   `json:"format"`
		APIKey string   `json:"api_key,omitempty"`
	}{texts, b.Source, b.Target, "text", p.options.APIKey})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.options.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, locale.ErrInvalid
	}
	if p.options.Username != "" {
		req.SetBasicAuth(p.options.Username, p.options.Password)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, locale.ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, locale.ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, int64(b.MaxResponseBytes)+1))
	if err != nil {
		return nil, locale.ErrUnavailable
	}
	if len(raw) > b.MaxResponseBytes {
		return nil, locale.ErrLimit
	}
	var reply struct {
		Text []string `json:"translatedText"`
	}
	if json.Unmarshal(raw, &reply) != nil || len(reply.Text) != len(texts) {
		return nil, locale.ErrInvalid
	}
	for i, text := range reply.Text {
		if text == "" {
			return nil, locale.ErrInvalid
		}
		*destinations[i] = text
	}
	valid := result[:0]
	for i, m := range b.Messages {
		if locale.ValidateTranslation(m.Source, result[i].Content) == nil {
			valid = append(valid, result[i])
		}
	}
	if len(valid) != len(result) {
		return valid, locale.ErrInvalid
	}
	return valid, nil
}
