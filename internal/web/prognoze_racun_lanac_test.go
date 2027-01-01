package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/prognoza"
)

// Letva glavnog lanca ima obrazac: veličina i način računa joj se ne biraju,
// rezerva smije imati dva ulaza, a ručnog nagiba i primjene nema.
func TestStranicaLetveGlavnogLanca(t *testing.T) {
	h, _ := rukovateljRacuna(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := stranicaRacuna(t, h, "?sektor=B&vodotok="+oznakaImena("Brodska rijeka")+"&letva=donji-miholjac", admin)
	redom(t, html, "<span>Donji Brod</span>", "protok · ulaz: ", `<span class="rac-cip">Glavni lanac</span>`,
		`<h2 id="rac-obrazac-naslov">Donji Brod</h2>`, `name="metoda" value="lanac"`,
		"Letva je u glavnom lancu Drave i Dunava i vodi se u protoku", `name="rezerva"`, `name="rezerva_b"`,
		"Rezerva 4", `value="spremi" class="btn btn-primary">Spremi nacrt`, "proba mjeri cijeli lanac dvaput", "do nekoliko minuta")
	for _, nema := range []string{`name="velicina"`, "Letva s malo arhive", `value="primijeni"`, `value="dnevni"`, porukaULancu} {
		if strings.Contains(html, nema) {
			t.Errorf("letva glavnog lanca ne smije imati %q", nema)
		}
	}
}

// Svaki račun glavnog lanca stane u obrazac: najviše dva ulaza i četiri rezerve
// od po najviše dva ulaza. Inače bi spremanje nacrta tiho skratilo račun.
func TestSvakiRacunLancaStaneUObrazac(t *testing.T) {
	for _, tok := range prognoza.Tokovi {
		for _, r := range tok.Racuni {
			z, ima := prognoza.ZapisIzLanca(r.Letva)
			if !ima {
				t.Fatalf("%s nije u lancu", r.Letva)
			}
			o := racuniModela{}.obrazac(r.Letva, r.Letva)
			if o.Zakljucano != "" || !o.Glavna || o.Velicina != z.Velicina || len(z.Racun.Ulazi) > len(o.Ulazi) || len(z.Racun.Rezerve) > len(o.Rezerve) {
				t.Errorf("%s ne stane u obrazac: %+v", r.Letva, z.Racun)
				continue
			}
			f := url.Values{"razine_nacin": {razineZadane}, "ulaz": o.Ulazi}
			for _, rez := range o.Rezerve {
				f.Add("rezerva", rez.Prvi)
				f.Add("rezerva_b", rez.Drugi)
			}
			natrag, err := zapisIzObrasca(f, r.Letva, z)
			if err != nil || natrag.Velicina != z.Velicina || !reflect.DeepEqual(natrag.Racun.Ulazi, z.Racun.Ulazi) ||
				len(natrag.Racun.Rezerve) != len(z.Racun.Rezerve) || (len(z.Racun.Rezerve) > 0 && !reflect.DeepEqual(natrag.Racun.Rezerve, z.Racun.Rezerve)) {
				t.Errorf("%s: iz obrasca %+v, u lancu %+v, %v", r.Letva, natrag.Racun, z.Racun, err)
			}
		}
	}
}

// Iz obrasca letve glavnog lanca veličina ostaje ona iz lanca, dnevni model se
// ne prima, a rezerva se slaže iz oba svoja polja.
func TestZapisGlavneLetveIzObrasca(t *testing.T) {
	stari, _ := prognoza.ZapisIzLanca("donji-miholjac")
	f := url.Values{"metoda": {"dnevni"}, "velicina": {"vodostaj"}, "ulaz": {"vrbovka", ""}, "razine_nacin": {razineZadane},
		"rezerva": {"moslavina", "", "belisce", ""}, "rezerva_b": {"", "", " osijek ", "barcs"}}
	z, err := zapisIzObrasca(f, "donji-miholjac", stari)
	if err != nil || z.Metoda != prognoza.MetodaLanac || z.Velicina != "protok" || !reflect.DeepEqual(z.Racun.Ulazi, []string{"vrbovka"}) ||
		!reflect.DeepEqual(z.Racun.Rezerve, [][]string{{"moslavina"}, {"belisce", "osijek"}, {"barcs"}}) {
		t.Errorf("zapis letve glavnog lanca: %+v, %v", z, err)
	}
	rm := racuniModela{zapisi: map[string]prognoza.ZapisLetve{"donji-miholjac": z}}
	if o := rm.obrazac("donji-miholjac", "Donji Brod"); !o.Glavna || o.Stanje != oznakaModel ||
		o.Rezerve[1] != (RezervaObrasca{Prvi: "belisce", Drugi: "osijek"}) || len(o.Rezerve) != najviseRezerviLanca {
		t.Errorf("obrazac iz zapisa: %+v", o)
	}
	if opis := (racuniModela{}).opis("donji-miholjac", nil); !strings.HasPrefix(opis, "protok · ulaz: ") {
		t.Errorf("opis letve glavnog lanca: %q", opis)
	}
	if r := rezervaUObrascu(nil); r != (RezervaObrasca{}) {
		t.Errorf("prazna rezerva: %+v", r)
	}
}

// Proba letve glavnog lanca pokazuje uz račun s izmjenom i račun sadašnjim
// modelom, a ispod letve nizvodno kojima se promašaj promijenio.
func TestProbaLancaNaStranici(t *testing.T) {
	proba := &prognoza.ProbaNacrta{Kad: "22. 11. 2026. 14:00", Razdoblje: []string{"2023-01-01", "2025-12-31"},
		Dosezi: []prognoza.MjeraDosega{{Doseg: 24, Promasaj: 5.2, BezModela: 9, Slucaja: 2100, Stanje: prognoza.MjeraBolje},
			{Doseg: 96, Promasaj: 20, BezModela: 21, Slucaja: 2000, Stanje: prognoza.MjeraIsto}},
		Lanac: &prognoza.ProbaLanca{Prije: []prognoza.MjeraDosega{{Doseg: 24, Promasaj: 6.1, Slucaja: 2100, Stanje: prognoza.MjeraBolje},
			{Doseg: 96, Slucaja: 3, Stanje: prognoza.MjeraNijeProvjereno}},
			Nizvodno: []prognoza.PromjenaNizvodno{{Letva: "donji-miholjac", Velicina: "vodostaj", Doseg: 24, Prije: 12.3, Poslije: 14},
				{Letva: "nepoznata", Velicina: "protok", Doseg: 48, Prije: 30, Poslije: 28.5}}}}
	p := probaRacuna(proba, "vodostaj")
	if !p.Lanac || p.Dosezi[0].Sada != "6,1" || p.Dosezi[1].Sada != "—" || len(p.Nizvodno) != 2 ||
		!p.Nizvodno[0].Losije || p.Nizvodno[1].Losije || p.Nizvodno[1].Jedinica != "m³/s" {
		t.Fatalf("proba lanca: %+v", p)
	}
	var nista *ProbaRacuna
	nista.imenuj(nil)
	p.imenuj(map[string]models.Station{"donji-miholjac": {Name: "Donji Brod"}})
	if p.Nizvodno[0].Ime != "Donji Brod" || p.Nizvodno[1].Ime != "nepoznata" {
		t.Errorf("imena nizvodno: %+v", p.Nizvodno)
	}
	h, _ := rukovateljRacuna(t)
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{IsGlobalAdmin: true})
	obrazac := &ObrazacRacuna{Kod: "donji-miholjac", Ime: "Donji Brod", Glavna: true, Velicina: "vodostaj", Ulazi: []string{"a", ""},
		Rezerve: make([]RezervaObrasca, najviseRezerviLanca), NacinRazina: razineZadane, Kad: "13:00", Pripremljen: "13:01", Proba: p}
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: SektorPrognoze{ID: "B"}, Vodotok: VodotokPrognoze{Ime: "Brodska rijeka"},
		SmijeUrediti: true, Obrazac: obrazac}
	w := httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	redom(t, w.Body.String(), `role="columnheader">S izmjenom (cm)</span>`, `role="columnheader">Sada (cm)</span>`, "+24 h", "5,2", "6,1",
		"Letve nizvodno", "Donji Brod · +24 h", "12,3 → 14,0 cm (lošije)", "nepoznata · +48 h", "30,0 → 28,5 m³/s", "Probaj ponovno")
	p.Nizvodno = nil
	w = httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.Body.String(), "Nijednoj drugoj letvi promašaj se nije promijenio.") {
		t.Error("proba bez promjena nizvodno mora to reći")
	}
}

