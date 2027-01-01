package ledger

import (
	"context"
	"fmt"
	"time"
)

// Zadani zapisi su popisi koje nosi sam program: katalog sredstava,
// blagdani, koeficijenti. Svako računalo upiše ih pri prvom pokretanju, prije
// nego što uđe u mrežu, pa ih u mreži upiše svako novo. Oznake zapisa svuda
// su iste. Da novo računalo ne vrati na zadano ono što je u mreži netko
// promijenio, ugasio ili obrisao, verzija zadanog zapisa ne nosi današnje
// vrijeme nego davno: u poretku je ispred svake izmjene i svakog brisanja.

// krajZadanih je vrijeme iza kojeg nijedna zadana verzija ne stoji. Starije je
// od svega što je u goCOP ikad upisano.
var krajZadanih = time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)

// vrijemeZadanog je vrijeme u oznaci zadane verzije upisane u trenutku sada:
// onoliko prije krajZadanih koliko je sada poslije njega. Što je upis
// kasniji, oznaka je manja, pa od dva zadana zapisa ostaje onaj koji je
// upisan prije. Zadani popis se s izdanjem programa smije promijeniti, a
// novo računalo ne mijenja ni zadano koje mreža već ima. Sat koji pokazuje
// vrijeme prije krajZadanih ne daje oznaku iza njega.
func vrijemeZadanog(sada time.Time) time.Time {
	if sada.Before(krajZadanih) {
		return krajZadanih
	}
	return krajZadanih.Add(-sada.Sub(krajZadanih))
}

// RecordZadano upisuje zadani zapis u zajednički kanal i javlja je li ga
// upisao. Zapis koji knjiga već ima, i obrisan, ne upisuje: tada vrijedi ono
// što je u knjizi, pa ga pozivatelj ne stavlja ni na površinu.
//
// Samo za prvo pokretanje, dok s ovog računala još ništa nije otišlo. Druga
// računala poslije traže samo verzije iza zadnje koju od njega imaju
// (Frontier), a ova je ispred, pa do njih više ne bi stigla.
func (r *Recorder) RecordZadano(ctx context.Context, tx Execer, entity, entityID string, payload any) (bool, error) {
	var ima bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM record_versions WHERE entity = ? AND entity_id = ?)`,
		entity, entityID).Scan(&ima); err != nil {
		return false, fmt.Errorf("zadani zapis %s/%s: %w", entity, entityID, err)
	}
	if ima {
		return false, nil
	}
	_, err := r.write(ctx, tx, "", entity, entityID, payload, false, oznakaZa(vrijemeZadanog(Sada())), "")
	return err == nil, err
}
