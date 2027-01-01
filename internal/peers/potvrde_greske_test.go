package peers

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// necitljiviStupac zamijeni knjigu pogledom u kojem se zadani stupac
// zapisa entiteta ne da pročitati, a sve ostalo se čita kao i prije
func necitljiviStupac(t *testing.T, s *Service, stupac, entitet string) {
	t.Helper()
	izraz := map[string]string{"version_id": "version_id", "payload": "payload"}
	izraz[stupac] = `CASE WHEN entity = '` + entitet + `' THEN json('{') ELSE ` + stupac + ` END AS ` + stupac
	if _, err := s.db.Exec(`ALTER TABLE record_versions RENAME TO prava_knjiga`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE VIEW record_versions AS SELECT entity, entity_id, node_id, archived, created_at, ` + izraz["version_id"] + `, ` + izraz["payload"] + ` FROM prava_knjiga`); err != nil {
		t.Fatal(err)
	}
}

// Kad se knjiga ili tablica ne daju pročitati ili upisati, potvrde iz poruke
// javljaju grešku, pa razgovor stane prije nego što granica knjige prijeđe
// preko njih.
func TestPotvrdeUzGreskuBaze(t *testing.T) {
	for ime, kvar := range map[string]func(t *testing.T, b *Service){
		"članstva u knjizi":  func(t *testing.T, b *Service) { necitljiviStupac(t, b, "payload", EntityMemberships) },
		"opozivi u knjizi":   func(t *testing.T, b *Service) { necitljiviStupac(t, b, "payload", EntityOpozivi) },
		"oznake verzija":     func(t *testing.T, b *Service) { necitljiviStupac(t, b, "version_id", EntityOpozivi) },
		"ovlasti u knjizi":   func(t *testing.T, b *Service) { necitljiviStupac(t, b, "payload", EntityOvlasti) },
		"upis članstva":      func(t *testing.T, b *Service) { kvarUpisa(t, b, "INSERT", "memberships", "") },
		"dok se čeka upis":   nil,
		"brava se ne dobije": nil,
	} {
		t.Run(ime, func(t *testing.T) {
			osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x")
			b, x := cl[0], cl[1]
			opoziv := opozivUVerziji(t, OpozivClanstva, x, osn, true)
			// u knjizi su i ovlast i drugi sadržaj pod oznakom tog opoziva
			uKnjizi := []ledger.Version{
				potpisanaProbe(t, osn.node.key, "ured-a", EntityOvlasti, "laptop-x", `{"id":1}`),
				potpisanaProbe(t, osn.node.key, "ured-a", EntityOpozivi, opoziv.EntityID, `{"id":1}`),
			}
			if n, err := b.rec.Apply(ctxRub, uKnjizi); n != 2 || err != nil {
				t.Fatalf("polazno: %d %v", n, err)
			}
			novi := rubniCvor(t, "laptop-n")
			m, err := osn.network.Admit("laptop-n", novi.javni(), "ured-a", MembershipValidity)
			if err != nil {
				t.Fatal(err)
			}
			uzeta := false // brava se uzima tek kad je sve pročitano
			uzmi := func(ctx context.Context) error { uzeta = true; return b.uzmiBravu(ctx) }
			switch ime {
			case "dok se čeka upis":
				uzmi = func(ctx context.Context) error {
					defer necitljiviStupac(t, b, "payload", EntityMemberships)
					return b.uzmiBravu(ctx)
				}
			case "brava se ne dobije":
				uzmi = func(context.Context) error { return errUpisZauzet }
			default:
				kvar(t, b)
			}
			stiglo := []ledger.Version{opoziv, clanstvoUVerziji(t, m)}
			dolazi := []ledger.Version{uKnjizi[1]}
			if err := b.upisiPotvrdeIzPoruke(ctxRub, stiglo, dolazi, uzmi); err == nil || uzeta != (ime == "upis članstva") {
				t.Errorf("greška %v, brava uzeta %v", err, uzeta)
			}
			var n int
			if err := b.db.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = 'laptop-n'`).Scan(&n); err != nil || n != 0 {
				t.Errorf("članstvo je ipak upisano: %d, %v", n, err)
			}
			if err := b.uzmiBravu(ctxRub); err != nil {
				t.Fatalf("brava je ostala zauzeta: %v", err)
			}
			b.pustiBravu()
		})
	}
}

