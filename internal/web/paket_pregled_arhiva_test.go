package web

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/repository"
)

// Pregled paketa mora razlikovati tri stanja arhive: pročitano i ima,
// pročitano i nema (novo računalo bez datoteke arhive), i nepročitano
// (oštećena/zatvorena arhiva ili djelomičan kvar usporedbe). Pri kvaru ne
// tvrdi da se ništa ne briše i ne nudi „Ugradi historijat”, nego ponovni
// pokušaj bez gubitka već odabranog paketa.
func TestPregledPaketaArhivaTriStanja(t *testing.T) {
	o := novaOkolinaStraniceLetve(t)
	paket := o.izveziPaketLetve(t, o.letva)
	id := o.letva.ID.String()

	ponovi := func(kljuc string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/stations/"+id+"/paket/pregled",
			strings.NewReader(url.Values{"kljuc": {kljuc}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr, r.Host = adresaLokalno, adresaCvoraTesta
		return zoviLetvu(t, o.h.PregledPaketa, r, id, adminPaketa)
	}
	ocistiKljuc := func(html string) {
		if m := kljucPripreme.FindStringSubmatch(html); m != nil {
			if s, ima := cekaju.uzmi(m[1]); ima {
				if err := os.Remove(s.put); err != nil {
					t.Log(err)
				}
			}
		}
	}

	// 1. Pročitano i ima: arhiva čitljiva, letva ima nizove -> pokazuje što se briše i nudi ugradnju
	wIma := o.posaljiPaket(t, "paket", paket)
	htmlIma := wIma.Body.String()
	if wIma.Code != http.StatusOK || !strings.Contains(htmlIma, "Ugradi historijat") || !strings.Contains(htmlIma, "briše 7") {
		t.Fatalf("pročitano i ima: %d", wIma.Code)
	}
	ocistiKljuc(htmlIma)

	// 2. Pročitano i nema: novo računalo (datoteke arhive stvarno nema) -> radi kao dosad
	ispravnaPut := o.arhivaPut
	o.arhivaPut = filepath.Join(t.TempDir(), "nema-arhive.db")
	o.h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	wNovo := o.posaljiPaket(t, "paket", paket)
	htmlNovo := wNovo.Body.String()
	if wNovo.Code != http.StatusOK || !strings.Contains(htmlNovo, "Arhiva o ovoj letvi zasad nema ništa") || !strings.Contains(htmlNovo, "Ugradi historijat") {
		t.Fatalf("novo računalo bez arhive: %d", wNovo.Code)
	}
	ocistiKljuc(htmlNovo)

	// 3a. Oštećena datoteka arhive na disku uz arh == nil -> ne nudi ugradnju, nudi ponovni pokušaj
	ostecena := filepath.Join(t.TempDir(), "ostecena.db")
	if err := os.WriteFile(ostecena, []byte("nije sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.arhivaPut = ostecena
	o.h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	wOst := o.posaljiPaket(t, "paket", paket)
	htmlOst := wOst.Body.String()
	if wOst.Code != http.StatusOK {
		t.Fatalf("oštećena arhiva status: %d", wOst.Code)
	}
	if strings.Contains(htmlOst, "Ugradi historijat") || strings.Contains(htmlOst, "ne odlazi nijedan zapis") {
		t.Errorf("oštećena arhiva ne smije nuditi ugradnju ni tvrditi da se ništa ne briše")
	}
	if !strings.Contains(htmlOst, "Pokušaj ponovno") || !strings.Contains(htmlOst, "ne da pročitati") {
		t.Errorf("oštećena arhiva mora nuditi ponovni pokušaj s porukom: %s", htmlOst)
	}
	m := kljucPripreme.FindStringSubmatch(htmlOst)
	if m == nil {
		t.Fatalf("oštećena arhiva mora sačuvati ključ za ponovni pokušaj")
	}

	// Ponovni pokušaj nakon što arhiva postane čitljiva ne gubi odabrani paket
	o.arhivaPut = ispravnaPut
	arh, err := repository.OpenArhiva(ispravnaPut)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = arh.Close() })
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	wPon := ponovi(m[1])
	htmlPon := wPon.Body.String()
	if wPon.Code != http.StatusOK || !strings.Contains(htmlPon, "Ugradi historijat") || !strings.Contains(htmlPon, "briše 7") {
		t.Errorf("ponovni pokušaj nakon oporavka nije uspio: %d", wPon.Code)
	}
	ocistiKljuc(htmlPon)

	// 3b. Zatvorena otvorena arhiva (StanjeLetve pada) -> ne nudi ugradnju, nudi ponovni pokušaj
	zatvorena, err := repository.OpenArhiva(ispravnaPut)
	if err != nil {
		t.Fatal(err)
	}
	_ = zatvorena.Close()
	o.h.SetArhiva(func() *repository.ArhivaRepository { return zatvorena })
	wZat := o.posaljiPaket(t, "paket", paket)
	htmlZat := wZat.Body.String()
	if strings.Contains(htmlZat, "Ugradi historijat") || strings.Contains(htmlZat, "ne odlazi nijedan zapis") || !strings.Contains(htmlZat, "Pokušaj ponovno") {
		t.Errorf("zatvorena arhiva: mora odbiti ugradnju i ponuditi ponovni pokušaj")
	}
	ocistiKljuc(htmlZat)

	// 3c. Djelomičan kvar usporedbe: StanjeLetve uspije, ali baza na arhivaPut nema tablicu izvori/nizovi
	krnja := filepath.Join(t.TempDir(), "krnja.db")
	dbKrnja, err := sql.Open("sqlite", krnja)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbKrnja.Exec(`CREATE TABLE prazno (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	_ = dbKrnja.Close()
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	o.arhivaPut = krnja
	wKrnja := o.posaljiPaket(t, "paket", paket)
	htmlKrnja := wKrnja.Body.String()
	if strings.Contains(htmlKrnja, "Ugradi historijat") || !strings.Contains(htmlKrnja, "Pokušaj ponovno") {
		t.Errorf("djelomičan kvar usporedbe: ne smije nuditi ugradnju")
	}
	ocistiKljuc(htmlKrnja)

	// 3d. Istekli ključ pri ponovnom pokušaju -> jasna poruka da paket treba ponovno odabrati
	wIstek := ponovi("00000000000000000000000000000000")
	if wIstek.Code != http.StatusOK || !strings.Contains(wIstek.Body.String(), "ponovno") || strings.Contains(wIstek.Body.String(), "Ugradi historijat") {
		t.Errorf("istekli ključ pri ponovnom pokušaju: %d", wIstek.Code)
	}

	// 3e. Pripremljena datoteka nestala prije ponovnog pokušaja
	kNestao := cekaju.spremi(filepath.Join(t.TempDir(), "nestao.cop"), "primjerovo")
	wNestao := ponovi(kNestao)
	if wNestao.Code != http.StatusOK || !strings.Contains(wNestao.Body.String(), "odaberi paket ponovno") {
		t.Errorf("nestala pripremljena datoteka: %d", wNestao.Code)
	}

	// 3f. Arhiva nije otvorena pri pokretanju (arh == nil), ali datoteka je čitljiva
	o.h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	o.arhivaPut = ispravnaPut
	wKasno := o.posaljiPaket(t, "paket", paket)
	if wKasno.Code != http.StatusOK || !strings.Contains(wKasno.Body.String(), "Ugradi historijat") || !strings.Contains(wKasno.Body.String(), "briše 7") {
		t.Errorf("naknadno čitljiva arhiva: %d", wKasno.Code)
	}
	ocistiKljuc(wKasno.Body.String())

	// 3g. Baza ima tablicu izvori (RazlikeIzvora uspije), ali nema tablicu nizovi (StoOdlazi pada)
	samoIzvori := filepath.Join(t.TempDir(), "samo-izvori.db")
	dbIzv, err := sql.Open("sqlite", samoIzvori)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbIzv.Exec(`CREATE TABLE izvori (naziv TEXT PRIMARY KEY, tocnost REAL, red INTEGER, ukljucen INTEGER, napomena TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = dbIzv.Close()
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	o.arhivaPut = samoIzvori
	wBezNiz := o.posaljiPaket(t, "paket", paket)
	if strings.Contains(wBezNiz.Body.String(), "Ugradi historijat") || !strings.Contains(wBezNiz.Body.String(), "Pokušaj ponovno") {
		t.Errorf("pad samo StoOdlazi: mora ponuditi ponovni pokušaj")
	}
	ocistiKljuc(wBezNiz.Body.String())

	// 3h. Arhiva je otvorena, ali datoteka na arhivaPut više ne postoji
	o.arhivaPut = filepath.Join(t.TempDir(), "nestala-arhiva.db")
	wBezDat := o.posaljiPaket(t, "paket", paket)
	if strings.Contains(wBezDat.Body.String(), "Ugradi historijat") || !strings.Contains(wBezDat.Body.String(), "Pokušaj ponovno") {
		t.Errorf("nestala datoteka uz otvorenu arhivu: mora ponuditi ponovni pokušaj")
	}
	ocistiKljuc(wBezDat.Body.String())

	// 3i. Nepoznata letva, nevaljan URL-encoded oblik, prevelika datoteka i nedostupna TMPDIR
	r404 := httptest.NewRequest(http.MethodPost, "/stations/nije-uuid/paket/pregled", nil)
	if w404 := zoviLetvu(t, o.h.PregledPaketa, r404, "nije-uuid", adminPaketa); w404.Code != http.StatusNotFound {
		t.Errorf("nepoznata letva: %d", w404.Code)
	}
	rLosForm := httptest.NewRequest(http.MethodPost, "/stations/"+id+"/paket/pregled", strings.NewReader("kljuc=%ZZ"))
	rLosForm.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if kljucPonovnogPregleda(rLosForm) != "" {
		t.Error("nevaljan oblik obrasca ne smije vratiti ključ")
	}
	stariLimit := najveciPaket
	najveciPaket = 4
	wVelik := o.posaljiPaket(t, "paket", paket)
	najveciPaket = stariLimit
	if wVelik.Code != http.StatusOK || !strings.Contains(wVelik.Body.String(), "ne bi trebao biti veći") {
		t.Errorf("prevelika datoteka: %d", wVelik.Code)
	}
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "nema-tmp"))
	wNoTmp := o.posaljiPaket(t, "paket", paket)
	if wNoTmp.Code != http.StatusOK || !strings.Contains(wNoTmp.Body.String(), "nema gdje spremiti") {
		t.Errorf("nedostupna privremena mapa: %d", wNoTmp.Code)
	}
}
