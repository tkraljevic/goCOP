package repository

// Računi i dužnosti kojima se neko vrijeme ne da pročitati (Odluke
// (23. 12. 2026.)). Za ostale zapise takva verzija ne odlučuje ni o čemu
// (istaOznaka). Računu i dužnosti bi to vratilo ranija prava: isključen račun
// opet bi radio, a stara lozinka opet vrijedila. Zato o njima odlučuje zadnja
// živa verzija i kad joj se ne da pročitati samo vrijeme:
//
//   - vrijeme se uzima iz oznake te verzije, pa je isto na svakom računalu;
//   - dužnost s nečitljivim istekom je istekla (istekPoOznaci);
//   - verzija prolazi istu ogradu kao svaka druga, a otisak za potpisanu
//     odluku računa se iz sadržaja kakav je u knjizi.
//
// Spomenik s nečitljivim vremenom ni ovdje ne odlučuje.

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// nosiPrava: entitet je račun ili dužnost, pa o njemu odlučuje i verzija s
// nečitljivim vremenom
func nosiPrava(entitet string) bool {
	_, ima := ogradePrava[entitet]
	return ima
}

// uvjetPovrsine je uvjet za retke knjige (nadimak s točkom ili prazno) iz
// kojih se slaže površina entiteta: ledger.UvjetVremena, a za račune i
// dužnosti i žive verzije s nečitljivim vremenom nastanka
func uvjetPovrsine(entitet, nadimak string) string {
	uvjet := ledger.UvjetVremena(nadimak + "created_at")
	if nosiPrava(entitet) {
		return `(` + nadimak + `archived = 0 OR ` + uvjet + `)`
	}
	return uvjet
}

// ideNaPovrsinu javlja odlučuje li verzija pročitana uz uvjetPovrsine o
// površini: istaOznaka, a za račune i dužnosti bez obzira na vremena
func ideNaPovrsinu(v ledger.Version) bool {
	if !nosiPrava(v.Entity) {
		return istaOznaka(v)
	}
	s, provjerava := oznakaZaProvjeru(v)
	if provjerava && s.oznaka != v.EntityID {
		zabiljeziDruguOznaku(v, s.oznaka)
		return false
	}
	return true
}

// bezVremena je vrijeme umjesto onoga koje se ne da saznati ni iz oznake
var bezVremena = time.Unix(0, 0).UTC()

// vrijemeIzOznake je trenutak iz oznake verzije; oznaka bez vremena ili s
// vremenom koje knjiga danas ne bi primila (NajviseUnaprijed) daje bezVremena
func vrijemeIzOznake(versionID string) time.Time {
	t, ima := ledger.VrijemeOznake(versionID)
	if !ima || t.After(ledger.Sada().Add(ledger.NajviseUnaprijed)) {
		return bezVremena
	}
	return t
}

// istekPoOznaci je istek dužnosti kojoj se istek u verziji versionID ne da
// pročitati. Pomak unatrag pokriva sat koji ide naprijed koliko knjiga
// dopušta, pa je takva dužnost istekla čim verzija stigne, i isti je na
// svakom računalu: da nije, računala bi dužnosti koja o njoj ovisi jedno
// drugom stalno upisivala svoj istek.
func istekPoOznaci(versionID string) time.Time {
	return vrijemeIzOznake(versionID).Add(-ledger.NajviseUnaprijed - time.Minute)
}

// necitljivoVrijeme: vrijeme postoji, a ne da se zapisati ni pročitati
func necitljivoVrijeme(t *time.Time) bool { return t != nil && !ledger.IspravnoVrijeme(*t) }

// necitljivIstek: istek ili zadani dan dužnosti ne da se pročitati
func necitljivIstek(d models.Duty) bool {
	return necitljivoVrijeme(d.ExpiresAt) || necitljivoVrijeme(d.Rok)
}

// istekniDuznost upisuje dužnosti istek u oba polja: privremenoj se istek
// računa i iz zadanog dana, pa bi je dan koji je ostao vratio na snagu
func istekniDuznost(d *models.Duty, istek time.Time) { d.ExpiresAt, d.Rok = &istek, &istek }