// Prijem računala stane kad se ne zna je li mu članstvo opozvano ni je li mu
// ime već izdano.
func TestPrijemUzGreskuBaze(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-x")
	x := cl[0]
	necitljiviStupac(t, osn, "payload", EntityOpozivi)
	pokvariTablicu(t, osn, "opozivi")
	if _, err := osn.opoziviPrijema(ctxRub, x.javni()); err == nil {
		t.Error("opozivi prijema: greška nije javljena")
	}
	if err := osn.provjeriNoviOpoziv(ctxRub, "laptop-x", x.javni(), nil); err == nil {
		t.Error("novi opoziv: greška nije javljena")
	}
	pokvariTablicu(t, osn, "memberships")
	losaImena := errors.New("ime ne prolazi")
	osn.PostaviPraviloImena(func(string) error { return losaImena })
	if err := osn.provjeriImeNovog(ctxRub, "laptop-x", x.javni()); err == nil || errors.Is(err, losaImena) {
		t.Errorf("ime novog: %v, očekivana greška baze", err)
	}
}

// Novije članstvo koje se ne da spremiti ne zaustavlja uparivanje, a tuđe se
// ne sprema kao vlastito.
func TestNovijeVlastitoKojeSeNeSprema(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x")
	b, x := cl[0], cl[1]
	prije := b.myMembership(ctxRub)
	izdaj := func(s *Service) razmjena.Membership {
		t.Helper()
		m, err := osn.network.AdmitOd(s.node.ID, s.javni(), "ured-a", prije.IssuedAt.Add(time.Hour), MembershipValidity)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	redak := func(id string) (n int) {
		t.Helper()
		if err := b.db.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND issued_at = ?`, id, prije.IssuedAt.Add(time.Hour).UTC()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	podTudjimImenom, err := osn.network.AdmitOd("laptop-x", b.javni(), "ured-a", prije.IssuedAt.Add(time.Hour), MembershipValidity)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []razmjena.Membership{izdaj(x), podTudjimImenom} {
		b.spremiNovijeVlastito(ctxRub, osn.network.Public, m)
		if redak("laptop-x") != 0 {
			t.Error("članstvo pod tuđim imenom ili ključem spremljeno je kao vlastito")
		}
	}
	kvarUpisa(t, b, "INSERT", "memberships", "")
	b.spremiNovijeVlastito(ctxRub, osn.network.Public, izdaj(b))
	if redak("laptop-b") != 0 || !b.myMembership(ctxRub).IssuedAt.Equal(prije.IssuedAt) {
		t.Error("nakon neuspjelog upisa ne vrijedi dosadašnje članstvo")
	}
}

// Zbroj odbijenih veza koji se vrati nakon neuspjelog upisa ne mijenja
// vrijeme novije veze.
func TestVraceniZbrojCuvaZadnjeVrijeme(t *testing.T) {
	var z zbrojVrata
	o := odbijenoNaVratima{}
	z.dodaj(o)
	zadnje := z.cekaju()[o].zadnje
	z.vrati(o, brojVeza{3, zadnje.Add(-time.Hour)})
	if b := z.cekaju()[o]; b.broj != 4 || !b.zadnje.Equal(zadnje) {
		t.Errorf("zbroj %+v, očekivano 4 i %v", b, zadnje)
	}
}

// Kasnije izdano članstvo koje više ne vrijedi ne smeta ranijem koje
// vrijedi, ni kad je u knjizi u više prijepisa.
func TestIsteklaClanstvaNeSmetaju(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b")
	b, novi := cl[0], rubniCvor(t, "laptop-n")
	izdano := func(prije time.Duration, rok time.Duration) razmjena.Membership {
		t.Helper()
		m, err := osn.network.AdmitOd("laptop-n", novi.javni(), "ured-a", time.Now().Add(-prije), rok)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	isteklo := izdano(50*24*time.Hour, time.Hour)
	if n, err := b.rec.Apply(ctxRub, []ledger.Version{clanstvoUVerziji(t, isteklo), clanstvoUVerziji(t, isteklo)}); n != 2 || err != nil {
		t.Fatalf("polazno: %d %v", n, err)
	}
	if err := b.potvrdeZaTest(clanstvoUVerziji(t, izdano(60*24*time.Hour, MembershipValidity))); err != nil {
		t.Fatal(err)
	}
	if n := len(verzijeEntiteta(t, b, EntityMemberships)); !pusta(t, b, novi) {
		t.Errorf("računalo s valjanim članstvom nije član; verzija članstava %d", n)
	}
	if p := potpisUBase64("nije base64!"); p != "nije base64!" {
		t.Errorf("nečitljiv potpis: %q", p)
	}
}
