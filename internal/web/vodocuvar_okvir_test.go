package web

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
)

// naredbe je n izmišljenih naredbi rukovoditelja, svaka od tri retka
func naredbeZaOkvir(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%d. Obrana od poplava: OBAVIJEST o uspostavi pripremnog stanja obrane od poplava (B-%d/2026), branjeno područje 99, dionice B.99.%d, vrijedi od 23.11.2026. u 06:00; vodomjer Primjerovo 194 cm s tendencijom daljnjeg porasta. Ovjerio Ivo Ivić.\n", i+1, i+1, i+1)
	}
	return strings.TrimSpace(b.String())
}

// Rubrika dnevnog lista raste s tekstom: šest naredbi ne izlazi iz okvira,
// a tekst dulji od stranice nastavlja se na sljedećoj.
func TestOkvirListaRasteSTekstom(t *testing.T) {
	sirina := 500.0
	redaka := func(tekst string) int {
		n := 0
		for _, o := range strings.Split(tekst, "\n") {
			n += len(pdfw.Prelomi(o, sirina-20, slovoRubrike, false))
		}
		return n
	}
	t.Run("kratak tekst drži zadanu visinu", func(t *testing.T) {
		d := pdfw.Novi("proba", "proba")
		d.Y = 200
		okvirLista(d, sirina, "Naredbe rukovoditelja:", "1. Obići nasip.", 120, false)
		if d.Y != 320 || d.Stranica() != 1 {
			t.Fatalf("Y %.1f na stranici %d, očekivano 320 na 1", d.Y, d.Stranica())
		}
	})
	t.Run("šest naredbi", func(t *testing.T) {
		d := pdfw.Novi("proba", "proba")
		d.Y = 200
		tekst := naredbeZaOkvir(6)
		okvirLista(d, sirina, "Naredbe rukovoditelja:", tekst, 120, false)
		potrebno := 30 + float64(redaka(tekst))*redakRubrike
		if potrebno <= 120 {
			t.Fatalf("proba ne vrijedi: %d redaka stane u 120", redaka(tekst))
		}
		if d.Stranica() != 1 || d.Y < 200+potrebno-0.01 {
			t.Fatalf("okvir do %.1f na stranici %d, tekst traži do %.1f", d.Y, d.Stranica(), 200+potrebno)
		}
	})
	t.Run("ne stane do dna, ide na sljedeću", func(t *testing.T) {
		d := pdfw.Novi("proba", "proba")
		d.Y = d.H - d.Dolje - 100
		okvirLista(d, sirina, "Naredbe rukovoditelja:", naredbeZaOkvir(6), 120, false)
		if d.Stranica() != 2 {
			t.Fatalf("okvir je na stranici %d, očekivana 2", d.Stranica())
		}
	})
	t.Run("dulji od stranice", func(t *testing.T) {
		d := pdfw.Novi("proba", "proba")
		d.Y = 200
		okvirLista(d, sirina, "Naredbe rukovoditelja:", naredbeZaOkvir(40), 120, false)
		if d.Stranica() < 2 || d.Y > d.H-d.Dolje {
			t.Fatalf("Y %.1f na stranici %d", d.Y, d.Stranica())
		}
	})
	t.Run("prenesen list po sadržaju", func(t *testing.T) {
		d := pdfw.Novi("proba", "proba")
		d.Y = 200
		okvirLista(d, sirina, "Posebna zapažanja:", "", 160, true)
		if d.Y != 230 {
			t.Fatalf("prazna rubrika prenesenog lista do %.1f, očekivano 230", d.Y)
		}
	})
}

// Cijeli list sa šest naredbi i dugim opisom vremena: rubrike rastu, pa
// potpisi prelaze na drugu stranicu umjesto da ih tekst prekrije.
func TestDnevniListSaSestNaredbi(t *testing.T) {
	kratki := &models.VodocuvarskiList{Ime: "Ivo Ivić", Broj: 7, Datum: time.Date(2026, 11, 23, 0, 0, 0, 0, models.Zagreb)}
	dugi := *kratki
	dugi.Naredbe = naredbeZaOkvir(6)
	dugi.Prilike = strings.Repeat("sunčano, kiša, vjetrovito, 5 °C, oborina 14 mm, ", 4)
	stranica := func(l *models.VodocuvarskiList) int {
		return bytes.Count(PDFVodocuvarskiList(l, models.OrgTerms{}, nil, nil), []byte("/Type /Page /Parent"))
	}
	if n := stranica(kratki); n != 1 {
		t.Fatalf("prazan list ima %d stranica, očekivana 1", n)
	}
	if n := stranica(&dugi); n != 2 {
		t.Fatalf("list sa šest naredbi ima %d stranica, očekivane 2", n)
	}
}

