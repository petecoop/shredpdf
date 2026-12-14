package shredpdf

import (
	"strings"
	"testing"
)

func TestDate(t *testing.T) {
	const ts = "2026-12-14T15:04:05.123+01:00"
	for _, c := range []struct {
		v    string
		args []any
		want string
	}{
		{"2026-12-14", []any{"dd/MM/yyyy"}, "14/12/2026"},
		{"2026-03-05", []any{"d/M/yy"}, "5/3/26"},
		{ts, []any{"yyyy-MM-dd'T'HH:mm:ss.SSSXXX"}, "2026-12-14T15:04:05.123+01:00"},
		{ts, []any{"EEEE d MMMM y 'at' h:mm a"}, "Monday 14 December 2026 at 3:04 PM"},
		{ts, []any{"EEE d MMM", "fr"}, "lun. 14 déc."},
		{ts, []any{"'Issued' d.M.y, 'o''clock' K"}, "Issued 14.12.2026, o'clock 3"},
		{ts, []any{"QQQ y, 'day' D"}, "Q4 2026, day 348"},
		{ts, []any{"short"}, "12/14/26"},
		{ts, []any{"short", "en-GB"}, "14/12/26"},
		{ts, []any{"long", "de"}, "14. Dezember 2026"},
		{ts, []any{"long", "de-XX"}, "14. Dezember 2026"},
		{ts, []any{"full", "pl"}, "poniedziałek, 14 grudnia 2026"},
		{ts, []any{"medium", "nope"}, "Dec 14, 2026"},
	} {
		got, err := formatDate(c.v, c.args)
		if err != nil || got != c.want {
			t.Errorf("%s %v = %q, %v; want %q", c.v, c.args, got, err, c.want)
		}
	}
	for _, bad := range []string{"Issued dd", "'open", "MMMMM"} {
		if _, err := formatDate(ts, []any{bad}); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
	if _, err := formatDate("14/12/2026", []any{"short"}); err == nil {
		t.Error("expected parse error")
	}
	tpl := fixture(t, `<t:p>{{ issued | date("d MMMM y", "fr") }} / {{ issued | date("short", "en-GB") }}</t:p>`)
	if b := rendered(t, tpl, map[string]any{"issued": "2026-12-14"}); !strings.Contains(b, "14 décembre 2026 / 14/12/26") {
		t.Fatal(b)
	}
}
