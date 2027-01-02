package repository

// Izmjena računa napisana na računalu kojem odluka računala s ključem mreže još nije
// stigla. Verzija nosi cijeli račun, pa i obična prijava ili novi telefon nose lozinku
// i uključenost kakve su ondje bile. Dok račun ima upravu, takva izmjena čeka odluku.
// Kad uprave više nema, prošla bi, i s njom bi se vratila lozinka koju je
// administrator odbio ili zamijenio, ili bi se opet uključio isključen račun.
//
// Računalo s ključem zato prije primjene primljenog takvu izmjenu odbije: lozinka i
// uključenost ostaju kakve su bile, a telefon i drugi obični podaci vrijede iz nje.
// Kad je mijenjala uključenost, upiše i svoju potpisanu verziju. Izmjena koju netko
// poslije napravi nastavlja se na nju, pa se vidi da je za odluku znala i račun se
// svugdje može opet uključiti. Isključenje iz odbijene izmjene pritom se provede.
//
// Gleda se samo ono što je upravo stiglo i samo prema zadnjoj potpisanoj odluci o
// računu. Isključenje običnog računa nije potpisano, pa se ovdje ne čuva.

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"gocop/internal/ledger"
)

// OdbijZastarjele na računalu s ključem mreže odbija primljene izmjene računa koje bi
// bez ičije odluke vratile odbijenu ili zamijenjenu lozinku ili opet uključile račun.
// Zove se kad je paket u knjizi, a prije primjene (ApplyVersions). Drugdje ne radi
// ništa. Račun na kojem ne uspije ostalima ne smeta, a njegove izmjene i dalje čekaju
// usporedbu i ne idu na površinu (apply_za_pregled.go). Kad zapne sama baza, staje i
// čekaju svi. Račun kojem je uprava istekla, a nije usklađen, čeka: što na njega u
// međuvremenu stigne gleda se uz usklađivanje (racunPrije.odbijZastarjele).
func OdbijZastarjele(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis PotpisMreze, paket []ledger.Version) error {
	if !drziKljuc(potpis) {
		return nil
	}
	racuni, stiglo := racuniPaketa(paket)
	var greske error
	for _, id := range racuni {
		err := odbijZastarjeleRacuna(ctx, baza, rec, potpis, id, stiglo)
		greske = errors.Join(greske, uZapisu([2]string{EntityUsers, id}, err))
		if err != nil && greskaBaze(ctx, err) {
			break
		}
	}
	return greske
}

// racuniPaketa su računi čije su verzije u paketu, i oznake tih verzija
func racuniPaketa(paket []ledger.Version) (racuni, verzije []string) {
	for _, v := range paket {
		if v.Entity == EntityUsers {
			racuni, verzije = append(racuni, v.EntityID), append(verzije, v.VersionID)
		}
	}
	slices.Sort(racuni)
	return slices.Compact(racuni), verzije
}

// odbijZastarjeleRacuna je OdbijZastarjele za jedan račun; stiglo su oznake
// primljenih verzija. Uz njih se gledaju i one koje od prije čekaju usporedbu.
func odbijZastarjeleRacuna(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis PotpisMreze, id string, stiglo []string) error {
	return uJednojTransakciji(ctx, baza, func(tx *sql.Tx) error {
		cekaju, err := cekajuPregled(ctx, tx, id)
		if err != nil {
			return err
		}
		p, err := procitajRacunPrije(ctx, tx, id)
		if err != nil || p.istekla {
			return err
		}
		odbijene, err := pregledaj(ctx, tx, rec, potpis, id, uSkupu(slices.Concat(stiglo, cekaju)))
		if err == nil && odbijene {
			err = obnoviUSavepointu(ctx, tx, EntityUsers, id)
		}
		return err
	})
}

// odbijZastarjele je odbijVracene poslije usklađivanja računa, za sve njegove verzije:
// dok se račun nije dao uskladiti, one koje su stizale nitko nije pogledao
func (p racunPrije) odbijZastarjele(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	_, err := pregledaj(ctx, tx, rec, potpis, p.id, func(string) bool { return true })
	return err
}

// odbijVracene odbija zastarjele verzije računa id koje odabere gledaj, a uključenost
// ostaje kakva je bila; javlja je li ijedna odbijena
func odbijVracene(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, gledaj func(versionID string) bool) (bool, error) {
	s, odbijene, err := odbijStigle(ctx, tx, rec, potpis, id, gledaj)
	if err != nil || len(odbijene) == 0 {
		return false, err
	}
	return true, ostaviUkljucenost(ctx, tx, rec, potpis, id, s, odbijene)
}

// ostaviUkljucenost: kad je neka od odbijenih verzija mijenjala uključenost računa,
// upisuje i potpisuje verziju s onim što vrijedi (s); račun koji je koja od njih
// isključila ostaje isključen. Obrisan račun nema što zadržati.
func ostaviUkljucenost(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, s stanjePrava, odbijene []string) error {
	if !zivaPrava(s.prava) || !s.dirajuUkljucenost(odbijene) {
		return nil
	}
	prava := s.prava
	if s.trebaIskljuciti(odbijene) {
		prava = iskljucena(prava)
	}
	return ostaviPrava(ctx, tx, rec, potpis, id, s, prava)
}

