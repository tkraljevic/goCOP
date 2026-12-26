package web

import (
	"fmt"
	"html/template"
	"io/fs"
)

// straniceSBazom su predlošci stranica koji proširuju base.html
var straniceSBazom = []string{
	"dashboard.html", "registri.html", "users.html", "user_detail.html", "user_form.html", "duty_form.html",
	"profile.html", "sections.html", "section_detail.html", "section_form.html", "territories.html",
	"county_form.html", "municipality_form.html", "municipality_detail.html", "stations.html",
	"station_detail.html", "station_form.html", "station_history.html", "station_history_form.html",
	"paket_pregled.html", "watercourses.html", "watercourse_detail.html", "watercourse_form.html",
	"slivovi.html", "kisomjer_form.html", "kisomjer.html", "karta.html", "structures.html",
	"structure_detail.html", "structure_form.html", "povezanost_objekata.html", "readings.html",
	"reading_history.html", "reading_form.html", "arhiva_ispravci.html", "moduli.html", "settings.html",
	"odrzavanje.html", "organizacija.html", "sector_form.html", "area_form.html", "contractor_form.html",
	"firme.html", "nazivi.html", "sudionici.html", "administracija.html", "administracija_potrosnja.html",
	"administracija_potrosnja_snimka.html", "administracija_prijave.html", "administracija_prijava.html",
	"uvozi.html", "sinkronizacija.html", "pretplate.html", "baza.html", "baza_paket.html", "izvori.html",
	"uvoz_niza.html", "dnevnici.html", "dnevnici_izbor.html", "administracija_potpisi.html", "prijave.html",
	"prijava_form.html", "prijava.html", "vodocuvar.html", "vodocuvar_list.html", "vodocuvar_kalendar.html",
	"posao.html", "dnevnik_form.html", "dnevnik.html", "dnevnik_cop.html", "dnevnik_cop_form.html",
	"dnevnik_list.html", "dnevnik_obracun.html", "dnevnik_dezurstva.html", "dnevnik_iors.html", "izvjesca.html",
	"izvjesce_form.html", "izvjesce.html", "sektorsko_form.html", "sektorsko.html", "obracun_postavke.html",
	"sredstva.html", "katalog.html", "skladiste.html", "zaprimi.html", "potrebe_form.html", "potrebe.html",
	"dogadjanja.html", "skladiste_form.html", "promet_form.html", "promet.html", "gdje_ima.html",
	"na_terenu.html", "popisi.html", "popis_form.html", "popis.html", "pomoc.html", "prognoze.html",
	"prognoze_vrijeme.html", "prognoze_led.html", "prognoze_metoda.html", "prognoze_postavke.html",
	"prognoze_model.html", "prognoze_racun.html", "akti.html", "akt_form.html", "akt.html", "primatelji.html",
	"spranca.html", "posta_racun.html", "administracija_posta.html", "posta_sanducic.html", "posta_pismo.html",
	"posta_novo.html", "posta_potpis.html", "sektor.html", "administracija_opcije.html",
	"administracija_tema.html", "administracija_karte.html", "administracija_telemetrija.html",
	"imenik_exchange.html", "county_detail.html", "djelatnici_dezurstva.html", "odbijenica.html", "greska_zahtjeva.html",
	"administracija_prijava_izvana.html", "propisi.html", "propis.html", "propis_izmjena.html",
	"propisi_ucitaj.html", "propisi_provjera.html", "propisi_provjera_izmjene.html", "propisi_slaganje.html",
	"propisi_ispravi.html", "propisi_stanja.html",
}

// samostalneStranice su predlošci bez base.html: prijava i ispis dnevnika
var samostalneStranice = []string{"login.html", "login_pin.html", "dnevnik_ispis.html", "uparivanje.html", "postavljanje.html", "pocetne_lozinke.html"}

// ucitajPredloske parsira predloške svih stranica iz mape templates. base.html
// parsira se jednom, a svaka stranica dobije svoju kopiju (Clone) prije nego
// joj se dodaju njezini dijelovi, pa blokovi jedne stranice ne prelaze na drugu.
func ucitajPredloske(korijen fs.FS, funkcije template.FuncMap) (map[string]*template.Template, error) {
	templatesFS, err := fs.Sub(korijen, "templates")
	if err != nil {
		return nil, fmt.Errorf("greška pri pristupu templates mapi: %w", err)
	}
	baza, err := template.New("base.html").Funcs(funkcije).ParseFS(templatesFS, "base.html")
	if err != nil {
		return nil, fmt.Errorf("greška pri parsiranju predloška base.html: %w", err)
	}
	templates := make(map[string]*template.Template, len(straniceSBazom)+len(samostalneStranice))
	for _, page := range straniceSBazom {
		dijelovi := DijeloviPredloska(page)
		if len(dijelovi) == 0 || dijelovi[0] != "base.html" {
			return nil, fmt.Errorf("predložak %s ne počinje s base.html", page)
		}
		t, err := baza.Clone()
		if err == nil {
			t, err = t.ParseFS(templatesFS, dijelovi[1:]...)
		}
		if err != nil {
			return nil, fmt.Errorf("greška pri parsiranju predloška %s: %w", page, err)
		}
		templates[page] = t
	}
	if err := ucitajSamostalne(templatesFS, funkcije, templates); err != nil {
		return nil, err
	}
	return templates, nil
}

// ucitajSamostalne dodaje predloške stranica bez base.html
func ucitajSamostalne(templatesFS fs.FS, funkcije template.FuncMap, templates map[string]*template.Template) error {
	for _, page := range samostalneStranice {
		t, err := template.New(page).Funcs(funkcije).ParseFS(templatesFS, page)
		if err != nil {
			return fmt.Errorf("greška pri parsiranju predloška %s: %w", page, err)
		}
		templates[page] = t
	}
	return nil
}
