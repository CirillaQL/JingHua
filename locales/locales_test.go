package locales

import (
	"testing"

	"github.com/egoist/mygo/i18n"
)

// The app picks its language of the system's as this does.
func TestLanguageOfSystem(t *testing.T) {
	for _, c := range []struct {
		system []string
		want   string
	}{
		{[]string{"zh-Hans-CN"}, "zh-Hans"},
		{[]string{"zh-CN"}, "zh-Hans"},
		{[]string{"en-GB", "zh-Hans-CN"}, "en"},
		{[]string{"fr-FR", "zh-Hans-CN"}, "zh-Hans"}, // the next one the user reads
		{[]string{"fr-FR"}, "en"},
	} {
		got := i18n.Match(c.system, i18n.Languages())
		if got == "" {
			got = i18n.Languages()[0]
		}
		if got != c.want {
			t.Errorf("system %v: %q, want %q", c.system, got, c.want)
		}
	}
}

func TestMessages(t *testing.T) {
	if got := In("en").ErrNotFolder("/a"); got != "/a is not a folder" {
		t.Errorf("en: %q", got)
	}
	if got := In("zh-Hans").ErrNotFolder("/a"); got != "/a 不是文件夹" {
		t.Errorf("zh-Hans: %q", got)
	}
}
