package repository

// Uprava koja prestane sama, kad joj prođe rok. To nije izmjena ni na jednom
// računalu, pa je nema tko potpisati, a promjena koja je na računu čekala sad bi
// prošla bez ičije odluke. Da je čekala, na računalu s ključem mreže i dalje piše u
// popisu promjena (prava_na_potvrdi), dok se račun ponovno ne izračuna. Zato to
// računalo prije svakog takvog izračuna pogleda ima li na popisu promjena koje bi
// prošle samo zbog isteka, i s njima radi kao uz opoziv (UskladiIstekleUprave).
//
// Kad se uprava prije toga produlji ili ponovno dodijeli, promjena samo čeka dalje.
// Druga računala promjenu mogu primijeniti dok im ne stigne odbijanje s računala s
// ključem.

import (
	"cmp"
	"context"
	"database/sql"
	"slices"

	"gocop/internal/db"
	"gocop/internal/ledger"
)

// UskladiIstekleUprave na računalu s ključem mreže odbija ono što je čekalo na
// računima kojima je uprava istekla, a ne bi smjelo proći bez odluke. Zove se
// prije nego što se stanje računa ponovno računa iz knjige: pri pokretanju, prije
// primjene primljenog i u redovnom krugu privremenih dužnosti. Uz to dovrši i usporedbu
// primljenih izmjena s odlukama koja je ranije zapela (apply_za_pregled.go). Drugdje, i
// kad ništa ne čeka, ne radi ništa. Račun koji se ne da uskladiti ostalima ne smeta: javlja se
// uz NeuskladjeniRacuni, a obnova i primjena poslije toga moraju ga preskočiti
// (BezNeuskladjenih).
func UskladiIstekleUprave(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis PotpisMreze) error {
	if !drziKljuc(potpis) {
		return zaboraviZaPregled(ctx, baza)
	}
	racuni, err := sviKojiCekaju(ctx, baza)
	if err != nil || len(racuni) == 0 {
		return err
	}
	var preskoceni error
	err = uJednojTransakciji(ctx, baza, func(tx *sql.Tx) (err error) {
		preskoceni, err = odvojiPreskoceno(uskladiIstekle(ctx, tx, rec, potpis))
		return err
	})
	return cmp.Or(err, preskoceni)
}

// uJednojTransakciji izvodi f u jednoj transakciji i potvrđuje je kad f uspije
func uJednojTransakciji(ctx context.Context, baza *sql.DB, f func(*sql.Tx) error) error {
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// UskladiIstekle je UskladiIstekleUprave s potpisom ovog repozitorija
func (r *UserRepository) UskladiIstekle(ctx context.Context) error {
	return UskladiIstekleUprave(ctx, r.db, r.rec, r.potpis)
}

// sviKojiCekaju je racuniKojiCekaju poslije nadoknadiPregled
func sviKojiCekaju(ctx context.Context, baza *sql.DB) ([]string, error) {
	err := uJednojTransakciji(ctx, baza, func(tx *sql.Tx) error { return nadoknadiPregled(ctx, tx) })
	if err != nil {
		return nil, err
	}
	return racuniKojiCekaju(ctx, baza)
}

// racuniKojiCekaju su oznake računa na kojima po popisu nešto čeka odluku, ili im
// primljene izmjene čekaju usporedbu s odlukama
func racuniKojiCekaju(ctx context.Context, q db.Execer) ([]string, error) {
	return idsOf(ctx, q, `SELECT entity_id FROM prava_na_potvrdi WHERE entity = ? AND stanje = ?
		UNION SELECT racun FROM racuni_za_pregled ORDER BY 1`, EntityUsers, PravaCeka)
}

// uskladiIstekle je UskladiIstekleUprave u transakciji pozivatelja, svaki račun odvojeno
// (uskladiOdvojeno)
func uskladiIstekle(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	racuni, err := racuniKojiCekaju(ctx, tx)
	var neuskladjeni NeuskladjeniRacuni
	for _, id := range racuni {
		if err != nil {
			return err
		}
		var n *NeuskladjenRacun
		n, err = uskladiOdvojeno(ctx, tx, id, func() error { return uskladiIstekao(ctx, tx, rec, potpis, id) })
		neuskladjeni.dodaj(n)
	}
	return cmp.Or(err, neuskladjeni.greska())
}

// uskladiIstekao je uskladiIstekle za račun id
func uskladiIstekao(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string) error {
	p, err := procitajRacunPrije(ctx, tx, id)
	if err != nil {
		return err
	}
	if !p.istekla {
		return pregledajZaostale(ctx, tx, rec, potpis, id)
	}
	// potpis počinje novo razdoblje, kao u uskladiBezUprave, pa se odbija i poslije njega
	for _, korak := range []func(context.Context, *sql.Tx, *ledger.Recorder, PotpisMreze) error{
		p.uskladiBezUprave, p.potpisiProslu, p.odbijProsle, p.odbijZastarjele} {
		if err == nil {
			err = korak(ctx, tx, rec, potpis)
		}
	}
	if err == nil {
		err = obnoviUSavepointu(ctx, tx, EntityUsers, id)
	}
	return err
}

// potpisiProslu potpisuje zadnju promjenu koja je čekala, a istekom uprave smije
// proći: isključenje ili brisanje računa. Istek na drugim računalima ne pokreće
// ponovni izračun računa kao opoziv, pa bi ondje i dalje čekala, a račun bi ostao
// uključen do idućeg pokretanja programa.
func (p racunPrije) potpisiProslu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	s, _, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, p.id)
	for j := len(s.verzije) - 1; err == nil && j >= 0; j-- {
		if i := &s.verzije[j]; i.stanje == "" && slices.Contains(p.ceka, i.v.VersionID) {
			return vlastitaPrava{v: &i.v, prava: i.prava}.potpisiBezSata(ctx, tx, rec, potpis)
		}
	}
	return err
}

// uzIsteklu dopunjava račun koji po satu više nema upravu: kad na popisu čeka
// promjena koja bi sad prošla, uprava je istekla, a račun još nije usklađen. Do
// tada se s njim radi kao da upravu ima.
func (p racunPrije) uzIsteklu(ctx context.Context, tx *sql.Tx, s stanjePrava) (racunPrije, error) {
	cekale, err := idsOf(ctx, tx, `SELECT version_id FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ? AND stanje = ?`,
		EntityUsers, p.id, PravaCeka)
	cekale = slices.DeleteFunc(cekale, func(v string) bool {
		i, ima := s.ishod(v)
		return !ima || i.stanje != ""
	})
	if len(cekale) > 0 {
		p.uprava, p.istekla, p.ceka = true, true, append(p.ceka, cekale...)
	}
	return p, err
}
