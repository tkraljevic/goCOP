package web

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Historijat letve mora razlikovati tri stanja za ispravke, bilješke,
// sažetak niza i popis godina: pročitano i ima, pročitano i nema, te kvar
// čitanja. Pri kvaru tablica se i dalje prikazuje, a iznad nje piše koje
// stavke nedostaju.
func TestHistorijatUpozorenjeKadIspravciIliBiljeskePadnu(t *testing.T) {
	o := novaOkolinaStraniceLetve(t)
	ctx := context.Background()
	id := o.letva.ID.String()

	// Otvorena baza za ispravke i bilješke
	otvBaza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "otvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = otvBaza.Close() })
	rec := ledger.New(otvBaza, "test")
	ispOtv := repository.NewIspravakRepository(otvBaza, rec)
	bilOtv := repository.NewBiljeskaRepository(otvBaza, rec)

	// Zatvorena baza za izazivanje kvara čitanja
	zatBaza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	ispZat := repository.NewIspravakRepository(zatBaza, nil)
	bilZat := repository.NewBiljeskaRepository(zatBaza, nil)
	_ = zatBaza.Close()

	arh, err := repository.OpenArhiva(o.arhivaPut)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = arh.Close() })
	godine, err := arh.SpojGodine(ctx, "primjerovo", "vodostaj", "satni")
	if err != nil || len(godine) == 0 {
		t.Fatalf("probne godine: %v, %v", godine, err)
	}
	god := godine[0]
	upit := "/stations/" + id + "/historijat?v=vodostaj&korak=satni&god=" + strconv.Itoa(god)

	// 1. Pročitano i nema (otvorene prazne baze) -> tablica bez upozorenja
	o.h.SetIspravci(func() *repository.IspravakRepository { return ispOtv })
	o.h.SetBiljeske(func() *repository.BiljeskaRepository { return bilOtv })
	wNema := dohvatiLetvu(t, o.h.HistorijatLetve, upit, id, adminPaketa)
	if wNema.Code != http.StatusOK {
		t.Fatalf("historijat bez ispravaka: %d", wNema.Code)
	}
	htmlNema := wNema.Body.String()
	if !strings.Contains(htmlNema, `data-listanje="arhiva"`) || strings.Contains(htmlNema, "ne daju pročitati") {
		t.Errorf("bez kvara ne smije biti upozorenja, a tablica mora biti prikazana")
	}

	// 2. Pročitano i ima: upiši ispravak i bilješku na jednu vrijednost iz probnaArhivaLetve
	od := time.Date(god, 1, 1, 0, 0, 0, 0, models.Zagreb)
	do := od.AddDate(1, 0, 0).Add(-time.Second)
	niz, err := arh.SpojRaspon(ctx, "primjerovo", "vodostaj", "satni", od, do, 10, 0, repository.PoVremenu)
	if err != nil || len(niz) == 0 {
		t.Fatalf("probni niz: %d, %v", len(niz), err)
	}
	tocka := niz[0]
	if _, err := ispOtv.Spremi(ctx, []models.ArhivaIspravak{{
		Letva: "primjerovo", Velicina: "vodostaj", Korak: "satni",
		Vrijeme: tocka.Kad, Vrijednost: 777, Razlog: "provjera terena",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := bilOtv.Spremi(ctx, []models.ArhivaBiljeska{{
		Letva: "primjerovo", Velicina: "vodostaj", Korak: "satni",
		Vrijeme: tocka.Kad, Tekst: "ledeni nanos", Tko: "Iva",
	}}); err != nil {
		t.Fatal(err)
	}
	wIma := dohvatiLetvu(t, o.h.HistorijatLetve, upit, id, adminPaketa)
	htmlIma := wIma.Body.String()
	if !strings.Contains(htmlIma, "777,0") || !strings.Contains(htmlIma, "ledeni nanos") || strings.Contains(htmlIma, "ne daju pročitati") {
		t.Errorf("s ispravkom i bilješkom očekujemo novu vrijednost bez upozorenja")
	}

	// 3a. Ispravci nečitljivi -> tablica ostaje, iznad nje upozorenje za ispravke (bez bilježaka)
	o.h.SetIspravci(func() *repository.IspravakRepository { return ispZat })
	o.h.SetBiljeske(func() *repository.BiljeskaRepository { return bilOtv })
	wIsp := dohvatiLetvu(t, o.h.HistorijatLetve, upit, id, adminPaketa)
	htmlIsp := wIsp.Body.String()
	if !strings.Contains(htmlIsp, `data-listanje="arhiva"`) {
		t.Fatal("tablica mora ostati prikazana kad ispravci padnu")
	}
	if !strings.Contains(htmlIsp, "ne daju pročitati: ispravci") || strings.Contains(htmlIsp, "bilješke") {
		t.Errorf("kvar ispravaka mora navesti ispravke bez bilježaka")
	}
	if !strings.Contains(htmlIsp, "možda ne sadrže upisane ispravke") {
		t.Errorf("kvar ispravaka mora upozoriti da vrijednosti možda ne sadrže ispravke")
	}
	if strings.Index(htmlIsp, "ne daju pročitati") > strings.Index(htmlIsp, `data-listanje="arhiva"`) {
		t.Error("upozorenje mora biti iznad tablice")
	}

	// 3b. Bilješke nečitljive -> tablica ostaje (s ispravkom), iznad nje upozorenje za bilješke
	o.h.SetIspravci(func() *repository.IspravakRepository { return ispOtv })
	o.h.SetBiljeske(func() *repository.BiljeskaRepository { return bilZat })
	wBil := dohvatiLetvu(t, o.h.HistorijatLetve, upit, id, adminPaketa)
	htmlBil := wBil.Body.String()
	if !strings.Contains(htmlBil, `data-listanje="arhiva"`) || !strings.Contains(htmlBil, "777,0") {
		t.Fatal("tablica i ispravci moraju ostati prikazani kad bilješke padnu")
	}
	if !strings.Contains(htmlBil, "ne daju pročitati: bilješke") || strings.Contains(htmlBil, "možda ne sadrže upisane ispravke") {
		t.Errorf("kvar bilježaka mora navesti samo bilješke")
	}

	// 3c. I ispravci i bilješke nečitljivi -> oboje navedeno
	o.h.SetIspravci(func() *repository.IspravakRepository { return ispZat })
	o.h.SetBiljeske(func() *repository.BiljeskaRepository { return bilZat })
	wOba := dohvatiLetvu(t, o.h.HistorijatLetve, upit, id, adminPaketa)
	htmlOba := wOba.Body.String()
	if !strings.Contains(htmlOba, "ne daju pročitati: ispravci, bilješke") {
		t.Errorf("kvar oboje mora navesti ispravke i bilješke")
	}

	// 3d. Sažetak niza i popis godina nečitljivi (zagrijan samo cache dosega, pa zatvorena arhiva)
	arhZat, err := repository.OpenArhiva(o.arhivaPut)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := arhZat.SpojDoseziZapamceni(ctx, "primjerovo"); err != nil {
		t.Fatal(err)
	}
	_ = arhZat.Close()
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arhZat })
	o.h.SetIspravci(func() *repository.IspravakRepository { return ispOtv })
	o.h.SetBiljeske(func() *repository.BiljeskaRepository { return bilOtv })
	wArh := dohvatiLetvu(t, o.h.HistorijatLetve, "/stations/"+id+"/historijat?v=vodostaj&korak=satni", id, adminPaketa)
	htmlArh := wArh.Body.String()
	if !strings.Contains(htmlArh, "sažetak niza") || !strings.Contains(htmlArh, "popis godina") {
		t.Errorf("kvar sažetka i popisa godina mora navesti oboje")
	}

	// 3e. Tražen satni korak za veličinu koja ima samo dnevni (protok) vraća se na dnevni bez greške
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	wProtok := dohvatiLetvu(t, o.h.HistorijatLetve, "/stations/"+id+"/historijat?v=protok&korak=satni", id, adminPaketa)
	if wProtok.Code != http.StatusOK || strings.Contains(wProtok.Body.String(), "ne daju pročitati") {
		t.Errorf("povratak na dnevni protok: status %d", wProtok.Code)
	}

	// 3f. Stranica kišomjera također prikazuje ArhUpozorenje iznad tablice
	htmlKis := iscrtaj(t, "kisomjer.html", KisomjerStranica{
		Stranica: "historijat",
		ArhivaPogled: ArhivaPogled{
			ArhVelicine:   []string{"oborina"},
			ArhVelicina:   "oborina",
			ArhKorak:      "dnevni",
			ArhUpozorenje: porukaNeprocitanogArhiva([]string{"popis godina"}),
		},
	})
	if !strings.Contains(htmlKis, "ne daju pročitati: popis godina") {
		t.Error("kisomjer.html ne prikazuje ArhUpozorenje")
	}
}
