package repository

import (
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// posaljiDanas šalje od a na b kao razmjena: samo iza granice od b i samo
// verzije koje b danas prima
func posaljiDanas(t *testing.T, a, b *cvor) {
	t.Helper()
	granica, err := b.rec.Frontier(ctxRaz)
	nuzno(t, err)
	delta, err := a.rec.Delta(ctxRaz, granica, func(string) bool { return true }, 0)
	nuzno(t, err)
	var primljene []ledger.Version
	for _, v := range delta {
		if ledger.ProvjeriPrimljenu(v, b.ime, time.Now()) == nil {
			primljene = append(primljene, v)
		}
	}
	primi(t, b, primljene)
}

// ponovljenaIzBuducnosti upisuje na c istu verziju još jednom, s oznakom dva
// sata ispred sata
func ponovljenaIzBuducnosti(t *testing.T, c *cvor, v ledger.Version, n int) {
	t.Helper()
	v.VersionID = oznakaU(time.Now().Add(2*time.Hour), n)
	nuzno(t, primiPaket(t, c, v))
}

// Potvrda prava kojoj je zadnja verzija dva sata ispred sata: nakon sažimanja
// treće računalo, koje razgovara samo s ovim, odmah dobije i potvrdu i prava.
func TestSazimanjeOstavljaPotvrduZaTreceRacunalo(t *testing.T) {
	m := novaMreza(t, laptopMreze, treceRacunalo)
	k, b, c := m.kljucem, m.ostala[0], m.ostala[1]
	u := noviAdmin("ppetric")
	nuzno(t, m.racuni(b).CreateUser(&u, nil))
	posaljiDanas(t, b, k)
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cekaju(t, k)[0].VersionID, tkoOdlucuje))
	// računalo s ključem poslije piše i drugo, pa potvrda nije njegova zadnja verzija
	drugi := noviRacun("mmarkic")
	nuzno(t, m.racuni(k).CreateUser(&drugi, nil))
	posaljiDanas(t, k, b)

	p := potvrdeUKnjizi(t, b, u.ID.String())
	if len(p) != 1 {
		t.Fatalf("potvrda na računalu koje sažima: %+v", p)
	}
	potvrda, err := b.rec.Latest(ctxRaz, EntityPotvrdePrava, p[0].ID)
	nuzno(t, err)
	ponovljenaIzBuducnosti(t, b, *potvrda, 1)
	ponovljenaIzBuducnosti(t, b, izmisljenaUKanalu(t, potvrda.NodeID), 2) // ni najveća nije potvrda
	sazmi(t, b)

	posaljiDanas(t, b, c)
	if n := len(potvrdeUKnjizi(t, c, u.ID.String())); n != 1 || stupacRacuna(t, c, u.ID, "is_global_admin") != "1" || len(cekaju(t, c)) != 0 {
		t.Errorf("treće računalo: potvrda %d, zastavica %q, čeka %+v", n, stupacRacuna(t, c, u.ID, "is_global_admin"), cekaju(t, c))
	}
}

// izmisljenaUKanalu je verzija drugog zapisa istog autora u zajedničkom kanalu
func izmisljenaUKanalu(t *testing.T, autor string) ledger.Version {
	t.Helper()
	v := verzijaZa(t, "izmisljeno", "drugi", oznakaU(time.Now(), 9), map[string]string{"id": "drugi"})
	v.NodeID = autor
	return v
}

// Opoziv se čuva po sadržaju (pravilaSazimanja). Kad je isti opoziv ponovljen
// dva sata ispred sata, a između je drukčiji, treće računalo nakon sažimanja
// odmah dobije oba.
func TestSazimanjeOstavljaOpozivZaTreceRacunalo(t *testing.T) {
	b, c := noviCvor(t, "ured"), noviCvor(t, "laptop")
	sad := time.Now().UTC().Truncate(time.Second)
	const id = "clanstvo:izmisljen-kljuc:1"
	opoziv := func(izdano time.Time) razmjena.Opoziv {
		return razmjena.Opoziv{ID: id, Vrsta: "clanstvo", NodeID: "stari", PublicKey: "izmisljen-kljuc", IssuedAt: izdano, OpozvanoAt: sad}
	}
	prvi, drukciji := opoziv(sad.Add(-3*time.Hour)), opoziv(sad.Add(-30*time.Hour))
	verzija := func(o razmjena.Opoziv, kad time.Time, n int) ledger.Version {
		v := verzijaZa(t, entitetOpozivi, id, oznakaU(kad, n), o)
		v.NodeID = "posluzitelj"
		return v
	}
	nuzno(t, primiPaket(t, b, verzija(prvi, sad.Add(-3*time.Hour), 1), verzija(drukciji, sad.Add(-time.Hour), 2)))
	granica := izmisljenaUKanalu(t, "posluzitelj")
	nuzno(t, primiPaket(t, b, granica))
	ponovljenaIzBuducnosti(t, b, verzija(prvi, sad, 3), 3)
	ponovljenaIzBuducnosti(t, b, granica, 4)
	sazmi(t, b)

	posaljiDanas(t, b, c)
	povijest, err := c.rec.History(ctxRaz, entitetOpozivi, id)
	nuzno(t, err)
	stigao := map[time.Time]bool{}
	for _, v := range povijest {
		var o razmjena.Opoziv
		nuzno(t, json.Unmarshal(v.Payload, &o))
		stigao[o.IssuedAt.UTC()] = true
	}
	if len(povijest) != 2 || !stigao[prvi.IssuedAt] || !stigao[drukciji.IssuedAt] {
		t.Errorf("trećem računalu stiglo je %d opoziva, izdanih %v", len(povijest), stigao)
	}
}