// citacSRetkom je čitač baze prognoza u kojoj letva glavnog lanca ima redak s
// prethodnim računom.
func citacSRetkom(t *testing.T) *CitacPrognoza {
	t.Helper()
	put := filepath.Join(t.TempDir(), "prognoze.db")
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`INSERT INTO model_letve (letva, proba, sadrzaj) VALUES ('donji-miholjac', '', '{"oblik":1,"letva":"donji-miholjac",
		"metoda":"lanac","velicina":"protok","racun":{"ulazi":["vrbovka"],"doseg":96},
		"promjene":[{"kad":"22. 11. 2026. 15:00","tko":"Iva Proba","razlog":"proba"}],
		"prethodni":{"oblik":1,"letva":"donji-miholjac","metoda":"lanac","velicina":"protok","racun":{"ulazi":["moslavina"],"doseg":96}}}')`); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// Primjena na glavni lanac kaže da je prognoza odmah izdana, a prethodni račun
// se ne vraća izravno nego učita u nacrt, pa ide kroz pripremu i probu.
func TestPrimjenaIPovratakGlavneLetveSaStranice(t *testing.T) {
	h, u := rukovateljRacuna(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	polja := func(radnja string) url.Values {
		return url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Brodska rijeka")}, "letva": {"donji-miholjac"}, "radnja": {radnja},
			"razlog": {"bliže izmjerenom"}}
	}
	if lok := posaljiRacun(h, polja("primijeni"), admin, false); !strings.Contains(lok, "primijenjen i prognoza je izdana novim modelom") ||
		len(u.primijenjeni) != 1 || !strings.HasPrefix(u.primijenjeni[0], "donji-miholjac|") {
		t.Errorf("primjena: %q, %v", lok, u.primijenjeni)
	}
	if lok := posaljiRacun(h, polja("vrati-nacrt"), admin, false); !strings.Contains(lok, "Model nema prethodnu inačicu") || len(u.spremljeni) != 0 {
		t.Errorf("povratak bez retka: %q", lok)
	}
	c := citacSRetkom(t)
	h.citac = func() *CitacPrognoza { return c }
	if lok := posaljiRacun(h, polja("vrati-nacrt"), admin, false); !strings.Contains(lok, "učitan je u nacrt") || len(u.spremljeni) != 1 ||
		u.spremljeni[0].Zapis.Racun.Ulazi[0] != "moslavina" || u.spremljeni[0].Tko == "" || len(u.spremljeni[0].Zapis.Promjene) != 0 {
		t.Errorf("povratak u nacrt: %q, %+v", lok, u.spremljeni)
	}
	html := stranicaRacuna(t, h, "?sektor=B&vodotok="+oznakaImena("Brodska rijeka")+"&letva=donji-miholjac", admin)
	redom(t, html, `<span class="rac-cip dobro">Model</span>`, "Primijenjeni model", "22. 11. 2026. 15:00 · Iva Proba",
		`value="vrati-nacrt" class="btn prog-obrub">Učitaj prethodni račun u nacrt`, "Model se mijenja istim putem")
	for _, nema := range []string{`value="ukloni"`, `value="vrati"`} {
		if strings.Contains(html, nema) {
			t.Errorf("letva glavnog lanca ne smije imati %q", nema)
		}
	}
	h.citac = nil
	if err := h.prethodniUNacrt("donji-miholjac", "Iva Proba"); err == nil {
		t.Error("bez baze prognoza nema prethodnog računa")
	}
	if _, err := (*CitacPrognoza)(nil).PrethodniGlavni("donji-miholjac"); err == nil {
		t.Error("čitač bez baze mora javiti grešku")
	}
}

