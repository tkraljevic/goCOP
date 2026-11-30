package pomocnik

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
)

// Poglavlje Pomoći po sidru: sidro poglavlja daje sve odlomke poglavlja
// redom, s naslovom poglavlja i kad h2 nema svoj tekst; sidro podnaslova
// samo taj odlomak; poveznica /pomoc#sidro vrijedi kao sidro
func TestPoglavljePomoci(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	p, err := o.znanje.Poglavlje(ctx, "sections")
	if err != nil {
		t.Fatal(err)
	}
	var naslovi []string
	for _, d := range p.Dijelovi {
		naslovi = append(naslovi, d.Sidro+"|"+d.Naslov)
	}
	if p.Sidro != "sections" || p.Poglavlje != "sections" || p.Naslov != "Dionice" ||
		strings.Join(naslovi, ";") != "sections|Dionice;dionica-obrana|Dionice — Proglašavanje obrane;sections|Dionice — Bez vlastitog sidra" {
		t.Errorf("poglavlje: %+v", p)
	}
	if p, err := o.znanje.Poglavlje(ctx, " /pomoc#dionica-obrana "); err != nil || p.Sidro != "dionica-obrana" ||
		p.Poglavlje != "sections" || p.Naslov != "Dionice — Proglašavanje obrane" || len(p.Dijelovi) != 1 {
		t.Errorf("podnaslov: %+v, %v", p, err)
	}
	// h2 bez teksta: naslov poglavlja ipak stoji
	if p, err := o.znanje.Poglavlje(ctx, "#stations"); err != nil || p.Naslov != "Letve" || len(p.Dijelovi) != 1 {
		t.Errorf("poglavlje bez teksta pod h2: %+v, %v", p, err)
	}
	// poglavlje bez h2: naslov je prvi odlomak
	if p, err := o.znanje.Poglavlje(ctx, "pojmovi"); err != nil || p.Naslov != "Dionica" {
		t.Errorf("poglavlje bez h2: %+v, %v", p, err)
	}
	if _, err := o.znanje.Poglavlje(ctx, "nema-ga"); !errors.Is(err, ErrNemaSidra) {
		t.Errorf("nepoznato sidro: %v", err)
	}
	if _, err := o.znanje.Poglavlje(ctx, " # "); err == nil || errors.Is(err, ErrNemaSidra) {
		t.Errorf("prazno sidro: %v", err)
	}
}

// read_help: poglavlje kao tekst s naslovima odlomaka; dugo poglavlje se
// reže, a odlomci koji nisu stali navode se sa sidrom
func TestReadHelp(t *testing.T) {
	o := novaOkolina(t)
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: &lazniZapis{},
		Alati: OsnovniAlati(Izvori{Ustroj: o.ustroj, Moduli: o.moduli, Znanje: o.znanje})})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPomoci](t, s, k, "read_help", `{"anchor":"sections"}`)
	if out.Anchor != "sections" || out.Chapter != "sections" || out.Title != "Dionice" || out.Link != "/pomoc#sections" ||
		out.Truncated || out.NotShown != nil || !strings.HasPrefix(out.Text, "## Dionice\n\nDionica je dio nasipa") ||
		!strings.Contains(out.Text, "## Dionice — Proglašavanje obrane\n\nStadij obrane") {
		t.Errorf("poglavlje: %+v", out)
	}
	for _, ulaz := range []string{`{"anchor":1}`, `{"anchor":"nema-ga"}`} {
		greskaAlata(t, s, k, "read_help", ulaz, nil)
	}

	dijelovi := []DioPomoci{{Sidro: "a", Naslov: "Prvi", Tekst: strings.Repeat("a", 30)},
		{Sidro: "b", Naslov: "Drugi", Tekst: strings.Repeat("b", 30)}, {Sidro: "c", Naslov: "Treći", Tekst: "c"}}
	tekst, izvan := tekstPoglavlja(dijelovi, 60)
	if !strings.HasPrefix(tekst, "## Prvi") || !strings.Contains(tekst, "## Drugi") || !strings.HasSuffix(tekst, "…") ||
		len(izvan) != 2 || izvan[0].Anchor != "b" || izvan[1].Title != "Treći" {
		t.Errorf("rezanje: %q, %+v", tekst, izvan)
	}
	if tekst, izvan := tekstPoglavlja(dijelovi, len("## Prvi\n\n")+30+2); strings.Contains(tekst, "Drugi") || len(izvan) != 2 {
		t.Errorf("točno do kraja prvog: %q, %+v", tekst, izvan)
	}
	for ulaz, zelim := range map[int]int{0: zadanoZnakovaPomoci, 10: najmanjeZnakovaPomoci, 99999: najviseZnakovaPomoci, 2000: 2000} {
		if g := (upitPomoci{MaxChars: ulaz}).granica(); g != zelim {
			t.Errorf("granica za %d: %d", ulaz, g)
		}
	}
}

// Baza sjemenki iz ranijeg izdanja nema stupce poglavlja: otvaranje ih
// doda, a odlomci se zatim upišu s poglavljem
func TestStaraBazaSjemenki(t *testing.T) {
	put := filepath.Join(t.TempDir(), "sjemenke.db")
	d, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE odlomci_pomoci (id INTEGER PRIMARY KEY, sidro TEXT NOT NULL, naslov TEXT NOT NULL,
		tekst TEXT NOT NULL); INSERT INTO odlomci_pomoci (sidro, naslov, tekst) VALUES ('stari', 'Stari', 'tekst')`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	z, err := PripremiZnanje(context.Background(), put, pomocIzmisljena, "0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := z.Poglavlje(context.Background(), "dionica-obrana"); err != nil || p.Poglavlje != "sections" {
		t.Errorf("poglavlje u staroj bazi: %+v, %v", p, err)
	}
	if err := z.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := z.Poglavlje(context.Background(), "sections"); err == nil {
		t.Error("poglavlje iz zatvorene baze")
	}
	// greška pri dopuni stupaca: baza se ne otvara
	zatvorena, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	if err := dopuniOdlomke(zatvorena); err == nil {
		t.Error("dopuna zatvorene baze prošla")
	}
}
