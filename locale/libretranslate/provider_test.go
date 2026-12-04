package libretranslate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gomnium/gomnium/locale"
)

func TestTranslatePluralAndRejectInvalidResults(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		ok          bool
	}{
		{"plural", `{"translatedText":["Eine Datei","{{.Count}} Dateien"]}`, true},
		{"lost variable", `{"translatedText":["Eine Datei","Dateien"]}`, false},
		{"short reply", `{"translatedText":["Eine Datei"]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Source, Target string
					Q              []string
					Key            string `json:"api_key"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != "POST" || payload.Key != "test-key" || payload.Source != "en" || payload.Target != "de" || len(payload.Q) != 2 || payload.Q[1] != "{{.Count}} files" {
					t.Error("wrong translation request")
				}
				_, _ = w.Write([]byte(tc.reply))
			}))
			defer srv.Close()
			p, err := locale.NewProvider("libretranslate", map[string]any{"endpoint": srv.URL, "api_key": "test-key"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Translate(t.Context(), locale.Batch{Source: "en", Target: "de", MaxResponseBytes: 2048, Messages: []locale.MachineMessage{{Key: "files", Source: locale.Forms{One: "One file", Other: "{{.Count}} files"}}}})
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
			if tc.ok && (len(got) != 1 || got[0].Key != "files" || got[0].Content.Other != "{{.Count}} Dateien") {
				t.Fatal(got)
			}
		})
	}
}