// Uz probanu letvu glavnog lanca stranica nudi primjenu, kaže da se prognoza
// izdaje odmah i upozorava kad je nekoj letvi nizvodno gore.
func TestPrimjenaGlavneLetveNaStranici(t *testing.T) {
	proba := probaRacuna(&prognoza.ProbaNacrta{Dosezi: []prognoza.MjeraDosega{{Doseg: 24, Promasaj: 5, BezModela: 9, Slucaja: 2000, Stanje: prognoza.MjeraBolje}},
		Lanac: &prognoza.ProbaLanca{Nizvodno: []prognoza.PromjenaNizvodno{{Letva: "belisce", Velicina: "protok", Doseg: 24, Prije: 10, Poslije: 12},
			{Letva: "belisce", Velicina: "protok", Doseg: 48, Prije: 15, Poslije: 18}, {Letva: "osijek", Velicina: "vodostaj", Doseg: 24, Prije: 9, Poslije: 8}}}}, "protok")
	if proba.LosijihNizvodno != 1 {
		t.Fatalf("letvi kojima je gore: %d", proba.LosijihNizvodno)
	}
	h, _ := rukovateljRacuna(t)
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{IsGlobalAdmin: true})
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: SektorPrognoze{ID: "B"}, Vodotok: VodotokPrognoze{Ime: "Brodska rijeka"},
		SmijeUrediti: true, Obrazac: &ObrazacRacuna{Kod: "donji-miholjac", Ime: "Donji Brod", Glavna: true, Velicina: "protok", Ulazi: []string{"a", ""},
			Rezerve: make([]RezervaObrasca, najviseRezerviLanca), NacinRazina: razineZadane, Kad: "13:00", Pripremljen: "13:01", Proba: proba}}
	w := httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	redom(t, w.Body.String(), "Primijeni", "Na 1 letvi nizvodno promašaj je s ovom izmjenom veći nego sada", `name="razlog"`,
		`value="primijeni" class="btn btn-primary">Primijeni model`, "prognoza se odmah izdaje iznova, za sve letve")
}

