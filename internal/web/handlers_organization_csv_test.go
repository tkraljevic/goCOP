package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// OIB je niz znamenki, ne broj: Excel bi mu pojeo vodeću nulu, pa bi
// tvrtka iz izvoza izašla s deset znamenki umjesto jedanaest.
func TestCsvTextCuvaVodecuNulu(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"01020304058", `="01020304058"`},
		{"12345678901", `="12345678901"`},
		{"", ""},
		{"HR01020304058", "HR01020304058"}, // nije samo znamenke, Excel ga ionako ne dira
		{"1020304-058", "1020304-058"},
	}
	for _, c := range cases {
		if got := csvText(c.in); got != c.want {
			t.Errorf("csvText(%q) = %q, očekivano %q", c.in, got, c.want)
		}
	}
}

// Omot mora preživjeti i pisanje CSV-a: csv.Writer navodnike udvostručuje,
// pa Excel na kraju vidi ="01020304058" i prikaže tekst.
func TestIzvozZadrzavaOmotOkoOIBa(t *testing.T) {
	rec := httptest.NewRecorder()
	writeCSV(rec, "test.csv", [][]string{{"OIB"}, {csvText("01020304058")}})
	out := rec.Body.String()
	if !strings.Contains(out, `"=""01020304058"""`) {
		t.Errorf("izvoz ne sadrži očekivani zapis, dobiveno: %q", out)
	}
}
