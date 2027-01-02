package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Sažimanje knjige i dnevni list vodočuvara (Odluke (8. 10. 2026.),
// pitanje 7). Površina lista slaže se iz cijele povijesti zapisa
// (apply_vodocuvarski.go): predan list može biti stariji od nacrta s drugog
// čvora, a bilješka rukovoditelja može stajati samo na starijoj verziji.
// Sažimanje briše starije verzije, pa bi obnova površine iz knjige nakon
// njega vratila nacrt preko predanog lista ili izgubila bilješku. Zato se
// prije sažimanja svaki takav list upisuje u knjigu kakav vrijedi, kao nova
// verzija: ona je zadnja i nosi sve, pa sažimanje više ništa ne gubi.

// SazmiKnjigu sažima knjigu u tri koraka kako brava upisa ne bi bila
// zaključana tijekom cijelog sažimanja: prvo u kratkoj transakciji upisuje
// listove vodočuvara složene iz povijesti (UpisiSlozeneListove), zatim u
// transakciji samo za čitanje slaže popis verzija za brisanje
// (PopisSazimljivih), a potom ih briše u kratkim transakcijama po 5.000
// (ObrisiVerzijeUPaketima). Verzija koja stigne nakon slaganja popisa ne može
// ući u već složen popis, a list koji se promijeni između prvog i drugog
// koraka ostaje cijeli u knjizi. Prekid na pola ostavlja ispravnu knjigu.
func SazmiKnjigu(ctx context.Context, db *sql.DB, rec *ledger.Recorder, olderThan time.Time) (int64, error) {
	r := NewVodocuvarRepository(db, rec)
	if _, err := r.UpisiSlozeneListove(ctx); err != nil {
		return 0, fmt.Errorf("dnevni listovi vodočuvara prije sažimanja: %w", err)
	}
	ids, err := popisZaSazimanje(ctx, db, rec, olderThan)
	if err != nil {
		return 0, err
	}
	return rec.ObrisiVerzijeUPaketima(ctx, ids)
}

// popisZaSazimanje u jednoj transakciji samo za čitanje slaže popis oznaka
// verzija koje SazmiKnjigu smije obrisati. Svaki list vodočuvara kojem je u
// međuvremenu stigla verzija koja traži složeni upis ostaje cijeli u knjizi.
func popisZaSazimanje(ctx context.Context, db *sql.DB, rec *ledger.Recorder, olderThan time.Time) ([]string, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("dnevni listovi vodočuvara prije sažimanja: %w", err)
	}
	defer tx.Rollback()
	cuvaj, err := cuvajListoveTx(ctx, tx, rec)
	if err != nil {
		return nil, fmt.Errorf("dnevni listovi vodočuvara prije sažimanja: %w", err)
	}
	neispravni, err := zapisiSNeispravnima(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("neispravne verzije prije sažimanja: %w", err)
	}
	return rec.PopisSazimljivih(ctx, tx, olderThan, append(cuvaj, neispravni...), pravilaSazimanja...)
}

// cuvajListoveTx vraća oznake zapisa listova vodočuvara koje sažimanje u
// čitanju mora ostaviti cijelima: sve iz listoviZaSazimanje i one koji bi
// nakon istodobnog prijema trebali novi složeni upis.
func cuvajListoveTx(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder) ([]string, error) {
	nepregledani, err := nepregledaniListova(ctx, tx, rec)
	if err != nil {
		return nil, err
	}
	listovi, cuvaj, err := listoviZaSazimanje(ctx, tx, nepregledani)
	for _, l := range listovi {
		cuvaj = append(cuvaj, l.ID)
	}
	return cuvaj, err
}