// probniUrednikDnevnog je probni urednik koji zna i dnevne blokove.
type probniUrednikDnevnog struct {
	*probniUrednik
	blokovi []prognoza.DnevniLetve
	radnje  []string
}

func (u *probniUrednikDnevnog) SpremiDnevni(letva string, blok prognoza.DnevniLetve, tko string) error {
	u.blokovi = append(u.blokovi, blok)
	u.radnje = append(u.radnje, "spremi "+letva+" "+tko)
	return u.greska
}
func (u *probniUrednikDnevnog) ObrisiDnevniNacrt(letva string) error {
	u.radnje = append(u.radnje, "odbaci "+letva)
	return u.greska
}
func (u *probniUrednikDnevnog) ProbajDnevniGlavni(letva string, p *poslovi.Posao) error {
	u.pripremljeni <- "dnevna proba " + letva
	p.Zavrsi("Proba je gotova.", nil)
	return nil
}
func (u *probniUrednikDnevnog) PrimijeniDnevni(letva, tko, razlog string) error {
	u.radnje = append(u.radnje, "primijeni "+letva+" "+razlog)
	return u.greska
}
func (u *probniUrednikDnevnog) UkloniDnevni(letva, tko, razlog string) error {
	u.radnje = append(u.radnje, "ukloni "+letva+" "+razlog)
	return u.greska
}