// popraviVremenaDuznosti zamjenjuje nečitljiva vremena u dužnosti iz verzije
// versionID; javlja je li bilo što zamijenjeno
func popraviVremenaDuznosti(d *models.Duty, versionID string) bool {
	los := necitljivIstek(*d)
	if los {
		istekniDuznost(d, istekPoOznaci(versionID))
	}
	return zamijeniNecitljiva(versionID, &d.CreatedAt) || los
}

// popraviVremenaRacuna zamjenjuje nečitljiva vremena u računu iz verzije
// versionID; javlja je li bilo što zamijenjeno
func popraviVremenaRacuna(uv *userVersion, versionID string) bool {
	vremena := []*time.Time{&uv.CreatedAt, &uv.UpdatedAt, uv.LastLoginAt, uv.PINAdresaPotvrdenaKad, uv.OdlazakDan}
	if uv.Izmjena != nil {
		vremena = append(vremena, &uv.Izmjena.Kad)
	}
	return zamijeniNecitljiva(versionID, vremena...)
}

// zamijeniNecitljiva svako nečitljivo vrijeme zamjenjuje onim iz oznake
func zamijeniNecitljiva(versionID string, vremena ...*time.Time) bool {
	los := false
	for _, t := range vremena {
		if necitljivoVrijeme(t) {
			*t, los = vrijemeIzOznake(versionID), true
		}
	}
	return los
}

// sIspravnimVremenima je verzija računa ili dužnosti s vremenima koja se daju
// zapisati, za površinu; ostale verzije vraća kakve jesu
func sIspravnimVremenima(v ledger.Version) (ledger.Version, error) {
	if necitljivoVrijeme(&v.CreatedAt) {
		v.CreatedAt = vrijemeIzOznake(v.VersionID)
	}
	if v.Archived {
		return v, nil
	}
	sadrzaj := popravljenSadrzaj(v)
	if sadrzaj == nil {
		return v, nil
	}
	v, _, err := sDrugimSadrzajem(v, sadrzaj)
	return v, err
}

// popravljenSadrzaj je račun ili dužnost iz verzije sa zamijenjenim
// nečitljivim vremenima; nil kad u verziji nema što zamijeniti
func popravljenSadrzaj(v ledger.Version) any {
	switch v.Entity {
	case EntityUsers:
		var uv userVersion
		if json.Unmarshal(v.Payload, &uv) == nil && popraviVremenaRacuna(&uv, v.VersionID) {
			return uv
		}
	case EntityDuties:
		var d models.Duty
		if json.Unmarshal(v.Payload, &d) == nil && popraviVremenaDuznosti(&d, v.VersionID) {
			return d
		}
	}
	return nil
}

// zadnjaPrava je zadnja verzija računa ili dužnosti iz knjige, spremna za
// usporedbu s površinom; false kad knjiga nema nijednu koja odlučuje. Zadnja
// se uzima i kad je primjenu pokrenula starija, pa je ishod isti kojim god
// redom verzije stignu.
func zadnjaPrava(ctx context.Context, tx *sql.Tx, entitet, id string) (ledger.Version, bool, error) {
	v, err := zadnjaIspravnaTx(ctx, tx, entitet, id)
	if err == nil {
		v, err = sIspravnimVremenima(v)
	}
	if err == nil && entitet == EntityDuties {
		v, err = uzIstekPopravkom(ctx, tx, v, v.VersionID)
	}
	return v, err == nil, bezVerzije(err)
}

// samoNecitljivi su računi i dužnosti kojima knjiga ima samo verzije s
// nečitljivim vremenom nastanka. LatestOf ih ne vraća, a na površinu idu, i
// na računalu koje ih još nema.
func samoNecitljivi(ctx context.Context, baza *sql.DB) ([]ledger.Version, error) {
	var out []ledger.Version
	err := citajRedove(ctx, baza, `SELECT entity, entity_id, MAX(version_id) FROM record_versions WHERE entity IN (?, ?)
		GROUP BY entity, entity_id HAVING SUM(`+ledger.UvjetVremena("created_at")+`) = 0`, []any{EntityUsers, EntityDuties}, func(rows *sql.Rows) error {
		var v ledger.Version
		err := rows.Scan(&v.Entity, &v.EntityID, &v.VersionID)
		out = append(out, v)
		return err
	})
	return out, err
}

