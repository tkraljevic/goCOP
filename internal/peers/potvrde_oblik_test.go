package peers

// Isto članstvo ili opoziv može stići u više oblika i prijepisa, i pod
// oznakom koju knjiga ne smije prepisati. Razmjena se zbog toga ne
// zaustavlja, zapisi se ne množe, a opoziv vrijedi.

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// uZoni je isti trenutak u zoni bez imena, različitoj od UTC-a i od zone
// ovog računala
func uZoni(kad time.Time) time.Time { return kad.In(time.FixedZone("", 5*3600+1800)) }

// opozivIz je opoziv iz verzije v
func opozivIz(t *testing.T, v ledger.Version) (op Opoziv) {
	t.Helper()
	if err := json.Unmarshal(v.Payload, &op); err != nil {
		t.Fatal(err)
	}
	return op
}

// sOpozivom je verzija v s opozivom op umjesto dosadašnjeg
func sOpozivom(t *testing.T, v ledger.Version, op Opoziv) ledger.Version {
	t.Helper()
	b, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	v.Payload = b
	return v
}

func TestOpozivIzDrugeZone(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x")
	b, x := cl[0], cl[1]
	v := opozivUVerziji(t, OpozivClanstva, x, osn, true)
	op := opozivIz(t, v)
	op.IssuedAt, op.OpozvanoAt = uZoni(op.IssuedAt), uZoni(op.OpozvanoAt)
	if err := b.potvrdeZaTest(sOpozivom(t, v, op)); err != nil {
		t.Fatal(err)
	}
	popis, err := b.ListOpozivi(ctxRub)
	if err != nil || len(popis) != 1 || !popis[0].IssuedAt.Equal(op.IssuedAt) {
		t.Fatalf("popis opoziva: %+v, %v", popis, err)
	}
	if pusta(t, b, x) {
		t.Error("opozvano računalo i dalje je član")
	}
	// opoziv ne pogađa članstvo istog ključa izdano poslije njega
	m, err := osn.network.AdmitOd("laptop-x", x.javni(), "ured-a", op.IssuedAt.Add(time.Second), MembershipValidity)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.potvrdeZaTest(clanstvoUVerziji(t, m)); err != nil {
		t.Fatal(err)
	}
	if !pusta(t, b, x) {
		t.Error("ponovno primljeno računalo nije član")
	}
}

// Potvrda se upiše i iza zapisa novije sheme pod istom oznakom, jednom, pa
// ide i računalu koje razgovara samo s ovim. Zapis novije sheme ostaje, a
// ostali zapisi iste razmjene stignu.
func TestPotvrdaPodZapisomNovijeSheme(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x", "laptop-c")
	b, x, c := cl[0], cl[1], cl[2]
	v := opozivUVerziji(t, OpozivClanstva, x, osn, true)
	novi := rubniCvor(t, "laptop-n")
	m, err := osn.network.Admit("laptop-n", novi.javni(), "ured-a", MembershipValidity)
	if err != nil {
		t.Fatal(err)
	}
	for entitet, zapis := range map[string]string{EntityOpozivi: v.EntityID, EntityMemberships: "laptop-n"} {
		novija := potpisanaProbe(t, nil, "laptop-b", entitet, zapis, `{"novo":1}`)
		novija.SchemaVersion = 99
		if n, err := b.rec.Apply(ctxRub, []ledger.Version{novija}); n != 1 || err != nil {
			t.Fatalf("zapis novije sheme: %d %v", n, err)
		}
	}
	proba := potpisanaProbe(t, osn.node.key, "ured-a", entitetProbe, "proba-1", `{"a":1}`)
	if n, err := osn.rec.Apply(ctxRub, []ledger.Version{v, clanstvoUVerziji(t, m), proba}); n != 3 || err != nil {
		t.Fatalf("polazno: %d %v", n, err)
	}
	for range 2 {
		razgovaraj(t, b, osn)
	}
	if len(verzijeEntiteta(t, b, entitetProbe)) != 1 {
		t.Error("ostali zapisi nisu stigli")
	}
	razgovaraj(t, c, b)
	for _, s := range []*Service{b, c} {
		if pusta(t, s, x) {
			t.Errorf("%s: opozvano računalo i dalje je član", s.node.ID)
		}
		if !pusta(t, s, novi) {
			t.Errorf("%s: primljeno računalo nije član", s.node.ID)
		}
	}
	// druga verzija od laptop-b je polazni zapis novije sheme
	for entitet, zapis := range map[string]string{EntityOpozivi: v.EntityID, EntityMemberships: "laptop-n"} {
		if n := vlastitihVerzija(t, b, entitet, zapis); n != 2 {
			t.Errorf("%s: %d verzija, očekivane 2", entitet, n)
		}
	}
	kvarUpisa(t, b, "INSERT", "opozivi", "")
	kvarUpisa(t, b, "UPDATE", "opozivi", "")
	if err := b.potvrdeZaTest(opozivUVerziji(t, OpozivClanstva, novi, osn, true)); err == nil {
		t.Error("greška baze nije javljena")
	}
}

