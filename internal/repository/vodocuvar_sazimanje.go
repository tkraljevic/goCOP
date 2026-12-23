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

// SazmiKnjigu sažima knjigu (ledger.Recorder.CompactOsim) nakon što listove
// vodočuvara složene iz povijesti upiše kao nove verzije; uz to čuva i
// verzije koje traže pravilaSazimanja (ovjere akta). Zapis lista koji
// drži dva potpisa (isti list predan na dva čvora) ne sažima se: oba
// predana lista su potpisani dokumenti. Ne sažima se ni list s ispravkom
// koji se ne vidi dok ga administrator ne pregleda, ni zapis kojem bi
// neispravna verzija istisnula ispravnu (zapisiSNeispravnima). Kad upis ne
// uspije, knjiga se ne sažima.
func SazmiKnjigu(ctx context.Context, db *sql.DB, rec *ledger.Recorder, olderThan time.Time) (int64, error) {
	_, cuvaj, err := NewVodocuvarRepository(db, rec).pripremiSazimanje(ctx)
	if err != nil {
		return 0, fmt.Errorf("dnevni listovi vodočuvara prije sažimanja: %w", err)
	}
	neispravni, err := zapisiSNeispravnima(ctx, db)
	if err != nil {
		return 0, fmt.Errorf("neispravne verzije prije sažimanja: %w", err)
	}
	return rec.CompactOsim(ctx, olderThan, append(cuvaj, neispravni...), pravilaSazimanja...)
}

// UpisiSlozeneListove upisuje kao novu verziju svaki dnevni list vodočuvara
// čija se površina, složena iz povijesti, razlikuje od zadnje verzije u
// knjizi; vraća koliko ih je upisano. Takav može biti svaki list s više
// verzija: i list jednog čvora, kad mu je sat neko vrijeme bio naprijed.
func (r *VodocuvarRepository) UpisiSlozeneListove(ctx context.Context) (int, error) {
	n, _, err := r.pripremiSazimanje(ctx)
	return n, err
}

// pripremiSazimanje je UpisiSlozeneListove koji vraća i oznake zapisa koji
// moraju ostati cijeli, da ih sažimanje ne dira; uz zapis lista to je i zapis
// njegovih izvornika, koji ima istu oznaku.
func (r *VodocuvarRepository) pripremiSazimanje(ctx context.Context) (int, []string, error) {
	nepregledani, err := nepregledaniListova(ctx, r.rec)
	if err != nil {
		return 0, nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	ids, err := idsOf(ctx, tx, `SELECT entity_id FROM record_versions WHERE entity = ?
		GROUP BY entity_id HAVING COUNT(*) > 1 ORDER BY entity_id`, EntityVodocuvarski)
	if err != nil {
		return 0, nil, err
	}
	n := 0
	var cuvaj []string
	for _, id := range ids {
		upisan, cijeli, err := r.pripremiZapisLista(ctx, tx, id, nepregledani[id])
		if err != nil {
			return 0, nil, err
		}
		if cijeli {
			cuvaj = append(cuvaj, id)
		}
		if upisan {
			n++
		}
	}
	return n, cuvaj, tx.Commit()
}

// pripremiZapisLista upiše zapis lista kakav vrijedi, kad zadnja verzija nije
// takva, i javi je li ga upisao i mora li zapis ostati cijeli: takav je zapis
// s dva potpisa, onaj koji se ne upisuje (ostajeKakavJest) i onaj kojem bi
// od verzija koje razmjena danas prima ostao drukčiji list (trebaPrimljive)
func (r *VodocuvarRepository) pripremiZapisLista(ctx context.Context, tx *sql.Tx, id string, ispravci []ledger.Version) (upisan, cijeli bool, err error) {
	s, upisati, err := slozeniZaSazimanje(ctx, tx, id)
	if err != nil {
		return false, false, err
	}
	ostaje, err := ostajeKakavJest(s, upisati, ispravci)
	if err != nil {
		return false, false, err
	}
	cijeli = ostaje || len(s.dvojnici) > 0 || trebaPrimljive(id, s.verzije)
	if ostaje || !upisati {
		return false, cijeli, nil
	}
	return true, cijeli, r.upisiList(ctx, tx, s.glavni)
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
