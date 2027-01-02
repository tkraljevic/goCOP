package web

import (
	"html/template"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Razred datum bez pravila u stilu ne radi ništa: datum bi se opet lomio.
func TestStilDatumaBraniPrelom(t *testing.T) {
	css, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\.datum\s*\{[^}]*white-space:\s*nowrap`).Match(css) {
		t.Error("u style.css nema pravila .datum { white-space: nowrap }")
	}
	// „640 cm” u „Što stoji u podacima” na kartici letve na 375 px lomio
	// se u dva retka
	if !regexp.MustCompile(`(?m)^\.krajnosti-iz-niza > div > strong\s*\{[^}]*white-space:\s*nowrap`).Match(css) {
		t.Error("vodostaj u „Što stoji u podacima” nema white-space: nowrap")
	}
}

// Sažetak ekstrema je gotova rečenica. Svaki datum u njoj ide u
// <span class="datum">, da se ne prelomi usred, a ostatak se lomi normalno.
// Brojke su izmišljene.
func TestBezPrelomaDatuma(t *testing.T) {
	for ulaz, zelim := range map[string]template.HTML{
		"najviši +457 cm (16. 5. 2012.) · najniži -38 cm (2022.)": `najviši +457 cm (<span class="datum">16. 5. 2012.</span>) · najniži -38 cm (2022.)`,
		"od 1. 1. 2001. do 31. 12. 2009.":                         `od <span class="datum">1. 1. 2001.</span> do <span class="datum">31. 12. 2009.</span>`,
		"pkm 14,62 · P 150 · IS 410 cm":                           "pkm 14,62 · P 150 · IS 410 cm",
		"<b> 16. 5. 2012.":                                        `&lt;b&gt; <span class="datum">16. 5. 2012.</span>`,
		"":                                                        "",
	} {
		if got := bezPrelomaDatuma(ulaz); got != zelim {
			t.Errorf("bezPrelomaDatuma(%q) = %q, želim %q", ulaz, got, zelim)
		}
	}
}

// Iza ispisanog datuma koji već završava točkom ne smije stajati još jedna točka.
func TestNemaDvostrukeTockeIzaDatuma(t *testing.T) {
	dan := time.Date(2026, 12, 22, 10, 0, 0, 0, models.Zagreb)
	u := &models.User{FullName: "Ana Anić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	htmlPropis := iscrtaj(t, "propisi_provjera.html", PropisiPageData{
		CurrentUser: u, Permissions: perms,
		Pregled: &service.PregledPropisa{
			Propis:  models.Propis{Naziv: "Probni zakon", Adresa: "probni"},
			Postoji: &models.Propis{Adresa: "probni", CreatedAt: dan},
		},
	})
	if !strings.Contains(htmlPropis, "Ovaj propis je već učitan 22. 12. 2026. Spremanjem") || strings.Contains(htmlPropis, "22. 12. 2026..") {
		t.Errorf("propisi_provjera.html ima dvostruku točku iza datuma")
	}

	htmlIzmjena := iscrtaj(t, "propisi_provjera_izmjene.html", PropisiPageData{
		CurrentUser: u, Permissions: perms,
		PregledIzmjene: &service.PregledIzmjene{
			Propis:  &models.Propis{Naziv: "Probni zakon", Adresa: "probni"},
			Postoji: &models.IzmjenaPropisa{CreatedAt: dan},
		},
	})
	if !strings.Contains(htmlIzmjena, "Ova izmjena je već dodana 22. 12. 2026. Spremanjem") || strings.Contains(htmlIzmjena, "22. 12. 2026..") {
		t.Errorf("propisi_provjera_izmjene.html ima dvostruku točku iza datuma")
	}

	htmlSektor := iscrtaj(t, "sektor.html", SektorData{
		CurrentUser: u, Permissions: perms,
		Sektor:   models.Sector{ID: "P", Name: "Sektor P"},
		SmijeZig: true,
		Zig:      &models.Zig{Uredio: "Ana Anić"},
		Kad:      dan,
	})
	if !strings.Contains(htmlSektor, "22. 12. 2026. Ovako će stajati na aktu") || strings.Contains(htmlSektor, "22. 12. 2026..") {
		t.Errorf("sektor.html ima dvostruku točku iza datuma")
	}

	htmlPopis := iscrtaj(t, "popis_form.html", MtsPageData{
		CurrentUser: u, Permissions: perms,
		Skladiste: &models.Skladiste{ID: "sk1", Naziv: "Skladište Primjer"},
		Popis:     &models.Popis{Dan: dan},
	})
	if !strings.Contains(htmlPopis, "<strong>22.12.2026.</strong> Stupac") || strings.Contains(htmlPopis, "<strong>22.12.2026.</strong>.") {
		t.Errorf("popis_form.html ima dvostruku točku iza datuma")
	}

	htmlUvoz := iscrtaj(t, "uvoz_niza.html", UvozPageData{
		CurrentUser: u, Permissions: perms,
		Id: "u1", Ime: "probno.csv", Pogodak: &Pogodak{}, Redaka: 2, Od: "01.01.2026.", Do: "22.12.2026.",
		Zatecen: &ZatecenNiz{Redaka: 2, Od: "01.01.2026.", Do: "22.12.2026."},
	})
	if strings.Contains(htmlUvoz, "22.12.2026..") || !strings.Contains(htmlUvoz, "01.01.2026. – 22.12.2026.") {
		t.Errorf("uvoz_niza.html ima dvostruku točku iza datuma")
	}

	kraj := dan
	grupe := []service.ObracunGrupa{{Za: "Sektor P"}}
	htmlObrZatv := iscrtaj(t, "dnevnik_obracun.html", JournalPageData{
		CurrentUser: u, Permissions: perms,
		Journal: &models.Journal{ID: "j1", Title: "Dnevnik P", EndedAt: &kraj},
		From:    "2026-10-12", To: "2026-10-26",
		Obracun: service.Obracun{Grupe: grupe},
	})
	if !strings.Contains(htmlObrZatv, "<strong>12. 10. – 26. 10. 2026.</strong></p>") || strings.Contains(htmlObrZatv, "26. 10. 2026.</strong>.") {
		t.Errorf("dnevnik_obracun.html (zaključen) ima dvostruku točku iza datuma")
	}
	htmlObrOtv := iscrtaj(t, "dnevnik_obracun.html", JournalPageData{
		CurrentUser: u, Permissions: perms,
		Journal: &models.Journal{ID: "j1", Title: "Dnevnik P"},
		From:    "2026-10-12", To: "2026-10-26",
		Obracun: service.Obracun{Grupe: grupe},
	})
	if !strings.Contains(htmlObrOtv, "<strong>12. 10. – 26. 10. 2026.</strong>, do kraja plana.</p>") {
		t.Errorf("dnevnik_obracun.html (otvoren) nema točku na kraju rečenice")
	}

	stanjeLeda := led.Stanje{
		FDD: 12, Najvise: 40,
		DanNajvise: time.Date(2026, 1, 18, 0, 0, 0, 0, time.UTC),
		Put: []led.TockaPuta{
			{Datum: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)},
			{Datum: time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)},
		},
	}
	if opisGrafaLeda(led.Stanje{}) != "" {
		t.Error("prazno stanje leda mora dati prazan opis")
	}
	if opis := opisGrafaLeda(stanjeLeda); strings.Contains(opis, "..") || !strings.HasSuffix(opis, "18.\u00a01.") {
		t.Errorf("opisGrafaLeda ima dvostruku točku: %q", opis)
	}
}
