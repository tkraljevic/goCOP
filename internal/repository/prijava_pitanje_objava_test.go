package repository

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Pitanje uvršteno u Najčešća pitanja putuje razmjenom kao svaka verzija
// prijave: drugo računalo ga vidi, stariji program pri izmjeni prijave ne
// briše uvrštavanje, povlačenje također putuje, a isti skup verzija daje isto
// stanje kojim god redom stigao. Osobe i tekstovi su izmišljeni.

// poljaObjave su JSON polja uvrštavanja na vrhu zapisa prijave
var poljaObjave = []string{"u_pomoci", "pitanje_za_objavu", "odgovor_za_objavu", "tema_objave", "objavio", "objavljeno_at"}

// prijavaStara je prijava kako je zna program bez uvrštavanja u Pomoć
type prijavaStara struct {
	ID            string    `json:"id"`
	UserID        string    `json:"user_id"`
	Ime           string    `json:"ime"`
	Uloga         string    `json:"uloga"`
	Vrsta         string    `json:"vrsta"`
	Opis          string    `json:"opis"`
	Stranica      string    `json:"stranica"`
	NazivStranice string    `json:"naziv_stranice"`
	Stanje        string    `json:"stanje"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// odgovorenoPitanje upiše pitanje i odgovor na njega
func odgovorenoPitanje(t *testing.T, r *PrijavaGreskeRepository) *models.PrijavaGreske {
	t.Helper()
	p := novaPrijavaGreske("osoba-1")
	p.Vrsta, p.Opis = models.VrstaPrijavePitanje, "Što znači ljubičasta crta na profilu?"
	nuzno(t, r.Save(ctxRaz, p))
	odg, err := r.Odgovori(ctxRaz, p.ID, models.StanjePrijaveRijeseno, "To je vodostaj jutros u 7 sati.", "Iva Primjer")
	nuzno(t, err)
	return odg
}

// uvrsti upiše uvrštavanje kakvo sprema servis
func uvrsti(t *testing.T, r *PrijavaGreskeRepository, p *models.PrijavaGreske) {
	t.Helper()
	p.UPomoci, p.PitanjeZaObjavu, p.OdgovorZaObjavu, p.TemaObjave = true, "Što znači ljubičasta crta na uzdužnom profilu?", p.ZadnjiOdgovor(), "prognoza"
	p.Objavio, p.ObjavljenoAt = "Iva Primjer", time.Date(2026, 12, 3, 20, 15, 0, 0, time.UTC)
	nuzno(t, r.SpremiObjavu(ctxRaz, p))
}

func pitanjeNa(t *testing.T, n *cvor, id string) *models.PrijavaGreske {
	t.Helper()
	p, err := NewPrijavaGreskeRepository(n.db, n.rec).Get(ctxRaz, id)
	nuzno(t, err)
	if p == nil {
		t.Fatalf("prijave %s nema na čvoru %s", id, n.ime)
	}
	return p
}

func TestUvrstenoPitanjePutujeRazmjenom(t *testing.T) {
	ured, teren := noviCvor(t, "ured"), noviCvor(t, "teren")
	ru := NewPrijavaGreskeRepository(ured.db, ured.rec)
	p := odgovorenoPitanje(t, ru)
	prije := p.UpdatedAt
	uvrsti(t, ru, p)
	if !p.UpdatedAt.Equal(prije) {
		t.Errorf("uvrštavanje pomaknulo vrijeme izmjene, a s njim i rok slike: %v → %v", prije, p.UpdatedAt)
	}

	posalji(t, ured, teren)
	na := pitanjeNa(t, teren, p.ID)
	if !na.UPomoci || na.PitanjeZaObjavu != p.PitanjeZaObjavu || na.OdgovorZaObjavu != "To je vodostaj jutros u 7 sati." ||
		na.TemaObjave != "prognoza" || na.Objavio != "Iva Primjer" || !na.ObjavljenoAt.Equal(p.ObjavljenoAt) {
		t.Fatalf("uvrštavanje na drugom računalu: %+v", na)
	}
	if na.Stanje != models.StanjePrijaveRijeseno || !na.UpdatedAt.Equal(prije) {
		t.Errorf("stanje ili vrijeme izmjene na drugom računalu: %+v", na)
	}

	// povlačenje s drugog računala stigne natrag, a pitanje i odgovor ostaju
	na.UPomoci = false
	nuzno(t, NewPrijavaGreskeRepository(teren.db, teren.rec).SpremiObjavu(ctxRaz, na))
	posalji(t, teren, ured)
	natrag := pitanjeNa(t, ured, p.ID)
	if natrag.UPomoci || natrag.PitanjeZaObjavu != p.PitanjeZaObjavu || natrag.OdgovorZaObjavu != p.OdgovorZaObjavu || natrag.TemaObjave != "prognoza" {
		t.Errorf("povlačenje na prvom računalu: %+v", natrag)
	}
}

// Stariji program ne zna polja uvrštavanja. Kad promijeni stanje pitanja,
// knjiga u novu verziju prepiše polja koja on ne zna, pa uvrštavanje ostaje.
func TestStarijiProgramNeBriseUvrstavanje(t *testing.T) {
	ured, stari := noviCvor(t, "ured"), noviCvor(t, "stari")
	ru := NewPrijavaGreskeRepository(ured.db, ured.rec)
	p := odgovorenoPitanje(t, ru)
	uvrsti(t, ru, p)
	posalji(t, ured, stari)

	tx, err := stari.db.Begin()
	nuzno(t, err)
	_, err = stari.rec.Record(ctxRaz, tx, EntityPrijaveGresaka, p.ID, prijavaStara{ID: p.ID, UserID: p.UserID, Ime: p.Ime, Uloga: p.Uloga,
		Vrsta: p.Vrsta, Opis: p.Opis, Stranica: p.Stranica, NazivStranice: p.NazivStranice, Stanje: models.StanjePrijaveURadu,
		CreatedAt: p.CreatedAt, UpdatedAt: time.Now().UTC()})
	nuzno(t, err)
	nuzno(t, tx.Commit())
	top, err := stari.rec.Latest(ctxRaz, EntityPrijaveGresaka, p.ID)
	nuzno(t, err)
	var m map[string]json.RawMessage
	nuzno(t, json.Unmarshal(top.Payload, &m))
	for _, polje := range poljaObjave {
		if len(m[polje]) == 0 {
			t.Fatalf("stari program izgubio je %s: %s", polje, top.Payload)
		}
	}

	posalji(t, stari, ured)
	na := pitanjeNa(t, ured, p.ID)
	if na.Stanje != models.StanjePrijaveURadu {
		t.Errorf("izmjena starog programa nije stigla: %+v", na)
	}
	if !na.UPomoci || na.PitanjeZaObjavu != p.PitanjeZaObjavu || na.OdgovorZaObjavu != p.OdgovorZaObjavu || na.TemaObjave != "prognoza" || na.Objavio != "Iva Primjer" {
		t.Errorf("uvrštavanje nakon izmjene starog programa: %+v", na)
	}
}

// Zapis bez polja uvrštavanja, kakav piše stariji program, primjenjuje se bez
// greške, a pitanje ostaje neuvršteno
func TestStariZapisPrijaveBezUvrstavanja(t *testing.T) {
	ured, stari := noviCvor(t, "ured"), noviCvor(t, "stari")
	p := novaPrijavaGreske("osoba-2")
	p.Vrsta = models.VrstaPrijavePitanje
	tx, err := stari.db.Begin()
	nuzno(t, err)
	p.ID, p.CreatedAt, p.UpdatedAt = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", time.Now().UTC(), time.Now().UTC()
	_, err = stari.rec.Record(ctxRaz, tx, EntityPrijaveGresaka, p.ID, prijavaStara{ID: p.ID, UserID: p.UserID, Vrsta: p.Vrsta, Opis: p.Opis,
		Stanje: models.StanjePrijaveNova, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt})
	nuzno(t, err)
	nuzno(t, tx.Commit())
	posalji(t, stari, ured)
	if na := pitanjeNa(t, ured, p.ID); na.UPomoci || na.PitanjeZaObjavu != "" || na.TemaObjave != "" || !na.ObjavljenoAt.IsZero() {
		t.Errorf("stari zapis na novom računalu: %+v", na)
	}
}

// Uvrštavanje, novo stanje i povlačenje stižu na dva računala obrnutim
// redom, a oba završe s istom prijavom
func TestUvrstavanjeNeOvisiORedoslijedu(t *testing.T) {
	ured := noviCvor(t, "ured")
	ru := NewPrijavaGreskeRepository(ured.db, ured.rec)
	p := odgovorenoPitanje(t, ru)
	uvrsti(t, ru, p)
	_, err := ru.Odgovori(ctxRaz, p.ID, models.StanjePrijaveURadu, "", "Iva Primjer")
	nuzno(t, err)
	p = pitanjeNa(t, ured, p.ID)
	p.UPomoci = false
	nuzno(t, ru.SpremiObjavu(ctxRaz, p))

	verzije, err := ured.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	obrnuto := slices.Clone(verzije)
	slices.Reverse(obrnuto)
	redom, unatrag := noviCvor(t, "redom"), noviCvor(t, "unatrag")
	for _, v := range verzije {
		primi(t, redom, []ledger.Version{v})
	}
	for _, v := range obrnuto {
		primi(t, unatrag, []ledger.Version{v})
	}
	a, b := pitanjeNa(t, redom, p.ID), pitanjeNa(t, unatrag, p.ID)
	for _, na := range []*models.PrijavaGreske{a, b} {
		if na.UPomoci || na.Stanje != models.StanjePrijaveURadu || na.PitanjeZaObjavu != p.PitanjeZaObjavu || na.TemaObjave != "prognoza" {
			t.Errorf("stanje nakon primanja: %+v", na)
		}
	}
	ja, err := json.Marshal(a)
	nuzno(t, err)
	jb, err := json.Marshal(b)
	nuzno(t, err)
	if string(ja) != string(jb) {
		t.Errorf("redoslijed primanja mijenja prijavu:\n redom   %s\n unatrag %s", ja, jb)
	}
}

// Baza koja već ima prijave dobije stupce uvrštavanja, a prijave ostaju
// čitljive i neuvrštene
func TestMigracijaUvrstavanjaNaBaziSPrijavama(t *testing.T) {
	baza, err := db.OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	nuzno(t, err)
	t.Cleanup(func() { baza.Close() })
	_, err = baza.Exec(`CREATE TABLE prijave_gresaka (
		id TEXT PRIMARY KEY, user_id TEXT NOT NULL, ime TEXT NOT NULL DEFAULT '', uloga TEXT NOT NULL DEFAULT '',
		vrsta TEXT NOT NULL, opis TEXT NOT NULL, stranica TEXT NOT NULL DEFAULT '', naziv_stranice TEXT NOT NULL DEFAULT '',
		izdanje TEXT NOT NULL DEFAULT '', cvor TEXT NOT NULL DEFAULT '', sustav TEXT NOT NULL DEFAULT '', preglednik TEXT NOT NULL DEFAULT '',
		zaslon TEXT NOT NULL DEFAULT '', greske TEXT NOT NULL DEFAULT '[]', stanje TEXT NOT NULL,
		created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL,
		slika_otisak TEXT NOT NULL DEFAULT '', slika_bajtova INTEGER NOT NULL DEFAULT 0, slika_vrsta TEXT NOT NULL DEFAULT '',
		slika_istekla INTEGER NOT NULL DEFAULT 0);
		INSERT INTO prijave_gresaka (id, user_id, vrsta, opis, stanje, created_at, updated_at)
		VALUES ('0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c', 'osoba-3', 'pitanje', 'Gdje je arhiva?', 'nova', '2026-12-01 08:00:00', '2026-12-01 08:00:00');`)
	nuzno(t, err)
	nuzno(t, db.InitSchema(baza))
	p, err := NewPrijavaGreskeRepository(baza, ledger.New(baza, "ured")).Get(ctxRaz, "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c")
	nuzno(t, err)
	if p == nil || p.Opis != "Gdje je arhiva?" || p.UPomoci || p.PitanjeZaObjavu != "" || !p.ObjavljenoAt.IsZero() {
		t.Fatalf("prijava nakon migracije: %+v", p)
	}
}

// Kvar baze pri uvrštavanju vraća grešku i ne ostavlja pola upisa
func TestSpremiObjavuKvarBaze(t *testing.T) {
	for _, x := range []struct {
		ime   string
		kvari string
	}{{"bez tablice prijava", `DROP TABLE prijave_gresaka`}, {"bez knjige verzija", `DROP TABLE record_versions`}, {"otkazan zahtjev", ""}} {
		t.Run(x.ime, func(t *testing.T) {
			baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kvar.db"))
			nuzno(t, err)
			t.Cleanup(func() { _ = baza.Close() }) // zatvaranje probne baze
			r := NewPrijavaGreskeRepository(baza, ledger.New(baza, "ured"))
			p := novaPrijavaGreske("osoba-1")
			p.Vrsta, p.UPomoci = models.VrstaPrijavePitanje, true
			ctx := ctxRaz
			if x.kvari == "" {
				c, otkazi := context.WithCancel(ctxRaz)
				otkazi()
				ctx = c
			} else {
				_, err = baza.Exec(x.kvari)
				nuzno(t, err)
			}
			if err := r.SpremiObjavu(ctx, p); err == nil {
				t.Error("kvar baze nije javljen")
			}
		})
	}
}

// Za izvoz se čitaju samo pitanja koja su sad u Najčešćim pitanjima
func TestUvrstenaPitanja(t *testing.T) {
	n := noviCvor(t, "ured")
	r := NewPrijavaGreskeRepository(n.db, n.rec)
	uvrsteno := odgovorenoPitanje(t, r)
	uvrsti(t, r, uvrsteno)
	povuceno := odgovorenoPitanje(t, r)
	uvrsti(t, r, povuceno)
	povuceno.UPomoci = false
	nuzno(t, r.SpremiObjavu(ctxRaz, povuceno))
	odgovorenoPitanje(t, r)
	greska := novaPrijavaGreske("osoba-2")
	greska.UPomoci = true
	nuzno(t, r.Save(ctxRaz, greska))

	pitanja, err := r.UvrstenaPitanja(ctxRaz)
	nuzno(t, err)
	if len(pitanja) != 1 || pitanja[0].ID != uvrsteno.ID {
		t.Errorf("uvrštena pitanja: %+v", pitanja)
	}
}
