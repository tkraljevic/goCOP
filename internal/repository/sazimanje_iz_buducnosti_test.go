package repository

import (
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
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

// listStar100Dana daje c list koji je Ivo predao, pa kasniji nacrt s drugog
// računala s bilješkom „prva”, oba stara 100 dana, i list složen iz njih s
// bilješkom „druga” kojem je oznaka toliko ispred sata
func listStar100Dana(t *testing.T, c *cvor, naprijed time.Duration) {
	t.Helper()
	davno := time.Now().AddDate(0, 0, -100).UTC().Truncate(time.Second)
	id := models.IDListaVodocuvara(ivoIvic, danIve)
	verzija := func(l *models.VodocuvarskiList, autor string, kad time.Time, n int) ledger.Version {
		v := verzijaZa(t, EntityVodocuvarski, l.ID, oznakaU(kad, n), l)
		v.NodeID, v.CreatedAt, v.Channel = autor, kad.UTC(), listChannel(l)
		return v
	}
	predan, nacrt := listIve("obilazak nasipa"), listIve("")
	predan.ID, nacrt.ID = id, id
	predan.PredanoAt, predan.NapisanoAt = &davno, &davno
	nacrt.Upisi = []models.UpisRukovoditelja{upisAne("prva", davno)}
	paket := []ledger.Version{verzija(predan, "laptop-a", davno, 1), verzija(nacrt, "laptop-b", davno.Add(time.Minute), 2)}
	for i, autor := range []string{"laptop-a", "laptop-b"} { // autori poslije pišu drugo, pa granicu ne drže ove verzije
		sutra := listIve("sutradan")
		sutra.Datum = danIve.AddDate(0, 0, 1)
		sutra.ID = models.IDListaVodocuvara(ivoIvic, sutra.Datum)
		paket = append(paket, verzija(sutra, autor, davno.Add(time.Hour), 10+i))
	}
	nuzno(t, primiPaket(t, c, paket...))
	slozen := jedanListIve(t, c)
	slozen.Upisi = append(slozen.Upisi, upisAne("druga", time.Now().UTC().Truncate(time.Second)))
	nuzno(t, primiPaket(t, c, verzija(&slozen, "ured", time.Now().Add(naprijed), 3)))
}

// Predan list ostaje predan i kad se knjiga sažme dok mu je zadnja verzija iz
// budućnosti, a ta se verzija poslije obriše: predaja stoji na najstarijoj
// verziji, a zadnja koju razmjena danas prima je nacrt. Dotad i drugo
// računalo dobije predan list. Verziju do dana ispred sata brisanje ne dira.
func TestSazimanjePaBrisanjeCuvaPredanList(t *testing.T) {
	for _, p := range []struct {
		naprijed time.Duration
		obrisano int
	}{{72 * time.Hour, 1}, {2 * time.Hour, 0}} {
		sNedovrsenima(t)
		c, novo := noviCvor(t, "posluzitelj"), noviCvor(t, "novo")
		listStar100Dana(t, c, p.naprijed)
		_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().AddDate(0, 0, -90))
		nuzno(t, err)
		posaljiDanas(t, c, novo)
		ocisti(t, c, p.obrisano)
		for _, n := range []*cvor{c, novo} {
			l := jedanListIve(t, n)
			if !l.Predan() || l.Opis != "obilazak nasipa" || !imaUpis(l, "prva") {
				t.Errorf("%s ispred sata, %s: %+v", p.naprijed, n.ime, l)
			}
		}
	}
}

