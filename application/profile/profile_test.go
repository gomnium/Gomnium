package profile

import "testing"

func TestPreferences(t *testing.T) {
	langs := []string{"de", "en", "pt-BR"}
	for _, v := range []Preferences{{Language: "", DateFormat: "locale"}, {Language: "en", DateFormat: "dd.MM.yyyy"}, {Language: "pt-BR", DateFormat: "yyyy-MM-dd"}} {
		if err := v.Validate(langs); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []Preferences{{Language: "es", DateFormat: "locale"}, {Language: "en", DateFormat: "blue"}} {
		if err := v.Validate(langs); err == nil {
			t.Fatal("accepted unavailable preference")
		}
	}
}
