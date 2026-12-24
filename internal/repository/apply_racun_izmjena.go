package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"gocop/internal/ledger"
)

// Prva prijava u danu piše cijeli račun kakav je na tom računalu, pa i kad
// ondje novija izmjena još nije stigla. Zato o računu ne odlučuje zadnja
// verzija po oznaci, nego zadnja prava izmjena: updated_at mijenja svaka
// izmjena računa, a prijava nikad. Živa verzija starijeg vremena izmjene od
// neke prije nje je zastarjela: od nje vrijedi samo zadnja prijava. Brisanje
// se ne preskače i ne mijenja to vrijeme.
//
// O računu tako odlučuje kasnija po oznaci od dviju verzija: živa s
// najkasnijim vremenom izmjene (od više istih zadnja) i zadnji spomenik. Ishod
// zato ovisi samo o skupu verzija. Sažimanje zadrži te dvije i one po kojima
// se zastarjela prijava prepozna i kad stigne poslije njega
// (verzijeRacunaZaCuvanje).

// izmjenaVrijediOd je trenutak od kojeg pravilo vrijedi: verzija napisana
// prije njega odlučuje po oznaci, kao prije. Nulto vrijeme znači da vrijedi i
// za sve stare verzije, pa prvo pokretanje vrati izmjene koje je prijava
// pregazila (ObnoviRacunePrviPut). Mora biti isto na svim računalima.
var izmjenaVrijediOd time.Time

// vrijemeIzmjene je vrijeme zadnje prave izmjene računa u verziji, najviše
// vrijeme iz njezine oznake: verzija s vremenom iz budućnosti inače bi
// zaustavila sve kasnije izmjene. Kad se vrijeme izmjene ne da pročitati ili
// je prije početka računanja vremena (godina 1), vrijedi vrijeme oznake.
func vrijemeIzmjene(v ledger.Version) time.Time {
	oznaka, _ := ledger.VrijemeOznake(v.VersionID)
	var p struct {
		UpdatedAt time.Time `json:"updated_at"`
	}
	err := json.Unmarshal(v.Payload, &p)
	izmjena := p.UpdatedAt.Truncate(time.Millisecond) // kao u oznaci
	if err != nil || !izmjena.After(time.Time{}) || izmjena.After(oznaka) || oznaka.Before(izmjenaVrijediOd) {
		return oznaka
	}
	return izmjena
}

// zastarjela je verzija računa koja ne odlučuje i verzija zbog koje je tako
type zastarjela struct {
	v, zbog ledger.Version
}

// poIzmjeni dijeli verzije računa (redom oznaka) na one koje vrijede i
// zastarjele. Prva živa i svaki spomenik vrijede uvijek, pa od barem jedne
// verzije barem jedna i vrijedi. Verzije drugih zapisa vrijede sve.
func poIzmjeni(entitet string, verzije []ledger.Version) (vrijede []ledger.Version, stare []zastarjela) {
	if entitet != EntityUsers {
		return verzije, nil
	}
	var zadnja time.Time
	var izmjena ledger.Version
	for _, v := range verzije {
		t := vrijemeIzmjene(v)
		switch {
		case v.Archived:
		case izmjena.VersionID != "" && t.Before(zadnja):
			stare = append(stare, zastarjela{v: v, zbog: izmjena})
			continue
		default:
			zadnja, izmjena = t, v
		}
		vrijede = append(vrijede, v)
	}
	return vrijede, stare
}

// vazeciRacun je verzija računa koja odlučuje, iz povijesti od najnovije
// prema najstarijoj; prazna kad je povijest prazna
func vazeciRacun(povijest []ledger.Version) ledger.Version {
	redom := slices.Clone(povijest)
	slices.Reverse(redom)
	vrijede, _ := poIzmjeni(EntityUsers, redom)
	if len(vrijede) == 0 {
		return ledger.Version{}
	}
	return vrijede[len(vrijede)-1]
}

// Nova verzija računa nastavlja se na onu koja odlučuje, a ne na zastarjelu
// prijavu iza nje: Događanja uspoređuju te dvije, a iz prethodne se prenose i
// polja novijeg programa.
func init() {
	ledger.PostaviPrethodnu(EntityUsers, func(povijest []ledger.Version) ledger.Version {
		return vazeciRacun(sIstomOznakom(povijest))
	})
}

// vazecaVerzija je verzija koja odlučuje o zapisu: za račun zadnja prava
// izmjena, a inače zadnja verzija u knjizi
func vazecaVerzija(ctx context.Context, rec *ledger.Recorder, entitet, id string) (*ledger.Version, error) {
	v, err := rec.Latest(ctx, entitet, id)
	if err != nil || entitet != EntityUsers {
		return v, err
	}
	odlucuje, _, err := izPovijesti(ctx, rec, *v, vazeciRacun)
	return &odlucuje, err
}