// Kad je zadnja verzija koju razmjena danas prima ista kao list složen iz
// takvih verzija, starije se smiju obrisati i uz zadnju iz budućnosti.
func TestSazimanjeListaIzBuducnostiBriseVisak(t *testing.T) {
	c := noviCvor(t, "posluzitelj")
	listStar100Dana(t, c, -99*24*time.Hour) // složen list je zadnji koji razmjena danas prima
	slozen := jedanListIve(t, c)
	b := verzijaZa(t, EntityVodocuvarski, slozen.ID, oznakaU(time.Now().Add(72*time.Hour), 4), &slozen)
	b.NodeID, b.Channel = "ured", listChannel(&slozen)
	nuzno(t, primiPaket(t, c, b))
	ostariVerzije(t, c)
	_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().AddDate(0, 0, -90))
	nuzno(t, err)
	if n := verzijeListaIve(t, c); n != 2 {
		t.Errorf("u knjizi su %d verzije lista, očekivane 2", n)
	}
}

// Dvije predaje istog dana među verzijama koje razmjena danas prima ostaju
// obje, a zapis kojem su sve verzije iz budućnosti nema što čuvati.
func TestTrebaPrimljive(t *testing.T) {
	sad := time.Now()
	verzija := func(predan *time.Time, kad time.Time, n int) verzijaLista {
		l := listIve("obilazak")
		l.ID, l.PredanoAt = "list-1", predan
		return verzijaLista{list: *l, cvor: "ured", verzija: oznakaU(kad, n), kanal: listChannel(l)}
	}
	jedna, druga := sad.Add(-2*time.Hour), sad.Add(-time.Hour)
	prva, dvojnik := verzija(&jedna, jedna, 1), verzija(&druga, druga, 2)
	kasnija := verzija(&jedna, druga.Add(time.Minute), 5) // glavni list je i zadnja verzija
	buduca := verzija(&jedna, sad.Add(72*time.Hour), 3)
	obrisana := prva
	obrisana.arhivirana, obrisana.verzija = true, oznakaU(druga, 4)
	krivogKanala := prva
	krivogKanala.kanal = "a|b"
	for _, s := range []struct {
		opis    string
		verzije []verzijaLista
		treba   bool
	}{
		{"dvije predaje", []verzijaLista{prva, dvojnik, buduca}, true},
		{"dvije predaje, zadnja je glavna", []verzijaLista{dvojnik, kasnija, buduca}, true},
		{"jedna predaja", []verzijaLista{prva, buduca}, false},
		{"zadnju razmjena prima", []verzijaLista{prva, dvojnik}, false},
		{"sve iz budućnosti", []verzijaLista{buduca}, false},
		{"obrisan list", []verzijaLista{obrisana, buduca}, false},
		{"kanal koji razmjena ne prima", []verzijaLista{krivogKanala, dvojnik, buduca}, false},
		{"bez verzija", nil, false},
	} {
		if treba := trebaPrimljive("list-1", s.verzije); treba != s.treba {
			t.Errorf("%s: %v, očekivano %v", s.opis, treba, s.treba)
		}
	}
}

// Iza ispravne verzije stoji ona koja u sadržaju nosi oznaku drugog zapisa, a
// iza nje ispravna iz budućnosti: sažimanje ostavlja sve tri, pa se zapis
// nakon brisanja zadnje ima na što vratiti.
func TestSazimanjeCuvaIspravnuIspodTudjeOznake(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	cm, krivo := 120, 999
	o, tudje := probnoOcitanje(&cm), probnoOcitanje(&cm)
	id := o.ID.String()
	paket := []ledger.Version{verzijaZa(t, EntityReadings, id, vid(1), o), verzijaZa(t, EntityReadings, id, vid(2), tudje)}
	o.LevelCm = &krivo
	paket = append(paket, izBuducnosti(t, EntityReadings, id, 1, o), verzijaZa(t, EntityReadings, tudje.ID.String(), vid(3), tudje))
	nuzno(t, primiPaket(t, c, paket...))
	sazmi(t, c)
	zeliObnovu(t, "očitanje", ocisti(t, c, 1), ObnovaNakonBrisanja{Obnovljeno: 1})
	if s := vodostajZapisa(t, c, o.ID); s != "120" {
		t.Errorf("očitanje je %s", s)
	}
}