// Zadatak i nalog ne smiju pretpostavljati rod onoga tko ih je dao: na
// stranicama i u PDF-u piše „od: Ime”, a datum u PDF-u bez vodećih nula
// („2. 1.”). Zaglavlje stupca „Zadao” u tablici ostaje.
func TestNatpisZadatkaOd(t *testing.T) {
	dan := time.Date(2026, 1, 2, 8, 15, 0, 0, models.Zagreb)
	zadatak := models.Zadatak{
		ID:       "z1",
		Tekst:    "Obiđi ustavu Primjer",
		Zadao:    "Ana Anić",
		ZadanoAt: dan,
		Status:   models.ZadatakOtvoren,
	}
	list := &models.VodocuvarskiList{
		ID:    "l1",
		Ime:   "Pero Perić",
		Broj:  3,
		Datum: dan,
		Od:    "07:00",
		Do:    "15:00",
		Zadaci: []models.ZadatakNaListu{
			{ID: "z1", Tekst: zadatak.Tekst, Zadao: zadatak.Zadao, ZadanoAt: dan, Status: models.ZadatakOtvoren},
		},
	}

	pdf := PDFVodocuvarskiList(list, models.OrgTerms{}, nil, nil)
	if n := bytes.Count(pdf, []byte("/Type /Page /Parent")); n != 1 {
		t.Errorf("PDF s jednim zadatkom ima %d stranica, očekivana 1", n)
	}
	if _, err := exec.LookPath("pdftotext"); err == nil {
		tekst := pdfTekst(t, pdf)
		if !strings.Contains(tekst, "(od: Ana Anić, 2. 1.)") {
			t.Errorf("PDF nema natpis „(od: Ana Anić, 2. 1.)”:\n%s", tekst)
		}
		if strings.Contains(tekst, "zadao ") {
			t.Errorf("PDF i dalje sadrži „zadao ”:\n%s", tekst)
		}
	}

	// PDF redak ne smije biti dulji od starog zapisa „(zadao Ime, 02.01.)”
	sirinaRubrike := 595.28 - 2*42.52 - 20
	stariRed := "1. " + zadatak.Tekst + " (zadao Ana Anić, 02.01.)"
	noviRed := "1. " + zadatak.Tekst + " (od: Ana Anić, 2. 1.)"
	if len(pdfw.Prelomi(noviRed, sirinaRubrike, slovoRubrike, false)) > len(pdfw.Prelomi(stariRed, sirinaRubrike, slovoRubrike, false)) {
		t.Errorf("novi zapis zadatka u PDF-u zauzima više redaka od starog")
	}

	u := &models.User{FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	htmlKnjige := iscrtaj(t, "vodocuvar.html", VodocuvarPageData{
		CurrentUser: u, Permissions: perms,
		Knjige: []KnjigaVodocuvara{{UserID: "u1", Ime: "Pero Perić", AreaID: 1, Zadaci: []models.Zadatak{zadatak}}},
	})
	if !strings.Contains(htmlKnjige, "(od: Ana Anić, 2. 1. 2026.)") || strings.Contains(htmlKnjige, "zadao ") {
		t.Errorf("vodocuvar.html nema „(od: Ana Anić, 2. 1. 2026.)” ili još ima „zadao ”")
	}

	htmlKalendar := iscrtaj(t, "vodocuvar_kalendar.html", KalendarData{
		CurrentUser: u, Permissions: perms,
		Vodocuvar: u, Mjesec: dan,
		Tjedni: [][]DanKalendara{{{Datum: dan, Kljuc: "2026-01-02", UMjesecu: true, Zadaci: []models.Zadatak{zadatak}}}},
	})
	if !strings.Contains(htmlKalendar, "· od: Ana Anić") || strings.Contains(htmlKalendar, "zadao ") {
		t.Errorf("vodocuvar_kalendar.html nema „· od: Ana Anić” ili još ima „zadao ”")
	}

	htmlUredi := iscrtaj(t, "vodocuvar_list.html", VodocuvarPageData{
		CurrentUser: u, Permissions: perms,
		List: list, Moj: true, Danas: "2026-01-02",
		ZadaciOsobe: []models.Zadatak{zadatak},
	})
	if strings.Count(htmlUredi, "od: Ana Anić, 2. 1. 2026.") != 2 || strings.Contains(htmlUredi, "zadao ") {
		t.Errorf("vodocuvar_list.html (obrazac i zadaci osobe) nema oba „od: Ana Anić, 2. 1. 2026.” ili još ima „zadao ”")
	}

	predan := *list
	predan.PredanoAt = &dan
	htmlPregled := iscrtaj(t, "vodocuvar_list.html", VodocuvarPageData{
		CurrentUser: u, Permissions: perms,
		List: &predan,
	})
	if !strings.Contains(htmlPregled, "od: Ana Anić, 2. 1.") || strings.Contains(htmlPregled, "zadao ") {
		t.Errorf("vodocuvar_list.html (pregled) nema „od: Ana Anić, 2. 1.” ili još ima „zadao ”")
	}

	htmlDnevnik := iscrtaj(t, "dnevnik.html", JournalPageData{
		CurrentUser: u, Permissions: perms,
		Journal: &models.Journal{ID: "j1", Kind: models.JournalKindMaintenanceA02, Title: "A.02. Kanali", Year: 2026, AreaID: 1},
		Area:    &models.Area{ID: 1, Name: "Primjerica"},
		OpenTasks: []models.JournalEntry{
			{ID: "e1", SheetID: "s1", Number: 1, Date: dan, Kind: models.EntryKindTask, Status: models.TaskOpen, Text: "Pokosi pokos", UserName: "Ana Anić"},
		},
	})
	for _, want := range []string{`<th class="usluga-ne-tablet">Zadao</th>`, " · od: Ana Anić", `<span class="usluga-samo-usko">· od: </span>Ana Anić`} {
		if !strings.Contains(htmlDnevnik, want) {
			t.Errorf("dnevnik.html nema %q", want)
		}
	}
	if strings.Contains(htmlDnevnik, "· zadao ") {
		t.Errorf("dnevnik.html još ima „· zadao ”")
	}
}