// odbijStigle odbija zastarjele verzije računa (zastarjela) koje odabere gledaj i vraća stanje
// poslije toga i oznake odbijenih. Poslije svake se stanje računa iznova: iduća se
// može osloniti na odbijenu.
func odbijStigle(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, gledaj func(versionID string) bool) (stanjePrava, []string, error) {
	var odbijene []string
	for {
		s, _, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, id)
		i := slices.IndexFunc(s.verzije, func(i ishodVerzije) bool { return gledaj(i.v.VersionID) && s.zastarjela(i) })
		if err != nil || i < 0 {
			return s, odbijene, err
		}
		v := s.verzije[i].v
		if err := potpisiOdbijanje(ctx, tx, rec, potpis, v); err != nil {
			return s, odbijene, err
		}
		odbijene = append(odbijene, v.VersionID)
	}
}

// dirajuUkljucenost: neka od odbijenih verzija uključivala je ili isključivala račun
func (s stanjePrava) dirajuUkljucenost(odbijene []string) bool {
	return slices.ContainsFunc(s.verzije, func(i ishodVerzije) bool {
		return slices.Contains(odbijene, i.v.VersionID) &&
			citajPrava[pravaRacuna](i.prije).Aktivan != citajPrava[pravaRacuna](i.prava).Aktivan
	})
}

// zastarjela: verzija je bez odluke prošla poslije zadnje potpisane odluke o računu, a
// vraća lozinku koje više nema (odbacena) ili uključuje račun koji je ta odluka
// isključila (protivnaIskljucenju). Od verzije koja čeka potpis ovog računala vrijedi samo
// ono što je sama promijenila, pa se gledaju prava iz potpisa.
func (s stanjePrava) zastarjela(i ishodVerzije) bool {
	if i.stanje != "" || i.v.VersionID <= s.tocka {
		return false
	}
	prije, prava := citajPrava[pravaRacuna](i.prije), citajPrava[pravaRacuna](cmp.Or(i.uzPotpis, i.prava))
	return prava.Lozinka != prije.Lozinka && s.odbacena(prava.Lozinka, i.v.VersionID) ||
		prava.Aktivan && !prije.Aktivan && s.protivnaIskljucenju(i.v)
}

// protivnaIskljucenju: zadnja potpisana odluka ostavila je račun isključen i otad ga
// nitko nije uključio, a tko je verziju napisao za tu odluku nije znao
func (s stanjePrava) protivnaIskljucenju(v ledger.Version) bool {
	return !s.znaZaOdluku(v) && !slices.ContainsFunc(s.verzije, func(i ishodVerzije) bool {
		return i.v.VersionID > s.tocka && i.v.VersionID <= v.VersionID && citajPrava[pravaRacuna](i.prije).Aktivan
	})
}

// odbacena: lozinka je na računu bila prije zadnje potpisane odluke, a s njom nije
// ostala, ili ju je donijela ranija verzija koja je odbijena. Svaka nova lozinka ima
// drugi sažetak, i kad je riječ ista, pa isti sažetak znači staru.
func (s stanjePrava) odbacena(lozinka, versionID string) bool {
	return lozinka != s.uzOdluku().Lozinka && slices.ContainsFunc(s.verzije, func(i ishodVerzije) bool {
		if i.v.VersionID >= versionID || citajPrava[pravaRacuna](i.prava).Lozinka != lozinka {
			return false
		}
		return i.v.VersionID < s.tocka || i.stanje == PravaOdbijeno && citajPrava[pravaRacuna](i.prije).Lozinka != lozinka
	})
}

// uzOdluku su prava koja su vrijedila odmah poslije zadnje potpisane odluke
func (s stanjePrava) uzOdluku() pravaRacuna {
	prava := s.prava
	if i := slices.IndexFunc(s.verzije, func(i ishodVerzije) bool { return i.v.VersionID > s.tocka }); i >= 0 {
		prava = s.verzije[i].prije
	}
	return citajPrava[pravaRacuna](prava)
}

// znaZaOdluku: verzija je napisana na računalu koje je znalo za zadnju potpisanu
// odluku o računu, ili ga je ondje isključenog vidjelo: do odluke ili do verzije s
// isključenim računom dolazi se od prethodnice do prethodnice. Kad koje od njih u
// knjizi nema, ne zna se, pa se uzima da nije znalo.
func (s stanjePrava) znaZaOdluku(v ledger.Version) bool {
	prethodna := v.Supersedes
	for prethodna > s.tocka && s.tocka != "" {
		p, prava, ima := s.karika(prethodna)
		if !ima || p.Supersedes >= prethodna {
			return false
		}
		if !citajPrava[pravaRacuna](prava).Aktivan {
			return true
		}
		prethodna = p.Supersedes
	}
	return s.tocka == "" || prethodna == s.tocka
}

// karika je verzija versionID i prava u njoj, i kad je to prijava sa starim
// podacima; false kad je u knjizi nema
func (s stanjePrava) karika(versionID string) (ledger.Version, string, bool) {
	if i, ima := s.ishod(versionID); ima {
		return i.v, i.prava, true
	}
	j := slices.IndexFunc(s.zastarjele, func(v ledger.Version) bool { return v.VersionID == versionID })
	if j < 0 {
		return ledger.Version{}, "", false
	}
	prava, _ := pravaVerzijeRacuna(s.zastarjele[j]) // bez vremena izmjene ne bi bila zastarjela, pa se da pročitati
	return s.zastarjele[j], prava, true
}