// UpisiSlozeneListove upisuje kao novu verziju svaki dnevni list vodočuvara
// čija se površina, složena iz povijesti, razlikuje od zadnje verzije u
// knjizi; vraća koliko ih je upisano. Takav može biti svaki list s više
// verzija: i list jednog čvora, kad mu je sat neko vrijeme bio naprijed.
func (r *VodocuvarRepository) UpisiSlozeneListove(ctx context.Context) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n, _, err := r.pripremiSazimanjeTx(ctx, tx)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// pripremiSazimanjeTx čita i upisuje složene listove unutar zadane transakcije
// te vraća njihov broj i oznake zapisa koje sažimanje ne smije dirati.
func (r *VodocuvarRepository) pripremiSazimanjeTx(ctx context.Context, tx *sql.Tx) (int, []string, error) {
	nepregledani, err := nepregledaniListova(ctx, tx, r.rec)
	if err != nil {
		return 0, nil, err
	}
	listovi, cuvaj, err := listoviZaSazimanje(ctx, tx, nepregledani)
	if err == nil {
		err = r.upisiListove(ctx, tx, listovi)
	}
	return len(listovi), cuvaj, err
}

// ZaSazimanje broji verzije koje bi SazmiKnjigu obrisala, za pregled prije
// radnje. Broji se samo čitanjem. Tek kad bi sažimanje prije brisanja upisalo
// složene listove vodočuvara, i ovdje se upišu, da se zna što bi poslije njih
// bilo višak, a na kraju se sve poništi.
func ZaSazimanje(ctx context.Context, db *sql.DB, rec *ledger.Recorder, olderThan time.Time) (int, error) {
	nepregledani, err := nepregledaniListova(ctx, db, rec)
	if err != nil {
		return 0, err
	}
	r := NewVodocuvarRepository(db, rec)
	n, listova, err := r.brojZaSazimanje(ctx, olderThan, nepregledani, true)
	if err == nil && listova > 0 {
		n, _, err = r.brojZaSazimanje(ctx, olderThan, nepregledani, false)
	}
	return n, err
}

// brojZaSazimanje vraća broj verzija za ZaSazimanje i broj listova koje bi
// sažimanje upisalo; uz samoCitanje ih ne upiše, pa broj uz njih ne vrijedi
func (r *VodocuvarRepository) brojZaSazimanje(ctx context.Context, olderThan time.Time, nepregledani map[string][]ledger.Version, samoCitanje bool) (int, int, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: samoCitanje})
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	listovi, cuvaj, err := listoviZaSazimanje(ctx, tx, nepregledani)
	if samoCitanje && len(listovi) > 0 || err != nil {
		return 0, len(listovi), err
	}
	if err := r.upisiListove(ctx, tx, listovi); err != nil {
		return 0, 0, err
	}
	neispravni, err := zapisiSNeispravnima(ctx, tx)
	if err != nil {
		return 0, 0, err
	}
	n, err := r.rec.CompactableIn(ctx, tx, olderThan, append(cuvaj, neispravni...), pravilaSazimanja...)
	return n, len(listovi), err
}

// listoviZaSazimanje su listovi koje prije sažimanja treba upisati kakvi
// vrijede, i oznake zapisa koji moraju ostati cijeli, da ih sažimanje ne dira;
// uz zapis lista to je i zapis njegovih izvornika, koji ima istu oznaku
func listoviZaSazimanje(ctx context.Context, tx *sql.Tx, nepregledani map[string][]ledger.Version) (listovi []*models.VodocuvarskiList, cuvaj []string, err error) {
	ids, err := idsOf(ctx, tx, `SELECT entity_id FROM record_versions WHERE entity = ?
		GROUP BY entity_id HAVING COUNT(*) > 1 ORDER BY entity_id`, EntityVodocuvarski)
	for _, id := range ids {
		upisati, cijeli, err := zapisListaZaSazimanje(ctx, tx, id, nepregledani[id])
		if err != nil {
			return nil, nil, err
		}
		if cijeli {
			cuvaj = append(cuvaj, id)
		}
		if upisati != nil {
			listovi = append(listovi, upisati)
		}
	}
	return listovi, cuvaj, err
}

func (r *VodocuvarRepository) upisiListove(ctx context.Context, tx *sql.Tx, listovi []*models.VodocuvarskiList) error {
	for _, l := range listovi {
		if err := r.upisiList(ctx, tx, l); err != nil {
			return err
		}
	}
	return nil
}

