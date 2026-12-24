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

// Primljena verzija entiteta kojem se vrijeme nastanka popravlja ulazi s
// vremenom iz oznake, živa i brisanje, i ne ide među odbijene ni u rupe.
// Verzija drugog entiteta u istoj poruci odbije se kao i dosad. Potpis se
// provjerava nad vremenom s kojim je stigla: kriv ne ulazi, a valjan se
// skida, jer uz novo vrijeme više ne vrijedi.
func TestPrimanjePopravljaNastanak(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b")
	b := cl[0]
	b.PostaviPopravakNastanka("users", "duties")
	nemoguca := func(entitet, zapis string, potpisi bool) ledger.Version {
		v := potpisanaProbe(t, nil, osn.node.ID, entitet, zapis, `{"id":"`+zapis+`"}`)
		v.CreatedAt = nakraj
		if potpisi {
			var err error
			if v.Potpis, v.KljucAutora, err = razmjena.PotpisiVerziju(osn.node.key, Protocol, PodaciVerzije(v)); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	racun, brisanje, potpisana := nemoguca("users", "u1", false), nemoguca("duties", "d1", false), nemoguca("users", "u2", true)
	brisanje.Archived = true
	kriva, letva := nemoguca("users", "u3", true), nemoguca("stations", "s1", false)
	kriva.Payload = []byte(`{"id":"u3","ime":"drugo"}`)

	ispravne, krive, cekaju := b.preskociNeispravne(ctxRub, prijem{put: "razmjena"}, []ledger.Version{racun, brisanje, potpisana, kriva, letva})
	oznake := func(verzije []ledger.Version) (out []string) {
		for _, v := range verzije {
			out = append(out, v.EntityID)
		}
		return out
	}
	if !slices.Equal(oznake(ispravne), []string{"u1", "d1", "u2"}) || !slices.Equal(oznake(krive), []string{"u3", "s1"}) || len(cekaju) != 0 {
		t.Fatalf("prolaze %v, odbijene %v, čekaju %v", oznake(ispravne), oznake(krive), oznake(cekaju))
	}
	if n, err := b.primijeniPodBravom(ctxRub, ispravne, nil); n != 3 || err != nil {
		t.Fatalf("upisano %d (%v)", n, err)
	}
	for _, v := range []ledger.Version{racun, brisanje, potpisana} {
		if kad := nastalaURetku(t, b, v.VersionID); !kad.Equal(ledger.NastanakIzOznake(v.VersionID)) {
			t.Errorf("%s nastao %v", v.EntityID, kad)
		}
		if redakKnjige(t, b, v.VersionID).Potpis != "" {
			t.Errorf("%s ima potpis koji ne vrijedi", v.EntityID)
		}
	}
	if n := odbijenoVrijeme(t, b); n != 1 {
		t.Errorf("odbijeno zbog vremena %d, a treba samo letva", n)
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
	if n, _, err := ledger.PopraviNastanak(ctxRub, a.db, "users"); n != 1 || err != nil {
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
