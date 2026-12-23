package propisi

import (
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// propisSTablicama je izmišljeni zakon iz primjena_test.go s tablicom uz
// članak 4. i prilogom koji je samo tablica. celije su ćelije priloga.
func propisSTablicama(t *testing.T, celije ...string) models.Propis {
	t.Helper()
	p := propisZaStanje(t)
	for i := range p.Dijelovi {
		if p.Dijelovi[i].Oznaka == "clanak-4" {
			p.Dijelovi[i].Stavci = append(p.Dijelovi[i].Stavci, models.StavakPropisa{Tablica: &models.TablicaPropisa{
				Retci: [][]models.CelijaTablice{{{Tekst: "Tko"}, {Tekst: "Gdje"}}, {{Tekst: "Rukovoditelj obrane"}, {Tekst: "nasip"}}}}})
		}
	}
	var redak []models.CelijaTablice
	for _, c := range celije {
		redak = append(redak, models.CelijaTablice{Tekst: c})
	}
	p.Dijelovi = append(p.Dijelovi, models.DioPropisa{Oznaka: "prilog-1", Vrsta: models.DioPrilog, Broj: "1.",
		Stavci: []models.StavakPropisa{{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{redak}}}}})
	return p
}

// celijeDijela su ćelije tablica dijela, redom
func celijeDijela(d models.DioPropisa) []string {
	var out []string
	for _, s := range d.Stavci {
		if s.Tablica == nil {
			continue
		}
		for _, r := range s.Tablica.Retci {
			for _, c := range r {
				out = append(out, c.Tekst)
			}
		}
	}
	return out
}

const uputaRukovoditelj = "U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »rukovoditelj« zamjenjuju se riječima: »voditelj«."

// Pregled 23. 12. 2026.: zamjena u cijelom tekstu nije dirala tablice i to
// nije javljala. Sad mijenja i ćelije, istim pravilom kao tekst (cijela
// riječ, veliko početno slovo), a tekst iz kojeg se primjenjuje ostaje isti.
func TestZamjenaUCijelomTekstuMijenjaTablice(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj", "rukovoditeljica", "zamjenik")
	p2 := p
	p2.Dijelovi = propisSTablicama(t, "rukovoditelj", "rukovoditeljica", "zamjenik").Dijelovi
	pr := primijeniIzmjenu(t, &p2, []string{uputaRukovoditelj})
	sveUputePrimijenjene(t, pr, 1)
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); !reflect.DeepEqual(got, []string{"voditelj", "rukovoditeljica", "zamjenik"}) {
		t.Errorf("ćelije priloga: %q", got)
	}
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "clanak-4")); !reflect.DeepEqual(got, []string{"Tko", "Gdje", "Voditelj obrane", "nasip"}) {
		t.Errorf("ćelije članka 4.: %q", got)
	}
	if !reflect.DeepEqual(p2.Dijelovi, p.Dijelovi) {
		t.Error("primjena je promijenila tablicu u tekstu iz kojeg se primjenjuje")
	}
}

// Kad su riječi samo u tablici, uputa je primijenjena, a ne „nema riječi”.
func TestZamjenaUCijelomTekstuSamoUTablici(t *testing.T) {
	p := propisSTablicama(t, "crpka Probna")
	pr := primijeniIzmjenu(t, &p, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »crpka« zamjenjuju se riječima: »crpna stanica«."})
	sveUputePrimijenjene(t, pr, 1)
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); got[0] != "crpna stanica Probna" {
		t.Errorf("ćelija priloga: %q", got)
	}
}

// Prilog koji je samo tablica dolazi na potvrdu kad se u njemu nešto
// promijeni.
func TestPrilogSamoTablicaCekaPotvrdu(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj")
	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "", []string{uputaRukovoditelj})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	if got := oznakeCekanja(s.Cekaju); !strings.Contains(got, "prilog-1") {
		t.Fatalf("čekaju %s, želi i prilog-1", got)
	}
	for _, c := range s.Cekaju {
		if c.Oznaka == "prilog-1" && (c.Prijedlog == nil || celijeDijela(*c.Prijedlog)[0] != "voditelj") {
			t.Errorf("prijedlog priloga: %+v", c.Prijedlog)
		}
	}
}

// Ćeliju u kojoj riječi stoje velikim slovima ili prelaze u novi redak
// ćelije program ne mijenja. Uputa tada ima napomenu i nije samo
// „primijenjena”, a prilog čeka potvrdu s tom napomenom.
func TestZamjenaUCijelomTekstuNesigurnaCelija(t *testing.T) {
	p := propisSTablicama(t, "RUKOVODITELJ OBRANE", "rukovoditelj\nobrane", "rukovoditelj obrane")
	uputa := "U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »rukovoditelj obrane« zamjenjuju se riječima: »voditelj obrane«."
	pr := primijeniIzmjenu(t, &p, []string{uputa})
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != napomenaTablice("rukovoditelj obrane") {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); !reflect.DeepEqual(got, []string{"RUKOVODITELJ OBRANE", "rukovoditelj\nobrane", "voditelj obrane"}) {
		t.Errorf("ćelije priloga: %q", got)
	}
	if got := ispisDijela(dioPoOznaci(t, pr.Dijelovi, "clanak-4")); !strings.Contains(got, "Nadzor provodi voditelj obrane.") {
		t.Errorf("članak 4.:\n%s", got)
	}

	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "", []string{uputa})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	nadjen := false
	for _, c := range s.Cekaju {
		if c.Oznaka == "prilog-1" {
			nadjen = true
			if len(c.Napomene) != 1 || c.Napomene[0] != napomenaTablice("rukovoditelj obrane") {
				t.Errorf("napomene priloga: %v", c.Napomene)
			}
		}
	}
	if !nadjen {
		t.Errorf("prilog ne čeka potvrdu: %s", oznakeCekanja(s.Cekaju))
	}
}

// Propis složen prije popravka: potvrda članka s tablicom ostaje važeća i
// stanje zadržava potvrđeni tekst, s tablicom kakva je bila. Program je ne
// poništava. Prilog koji je samo tablica nije bio na potvrdi, pa sad čeka,
// a stanje nije potvrđeno dok ga administrator ne potvrdi.
func TestPotvrdaPrijePopravkaOstaje(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj")
	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "", []string{uputaRukovoditelj})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	var potvrde []models.PotvrdaClanka
	for _, pt := range prihvati(s.Cekaju, p.ID) {
		if pt.Oznaka == "prilog-1" {
			continue // stari program prilog nije stavio na potvrdu
		}
		if pt.Oznaka == "clanak-4" {
			pt.Dio.Stavci[len(pt.Dio.Stavci)-1].Tablica.Retci[1][0].Tekst = "Rukovoditelj obrane" // stari prijedlog
		}
		potvrde = append(potvrde, pt)
	}
	s = SloziStanje(p, []models.IzmjenaPropisa{iz}, potvrde, 1)
	if s.Potvrdeno || oznakeCekanja(s.Cekaju) != "prilog-1" {
		t.Fatalf("potvrđeno %v, čekaju %s; želi da čeka samo prilog-1", s.Potvrdeno, oznakeCekanja(s.Cekaju))
	}
	for _, d := range s.Dijelovi {
		if d.Dio.Oznaka == "clanak-4" {
			if got := celijeDijela(d.Dio); got[2] != "Rukovoditelj obrane" {
				t.Errorf("članak 4. u stanju: %q, želi potvrđeni tekst", got)
			}
		}
	}
}