// zapisListaZaSazimanje je list kakav vrijedi kad ga prije sažimanja treba
// upisati, jer zadnja verzija nije takva, i javlja mora li zapis ostati
// cijeli: takav je zapis s dva potpisa, onaj koji se ne upisuje
// (ostajeKakavJest) i onaj kojem bi od verzija koje razmjena danas prima ostao
// drukčiji list (trebaPrimljive)
func zapisListaZaSazimanje(ctx context.Context, tx *sql.Tx, id string, ispravci []ledger.Version) (upisati *models.VodocuvarskiList, cijeli bool, err error) {
	s, treba, err := slozeniZaSazimanje(ctx, tx, id)
	if err != nil {
		return nil, false, err
	}
	ostaje, err := ostajeKakavJest(s, treba, ispravci)
	if err != nil {
		return nil, false, err
	}
	cijeli = ostaje || len(s.dvojnici) > 0 || trebaPrimljive(id, s.verzije)
	if ostaje || !treba {
		return nil, cijeli, nil
	}
	return s.glavni, cijeli, nil
}

// ostajeKakavJest javlja da se zapis lista ne smije ili ne može upisati kao
// nova verzija: ona bi ispravak koji nitko nije pregledao prikazala kao
// riješen (nestaloSLista), a iza verzije iz dalekog vremena ne bi bila
// zadnja, pa bi je svako sažimanje pisalo iznova
func ostajeKakavJest(s slozeniListovi, upisati bool, ispravci []ledger.Version) (bool, error) {
	if upisati && !ledger.StaneIza(s.verzije[len(s.verzije)-1].verzija) {
		return true, nil
	}
	return jeLiNestaloSLista(ispravci, s.glavni)
}

// trebaPrimljive javlja da se list složen iz verzija koje bi razmjena danas
// primila razlikuje od zadnje takve verzije, a zadnju u knjizi danas ne bi
// primila. Dok je tako, drugo računalo dobije samo te verzije, a kad se
// verzija iz budućnosti obriše, samo one i ostanu. Sažimanje bi od njih
// ostavilo zadnju, a predaja ili bilješka mogu stajati na starijoj.
func trebaPrimljive(id string, verzije []verzijaLista) bool {
	sada := time.Now()
	var primljive []verzijaLista
	for _, v := range verzije {
		if v.primljiva(id, sada) {
			primljive = append(primljive, v)
		}
	}
	if len(primljive) == 0 || verzije[len(verzije)-1].primljiva(id, sada) {
		return false
	}
	s := slozi(id, primljive)
	return len(s.dvojnici) > 0 || s.glavni != nil && !jednakZadnjoj(s.glavni, primljive[len(primljive)-1])
}

// primljiva javlja bi li razmjena danas primila ovu verziju lista id
// (ledger.ProvjeriPrimljenu). Vrijeme nastanka joj se da pročitati, jer
// druge u slaganje i ne ulaze (verzijeListaTx).
func (v verzijaLista) primljiva(id string, sada time.Time) bool {
	return ledger.ProvjeriPrimljenu(ledger.Version{VersionID: v.verzija, Entity: EntityVodocuvarski, EntityID: id,
		NodeID: v.cvor, Channel: v.kanal, CreatedAt: sada}, "", sada) == nil
}

// slozeniZaSazimanje slaže listove zapisa iz povijesti i javlja treba li
// glavni list upisati kao novu verziju: kad ga ima, a zadnja verzija u
// knjizi nije takva
func slozeniZaSazimanje(ctx context.Context, tx *sql.Tx, id string) (slozeniListovi, bool, error) {
	verzije, err := verzijeListaTx(ctx, tx, id)
	if err != nil {
		return slozeniListovi{}, false, err
	}
	s := slozi(id, verzije)
	return s, s.glavni != nil && !jednakZadnjoj(s.glavni, verzije[len(verzije)-1]), nil
}

// jednakZadnjoj javlja je li složen list ista verzija kao zadnja u knjizi;
// zadnja verzija koja je brisanje nije
func jednakZadnjoj(l *models.VodocuvarskiList, zadnja verzijaLista) bool {
	if zadnja.arhivirana {
		return false
	}
	a, _ := json.Marshal(l)
	b, _ := json.Marshal(zadnja.list)
	return bytes.Equal(a, b)
}
