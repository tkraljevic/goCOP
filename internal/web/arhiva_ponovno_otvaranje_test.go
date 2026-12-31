package web

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/repository"
)

// Kad ponovno otvaranje arhive ne uspije (oštećena datoteka ili datoteka
// nestala nakon upisa), dotadašnja otvorena arhiva ostaje u radu, a razlog
// se bilježi u dnevnik programa. Kad uspije, zamjenjuje se novim čitačem.
func TestPonovoOtvoriArhivuZadrzavaStaruPriKvaru(t *testing.T) {
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT, letva TEXT, izvor TEXT, velicina TEXT, vrsta TEXT, po_danu INTEGER, od TEXT, do_ TEXT, zapisa INTEGER, otisak TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	stara, err := repository.OpenArhiva(put)
	if err != nil || stara == nil {
		t.Fatalf("početno otvaranje: %v, %v", stara, err)
	}
	s := &Server{}
	s.SetArhiva(stara)
	s.SetArhivaPut(put)
	t.Cleanup(func() {
		if a := s.Arhiva(); a != nil {
			_ = a.Close()
		}
	})

	// 1. Oštećena datoteka na novoj putanji -> stara arhiva ostaje otvorena, razlog u dnevniku
	ostecena := filepath.Join(t.TempDir(), "ostecena.db")
	if err := os.WriteFile(ostecena, []byte("oštećeno"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.SetArhivaPut(ostecena)
	buf := hvatajDnevnik(t)

	if err := s.ponovoOtvoriArhivu(); err != nil {
		t.Fatalf("izmjena je upisana, a javlja se greška: %v", err)
	}
	if err := (&Server{arhivaPut: ostecena}).ponovoOtvoriArhivu(); err == nil {
		t.Error("bez ijedne otvorene arhive greška se mora vratiti")
	}
	if s.Arhiva() != stara {
		t.Error("dotadašnja arhiva nije zadržana nakon greške ponovnog otvaranja")
	}
	if _, err := s.Arhiva().Nizovi(context.Background(), "primjerovo"); err != nil {
		t.Errorf("zadržana arhiva više ne radi: %v", err)
	}
	if !strings.Contains(buf.String(), "ostaje dosadašnja") {
		t.Errorf("dnevnik nema zapis o zadržanoj arhivi: %q", buf.String())
	}

	// 2. Datoteka ne postoji -> stara arhiva ostaje otvorena, razlog u dnevniku
	buf.Reset()
	s.SetArhivaPut(filepath.Join(t.TempDir(), "nema.db"))
	if err := s.ponovoOtvoriArhivu(); err != nil {
		t.Fatalf("izmjena je upisana, a javlja se greška: %v", err)
	}
	if s.Arhiva() != stara {
		t.Error("dotadašnja arhiva nije zadržana kad nove datoteke nema")
	}
	if !strings.Contains(buf.String(), "nije pronađena nakon upisa") {
		t.Errorf("dnevnik nema razlog nestanka: %q", buf.String())
	}

	// 3. Ispravna putanja -> zamjenjuje staru novim čitačem
	s.SetArhivaPut(put)
	if err := s.ponovoOtvoriArhivu(); err != nil {
		t.Fatalf("ponovno otvaranje ispravne arhive: %v", err)
	}
	if s.Arhiva() == nil || s.Arhiva() == stara {
		t.Error("očekivan novi čitač arhive")
	}
}

// Server.UgradiPaket, Server.PostaviIzvor i Server.IzgradiLetvu po upisu
// ponovno otvaraju arhivu i prijavljuju greške kad uvjeti nisu ispunjeni.
func TestServerMetodePonovnoOtvarajuArhivu(t *testing.T) {
	// Priprema izvorne arhive i paketa za izmišljenu letvu „primjerovo”
	izvorPut := probnaArhivaLetve(t)
	izvorDB, err := sql.Open("sqlite", izvorPut)
	if err != nil {
		t.Fatal(err)
	}
	defer izvorDB.Close()
	var paketBuf bytes.Buffer
	if _, err := arhiva.SljedeceIzdanje(izvorDB, "", "primjerovo", "cop-test", &paketBuf); err != nil {
		t.Fatal(err)
	}
	sadrzaj, err := arhiva.Procitaj(bytes.NewReader(paketBuf.Bytes()), int64(paketBuf.Len()))
	if err != nil {
		t.Fatal(err)
	}

	// UgradiPaket: bez putanje, neispravna putanja (mapa), pa uspješna ugradnja
	if err := (&Server{}).UgradiPaket(sadrzaj); err == nil {
		t.Error("UgradiPaket bez putanje mora vratiti grešku")
	}
	if err := (&Server{arhivaPut: t.TempDir()}).UgradiPaket(sadrzaj); err == nil {
		t.Error("UgradiPaket nad mapom mora vratiti grešku")
	}
	ciljPut := filepath.Join(t.TempDir(), "cilj.db")
	s := &Server{arhivaPut: ciljPut}
	t.Cleanup(func() {
		if a := s.Arhiva(); a != nil {
			_ = a.Close()
		}
	})
	if err := s.UgradiPaket(sadrzaj); err != nil {
		t.Fatalf("UgradiPaket: %v", err)
	}
	if s.Arhiva() == nil {
		t.Fatal("arhiva nije otvorena nakon UgradiPaket")
	}
	if err := s.UgradiPaket(nil); err == nil {
		t.Error("UgradiPaket(nil) mora vratiti grešku")
	}

	// PostaviIzvor: bez putanje, greška na mapi, samo napomena (nema spajanja),
	// pa promjena točnosti (spaja primjerovo i otvara arhivu iznova)
	if _, err := (&Server{}).PostaviIzvor(arhiva.Izvor{Naziv: "his2000"}); err == nil {
		t.Error("PostaviIzvor bez putanje mora vratiti grešku")
	}
	if _, err := (&Server{arhivaPut: t.TempDir()}).PostaviIzvor(arhiva.Izvor{Naziv: "his2000"}); err == nil {
		t.Error("PostaviIzvor nad mapom mora vratiti grešku")
	}
	ciljDB, err := sql.Open("sqlite", ciljPut)
	if err != nil {
		t.Fatal(err)
	}
	var izvorLetve string
	if err := ciljDB.QueryRow(`SELECT izvor FROM nizovi WHERE letva = 'primjerovo' LIMIT 1`).Scan(&izvorLetve); err != nil {
		_ = ciljDB.Close()
		t.Fatal(err)
	}
	izvori, err := arhiva.Izvori(ciljDB)
	_ = ciljDB.Close()
	if err != nil || len(izvori) == 0 {
		t.Fatalf("izvori ciljne arhive: %v, %v", izvori, err)
	}
	var ciljIzvor arhiva.Izvor
	for _, iz := range izvori {
		if iz.Naziv == izvorLetve {
			ciljIzvor = iz
			break
		}
	}
	ciljIzvor.Napomena = "nova napomena"
	if l, err := s.PostaviIzvor(ciljIzvor); err != nil || len(l) != 0 {
		t.Errorf("PostaviIzvor samo napomena: %v, %v", l, err)
	}
	ciljIzvor.Tocnost += 3
	if l, err := s.PostaviIzvor(ciljIzvor); err != nil || len(l) == 0 {
		t.Errorf("PostaviIzvor promjena točnosti: %v, %v", l, err)
	}
	brava, err := arhiva.Uzmi(ciljPut, "drugi posao", "cvor-test")
	if err != nil {
		t.Fatal(err)
	}
	ciljIzvor.Tocnost += 1
	if _, err := s.PostaviIzvor(ciljIzvor); !arhiva.JeZauzeta(err) {
		t.Errorf("PostaviIzvor dok je arhiva zauzeta: %v", err)
	}
	brava.Pusti()

	// IzgradiLetvu: bez stabla, bez putanje, nepostojeća letva, pa uspješna gradnja
	if _, err := (&Server{}).IzgradiLetvu("primjerovo", nil); err == nil {
		t.Error("IzgradiLetvu bez stabla mora vratiti grešku")
	}
	if _, err := (&Server{podaciDir: t.TempDir()}).IzgradiLetvu("primjerovo", nil); err == nil {
		t.Error("IzgradiLetvu bez putanje arhive mora vratiti grešku")
	}
	koren := t.TempDir()
	gradnjaPut := filepath.Join(t.TempDir(), "gradnja.db")
	sg := &Server{podaciDir: koren, arhivaPut: gradnjaPut}
	t.Cleanup(func() {
		if a := sg.Arhiva(); a != nil {
			_ = a.Close()
		}
	})
	if _, err := sg.IzgradiLetvu("nema-je", nil); err == nil {
		t.Error("IzgradiLetvu za nepostojeću letvu mora vratiti grešku")
	}
	kad := time.Date(2025, 4, 10, 7, 0, 0, 0, time.UTC)
	if _, err := arhiva.Upisi(koren, "primjerica", "primjerovo", "cop", "vodostaj", "satni",
		[]arhiva.Redak{{Vrijeme: kad, Vrijednost: 120}}); err != nil {
		t.Fatal(err)
	}
	if iz, err := sg.IzgradiLetvu("primjerovo", nil); err != nil || iz.Nizova == 0 {
		t.Fatalf("IzgradiLetvu: %+v, %v", iz, err)
	}
	if sg.Arhiva() == nil {
		t.Error("arhiva nije otvorena nakon IzgradiLetvu")
	}
}