// zadnjaPrijava je vrijeme prijave iz verzije računa, najviše vrijeme iz njezine
// oznake: prijava s računala kojem sat žuri inače bi zauvijek ostala zadnja.
// Nulto je kad prijave nema.
func zadnjaPrijava(v ledger.Version) time.Time {
	var p struct {
		Prijava time.Time `json:"last_login_at"`
	}
	_ = json.Unmarshal(v.Payload, &p) // verzija koja se ne da pročitati nema prijavu
	if oznaka, _ := ledger.VrijemeOznake(v.VersionID); p.Prijava.Truncate(time.Millisecond).After(oznaka) {
		return oznaka
	}
	return p.Prijava
}

// najkasnijaPrijava je verzija s najkasnijom prijavom (od više istih
// zadnja); false kad prijave nema
func najkasnijaPrijava(verzije []ledger.Version) (ledger.Version, bool) {
	var out ledger.Version
	var kad time.Time
	for _, v := range verzije {
		if t := zadnjaPrijava(v); !t.IsZero() && !t.Before(kad) {
			out, kad = v, t
		}
	}
	return out, !kad.IsZero()
}

// vrijemeNoveIzmjene je updated_at nove izmjene računa: sada, ali uvijek
// poslije dosadašnjeg na površini. To vrijeme može biti ispred oznake verzije,
// npr. kad sat ovog računala kasni za primljenom izmjenom. Odlučuje najviše
// vrijeme oznake (vrijemeIzmjene), pa takva izmjena na površini stoji samo do
// sljedeće obnove, a poslije nje opet vrijedi primljena.
func vrijemeNoveIzmjene(ctx context.Context, tx *sql.Tx, id string) (time.Time, error) {
	var dosad time.Time
	err := tx.QueryRowContext(ctx, `SELECT updated_at FROM users WHERE id = ?`, id).Scan(&dosad)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil // da računa nema, javi izmjena
	}
	sad := time.Now().UTC()
	if prva := dosad.Add(time.Millisecond).UTC(); sad.Before(prva) {
		sad = prva
	}
	return sad, err
}

// verzijeRacunaZaCuvanje su verzije računa koje sažimanje ne smije obrisati,
// uz one koje čuva i inače: zadnja prava izmjena, zadnji spomenik, najkasnija
// prijava, sama izmjena kad su je poslije ponovile prijave, izmjena zbog koje
// je neka verzija zastarjela i svaka izmjena prava s potpisanom potvrdom. Bez
// njih bi zastarjela prijava, i ona koja stigne tek poslije sažimanja, opet
// izgledala kao izmjena.
func verzijeRacunaZaCuvanje(ctx context.Context, tx *sql.Tx) ([]string, error) {
	racuni, err := idsOf(ctx, tx, `SELECT entity_id FROM record_versions WHERE entity = ? GROUP BY entity_id HAVING COUNT(*) > 1`, EntityUsers)
	var out []string
	for _, id := range racuni {
		var verzije []ledger.Version
		if err == nil {
			verzije, err = sveVerzijeTx(ctx, tx, EntityUsers, id)
		}
		out = append(out, zaCuvanje(verzije)...)
		var odluke odlukeZapisa
		if err == nil {
			odluke, _, err = odlukeZaStanje(ctx, tx, EntityUsers, id)
		}
		for potvrdjena := range odluke.potvrde {
			out = append(out, potvrdjena)
		}
	}
	return out, err
}

// zaCuvanje su oznake verzija jednog računa za verzijeRacunaZaCuvanje
func zaCuvanje(verzije []ledger.Version) []string {
	var out []string
	vrijede, stare := poIzmjeni(EntityUsers, verzije)
	for _, brisanje := range []bool{false, true} {
		zadnja := ""
		for _, v := range vrijede {
			if v.Archived == brisanje {
				zadnja = v.VersionID
			}
		}
		out = append(out, zadnja)
	}
	for _, z := range stare {
		out = append(out, z.zbog.VersionID)
	}
	out = append(out, prvaZadnjeIzmjene(vrijede))
	prijava, _ := najkasnijaPrijava(verzije)
	return append(out, prijava.VersionID)
}

// prvaZadnjeIzmjene je oznaka prve od živih verzija s najkasnijim vremenom
// izmjene. To je sama izmjena, a ostale su prijave koje je ponavljaju. Kad
// poslije sažimanja stigne izmjena nastala između njih, ona ih učini
// zastarjelima, pa bez prve od računa ne bi ostalo ništa što vrijedi.
func prvaZadnjeIzmjene(vrijede []ledger.Version) string {
	prva := ""
	var kad time.Time
	for _, v := range vrijede {
		if v.Archived {
			continue
		}
		if t := vrijemeIzmjene(v); prva == "" || t.After(kad) {
			prva, kad = v.VersionID, t
		}
	}
	return prva
}