// Potpisane potvrde u knjigu idu točno onakve kakve jesu: polje iz ranije
// verzije istog zapisa, koje program ne zna ili ga zna pod drugim velikim i
// malim slovima, ne prenosi se.
func TestPotvrdeBezTudjihPolja(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-c", "laptop-x")
	b, c, x := cl[0], cl[1], cl[2]
	razgovaraj(t, b, osn)
	v := opozivUVerziji(t, OpozivClanstva, x, osn, true)
	op := opozivIz(t, v)
	upisiRanije := func(s *Service, entitet, zapis string) {
		t.Helper()
		ranije := potpisanaProbe(t, s.node.key, s.node.ID, entitet, zapis, `{"issuedat":"2001-01-01T00:00:00Z","issued_AT":"2001-01-01T00:00:00Z","tudje":1}`)
		if n, err := s.rec.Apply(ctxRub, []ledger.Version{ranije}); n != 1 || err != nil {
			t.Fatalf("polazno: %d %v", n, err)
		}
	}
	upisiRanije(b, EntityOpozivi, op.ID)
	if err := b.potvrdeZaTest(v); err != nil {
		t.Fatal(err)
	}
	razgovaraj(t, c, b)
	for _, s := range []*Service{b, c} {
		if pusta(t, s, x) {
			t.Errorf("%s: opozvano računalo i dalje je član", s.node.ID)
		}
	}
	upisiRanije(osn, EntityOvlasti, "laptop-c")
	upisiRanije(osn, EntityMemberships, "laptop-c")
	upisiRanije(c, EntityZahtjeviObnove, "laptop-c")
	if _, err := c.ZatraziObnovu(ctxRub); err != nil {
		t.Fatal(err)
	}
	if _, err := osn.IzdajOvlast(ctxRub, "laptop-c"); err != nil {
		t.Fatal(err)
	}
	if err := osn.saveMembership(ctxRub, *c.myMembership(ctxRub)); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		s       *Service
		entitet string
	}{{b, EntityOpozivi}, {osn, EntityOvlasti}, {osn, EntityMemberships}, {c, EntityZahtjeviObnove}} {
		sve := verzijeEntiteta(t, p.s, p.entitet)
		if zadnja := string(sve[len(sve)-1].Payload); strings.Contains(zadnja, "tudje") || strings.Contains(zadnja, "2001") {
			t.Errorf("%s nosi tuđa polja: %s", p.entitet, zadnja)
		}
	}
}