// Letva koja je cilj dnevnog modela Drave i Dunava ima na stranici zaseban
// obrazac dnevnog modela: ulazi i slivovi s kvačicama i dani prijelaza iz
// programa. Radnje tog obrasca idu uredniku dnevnih blokova.
func TestDnevniModelGlavneLetveNaStranici(t *testing.T) {
	h, stari := rukovateljRacuna(t)
	u := &probniUrednikDnevnog{probniUrednik: stari}
	h.urednik = u
	h.SetSlivovi(func(context.Context) []models.Sliv {
		return []models.Sliv{{Oznaka: "A", Naziv: "Drava do Borla"}, {Oznaka: "Q", Naziv: "Novi sliv"}}
	})
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	adresa := "?sektor=B&vodotok=" + oznakaImena("Brodska rijeka") + "&letva=donji-miholjac"
	html := stranicaRacuna(t, h, adresa, admin)
	redom(t, html, "Dnevni model (dani do šestog)", "Sada se uči iz ulaza i slivova koji dolaze s programom",
		`name="d_ulaz" value="terezino-polje" checked`, `name="d_ulaz" value="osijek"> `, `name="d_ulaz_jos"`,
		`name="d_porast_ulaza" value="1"> Uči i iz duljeg porasta uzvodnih letvi`,
		`name="d_sliv" value="A" checked> A · Drava do Borla`, `name="d_sliv" value="Q"> Q · Novi sliv`,
		`name="d_od_dana"`, `name="d_visoka_po_vrhu" value="1"> Gledaj i vrh satnog lanca`,
		`value="dnevni-probaj" class="btn btn-primary">Probaj dnevni model`)
	for _, nema := range []string{`name="d_ulaz" value="donji-miholjac"`, `value="dnevni-primijeni"`, `value="dnevni-ukloni"`, `value="dnevni-odbaci"`} {
		if strings.Contains(html, nema) {
			t.Errorf("obrazac dnevnog modela bez nacrta i zapisa ne smije imati %q", nema)
		}
	}
	if strings.Contains(stranicaRacuna(t, h, "?sektor=B&vodotok="+oznakaImena("Potok Lug")+"&letva=potok-gornji", admin), "Dnevni model (dani do šestog)") {
		t.Error("letva izvan dnevnog modela nema njegov obrazac")
	}

	polja := func(radnja string) url.Values {
		return url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Brodska rijeka")}, "letva": {"donji-miholjac"}, "radnja": {radnja},
			"razlog": {"pritoka"}, "d_ulaz": {"terezino-polje", "botovo"}, "d_ulaz_jos": {" botovo ", "barcs"}, "d_sliv": {"A", "D"},
			"d_od_dana": {"4"}, "d_od_dana_niska": {""}, "d_visoka_voda": {"312,5"}, "d_visoka_po_vrhu": {"1"},
			"d_porast_ulaza": {"1"}}
	}
	h.SetPripremaModela(nil, nil, poslovi.NoviRegistar(), predlozakStranice(t, "posao.html"))
	w := httptest.NewRecorder()
	h.SpremiRacun(w, zahtjevOsobe(http.MethodPost, "/prognoze/model/racun", polja("dnevni-probaj").Encode(), admin))
	select {
	case sto := <-u.pripremljeni:
		if sto != "dnevna proba donji-miholjac" || w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Proba dnevnog modela: Donji Brod") {
			t.Errorf("proba dnevnog modela: %q, status %d", sto, w.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("posao probe dnevnog modela nije pokrenut")
	}
	if len(u.blokovi) != 1 || !reflect.DeepEqual(u.blokovi[0].Ulazi, []string{"terezino-polje", "botovo", "barcs"}) ||
		!reflect.DeepEqual(u.blokovi[0].Slivovi, []string{"A", "D"}) || *u.blokovi[0].OdDana != 4 || u.blokovi[0].OdDanaNiska != nil || *u.blokovi[0].VisokaVoda != 312.5 ||
		!u.blokovi[0].VisokaPoVrhuLanca || !u.blokovi[0].PorastUlaza {
		t.Fatalf("blok iz obrasca: %+v", u.blokovi)
	}
	for radnja, zeljeno := range map[string][2]string{
		"dnevni-primijeni": {"primijeni donji-miholjac pritoka", "Dnevni model letve Donji Brod je primijenjen"},
		"dnevni-ukloni":    {"ukloni donji-miholjac pritoka", "opet se uči iz programa"},
		"dnevni-odbaci":    {"odbaci donji-miholjac", "Nacrt dnevnog modela letve Donji Brod je odbačen"},
		"dnevni-spremi":    {"spremi donji-miholjac Ana Anić", "Nacrt dnevnog modela letve Donji Brod je spremljen"},
	} {
		if lok := posaljiRacun(h, polja(radnja), admin, false); !strings.Contains(lok, zeljeno[1]) || !slices.Contains(u.radnje, zeljeno[0]) {
			t.Errorf("%s: %q, radnje %v", radnja, lok, u.radnje)
		}
	}
	lose := polja("dnevni-spremi")
	lose.Set("d_od_dana", "treći")
	if lok := posaljiRacun(h, lose, admin, false); !strings.Contains(lok, "mora biti cijeli broj") {
		t.Errorf("dan koji nije broj: %q", lok)
	}
	lose = polja("dnevni-spremi")
	lose.Set("d_od_dana_niska", "x")
	if lok := posaljiRacun(h, lose, admin, false); !strings.Contains(lok, "mora biti cijeli broj") {
		t.Errorf("dan niske vode koji nije broj: %q", lok)
	}
	lose = polja("dnevni-spremi")
	lose.Set("d_visoka_voda", "visoko")
	if lok := posaljiRacun(h, lose, admin, false); !strings.Contains(lok, "Granica visoke vode mora biti broj") {
		t.Errorf("granica koja nije broj: %q", lok)
	}
	// urednik koji ne zna dnevne blokove
	h.urednik = stari
	if lok := posaljiRacun(h, polja("dnevni-primijeni"), admin, false); !strings.Contains(lok, "Baza prognoza nije otvorena") {
		t.Errorf("bez urednika dnevnih blokova: %q", lok)
	}
	if naziv, posao := h.posaoNacrta("dnevni-probaj"); naziv != "" || posao != nil {
		t.Error("bez urednika dnevnih blokova nema ni probe")
	}
	h.urednik = urednikPosluzitelja{&Server{}}
	if _, err := h.urednikDnevnog(); err == nil {
		t.Error("poslužitelj bez urednika nema ni urednika dnevnih blokova")
	}
}

