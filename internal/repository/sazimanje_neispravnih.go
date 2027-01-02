package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Sažimanje i verzije koje ne idu na površinu. Na površini stoji zadnja
// ispravna verzija zapisa (ideNaPovrsinu), a sažimanje bi je obrisalo kad je
// iza nje neispravna: u knjizi bi ostala samo neispravna, pa novi čvor zapis
// ne bi imao. Isto vrijedi za akt, dnevnik i druge zapise kojima površina
// ovisi i o starijim verzijama (pravilaSazimanja): neispravna bi zauzela
// mjesto zadnje verzije koju pravilo čuva. Povijest takvog zapisa zato
// ostaje cijela.

// verzijeZaProvjeruUpit čita verzije o kojima ovisi smije li se zapis
// sažeti: za entitete iz pravilaSazimanja sve, a za ostale zadnju i zadnju
// koju bi razmjena danas primila. Sažimanje čuva obje, a kad je zadnja iz
// budućnosti, poslije njezina brisanja ostaje samo druga. Zapis s jednom
// verzijom izostaje, jer mu sažimanje nema što obrisati.
const verzijeZaProvjeruUpit = `SELECT v.entity, v.entity_id, v.version_id, COALESCE(v.supersedes, ''), v.node_id, v.archived, v.payload
	FROM (SELECT entity, entity_id FROM record_versions GROUP BY entity, entity_id HAVING COUNT(*) > 1) z
	JOIN record_versions v ON v.entity = z.entity AND v.entity_id = z.entity_id
	WHERE v.entity IN (`

// zapisiSNeispravnima su oznake zapisa koji zbog verzija koje ne idu na
// površinu ostaju u knjizi cijeli
func zapisiSNeispravnima(ctx context.Context, q citacRedaka) ([]string, error) {
	var sPravilom []string
	for _, p := range pravilaSazimanja {
		sPravilom = append(sPravilom, p.Entity)
	}
	zadnja := `(SELECT c.version_id FROM record_versions c
			WHERE c.entity = z.entity AND c.entity_id = z.entity_id AND ` + ledger.UvjetVremena("c.created_at")
	const redom = ` ORDER BY c.version_id DESC LIMIT 1)`
	oblik, najvisa := ledger.OznakeGranice(time.Now())
	rows, err := q.QueryContext(ctx, verzijeZaProvjeruUpit+popisSQL(sPravilom)+`) OR v.version_id = `+zadnja+redom+`
		OR v.version_id = `+zadnja+` AND c.version_id GLOB ? AND c.version_id <= ?
			AND instr(c.node_id, '|') = 0 AND instr(c.channel, '|') = 0`+redom, oblik, najvisa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	oznake := map[string]bool{}
	ocitanja := pracenjeOcitanja{bezOdluke: map[string]string{}, zaProvjeru: map[string]bool{}}
	for err == nil && rows.Next() {
		var v ledger.Version
		var sadrzaj string
		err = rows.Scan(&v.Entity, &v.EntityID, &v.VersionID, &v.Supersedes, &v.NodeID, &v.Archived, &sadrzaj)
		v.Payload = json.RawMessage(sadrzaj)
		if err == nil {
			provjeriVerzijuZaSazimanje(v, oznake, &ocitanja)
		}
	}
	if err == nil {
		err = errors.Join(rows.Err(), ocitanja.dodajZaCuvanje(ctx, q, oznake))
	}
	return slices.Collect(maps.Keys(oznake)), err
}

// provjeriVerzijuZaSazimanje bilježi neispravnu verziju u oznake, a ispravnu
// verziju očitanja predaje praćenju radi zaštite pri sažimanju.
func provjeriVerzijuZaSazimanje(v ledger.Version, oznake map[string]bool, ocitanja *pracenjeOcitanja) {
	if !ispravnaZaPovrsinu(v) {
		oznake[v.EntityID] = true
		return
	}
	ocitanja.zabiljezi(v)
}

// imaIspravnu javlja ima li među verzijama u knjizi koje ispunjavaju uvjet
// ijedna koja ide na površinu (ispravnaZaPovrsinu)
func imaIspravnu(ctx context.Context, q citacRedaka, uvjet string, args ...any) (ima bool, err error) {
	err = citajRedove(ctx, q, `SELECT entity, entity_id, version_id, node_id, archived, payload FROM record_versions
		WHERE `+uvjet+` AND `+ledger.UvjetVremena("created_at"), args, func(rows *sql.Rows) error {
		var v ledger.Version
		var sadrzaj string
		err := rows.Scan(&v.Entity, &v.EntityID, &v.VersionID, &v.NodeID, &v.Archived, &sadrzaj)
		v.Payload = json.RawMessage(sadrzaj)
		ima = ima || err == nil && ispravnaZaPovrsinu(v)
		return err
	})
	return ima, err
}

// ZadnjaZaPovrsinu javlja je li v zadnja verzija svog zapisa koja ide na
// površinu. Bez nje novi čvor zapis ne bi imao, i kad iza nje stoji verzija
// koja na površinu ne ide.
func ZadnjaZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (bool, error) {
	povijest, err := rec.History(ctx, v.Entity, v.EntityID)
	i := slices.IndexFunc(povijest, ispravnaZaPovrsinu)
	return err == nil && i >= 0 && povijest[i].VersionID == v.VersionID, err
}

// ispravnaZaPovrsinu je ideNaPovrsinu i za dnevni list vodočuvara i njegove
// izvornike, čije se verzije inače provjeravaju pri slaganju iz povijesti
// (verzijeListaTx, verzijeIzvornikaTx)
func ispravnaZaPovrsinu(v ledger.Version) bool {
	switch {
	case v.Archived || !oznakeIzPovijesti[v.Entity]:
		return ideNaPovrsinu(v)
	case v.Entity == EntityVodocuvarski:
		var l models.VodocuvarskiList
		return json.Unmarshal(v.Payload, &l) == nil && vremenaIspravna(&l) && listPodOznakom(v.EntityID, l)
	}
	var iz models.IzvornikLista
	return json.Unmarshal(v.Payload, &iz) == nil && vremenaIspravna(&iz) && izvornikPodOznakom(v.EntityID, iz)
}
