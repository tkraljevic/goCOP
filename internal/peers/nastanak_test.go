package peers

import (
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// nastalaURetku je vrijeme nastanka verzije u knjizi
func nastalaURetku(t *testing.T, s *Service, id string) time.Time {
	t.Helper()
	v, err := s.rec.Verzije(ctxRub, []string{id})
	if err != nil || len(v) != 1 {
		t.Fatalf("verzija %s: %v (%v)", id, v, err)
	}
	return v[0].CreatedAt
}

// probaNastanka je verzija računala a s nemogućim vremenom nastanka, po
// želji potpisana njegovim ključem
func probaNastanka(t *testing.T, a *Service, entitet, zapis string, potpisi bool, nastala time.Time) ledger.Version {
	t.Helper()
	v := potpisanaProbe(t, nil, a.node.ID, entitet, zapis, `{"id":"`+zapis+`"}`)
	v.CreatedAt = nastala
	if potpisi {
		var err error
		if v.Potpis, v.KljucAutora, err = razmjena.PotpisiVerziju(a.node.key, Protocol, PodaciVerzije(v)); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

// zapisiVerzija su oznake zapisa verzija, istim redom
func zapisiVerzija(verzije []ledger.Version) (out []string) {
	for _, v := range verzije {
		out = append(out, v.EntityID)
	}
	return out
}

// Nepotpisana primljena verzija entiteta kojem se vrijeme nastanka popravlja
// ulazi s vremenom iz oznake, živa i brisanje, i ne ide među odbijene ni u
// rupe. Potpisana se odbije, i kad joj potpis vrijedi, kao i verzija drugog
// entiteta. S računala koje potpis ne prenosi ista stigne bez njega, pa uđe.
func TestPrimanjePopravljaNastanak(t *testing.T) {
	for _, nastala := range []time.Time{nakraj, time.Date(0, 6, 1, 0, 0, 0, 0, time.UTC)} {
		osn, cl := mrezaPotvrda(t, "laptop-b")
		b := cl[0]
		b.PostaviPopravakNastanka("users", "duties")
		racun, brisanje := probaNastanka(t, osn, "users", "u1", false, nastala), probaNastanka(t, osn, "duties", "d1", false, nastala)
		brisanje.Archived = true
		potpisana, letva := probaNastanka(t, osn, "users", "u2", true, nastala), probaNastanka(t, osn, "stations", "s1", false, nastala)

		uzOznaku := prijem{put: "razmjena", strogo: true}
		ispravne, krive, cekaju := b.preskociNeispravne(ctxRub, uzOznaku, []ledger.Version{racun, brisanje, potpisana, letva})
		if !slices.Equal(zapisiVerzija(ispravne), []string{"u1", "d1"}) || !slices.Equal(zapisiVerzija(krive), []string{"u2", "s1"}) || len(cekaju) != 0 {
			t.Fatalf("prolaze %v, odbijene %v, čekaju %v", zapisiVerzija(ispravne), zapisiVerzija(krive), zapisiVerzija(cekaju))
		}
		if n := odbijenoVrijeme(t, b); n != 2 {
			t.Errorf("odbijeno zbog vremena %d, a trebaju potpisana i letva", n)
		}
		// potpisana ne ulazi ni kad pošiljatelj nije javio da potpise prenosi
		if prolaze, krive, _ := b.preskociNeispravne(ctxRub, prijem{put: "razmjena"}, []ledger.Version{potpisana}); len(prolaze) != 0 || len(krive) != 1 {
			t.Errorf("potpisana bez oznake pošiljatelja: prolazi %d, odbijeno %d", len(prolaze), len(krive))
		}
		bez, krive, _ := b.preskociNeispravne(ctxRub, prijem{put: "razmjena"}, bezPotpisa([]ledger.Version{potpisana}))
		if len(bez) != 1 || len(krive) != 0 {
			t.Fatalf("bez oznake prolazi %v, odbijeno %v", zapisiVerzija(bez), zapisiVerzija(krive))
		}
		if n, err := b.primijeniPodBravom(ctxRub, append(ispravne, bez...), nil); n != 3 || err != nil {
			t.Fatalf("upisano %d (%v)", n, err)
		}
		for _, v := range []ledger.Version{racun, brisanje, potpisana} {
			if kad := nastalaURetku(t, b, v.VersionID); !kad.Equal(ledger.NastanakIzOznake(v.VersionID)) || redakKnjige(t, b, v.VersionID).Potpis != "" {
				t.Errorf("%s nastao %v", v.EntityID, kad)
			}
		}
	}
}

// Autor pri pokretanju popravi vrijeme i verziju ponovno potpiše. Kad stigne
// potpisana, potpis se dopiše računalu koje je u svojoj knjizi vrijeme već
// popravilo. Onome koje još nije dopiše se tek kad ga popravi i ponovno
// primi istu verziju.
func TestDopunaPotpisaPopravljenogNastanka(t *testing.T) {
	for _, nastala := range []time.Time{nakraj, time.Date(0, 6, 1, 0, 0, 0, 0, time.UTC)} {
		cv := clanovi(t, "cop-osijek", "laptop-b", "laptop-c")
		autor, popravljeno, staro := cv[0], cv[1], cv[2]
		autor.PostaviStrogePotpise("users")
		v := zapisKorisnika(t, autor, "u1")
		for _, s := range cv {
			s.SetWantsAll(true)
			if s != autor {
				razgovaraj(t, s, autor)
			}
		}
		for _, s := range cv {
			nastalaU(t, s, v.VersionID, nastala)
		}
		if _, err := autor.db.Exec(`UPDATE record_versions SET primljeno = created_at WHERE version_id = ?`, v.VersionID); err != nil {
			t.Fatal(err)
		}
		popravi := func(s *Service) {
			t.Helper()
			if n, _, err := s.rec.PopraviNastanak(ctxRub, "users"); n != 1 || err != nil {
				t.Fatalf("%s: popravljeno %d (%v)", s.node.ID, n, err)
			}
		}
		popravi(autor)
		popravi(popravljeno)
		autor.rec.PostaviPotpisnika(autor.node.PotpisnikVerzija(Protocol))
		if n, err := autor.PotpisiVlastiteStare(ctxRub); n != 1 || err != nil {
			t.Fatalf("autor je potpisao %d (%v)", n, err)
		}
		verzije, err := autor.rec.Verzije(ctxRub, []string{v.VersionID})
		if err != nil || len(verzije) != 1 {
			t.Fatal(verzije, err)
		}
		potpisana := verzije[0]
		vrijediPotpis(t, autor, Protocol, potpisana)
		stigne := func(s *Service) string {
			t.Helper()
			ispravne, _, _ := s.preskociNeispravne(ctxRub, prijem{put: "razmjena", strogo: true}, []ledger.Version{potpisana})
			if n, err := s.primijeniPodBravom(ctxRub, ispravne, nil); len(ispravne) != 1 || n != 0 || err != nil {
				t.Fatalf("%s: prolazi %d, upisano %d (%v)", s.node.ID, len(ispravne), n, err)
			}
			return redakKnjige(t, s, v.VersionID).Potpis
		}
		if stigne(popravljeno) != potpisana.Potpis || stigne(staro) != "" {
			t.Error("potpis mora ući samo u popravljen zapis")
		}
		popravi(staro)
		if stigne(staro) != potpisana.Potpis {
			t.Error("nakon popravka potpis nije dopisan")
		}
	}
}

// Računalo koje je vrijeme popravilo i ono koje ga još nije, u knjizi imaju
// isto: treće računalo od oba dobije istu verziju, a razmjena se smiri
func TestRazmjenaPopravljenogNastanka(t *testing.T) {
	cv := clanovi(t, "cop-osijek", "laptop-baranja", "laptop-c")
	a, b, c := cv[0], cv[1], cv[2]
	for _, s := range cv {
		s.SetWantsAll(true)
		s.PostaviPopravakNastanka("users")
	}
	v := zapisKorisnika(t, a, "u-1")
	nastalaU(t, a, v.VersionID, nakraj)
	if n, _, err := a.rec.PopraviNastanak(ctxRub, "users"); n != 1 || err != nil {
		t.Fatalf("popravljeno %d (%v)", n, err)
	}
	a.PripremiRupe(ctxRub)
	if rupe := rupeCvora(t, a); len(rupe) != 0 || odbijenoVrijeme(t, a) != 0 {
		t.Errorf("nakon popravka rupe %v, na popisu odbijenog %d", rupe, odbijenoVrijeme(t, a))
	}
	razgovaraj(t, b, a)
	razgovaraj(t, c, b)
	for _, s := range cv {
		if kad := nastalaURetku(t, s, v.VersionID); !kad.Equal(ledger.NastanakIzOznake(v.VersionID)) {
			t.Errorf("%s: nastao %v", s.node.ID, kad)
		}
	}
	for _, par := range [][2]*Service{{a, b}, {b, c}, {c, a}} {
		razgovaraj(t, par[0], par[1])
		if p, z := razgovaraj(t, par[0], par[1]); p.sent != 0 || z.sent != 0 {
			t.Errorf("%s i %s i dalje šalju: %d, %d", par[0].node.ID, par[1].node.ID, p.sent, z.sent)
		}
	}
}