// samoNecitljiveTx: knjiga ima živu verziju zapisa kojoj se neko vrijeme ne
// da pročitati, a nijednu ispravnu
func samoNecitljiveTx(ctx context.Context, tx *sql.Tx, entitet, id string) (bool, error) {
	ispravnih, necitljivih := 0, 0
	err := citajRedove(ctx, tx, `SELECT archived, payload, `+ledger.UvjetVremena("created_at")+` FROM record_versions
		WHERE entity = ? AND entity_id = ? AND `+uvjetPovrsine(entitet, ""), []any{entitet, id}, func(rows *sql.Rows) error {
		v := ledger.Version{Entity: entitet, EntityID: id}
		var nastala bool
		err := rows.Scan(&v.Archived, (*[]byte)(&v.Payload), &nastala)
		s, _ := oznakaZaProvjeru(v)
		switch {
		case err != nil || !ideNaPovrsinu(v):
		case nastala && s.vremena:
			ispravnih++
		default:
			necitljivih++
		}
		return err
	})
	return necitljivih > 0 && ispravnih == 0, err
}

// ---- dužnost koju je popravak zatekao s nečitljivim istekom ----

// zapamtiIstekPopravkom bilježi da je popravak dužnosti upisao istek jer se
// onaj iz verzije versionID ne da pročitati. Trag je samo na ovom računalu.
func zapamtiIstekPopravkom(ctx context.Context, tx *sql.Tx, id, versionID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO istek_popravkom (duznost, verzija) VALUES (?, ?)
		ON CONFLICT (duznost) DO UPDATE SET verzija = max(verzija, excluded.verzija)`, id, versionID)
	return err
}

// tragIsteka je verzija zbog koje je popravak dužnosti upisao istek; prazna
// kad traga nema
func tragIsteka(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var verzija string
	err := tx.QueryRowContext(ctx, `SELECT verzija FROM istek_popravkom WHERE duznost = ?`, id).Scan(&verzija)
	return verzija, bezRetka(err)
}

// uzIstekPopravkom ostavlja isteklom dužnost koju je popravak zatekao s
// nečitljivim istekom, kad prava u verziji v potječu iz verzije (izvor)
// starije od one s tim istekom. Tako je i kad te verzije više nema u knjizi.
// Prestaje s novijom verzijom i s potpisanom odlukom o onoj s tim istekom
// (uzTragIsteka). Opozvana dužnost ostaje opozvana.
func uzIstekPopravkom(ctx context.Context, tx *sql.Tx, v ledger.Version, izvor string) (ledger.Version, error) {
	trag, err := tragIsteka(ctx, tx, v.EntityID)
	if err != nil || v.Archived || izvor >= trag {
		return v, err
	}
	var d models.Duty
	opozvana, err := opozvanaNaPovrsini(ctx, tx, v.EntityID)
	if err != nil || json.Unmarshal(v.Payload, &d) != nil {
		return v, err
	}
	istekniDuznost(&d, istekPoOznaci(trag))
	d.IsActive = d.IsActive && !opozvana
	v, _, err = sDrugimSadrzajem(v, d)
	return v, err
}

// opozvanaNaPovrsini: dužnost je na površini ovog računala opozvana
func opozvanaNaPovrsini(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	cur, err := duznostSPovrsine(ctx, tx, id)
	return cur != nil && !cur.IsActive, err
}

// istekaoPoTragu: dužnost s površine nije opozvana, a nosi istek koji je
// upisao popravak. Opozvanoj je prestanak odredio čovjek, pa se potvrđuje.
func istekaoPoTragu(prava, trag string) bool {
	d := duznostIzPrava(prava)
	return trag != "" && d != nil && d.IsActive && d.ExpiresAt != nil && d.ExpiresAt.Unix() == istekPoOznaci(trag).Unix()
}

// polazistePrijeIsteka je zadnja živa verzija dužnosti s čitljivim istekom
// starija od verzije trag, s njezinim pravima; nil kad je nema. Tako ostala
// računala do potvrde zadrže prava koja su imala, a ne istek koji nitko nije
// potvrdio.
func polazistePrijeIsteka(verzije []ledger.Version, trag string) (*ledger.Version, string) {
	for j := len(verzije) - 1; j >= 0; j-- {
		v := verzije[j]
		var d models.Duty
		if v.VersionID < trag && !v.Archived && json.Unmarshal(v.Payload, &d) == nil && !necitljivIstek(d) {
			return &v, pravaDuznosti(d)
		}
	}
	return nil, ""
}