// Članstvo koje knjiga već ima ne upisuje se opet, ma kako bilo zapisano i
// istječe li, a kasnije izdano koje više ne vrijedi ne sprječava upis.
func TestIstoClanstvoUDrugomObliku(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-c")
	b, c, x := cl[0], cl[1], rubniCvor(t, "laptop-x")
	razgovaraj(t, b, c)
	sada := time.Now()
	izdaj := func(od time.Time, traje time.Duration) razmjena.Membership {
		t.Helper()
		m, err := osn.network.AdmitOd("laptop-x", x.javni(), "ured-a", od, traje)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	// rok prije izdavanja: ne upisuje se, i ne kruži
	naopako := izdaj(sada, -time.Hour)
	for _, s := range []*Service{b, c, b} {
		if err := s.potvrdeZaTest(clanstvoUVerziji(t, naopako)); err != nil {
			t.Fatal(err)
		}
	}
	if n := zapisaClanstva(t, b, "laptop-x") + zapisaClanstva(t, c, "laptop-x"); n != 0 {
		t.Errorf("rok prije izdavanja: %d zapisa", n)
	}

	// kasnije izdano, ali više ne vrijedi: valjano ulazi
	kratko := izdaj(sada.Add(-60*24*time.Hour), 24*time.Hour)
	if n, err := b.rec.Apply(ctxRub, []ledger.Version{clanstvoUVerziji(t, kratko)}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	m := izdaj(sada.Add(-90*24*time.Hour), MembershipValidity)
	if err := b.potvrdeZaTest(clanstvoUVerziji(t, m)); err != nil {
		t.Fatal(err)
	}
	if n := zapisaClanstva(t, b, "laptop-x"); n != 2 || !pusta(t, b, x) {
		t.Errorf("valjano uz kasnije nevaljano: %d zapisa", n)
	}

	oblici := func(m razmjena.Membership) (out []ledger.Version) {
		zona, dio, potpis := m, m, m
		zona.IssuedAt, zona.ExpiresAt = uZoni(m.IssuedAt), uZoni(m.ExpiresAt)
		dio.IssuedAt, dio.ExpiresAt = m.IssuedAt.Add(300*time.Millisecond), m.ExpiresAt.Add(700*time.Millisecond)
		potpis.Signature = m.Signature[:10] + "\n" + m.Signature[10:]
		for _, x := range []razmjena.Membership{zona, dio, potpis, m} {
			out = append(out, clanstvoUVerziji(t, x))
		}
		return out
	}
	for range 3 {
		if err := b.potvrdeZaTest(oblici(m)...); err != nil {
			t.Fatal(err)
		}
	}
	if n := zapisaClanstva(t, b, "laptop-x"); n != 2 {
		t.Errorf("isto u drugom obliku: %d zapisa", n)
	}
	// i kad ga knjiga nema, uđe jednom, u obliku u kojem je izdano
	novo := izdaj(sada, MembershipValidity)
	if err := b.potvrdeZaTest(oblici(novo)...); err != nil {
		t.Fatal(err)
	}
	redak, err := b.getMembership(ctxRub, "laptop-x")
	if n := zapisaClanstva(t, b, "laptop-x"); n != 3 || err != nil || kljucSadrzaja(*redak) != kljucSadrzaja(novo) {
		t.Errorf("novo u više oblika: %d zapisa, %+v, %v", n, redak, err)
	}

	// Zapis u knjizi koji se od valjanog razlikuje, pa sam ne vrijedi, ne
	// uzima se za isti.
	y := rubniCvor(t, "laptop-y")
	pravo, err := osn.network.Admit("laptop-y", y.javni(), "ured-a", MembershipValidity)
	if err != nil {
		t.Fatal(err)
	}
	izmijenjeno := pravo
	izmijenjeno.ExpiresAt = pravo.ExpiresAt.Add(time.Hour)
	if n, err := b.rec.Apply(ctxRub, []ledger.Version{clanstvoUVerziji(t, izmijenjeno)}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if err := b.potvrdeZaTest(clanstvoUVerziji(t, pravo)); err != nil || !pusta(t, b, y) {
		t.Errorf("izmijenjen zapis sprječava upis valjanog: %v", err)
	}
}

// Isti opoziv s drukčije zapisanim potpisom ne daje nove zapise.
func TestIstiOpozivUDrugomObliku(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x")
	b, x := cl[0], cl[1]
	v := opozivUVerziji(t, OpozivClanstva, x, osn, true)
	drugi := opozivIz(t, v)
	drugi.Potpis = "\n" + drugi.Potpis
	for range 2 {
		if err := b.potvrdeZaTest(sOpozivom(t, v, drugi), v, v); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(verzijeEntiteta(t, b, EntityOpozivi)); n != 1 {
		t.Errorf("opoziva u knjizi: %d", n)
	}
	// zapis pod istom oznakom koji sam ne vrijedi ne uzima se za opoziv
	ispravna := opozivUVerziji(t, OpozivClanstva, b, osn, true)
	pokvaren := opozivIz(t, ispravna)
	pokvaren.Potpis = base64.StdEncoding.EncodeToString(make([]byte, 64))
	oznaka := potpisanaProbe(t, nil, "x", EntityOpozivi, ispravna.EntityID, "{}")
	if n, err := osn.rec.Apply(ctxRub, []ledger.Version{sOpozivom(t, oznaka, pokvaren)}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if err := osn.potvrdeZaTest(ispravna); err != nil {
		t.Fatal(err)
	}
	if n := len(verzijeEntiteta(t, osn, EntityOpozivi)); n != 2 {
		t.Errorf("pokvaren zapis sprječava upis ispravnog: %d", n)
	}
}

// Prijepisi istog članstva i opoziva, u knjizi i u poruci, gledaju se
// jednom: trajanje ne raste s umnoškom njihova broja.
func TestMnogoPrijepisaPotvrda(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x")
	b, x := cl[0], cl[1]
	const n = 600
	clanstvo := *osn.myMembership(ctxRub)
	staro, err := osn.network.AdmitOd("laptop-x", x.javni(), "ured-a", time.Now().Add(-time.Hour), MembershipValidity)
	if err != nil {
		t.Fatal(err)
	}
	op := opozivUVerziji(t, OpozivOvlasti, x, osn, true)
	predlozak := []ledger.Version{clanstvoUVerziji(t, clanstvo), clanstvoUVerziji(t, staro), op}
	var uKnjizi, uPoruci []ledger.Version
	for range n {
		for _, p := range predlozak {
			uKnjizi = append(uKnjizi, potpisanaProbe(t, nil, "x", p.Entity, p.EntityID, string(p.Payload)))
			uPoruci = append(uPoruci, potpisanaProbe(t, nil, "x", p.Entity, p.EntityID, string(p.Payload)))
		}
	}
	if k, err := b.rec.Apply(ctxRub, uKnjizi); k != len(uKnjizi) || err != nil {
		t.Fatal(k, err)
	}
	pocetak := time.Now()
	fali, err := b.potvrdeKojihNema(ctxRub, procitajPotvrde(uPoruci), nil)
	if err != nil || !fali.prazno() {
		t.Errorf("poznate potvrde: %+v, %v", fali, err)
	}
	if trajalo := time.Since(pocetak); trajalo > 5*time.Second {
		t.Errorf("%d prijepisa: %v", n, trajalo)
	} else {
		t.Logf("%d prijepisa: %v", n, trajalo)
	}
}

// Računalo s imenom koje pravilo više ne prihvaća zadržava ga i kad je
// ovlast oduzeta onome tko ga je primio; nakon opoziva njega samog ne.
func TestStaroImeNakonOduzeteOvlasti(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "primatelj-c")
	c, stari := cl[0], rubniCvor(t, "Stari_Laptop")
	if _, err := osn.IzdajOvlast(ctxRub, "primatelj-c"); err != nil {
		t.Fatal(err)
	}
	razgovaraj(t, c, osn)
	if ovlast, err := osn.getOvlast(ctxRub, "primatelj-c"); err != nil || ovlast == nil {
		t.Fatal(ovlast, err)
	} else if err := c.saveOvlast(ctxRub, *ovlast); err != nil {
		t.Fatal(err)
	}
	primiIzravno(t, c, stari)
	razgovaraj(t, c, osn)
	osn.PostaviPraviloImena(strogoIme)
	pogodjeni, err := osn.OpozoviOvlast(ctxRub, "primatelj-c")
	if err != nil || len(pogodjeni) != 1 || pogodjeni[0] != "Stari_Laptop" {
		t.Fatalf("pogođeni: %v, %v", pogodjeni, err)
	}
	if ishod, m := upariIme(t, osn, stari); ishod.Ishod != IshodPrimio || m == nil {
		t.Fatalf("ponovno uparivanje: %+v", ishod)
	}
	if _, err := osn.RevokeMembership(ctxRub, "Stari_Laptop"); err != nil {
		t.Fatal(err)
	}
	if ishod, m := upariIme(t, osn, stari); ishod.Ishod == IshodPrimio || m != nil {
		t.Errorf("nakon opoziva: %+v", ishod)
	}
}

// Članstvo izdano uz ovlast čiji je potpis drukčije zapisan (prelomljen u dva
// retka) vrijedi i upiše se jednom, s istim zapisom: potpis članstva ga pokriva.
func TestClanstvoUzDrukcijeZapisanPotpisOvlasti(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "primatelj-c")
	b, c, x := cl[0], cl[1], rubniCvor(t, "laptop-x")
	ovlast, err := osn.IzdajOvlast(ctxRub, "primatelj-c")
	if err != nil {
		t.Fatal(err)
	}
	ovlast.Signature = ovlast.Signature[:10] + "\n" + ovlast.Signature[10:]
	m, err := razmjena.AdmitAs(c.node.key, ovlast, "laptop-x", x.javni(), MembershipValidity)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.potvrdeZaTest(clanstvoUVerziji(t, m)); err != nil {
			t.Fatal(err)
		}
	}
	if n := zapisaClanstva(t, b, "laptop-x"); n != 1 || !pusta(t, b, x) {
		t.Errorf("zapisa članstva %d", n)
	}
}

// Pokvaren opoziv ispred ispravnog s istom oznakom, u istoj poruci, ne
// zakloni ispravan
func TestPokvarenOpozivIspredIspravnog(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x")
	b, x := cl[0], cl[1]
	v := opozivUVerziji(t, OpozivClanstva, x, osn, true)
	op := opozivIz(t, v)
	op.NodeID = "laptop-y"
	prva := sOpozivom(t, potpisanaProbe(t, rubniCvor(t, "nepoznat").node.key, "nepoznat", EntityOpozivi, op.ID, "{}"), op)
	if err := b.potvrdeZaTest(prva, v); err != nil {
		t.Fatal(err)
	}
	if n := len(verzijeEntiteta(t, b, EntityOpozivi)); n != 1 || pusta(t, b, x) {
		t.Errorf("upisano opoziva %d, opozvano računalo je član: %v", n, pusta(t, b, x))
	}
}

// Opoziv, obnova i ovlast prolaze i kad u knjizi stoji zapis novije sheme
// koji je o svojem članstvu i ovlasti napisao sam član
func TestOdlukeOClanuUzZapisNovijeSheme(t *testing.T) {
	for ime, odluka := range map[string]struct {
		radnja       func(osn *Service) error
		clan, ovlast bool
	}{
		"opoziv članstva": {func(osn *Service) error { _, err := osn.RevokeMembership(ctxRub, "laptop-x"); return err }, false, false},
		"opoziv ovlasti":  {func(osn *Service) error { _, err := osn.OpozoviOvlast(ctxRub, "laptop-x"); return err }, true, false},
		"obnova članstva": {func(osn *Service) error { _, err := osn.ObnoviClana(ctxRub, "laptop-x"); return err }, true, true},
		"nova ovlast":     {func(osn *Service) error { _, err := osn.IzdajOvlast(ctxRub, "laptop-x"); return err }, true, true},
	} {
		osn, x := rubnaMreza(t, "ured-a"), rubniCvor(t, "laptop-x")
		m, err := osn.network.AdmitOd("laptop-x", x.javni(), "ured-a", time.Now().Add(-time.Hour), 40*24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if err := osn.saveMembership(ctxRub, m); err != nil {
			t.Fatal(err)
		}
		n := osn.NetworkInfo()
		if err := x.joinNetwork(ctxRub, welcomePack{NetworkName: n.Name, NetworkKey: n.PublicKey, ForYou: &m}); err != nil {
			t.Fatal(err)
		}
		if _, err := osn.IzdajOvlast(ctxRub, "laptop-x"); err != nil {
			t.Fatal(err)
		}
		razgovaraj(t, x, osn)
		for _, entitet := range []string{EntityMemberships, EntityOvlasti} {
			v := potpisanaProbe(t, nil, "laptop-x", entitet, "laptop-x", `{"novo":1}`)
			v.SchemaVersion = 99
			if v.Potpis, v.KljucAutora, err = razmjena.PotpisiVerziju(x.node.key, Protocol, PodaciVerzije(v)); err != nil {
				t.Fatal(err)
			}
			if n, err := x.rec.Apply(ctxRub, []ledger.Version{v}); n != 1 || err != nil {
				t.Fatalf("polazno: %d %v", n, err)
			}
		}
		razgovaraj(t, x, osn)
		for _, entitet := range []string{EntityMemberships, EntityOvlasti} {
			if v, err := osn.rec.Latest(ctxRub, entitet, "laptop-x"); err != nil || v.SchemaVersion != 99 {
				t.Fatalf("%s: zapis novije sheme nije stigao: %+v, %v", entitet, v, err)
			}
		}
		if err := odluka.radnja(osn); err != nil {
			t.Errorf("%s: %v", ime, err)
			continue
		}
		razgovaraj(t, x, osn) // odluka je u knjizi, pa je i član dobije
		for _, s := range []*Service{osn, x} {
			ovlasti, err := s.ovlastiCvora(ctxRub, "laptop-x")
			if err != nil {
				t.Fatal(err)
			}
			if pusta(t, s, x) != odluka.clan || (len(ovlasti) > 0) != odluka.ovlast {
				t.Errorf("%s, %s: član %v, ovlasti %d", ime, s.node.ID, pusta(t, s, x), len(ovlasti))
			}
		}
	}
}
