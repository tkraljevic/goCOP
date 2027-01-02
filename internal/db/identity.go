package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	"gocop/internal/ledger"
)

// nsGoCOP je prostor imena za determinističke identifikatore seeda.
//
// Svaki čvor sam pokreće seed. Kad bi pritom izmišljao nove UUID-ove,
// Županja na jednom čvoru i Županja na drugom bile bi ISTA postaja s
// različitim identitetom, i prva sinkronizacija bi pukla na jedinstvenoj
// šifri. Zato identifikator seedanog zapisa slijedi iz onoga što ga
// stvarno određuje — šifre postaje, korisničkog imena — pa svaka kopija
// svijeta ima iste ključeve. Verzije koje kasnije nastaju vežu se na te
// ključeve i putuju bez sudara. Korisnik otvoren u programu dobije isti
// identifikator iz korisničkog imena (repository.CreateUser), pa ga
// pokretanje više ne mora prekodirati. Isto vrijedi za novu letvu
// (OznakaNoveLetve).
var nsGoCOP = uuid.NewSHA1(uuid.NameSpaceURL, []byte("https://github.com/tkraljevic/goCOP"))

// StableID vraća isti UUID za isti (vrsta, ključ) na svakom čvoru
func StableID(kind, key string) uuid.UUID {
	return uuid.NewSHA1(nsGoCOP, []byte(kind+":"+key))
}

const (
	upitPostojiLetva  = `SELECT EXISTS (SELECT 1 FROM stations WHERE id = ?)`
	upitPostojiObjekt = `SELECT EXISTS (SELECT 1 FROM structures WHERE id = ?)`
)

// OznakaNoveLetve je oznaka letve koja se upravo otvara: stalna oznaka iz
// šifre, ista na svakom računalu, pa je pokretanje programa ne prekodira.
// Kad stalnu oznaku drži druga letva (šifra joj je promijenjena, a program
// još nije ponovno pokrenut) ili je pod njom u knjizi povijest letve s drugom
// šifrom, nova letva dobiva nasumičnu oznaku: dvije letve pod istom oznakom
// pomiješale bi povijest.
func OznakaNoveLetve(ctx context.Context, q Execer, sifra string) (uuid.UUID, error) {
	return oznakaNovogZapisa(ctx, q, "station", "stations", upitPostojiLetva, sifra)
}

// OznakaNovogObjekta je oznaka objekta koji se upravo otvara: stalna oznaka iz
// šifre (StableID("structure", sifra)), ista na svakom računalu. Objekt bez
// šifre dobiva nasumičnu oznaku. Kad stalnu oznaku drži drugi objekt ili je pod
// njom u knjizi povijest objekta s drugom šifrom, novi objekt dobiva nasumičnu
// oznaku.
func OznakaNovogObjekta(ctx context.Context, q Execer, sifra string) (uuid.UUID, error) {
	return oznakaNovogZapisa(ctx, q, "structure", "structures", upitPostojiObjekt, sifra)
}

// oznakaNovogZapisa računa stalnu oznaku iz šifre kad je šifra zadana i
// oznaka ne pripada drugom zapisu; inače vraća novu nasumičnu oznaku.
func oznakaNovogZapisa(ctx context.Context, q Execer, vrsta, entitet, postojiSQL, sifra string) (uuid.UUID, error) {
	if strings.TrimSpace(sifra) == "" {
		return uuid.NewV7()
	}
	id := StableID(vrsta, sifra)
	zauzeta, err := oznakaZapisaZauzeta(ctx, q, entitet, postojiSQL, id.String(), sifra)
	if err != nil || !zauzeta {
		return id, err
	}
	return uuid.NewV7()
}

// oznakaZapisaZauzeta javlja pripada li oznaka drugom zapisu, a ne zapisu sa
// šifrom sifra: na površini je redak s tom oznakom ili zadnja verzija pod tom
// oznakom u knjizi nosi drugu šifru.
func oznakaZapisaZauzeta(ctx context.Context, q Execer, entitet, postojiSQL, oznaka, sifra string) (bool, error) {
	var ima bool
	if err := q.QueryRowContext(ctx, postojiSQL, oznaka).Scan(&ima); err != nil || ima {
		return ima, err
	}
	var sadrzaj string
	err := q.QueryRowContext(ctx, `SELECT payload FROM record_versions WHERE entity = ? AND entity_id = ?
		AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id DESC LIMIT 1`, entitet, oznaka).Scan(&sadrzaj)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var zapis struct {
		Code string `json:"code"`
	}
	if json.Unmarshal([]byte(sadrzaj), &zapis) != nil || zapis.Code == "" {
		return false, nil // sadržaj bez šifre ne kaže čija je oznaka
	}
	return zapis.Code != sifra, nil
}

// SifraVerzijeLetve je izraz za šifru letve iz sadržaja verzije u knjizi;
// NULL kad sadržaj nije JSON ili šifre nema. Kazalo idx_versions_sifra_letve
// vrijedi samo za upit koji ima baš ovaj izraz i entity = 'stations'.
const SifraVerzijeLetve = `CASE WHEN json_valid(payload) THEN json_extract(payload, '$.code') END`

// DnevnikVerzije je izraz za oznaku dnevnika iz sadržaja verzije upisa,
// lista ili dežurstva u knjizi; NULL kad sadržaj nije JSON ili oznake nema.
// Kazalo idx_versions_brisanja_dnevnika nosi isti izraz, pa upit po njemu ne
// čita sadržaj svih brisanja.
const DnevnikVerzije = `CASE WHEN json_valid(payload) THEN CAST(json_extract(payload, '$.journal_id') AS TEXT) END`

// LetvaPoPovijestiSifara traži letvu na površini po šifri iz zadnje verzije
// letve pod oznakom id. Kad letve s tom šifrom nema, šifra je promijenjena
// poslije, pod stalnom oznakom iz nje, pa se traži dalje odande. Ide se samo
// prema novijim verzijama: šifra koju je kasnije dobila druga letva ne vodi
// na nju, a traženje završi jer svaki korak traži noviju verziju od
// prethodne. Vraća prazno kad takve letve nema.
func LetvaPoPovijestiSifara(ctx context.Context, q Execer, id string) (string, error) {
	oznaka, nakon := id, ""
	for {
		sifra, verzija, err := zadnjaSifraLetve(ctx, q, oznaka, nakon)
		if err != nil || sifra == "" {
			return "", err
		}
		var nadjena string
		err = q.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ?`, sifra).Scan(&nadjena)
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return nadjena, err
		}
		oznaka, nakon = StableID("station", sifra).String(), verzija
	}
}

// zadnjaSifraLetve vraća šifru iz zadnje verzije letve pod oznakom, ako je
// novija od verzije nakon, i oznaku te verzije; prazno kad takve verzije nema
// ili ne nosi šifru
func zadnjaSifraLetve(ctx context.Context, q Execer, oznaka, nakon string) (sifra, verzija string, err error) {
	err = q.QueryRowContext(ctx, `SELECT COALESCE(`+SifraVerzijeLetve+`, ''), version_id
		FROM record_versions WHERE entity = 'stations' AND entity_id = ? AND version_id > ? AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id DESC LIMIT 1`,
		oznaka, nakon).Scan(&sifra, &verzija)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return sifra, verzija, err
}