// Nacrt dnevnog bloka i njegova proba vide se u obrascu, a letva koja u modelu
// već ima dnevni blok nudi povratak na program.
func TestNacrtDnevnogBlokaNaStranici(t *testing.T) {
	h, stari := rukovateljRacuna(t)
	h.urednik = &probniUrednikDnevnog{probniUrednik: stari}
	put := filepath.Join(t.TempDir(), "prognoze.db")
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`INSERT INTO model_letve (letva, proba, sadrzaj) VALUES ('donji-miholjac', '', '{"oblik":1,"letva":"donji-miholjac",
		"metoda":"lanac","velicina":"protok","racun":{"ulazi":["moslavina"],"doseg":96},"dnevni":{"ulazi":["botovo"],"slivovi":["A"]}}')`); err != nil {
		t.Fatal(err)
	}
	nacrt := prognoza.NacrtDnevnog{Letva: "donji-miholjac", Tko: "Iva Proba", Kad: "22. 11. 2026. 18:00",
		Blok: prognoza.DnevniLetve{Ulazi: []string{"botovo", "barcs"}, Slivovi: []string{"A"}}}
	if err := prognoza.SpremiDnevniNacrt(pb, nacrt); err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`UPDATE model_nacrt SET sadrzaj = json_set(sadrzaj, '$.proba', json('{"kad":"22. 11. 2026. 18:05","razdoblje":["2024-11-01","2026-10-31"],
		"natpisi":["Mjeren je sam dnevni model"],"dani":[{"Dan":1,"Promasaj":4.2,"BezModela":6,"Slucaja":700,"Stanje":"Pouzdanije od zadnjeg mjerenja"},
		{"Dan":2,"Promasaj":9,"BezModela":8,"Slucaja":700,"Stanje":"Zadnje mjerenje je pouzdanije"},{"Dan":3,"Slucaja":5,"Stanje":"Nije provjereno"}],
		"prije":[{"Dan":1,"Promasaj":4.9,"BezModela":6,"Slucaja":700,"Stanje":"Pouzdanije od zadnjeg mjerenja"},{"Dan":3,"Slucaja":5,"Stanje":"Nije provjereno"}]}'))
		WHERE letva = 'dnevni:donji-miholjac'`); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	h.citac = func() *CitacPrognoza { return c }
	html := stranicaRacuna(t, h, "?sektor=B&vodotok="+oznakaImena("Brodska rijeka")+"&letva=donji-miholjac", &models.UserPermissions{IsGlobalAdmin: true})
	redom(t, html, "Dnevni model (dani do šestog)", "Sada se uči iz zapisa u modelu", "Nacrt je spremljen 22. 11. 2026. 18:00, Iva Proba",
		`name="d_ulaz" value="botovo" checked`, `name="d_ulaz" value="barcs" checked`, "Proba dnevnog modela", "1. dan", "4,2", "4,9", "6,0",
		"Pouzdanije od zadnjeg mjerenja", "2. dan", "9,0", `data-naslov="Sada (cm)">—</span>`, "Zadnje mjerenje je pouzdanije", "3. dan", "Nije provjereno",
		"1. 11. 2024. – 31. 10. 2026.", "Mjeren je sam dnevni model.", `value="dnevni-probaj" class="btn btn-primary">Probaj ponovno`, `value="dnevni-odbaci"`,
		"Na 1 danu zadnje mjerenje je pouzdanije od ovog modela", `value="dnevni-primijeni"`, `value="dnevni-ukloni"`)
	// tablica nacrta koja se ne da pročitati ne ruši stranicu
	kriva := filepath.Join(t.TempDir(), "kriva.db")
	kb, err := prognoza.Otvori(kriva)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kb.Exec(`DROP TABLE model_nacrt; CREATE TABLE model_nacrt (nesto TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := kb.Close(); err != nil {
		t.Fatal(err)
	}
	kc, err := OtvoriPrognoze(kriva)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kc.Close() })
	if n, err := kc.DnevniNacrti(); n != nil || err == nil {
		t.Errorf("nečitljiva tablica nacrta mora vratiti grešku: %v, %v", n, err)
	}
	if n, err := (*CitacPrognoza)(nil).DnevniNacrti(); n != nil || err != nil || probaBloka(nil) != nil {
		t.Error("bez baze i bez probe nema ni nacrta ni tablice")
	}
	if n, ima := (&PrognozeHandler{}).dnevniNacrt("donji-miholjac"); ima || n.Letva != "" || (&PrognozeHandler{}).imaDnevniBlok("donji-miholjac") {
		t.Error("stranica bez baze prognoza nema nacrta dnevnog bloka")
	}
}

// Letva glavnog lanca koja u modelu nosi samo dnevni blok na stranici i dalje
// pokazuje svoj satni račun iz programa, bez gumba za prethodni satni račun;
// spremanje nacrta čuva veličinu iz lanca, a već spremljeni zapis sa satnim
// računom ostaje čitljiv i nudi prethodni satni račun.
func TestStranicaGlavneLetveSamoSDnevnimZapisom(t *testing.T) {
	h, stari := rukovateljRacuna(t)
	h.urednik = &probniUrednikDnevnog{probniUrednik: stari}
	put := filepath.Join(t.TempDir(), "prognoze.db")
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`INSERT INTO model_letve (letva, proba, sadrzaj) VALUES ('donji-miholjac', '', '{"oblik":1,"letva":"donji-miholjac",
		"metoda":"dnevni","velicina":"vodostaj","dnevni":{"ulazi":["botovo"],"slivovi":["A"]},
		"promjene":[{"kad":"22. 11. 2026. 18:00","tko":"Iva Proba","razlog":"dnevni bez satnog"}],
		"prethodni":{"oblik":1,"letva":"donji-miholjac","metoda":"dnevni","velicina":"vodostaj","dnevni":{"ulazi":["barcs"],"slivovi":["A"]}}}')`); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	h.citac = func() *CitacPrognoza { return c }
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := stranicaRacuna(t, h, "?sektor=B&vodotok="+oznakaImena("Brodska rijeka")+"&letva=donji-miholjac", admin)
	redom(t, html, "<span>Donji Brod</span>", "protok · ulaz: ", `<span class="rac-cip dobro">Model</span>`,
		"vodi se u protoku", "22. 11. 2026. 18:00 · Iva Proba", "dnevni bez satnog",
		"Dnevni model (dani do šestog)", "Sada se uči iz zapisa u modelu", `value="dnevni-ukloni"`)
	for _, nema := range []string{"vodi se u vodostaju", `value="vrati-nacrt"`, "dnevni model · ulaz:"} {
		if strings.Contains(html, nema) {
			t.Errorf("letva glavnog lanca samo s dnevnim blokom ne smije imati %q", nema)
		}
	}
	rm := h.racuniModela()
	o := rm.obrazac("donji-miholjac", "Donji Brod")
	if o.Dnevni || o.Velicina != "protok" || o.ImaPrethodni || !o.ImaModel || o.Ulazi[0] != "moslavina" {
		t.Fatalf("obrazac glavne letve samo s dnevnim blokom: %+v", o)
	}
	stariZapis, _ := rm.definicija("donji-miholjac")
	f := url.Values{"ulaz": {"vrbovka"}, "razine_nacin": {razineZadane}}
	if z, err := zapisIzObrasca(f, "donji-miholjac", stariZapis); err != nil || z.Velicina != "protok" || z.Metoda != prognoza.MetodaLanac {
		t.Errorf("spremanje satnog nacrta uz dnevni redak: %+v, %v", z, err)
	}
}
