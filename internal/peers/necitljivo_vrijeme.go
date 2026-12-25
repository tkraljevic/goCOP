package peers

// Verzije u knjizi s vremenom nastanka izvan godina od 1. do 9999. Razmjena
// ih više ne prima, ali knjiga ih može imati od prije. Redak ostaje kakav
// jest, a ponaša se kao odbijena verzija (ledger.UvjetVremena): ne šalje se,
// ne pomiče granicu, vidi se u zapisu odbijenog, a za njegovo mjesto u nizu
// ovo računalo drugima ne jamči.

import (
	"context"
	"errors"
	"log"

	"gocop/internal/ledger"
)

// necitljiveSQL su verzije s nečitljivim vremenom, uz najveću čitljivu
// verziju istog autora i kanala ispod svake i to je li oznaka takva da bi
// verzija bez toga ušla u granicu
var necitljiveSQL = `SELECT v.version_id, v.entity, v.node_id, v.channel,
	coalesce((SELECT max(z.version_id) FROM record_versions z WHERE z.node_id = v.node_id AND z.channel = v.channel
		AND z.version_id < v.version_id AND ` + ledger.UvjetVremena("z.created_at") + `), ''),
	v.version_id GLOB ? AND v.version_id <= ? AND instr(v.node_id, '|') = 0 AND instr(v.channel, '|') = 0
	FROM record_versions v WHERE NOT (` + ledger.UvjetVremena("v.created_at") + `) ORDER BY v.version_id`

// necitljiva je verzija iz upita necitljiveSQL
type necitljiva struct {
	id, entitet, autor, kanal, ispod string
	uredna                           bool
}

// necitljive su sve verzije u knjizi s nečitljivim vremenom, redom oznake
func (s *Service) necitljive(ctx context.Context) ([]necitljiva, error) {
	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	rows, err := s.db.QueryContext(ctx, necitljiveSQL, oblik, najvisa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []necitljiva
	for err == nil && rows.Next() {
		var n necitljiva
		err = rows.Scan(&n.id, &n.entitet, &n.autor, &n.kanal, &n.ispod, &n.uredna)
		out = append(out, n)
	}
	return out, errors.Join(err, rows.Err())
}

// PrebrojiNeispravne iznova prebroji verzije iz knjige koje se ne šalju
// drugima. Zove se kad ih čišćenje obriše: ploča i popis odbijenog inače bi
// ih pokazivali do ponovnog pokretanja. One koje su ostale, a ne smeta im
// vrijeme, ponovno zabilježi prva razmjena koja na njih naiđe.
func (s *Service) PrebrojiNeispravne(ctx context.Context) error {
	s.neispravne.Clear()
	return s.pripremiNecitljive(ctx)
}

// pripremiNecitljive prebroji verzije s nečitljivim vremenom, zapiše ih u
// dnevnik i za tuđe zapiše rupu od zadnje čitljive ispod njih. Prolazi
// cijelu knjigu, pa se zove samo pri pokretanju i nakon čišćenja knjige
// (PrebrojiNeispravne): nove takve ne ulaze.
func (s *Service) pripremiNecitljive(ctx context.Context) error {
	verzije, err := s.necitljive(ctx)
	if err != nil {
		return err
	}
	p := promjenaRupa{kljucevi: map[string]promjenaKljuca{}, ograda: s.ogradaSada()}
	for _, n := range verzije {
		if _, bilo := s.neispravne.LoadOrStore(n.id, struct{}{}); !bilo {
			log.Printf("razmjena: verzija %.80q (%.80q) u knjizi %v i ne šalje se drugim čvorovima", n.id, n.entitet, ledger.ErrVrijemeIzvan)
		}
		if n.uredna && n.autor != s.node.ID {
			k := ledger.FrontierKey(n.autor, n.kanal)
			p.kljucevi[k] = promjenaKljuca{odbijeno: p.kljucevi[k].odbijeno.uz(raspon{Od: n.ispod, Do: n.id})}
		}
	}
	s.necitljivih.Store(int64(len(verzije)))
	return s.rupePodBravom(ctx, p, promjenaKljuca.prosiri)
}
